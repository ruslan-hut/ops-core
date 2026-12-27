package paymentreq

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OneCClient calls 1C's HTTP service PaymentRequests (/hs/payment-requests),
// the only way a payment request is written from OpsCore. 1C holds the rules:
// the applicant's cash desks, choice lists, validation and posting all run
// there for the employee passed explicitly, so OpsCore copies none of them.
type OneCClient struct {
	base string
	user string
	pass string
	http *http.Client
}

// ErrOneCDisabled means the client has no address configured.
var ErrOneCDisabled = errors.New("1c client not configured")

// ErrOneCUnavailable wraps transport failures and 5xx answers: the request may
// be retried. Anything else 1C answered is final for that payload.
var ErrOneCUnavailable = errors.New("1c unavailable")

// Reasons an attempt may be retried — short codes, safe to show the author
// (the full error, with addresses, stays in the log).
const (
	ReasonUnreachable = "unreachable"
	ReasonTimeout     = "timeout"
	ReasonAuth        = "auth"
	ReasonServer      = "server"
	ReasonBusy        = "busy"
	ReasonUnreadable  = "unreadable"
)

// Ceilings on how much of 1C's answer is read. A request's document carries
// its files in base64: the agreed 25 MB of files is about 34 MB of answer.
const (
	answerMaxBytes   int64 = 8 << 20
	documentMaxBytes int64 = 40 << 20
)

// ErrOneCTooLarge means 1C answered more than the ceiling of the call: the
// answer is not read at all, rather than cut and misread. Asking again gets
// the same answer, so it is not retryable.
var ErrOneCTooLarge = errors.New("відповідь 1С більша за ліміт")

// UnavailableError is a retryable failure with its reason code. It matches
// ErrOneCUnavailable under errors.Is.
type UnavailableError struct {
	Reason string
	Err    error
}

func (e *UnavailableError) Error() string {
	return "1c unavailable (" + e.Reason + "): " + e.Err.Error()
}
func (e *UnavailableError) Unwrap() error   { return e.Err }
func (e *UnavailableError) Is(t error) bool { return t == ErrOneCUnavailable }

func unavailable(reason string, err error) error { return &UnavailableError{Reason: reason, Err: err} }

// retryableStatus are answers about the moment, not the payload: our
// credentials or the role (fixed by an admin), the server, or a request with
// the same key still in progress.
func retryableStatus(code int) bool {
	switch code {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusRequestTimeout, http.StatusConflict,
		http.StatusLocked, http.StatusTooEarly, http.StatusTooManyRequests:
		return true
	}
	return code >= 500
}

// finalConflicts are 1C's 409 codes that no retry changes: the request is no
// longer ПринятоКОплате, or it has payments already; or a draft's key already
// holds a request the edited body can't be applied to.
var finalConflicts = map[string]bool{"STATUS_CHANGED": true, "PAID": true, CodeAlreadyCreated: true}

// CodeAlreadyCreated: PUT /requests/{id} with a body other than the one the
// request was made from, and the request can't take it any more (it left
// Подготовка, another firm, another recipient). The answer describes the
// request (Ref, Number, Status).
const CodeAlreadyCreated = "ALREADY_CREATED"

// codeGateway marks a refusal from the publication or the web gateway, not
// from 1C's service.
const codeGateway = "GATEWAY"

// OneCError is a 4xx answer of the service: { error, error_code, fields }.
type OneCError struct {
	Status  int          `json:"-"`
	Message string       `json:"error"`
	Code    string       `json:"error_code"`
	Fields  []FieldError `json:"fields"`
	// Ref, Number and RequestStatus describe the request an ALREADY_CREATED
	// answer is about.
	Ref           string `json:"ref,omitempty"`
	Number        string `json:"number,omitempty"`
	RequestStatus string `json:"status,omitempty"`
}

// Answered reports whether 1C's service itself refused, as opposed to the
// gateway in front of it.
func (e *OneCError) Answered() bool { return e.Code != "" && e.Code != codeGateway }

func (e *OneCError) Error() string { return fmt.Sprintf("1c %d %s: %s", e.Status, e.Code, e.Message) }

// FieldError is one problem 1C (or the draft check) found, tied to a form
// field when it can be: field is the request's JSON name, "" when general.
type FieldError struct {
	Field   string `bson:"field"   json:"field"`
	Message string `bson:"message" json:"message"`
}

