package tg

import (
	"errors"
	"fmt"
	"testing"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func TestChatBlocked(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"blocked", &tgbotapi.Error{Code: 403, Message: "Forbidden: bot was blocked by the user"}, true},
		{"deactivated", &tgbotapi.Error{Code: 403, Message: "Forbidden: user is deactivated"}, true},
		{"wrapped", fmt.Errorf("send: %w", &tgbotapi.Error{Code: 403}), true},
		{"bad request", &tgbotapi.Error{Code: 400, Message: "Bad Request: chat not found"}, false},
		{"rate limit", &tgbotapi.Error{Code: 429}, false},
		{"transport", errors.New("dial tcp: timeout"), false},
		{"nil", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := chatBlocked(tt.err); got != tt.want {
				t.Errorf("chatBlocked(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}
