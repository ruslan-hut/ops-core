package auth

import "testing"

func TestTelegramActive(t *testing.T) {
	tests := []struct {
		name string
		u    User
		want bool
	}{
		{"linked", User{TelegramChatID: "1"}, true},
		{"linked active", User{TelegramChatID: "1", AccountState: AccountActive}, true},
		{"not linked", User{}, false},
		{"paused", User{TelegramChatID: "1", TelegramPaused: true}, false},
		{"deactivated by 1C", User{TelegramChatID: "1", AccountState: AccountInactive}, false},
		{"no login", User{TelegramChatID: "1", AccountState: AccountNoLogin}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.u.TelegramActive(); got != tt.want {
				t.Errorf("TelegramActive() = %v, want %v", got, tt.want)
			}
		})
	}
}
