package tg

import (
	"testing"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func TestFromPrivateChat(t *testing.T) {
	msg := func(kind string) *tgbotapi.Message {
		return &tgbotapi.Message{Chat: &tgbotapi.Chat{Type: kind}}
	}
	cases := []struct {
		name string
		u    tgbotapi.Update
		want bool
	}{
		{"direct message", tgbotapi.Update{Message: msg("private")}, true},
		{"group", tgbotapi.Update{Message: msg("group")}, false},
		{"supergroup", tgbotapi.Update{Message: msg("supergroup")}, false},
		{"channel", tgbotapi.Update{Message: msg("channel")}, false},
		{"button in a direct message", tgbotapi.Update{CallbackQuery: &tgbotapi.CallbackQuery{Message: msg("private")}}, true},
		{"button in a group", tgbotapi.Update{CallbackQuery: &tgbotapi.CallbackQuery{Message: msg("group")}}, false},
		{"button with no message", tgbotapi.Update{CallbackQuery: &tgbotapi.CallbackQuery{}}, false},
		{"neither", tgbotapi.Update{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := fromPrivateChat(c.u); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
