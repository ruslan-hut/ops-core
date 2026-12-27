package paymentreq

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// BankClient calls the bank gateway's payment endpoints: a checked request becomes a monobank payment prepared for
// signing. The bank gateway never signs it; the founders and the lawyer do.
type BankClient struct {
	base string
	key  string
	http *http.Client

	mu        sync.Mutex
	accounts  []string
	accountAt time.Time
}

// accountsTTL is how long the list of accounts with payment access is kept:
// an admin ticks an account in the bank gateway rarely, a check runs per request.
const accountsTTL = 10 * time.Minute

// NewBankClient builds the client. An empty base disables it.
func NewBankClient(base, key string, timeout time.Duration) *BankClient {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &BankClient{
		base: strings.TrimRight(strings.TrimSpace(base), "/"),
		key:  key,
		http: &http.Client{
			Timeout:       timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Enabled reports whether an address is configured.
func (c *BankClient) Enabled() bool { return c != nil && c.base != "" }

// The bank gateway's error codes this side acts on.
const (
	BankCurrencyNotSupported = "currency_not_supported"
	BankRejected             = "bank_rejected"
	BankConflict             = "payment_conflict"
	BankAlreadyPrepared      = "payment_already_prepared"
	BankNotFound             = "payment_not_found"
	BankNotConfigured        = "bank_not_configured"
	BankUnavailable          = "bank_unavailable"
	BankDisabled             = "bank_disabled"
)

// BankError is an answer of the bank gateway other than 2xx, or no answer at all
// (Code bank_unavailable, Status 0).
type BankError struct {
	Status  int
	Code    string
	Message string
}

func (e *BankError) Error() string {
	return fmt.Sprintf("bank gateway %d %s: %s", e.Status, e.Code, e.Message)
}

// Retryable is whether the same call may succeed later: the bank or the bank gateway
// down, its setup incomplete, an older payment still live until someone
// declines it in monobank, or OpsCore's key refused by the bank gateway (401) — a
// key being rotated is fixed in config, not by the payee, so the request
// waits for it instead of failing for good.
func (e *BankError) Retryable() bool {
	switch e.Code {
	case BankUnavailable, BankNotConfigured, BankDisabled, BankAlreadyPrepared, "bank_auth_failed", "timeout", "storage_unavailable":
		return true
	}
	return e.Status == 0 || e.Status >= 500 || e.Status == http.StatusTooManyRequests || e.Status == http.StatusUnauthorized
}

// Receiver is the payee of a payment.
type Receiver struct {
	IBAN   string `json:"iban"`
	EDRPOU string `json:"edrpou"`
	Name   string `json:"name"`
}

// BankPaymentRequest is the body of POST /api/v1/monobank/payments.
type BankPaymentRequest struct {
	RequestID   string   `json:"request_id"`
	Version     int      `json:"version"`
	Currency    string   `json:"currency"`
	Amount      int64    `json:"amount"`
	Receiver    Receiver `json:"receiver"`
	Destination string   `json:"destination"`
	// SenderIBAN is the account the money leaves from: the request's cash
	// desk. The bank gateway picks the client that serves it; empty would fall back
	// to its default account, which is why a request without one is never sent.
	SenderIBAN string `json:"sender_iban,omitempty"`
}

// BankPayment is the bank gateway's payment object, the part kept here.
type BankPayment struct {
	Version       int        `bson:"version"                   json:"version"`
	Stage         string     `bson:"stage"                     json:"stage"`
	BankPaymentID string     `bson:"bank_payment_id,omitempty" json:"-"`
	BankState     string     `bson:"bank_state,omitempty"      json:"bankState,omitempty"`
	BankStatus    string     `bson:"bank_status,omitempty"     json:"bankStatus,omitempty"`
	LastError     string     `bson:"last_error,omitempty"      json:"-"`
	PreparedAt    *time.Time `bson:"prepared_at,omitempty"     json:"preparedAt,omitempty"`
	CompletedAt   *time.Time `bson:"completed_at,omitempty"    json:"completedAt,omitempty"`
}

type bankPaymentWire struct {
	Version     int        `json:"version"`
	Stage       string     `json:"stage"`
	BankID      string     `json:"bank_payment_id"`
	State       string     `json:"bank_state"`
	Status      string     `json:"bank_status"`
	Error       string     `json:"last_error"`
	PreparedAt  *time.Time `json:"prepared_at"`
	CompletedAt *time.Time `json:"completed_at"`
}

func (w bankPaymentWire) payment() BankPayment {
	return BankPayment{
		Version: w.Version, Stage: w.Stage, BankPaymentID: w.BankID, BankState: w.State,
		BankStatus: w.Status, LastError: oneLine(w.Error), PreparedAt: w.PreparedAt, CompletedAt: w.CompletedAt,
	}
}

// Final is whether the bank has decided the payment: done or declined.
func (p BankPayment) Final() bool {
	return p.BankStatus == "DONE" || p.BankStatus == "DECLINED" || p.BankState == "DECLINED" || p.Stage == "rejected"
}

// Prepare sends a payment for signing. Repeating it with the same request id
// and version returns the payment already made.
func (c *BankClient) Prepare(ctx context.Context, body BankPaymentRequest) (BankPayment, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return BankPayment{}, err
	}
	return c.payment(ctx, http.MethodPost, "/api/v1/monobank/payments", raw)
}

// Payment reads a payment's state, refreshed from the bank by the bank gateway.
func (c *BankClient) Payment(ctx context.Context, requestID string, version int) (BankPayment, error) {
	return c.payment(ctx, http.MethodGet,
		"/api/v1/monobank/payments/"+url.PathEscape(requestID)+"?version="+strconv.Itoa(version), nil)
}

// PaymentAccounts are the IBANs the bank gateway can prepare a payment from: its
// GET /api/v1/accounts rows marked payments — the selected UAH accounts of
// enabled monobank ТОВ clients, ФОП ones not. Kept for accountsTTL.
func (c *BankClient) PaymentAccounts(ctx context.Context) ([]string, error) {
	c.mu.Lock()
	if c.accounts != nil && time.Since(c.accountAt) < accountsTTL {
		defer c.mu.Unlock()
		return c.accounts, nil
	}
	c.mu.Unlock()
	raw, err := c.do(ctx, http.MethodGet, "/api/v1/accounts?limit=1000", nil)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Account  string `json:"account"`
		Payments bool   `json:"payments"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, &BankError{Code: BankUnavailable, Message: "unreadable answer"}
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.Payments {
			out = append(out, normalIBAN(r.Account))
		}
	}
	c.mu.Lock()
	c.accounts, c.accountAt = out, time.Now()
	c.mu.Unlock()
	return out, nil
}

func (c *BankClient) payment(ctx context.Context, method, path string, body []byte) (BankPayment, error) {
	raw, err := c.do(ctx, method, path, body)
	if err != nil {
		return BankPayment{}, err
	}
	var w bankPaymentWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return BankPayment{}, &BankError{Code: BankUnavailable, Message: "unreadable answer"}
	}
	return w.payment(), nil
}

// do calls the bank gateway and returns the data of a 2xx answer.
func (c *BankClient) do(ctx context.Context, method, path string, body []byte) (json.RawMessage, error) {
	if !c.Enabled() {
		return nil, &BankError{Code: BankDisabled, Message: "bank gateway address not configured"}
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &BankError{Code: BankUnavailable, Message: err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, &BankError{Code: BankUnavailable, Message: err.Error()}
	}
	var env struct {
		Data      json.RawMessage `json:"data"`
		Message   string          `json:"status_message"`
		ErrorCode string          `json:"error_code"`
	}
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		code := env.ErrorCode
		if code == "" {
			code = BankUnavailable
		}
		return nil, &BankError{Status: resp.StatusCode, Code: code, Message: oneLine(env.Message)}
	}
	return env.Data, nil
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) > 200 {
		s = string([]rune(s)[:200])
	}
	return s
}

// errNotKopecks means a sum has more than two decimals or is not a number.
var errNotKopecks = errors.New("amount is not a whole number of kopecks")

// Kopecks converts 1C's decimal text exactly.
func Kopecks(amount string) (int64, error) {
	amount = normalAmount(amount)
	if !amountRe.MatchString(amount) {
		return 0, errNotKopecks
	}
	r, ok := new(big.Rat).SetString(amount)
	if !ok {
		return 0, errNotKopecks
	}
	r.Mul(r, big.NewRat(100, 1))
	if !r.IsInt() || r.Sign() <= 0 || !r.Num().IsInt64() {
		return 0, errNotKopecks
	}
	return r.Num().Int64(), nil
}