// NewOneCClient builds the client. An empty base disables it.
func NewOneCClient(base, user, pass string, timeout time.Duration) *OneCClient {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &OneCClient{
		base: strings.TrimRight(strings.TrimSpace(base), "/"),
		user: user,
		pass: pass,
		http: &http.Client{
			Timeout: timeout,
			// A redirect would turn the PUT into a GET; the service never
			// redirects, so one means a misconfigured address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Timeout is the longest one call may take.
func (c *OneCClient) Timeout() time.Duration { return c.http.Timeout }

// Enabled reports whether an address is configured.
func (c *OneCClient) Enabled() bool { return c != nil && c.base != "" }

// Context returns what the form needs before filling: the applicant's unit,
// cash desks, firms, operations. Passed through as 1C sent it.
func (c *OneCClient) Context(ctx context.Context, employeeRef string) (json.RawMessage, error) {
	return c.get(ctx, "/context", url.Values{"employee": {employeeRef}})
}

// ChoiceKinds are the lists the service serves.
var ChoiceKinds = map[string]bool{
	"counterparty": true, "account": true, "card": true,
	"cost_article": true, "warehouse": true, "pay_method": true,
	"enterprise_type": true, "supplier_kind": true, "supplier_fields": true,
}

// Choices returns one choice list, filtered for the applicant.
func (c *OneCClient) Choices(ctx context.Context, kind string, q url.Values) (json.RawMessage, error) {
	if !ChoiceKinds[kind] {
		return nil, &OneCError{Status: http.StatusNotFound, Code: "UNKNOWN_KIND", Message: "unknown list"}
	}
	return c.get(ctx, "/choices/"+kind, q)
}

// OneCRequest is 1C's answer about a created (or found) request.
type OneCRequest struct {
	Ref     string `json:"ref"`
	Number  string `json:"number"`
	Date    string `json:"date"`
	Status  string `json:"status"`
	Posted  bool   `json:"posted"`
	Created bool   `json:"created"`
	// Updated: the request was already there and 1C applied this body to it
	// (a draft edited after an unanswered send, Tb3835f8c).
	Updated bool `json:"updated"`

	// What 1C did with analytics.fill, when the body carried one.
	Filled     []string       `json:"filled"`
	Mismatches []FillMismatch `json:"mismatches"`
	FillErrors []FieldError   `json:"fill_errors"`
}

// FillMismatch is a card field that already held another value than the
// document's: 1C kept the card's.
type FillMismatch struct {
	Field string `bson:"field" json:"field"`
	Card  string `bson:"card"  json:"card"`
	Sent  string `bson:"sent"  json:"sent"`
}

// FillResult is 1C's answer to analytics.fill, shown to the author after
// Send: what went into the counterparty's card, what differs there, and why
// the card could not be written (the request goes on regardless).
type FillResult struct {
	Filled     []string       `bson:"filled,omitempty"     json:"filled,omitempty"`
	Mismatches []FillMismatch `bson:"mismatches,omitempty" json:"mismatches,omitempty"`
	Errors     []FieldError   `bson:"errors,omitempty"     json:"errors,omitempty"`
}

// fillResult is the answer's fill part; nil when there is none.
func (q OneCRequest) fillResult() *FillResult {
	if len(q.Filled) == 0 && len(q.Mismatches) == 0 && len(q.FillErrors) == 0 {
		return nil
	}
	return &FillResult{Filled: q.Filled, Mismatches: q.Mismatches, Errors: q.FillErrors}
}

// Create writes and posts the request under key id. Repeating the call with
// the same id returns the request already made and applies nothing.
func (c *OneCClient) Create(ctx context.Context, id string, payload any) (OneCRequest, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return OneCRequest{}, err
	}
	raw, err := c.do(ctx, http.MethodPut, "/requests/"+url.PathEscape(id), nil, body, answerMaxBytes)
	if err != nil {
		return OneCRequest{}, err
	}
	var out OneCRequest
	if err := json.Unmarshal(raw, &out); err != nil || out.Ref == "" {
		return OneCRequest{}, unavailable(ReasonUnreadable, errors.New("answer without a request ref"))
	}
	return out, nil
}

// RequestDocument is a request's invoice as 1C keeps it: the files of its
// Файлы table and those attached to its basis document.
type RequestDocument struct {
	Ref    string `json:"ref"`
	Number string `json:"number"`
	Status string `json:"status"`
	Files  []struct {
		Name   string `json:"name"`
		Data   string `json:"data"`
		Source string `json:"source"`
		Kind   string `json:"kind"`
		// Origin auto: OpsCore laid the file out of an archive and keeps its
		// bytes; 1C answers its SHA-256 instead of data.
		Origin string `json:"origin"`
		SHA256 string `json:"sha256"`
	} `json:"files"`
}

// Document returns the files of the request with 1C ref (the document's own
// UUID, not an OpsCore draft key: requests made in 1C have none).
func (c *OneCClient) Document(ctx context.Context, ref string) ([]DraftFile, error) {
	raw, err := c.do(ctx, http.MethodGet, "/requests/"+url.PathEscape(ref)+"/document", nil, nil, documentMaxBytes)
	if err != nil {
		return nil, err
	}
	var doc RequestDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, unavailable(ReasonUnreadable, err)
	}
	out := make([]DraftFile, 0, len(doc.Files))
	for _, f := range doc.Files {
		if strings.EqualFold(f.Origin, OriginAuto) {
			out = append(out, DraftFile{Name: f.Name, Source: f.Source, Kind: docKind(f.Kind),
				Origin: OriginAuto, SHA256: strings.ToLower(strings.TrimSpace(f.SHA256))})
			continue
		}
		data, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil {
			return nil, unavailable(ReasonUnreadable, fmt.Errorf("file %q: %w", f.Name, err))
		}
		out = append(out, DraftFile{Name: f.Name, Data: data, Source: f.Source, Kind: docKind(f.Kind)})
	}
	return out, nil
}

// Attachments adds the files OpsCore laid out of the request's archives
// (origin auto), replaces its goods and services when Items is set and drops
// the archives read in full (POST /requests/{ref}/attachments). 1C skips a
// file it has by SHA-256 and never changes the request's amount. Items alone
// it takes in any status, without touching the document's ДатаИзменения; with
// files or remove_sha256 a request past Подготовка answers 409 STATUS_CHANGED
// to the whole call. 409 LOCKED (the request is open in 1C) is retryable.
func (c *OneCClient) Attachments(ctx context.Context, ref string, body AttachmentsBody) (AttachmentsResult, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return AttachmentsResult{}, err
	}
	out, err := c.do(ctx, http.MethodPost, "/requests/"+url.PathEscape(ref)+"/attachments", nil, raw, answerMaxBytes)
	if err != nil {
		return AttachmentsResult{}, err
	}
	var res AttachmentsResult
	if err := json.Unmarshal(out, &res); err != nil {
		return AttachmentsResult{}, unavailable(ReasonUnreadable, err)
	}
	return res, nil
}

