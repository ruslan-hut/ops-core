package tg

import (
	"strings"
	"testing"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

func TestUnreadLines(t *testing.T) {
	rows := []NotifRow{
		{Kind: "comment", Title: "Звірка каси", Actor: "Іван", Excerpt: "<p>Подивіться <b>залишки</b></p>"},
		{Kind: "mention", Title: "Акт", Actor: "Оля"},
		{Kind: "changed", Title: "Переоблік", Actor: "Петро", ChangeKey: "status", ChangeArgs: map[string]string{"status": "in_progress"}},
		{Kind: "changed", Title: "Інвентаризація", ChangeKey: "role", ChangeArgs: map[string]string{"role": "participant"}},
		{Kind: "deadline_passed", Title: "Звіт"},
	}
	lines := unreadLines(rows)
	if len(lines) != 5 {
		t.Fatalf("got %d lines: %v", len(lines), lines)
	}
	want := []string{
		"💬 <b>Звірка каси</b> — Іван: Подивіться залишки",
		"📣 <b>Акт</b> — вас згадали: Оля",
		"✏️ <b>Переоблік</b> — статус: В роботі · Петро",
		"✏️ <b>Інвентаризація</b> — вас додали як учасника",
		"⌛️ <b>Звіт</b> — дедлайн минув",
	}
	for i, w := range want {
		if lines[i] != w {
			t.Errorf("line %d = %q, want %q", i, lines[i], w)
		}
	}
}

func TestUnreadLines_Limit(t *testing.T) {
	rows := make([]NotifRow, unreadListLimit+3)
	for i := range rows {
		rows[i] = NotifRow{Kind: "comment", Title: "t"}
	}
	if got := len(unreadLines(rows)); got != unreadListLimit {
		t.Errorf("listed %d rows, want the %d newest", got, unreadListLimit)
	}
	if got := unreadLines(nil); len(got) != 0 {
		t.Errorf("no rows = %v", got)
	}
}

func TestUnreadLines_UnknownKindStaysReadable(t *testing.T) {
	lines := unreadLines([]NotifRow{{Kind: "brand_new", Title: "Задача", Actor: "Оля"}})
	if len(lines) != 1 || !strings.Contains(lines[0], "🔔") || !strings.Contains(lines[0], "Оля") {
		t.Errorf("unknown kind = %v", lines)
	}
}

func TestUnreadLines_EscapesUserText(t *testing.T) {
	lines := unreadLines([]NotifRow{{Kind: "comment", Title: "a < b", Actor: "O'Neil & Co", Excerpt: "5 < 6"}})
	if strings.Contains(lines[0], "a < b") || !strings.Contains(lines[0], "a &lt; b") {
		t.Errorf("title not escaped: %q", lines[0])
	}
	if !strings.Contains(lines[0], "5 &lt; 6") {
		t.Errorf("excerpt not escaped: %q", lines[0])
	}
}

func TestFormatDigest_UnreadBlock(t *testing.T) {
	rows := []NotifRow{{Kind: "comment", Title: "Каса", Actor: "Іван", Excerpt: "є питання"}}
	text := formatDigest(digestData{}, 7, rows)
	if !strings.Contains(text, "Непрочитані сповіщення: <b>7</b>") {
		t.Errorf("counter missing: %q", text)
	}
	if !strings.Contains(text, "💬 <b>Каса</b> — Іван: є питання") {
		t.Errorf("row missing: %q", text)
	}
	if !strings.Contains(text, "…та ще 6") {
		t.Errorf("rest-of-the-inbox line missing: %q", text)
	}
	// Nothing unread: no block at all.
	if strings.Contains(formatDigest(digestData{}, 0, nil), "Непрочитані") {
		t.Error("zero unread must not add the block")
	}
	// A counter the rows can't explain (rows unavailable) still sends.
	if text := formatDigest(digestData{}, 3, nil); strings.Contains(text, "та ще") {
		t.Errorf("no rows means no tail line: %q", text)
	}
}

func TestInboxTaskIDs(t *testing.T) {
	rows := []NotifRow{
		{Kind: "comment", TaskID: "t1"},
		{Kind: "payment_request_status"},
		{Kind: "mention", TaskID: "t2"},
		{Kind: "changed", TaskID: "t1"},
	}
	got := inboxTaskIDs(rows)
	if len(got) != 2 || got[0] != "t1" || got[1] != "t2" {
		t.Errorf("got %v, want [t1 t2] — newest first, once each", got)
	}
	if got := inboxTaskIDs([]NotifRow{{Kind: "payment_request_status"}}); len(got) != 0 {
		t.Errorf("rows without a task = %v", got)
	}
}

func TestInboxSectionView(t *testing.T) {
	b := &Bot{loc: time.UTC, publicURL: "https://ops.example.com"}
	secs := []section{{Kind: secInbox, Tasks: []tasks.Task{{ID: "t1", Title: "Каса"}, {ID: "t2", Title: "Акт"}}}}

	menu := b.menuRows(secs)
	if len(menu) == 0 || menu[0][0].Text != "🔔 Задачі зі сповіщень · 2" {
		t.Fatalf("menu row = %+v", menu)
	}
	if *menu[0][0].CallbackData != cbSection(secInbox) {
		t.Errorf("menu row opens %q", *menu[0][0].CallbackData)
	}

	v := b.sectionView(secInbox, secs)
	if !strings.Contains(v.text, "🔔 Задачі зі сповіщень</b> · 2") {
		t.Errorf("section text = %q", v.text)
	}
	// Two cards, the link to the inbox, and back to the menu.
	if len(v.rows) != 4 {
		t.Fatalf("section rows = %d: %+v", len(v.rows), v.rows)
	}
	if *v.rows[0][0].CallbackData != cbCard("t1", secInbox) {
		t.Errorf("first card = %q", *v.rows[0][0].CallbackData)
	}
	if v.rows[2][0].URL == nil || *v.rows[2][0].URL != "https://ops.example.com/notifications" {
		t.Errorf("inbox link = %+v", v.rows[2][0])
	}
	// A card from this section comes back to it.
	if _, _, _, back, ok := parseCallback(cbCard("t1", secInbox)); !ok || back != secInbox {
		t.Errorf("card callback: back = %q, ok = %v", back, ok)
	}
}
