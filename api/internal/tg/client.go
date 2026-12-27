package tg

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// requestTimeout caps one Bot API call. It sits above the 30 s long poll of
// RunUpdates, so getUpdates ends on Telegram's answer, not on this.
const requestTimeout = 60 * time.Second

// initTimeout caps the getMe the bot is created with. It runs before the API
// listens, so an unreachable Telegram must cost seconds, not the deploy's
// whole health-check window.
const initTimeout = 10 * time.Second

// newHTTPClient pings an idle HTTP/2 connection. Without it a dead connection
// to api.telegram.org stays in the pool and every getUpdates queued on it
// fails for half an hour; with it the connection is dropped within ~40 s.
func newHTTPClient() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.HTTP2 = &http.HTTP2Config{
		SendPingTimeout: 30 * time.Second,
		PingTimeout:     10 * time.Second,
	}
	return &http.Client{Transport: tr, Timeout: requestTimeout}
}

// tokenSafeClient is the Bot API's HTTP client. The library builds the URL
// as …/bot<token>/<method>, so every transport error carries the token; it is
// masked here, before the library logs the error or hands it to us.
//
// It is also where every call's outcome is seen, so it feeds the bot's
// health (nil = not recorded).
type tokenSafeClient struct {
	client *http.Client
	token  string
	health *apiHealth
}

func (c tokenSafeClient) Do(req *http.Request) (*http.Response, error) {
	resp, err := c.client.Do(req)
	if err != nil {
		err = redactErr(err, c.token)
	}
	c.health.record(req, resp, err, time.Now())
	return resp, err
}

func redact(s, token string) string {
	if token == "" {
		return s
	}
	return strings.ReplaceAll(s, token, "***")
}

func redactErr(err error, token string) error {
	if err == nil || token == "" || !strings.Contains(err.Error(), token) {
		return err
	}
	var ue *url.Error
	if errors.As(err, &ue) && ue == err && !strings.Contains(ue.Err.Error(), token) {
		return &url.Error{Op: ue.Op, URL: redact(ue.URL, token), Err: ue.Err}
	}
	return errors.New(redact(err.Error(), token))
}

// libLogger sends the library's own lines (the getUpdates retry loop) to slog
// instead of stderr, masked in case one still carries the token.
type libLogger struct{ token string }

func (l libLogger) Println(v ...any) {
	slog.Warn("tg lib", "msg", redact(strings.TrimSuffix(fmt.Sprintln(v...), "\n"), l.token))
}

func (l libLogger) Printf(format string, v ...any) {
	slog.Warn("tg lib", "msg", redact(strings.TrimSuffix(fmt.Sprintf(format, v...), "\n"), l.token))
}

func newBotAPI(token string, health *apiHealth) (*tgbotapi.BotAPI, error) {
	if err := tgbotapi.SetLogger(libLogger{token: token}); err != nil {
		return nil, err
	}
	first := newHTTPClient()
	first.Timeout = initTimeout
	api, err := tgbotapi.NewBotAPIWithClient(token, tgbotapi.APIEndpoint, tokenSafeClient{client: first, token: token, health: health})
	if err != nil {
		return nil, redactErr(err, token)
	}
	api.Client = tokenSafeClient{client: newHTTPClient(), token: token, health: health}
	return api, nil
}