// ReworkBody is the body of POST /requests/{ref}/rework.
type ReworkBody struct {
	Comment       string        `json:"comment"`
	Discrepancies []Discrepancy `json:"discrepancies"`
	Actor         string        `json:"actor"`
}

// ReworkResult is 1C's answer to a rework.
type ReworkResult struct {
	Number        string `json:"number"`
	Status        string `json:"status"`
	StatusComment string `json:"status_comment"`
}

// Rework returns the request to its author (status Доработка) with the
// comment. 1C answers 409 STATUS_CHANGED when the request is no longer
// ПринятоКОплате.
func (c *OneCClient) Rework(ctx context.Context, ref string, body ReworkBody) (ReworkResult, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return ReworkResult{}, err
	}
	out, err := c.do(ctx, http.MethodPost, "/requests/"+url.PathEscape(ref)+"/rework", nil, raw, answerMaxBytes)
	if err != nil {
		return ReworkResult{}, err
	}
	var res ReworkResult
	if err := json.Unmarshal(out, &res); err != nil {
		return ReworkResult{}, unavailable(ReasonUnreadable, err)
	}
	return res, nil
}

func (c *OneCClient) get(ctx context.Context, path string, q url.Values) (json.RawMessage, error) {
	return c.do(ctx, http.MethodGet, path, q, nil, answerMaxBytes)
}

func (c *OneCClient) do(ctx context.Context, method, path string, q url.Values, body []byte, limit int64) (json.RawMessage, error) {
	if !c.Enabled() {
		return nil, ErrOneCDisabled
	}
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.user, c.pass)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var ne interface{ Timeout() bool }
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
			return nil, unavailable(ReasonTimeout, err)
		}
		return nil, unavailable(ReasonUnreachable, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, unavailable(ReasonUnreachable, err)
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrOneCTooLarge, limit)
	}
	code := resp.StatusCode
	if code == http.StatusConflict {
		// 409 is mostly "the same key is still in progress", but a rework
		// refused because the request moved on in 1C is final.
		var e OneCError
		if json.Unmarshal(raw, &e) == nil && finalConflicts[e.Code] {
			e.Status = code
			return nil, &e
		}
	}
	switch {
	case code >= 200 && code < 300:
		return raw, nil
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return nil, unavailable(ReasonAuth, fmt.Errorf("status %d", code))
	case retryableStatus(code) && code >= 500:
		return nil, unavailable(ReasonServer, fmt.Errorf("status %d", code))
	case retryableStatus(code):
		return nil, unavailable(ReasonBusy, fmt.Errorf("status %d", code))
	}
	e := &OneCError{Status: code}
	if json.Unmarshal(raw, e) != nil || e.Code == "" {
		// Not the service's own error shape: the publication or the web
		// gateway refused the request itself (unknown path, body too large).
		// Sending it again would get the same answer.
		return nil, &OneCError{Status: code, Code: codeGateway, Message: "gateway"}
	}
	return nil, e
}
