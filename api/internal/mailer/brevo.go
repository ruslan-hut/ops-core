package mailer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const brevoEndpoint = "https://api.brevo.com/v3/smtp/email"

// BrevoTransport sends transactional email via Brevo's REST API.
//
// Brevo ships an OpenAPI-generated SDK for Node/Python/PHP but not Go; the
// REST surface for transactional send is a single POST and not worth
// pulling a generated client for.
type BrevoTransport struct {
	apiKey   string
	endpoint string
	http     *http.Client
}

func NewBrevoTransport(apiKey string, timeout time.Duration) *BrevoTransport {
	return &BrevoTransport{
		apiKey:   apiKey,
		endpoint: brevoEndpoint,
		http:     &http.Client{Timeout: timeout},
	}
}

type brevoAddress struct {
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
}

type brevoPayload struct {
	Sender      brevoAddress   `json:"sender"`
	To          []brevoAddress `json:"to"`
	ReplyTo     *brevoAddress  `json:"replyTo,omitempty"`
	Subject     string         `json:"subject"`
	HTMLContent string         `json:"htmlContent,omitempty"`
	TextContent string         `json:"textContent,omitempty"`
	Tags        []string       `json:"tags,omitempty"`
}

type brevoResponse struct {
	MessageID  string `json:"messageId"`
	MessageIDs any    `json:"messageIds"`
}

type brevoError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (t *BrevoTransport) Send(ctx context.Context, from Sender, m Message) (string, error) {
	payload := brevoPayload{
		Sender:      brevoAddress{Email: from.Email, Name: from.Name},
		To:          toBrevoAddresses(m.To),
		Subject:     m.Subject,
		HTMLContent: m.HTML,
		TextContent: m.Text,
		Tags:        m.Tags,
	}
	if from.ReplyTo != "" {
		payload.ReplyTo = &brevoAddress{Email: from.ReplyTo}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("api-key", t.apiKey)
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "application/json")

	resp, err := t.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("brevo: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 400 {
		var be brevoError
		_ = json.Unmarshal(respBody, &be)
		if be.Message != "" {
			return "", fmt.Errorf("brevo %d %s: %s", resp.StatusCode, be.Code, be.Message)
		}
		const maxErrBody = 300
		if len(respBody) > maxErrBody {
			respBody = append(respBody[:maxErrBody:maxErrBody], "…"...)
		}
		return "", fmt.Errorf("brevo %d: %s", resp.StatusCode, string(respBody))
	}

	var br brevoResponse
	_ = json.Unmarshal(respBody, &br)
	return br.MessageID, nil
}

func toBrevoAddresses(rs []Recipient) []brevoAddress {
	out := make([]brevoAddress, len(rs))
	for i, r := range rs {
		out[i] = brevoAddress{Email: r.Email, Name: r.Name}
	}
	return out
}
