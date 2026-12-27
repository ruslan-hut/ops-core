package tg

import (
	"strings"
	"testing"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"

	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

var (
	menuNow = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	me      = tasks.Person{Email: "me@x", Name: "Me"}
	other   = tasks.Person{Email: "other@x", Name: "Other"}
)

func TestSectionOf(t *testing.T) {
	past := menuNow.Add(-time.Hour)
	later := menuNow.Add(3 * time.Hour)
	nextWeek := menuNow.AddDate(0, 0, 7)
	endOfDay := time.Date(2026, 6, 15, 23, 59, 59, 0, time.UTC)
	mine := []tasks.Person{me}

	tests := []struct {
		name string
		task tasks.Task
		want sectionKind
	}{
		{"overdue beats blocked", tasks.Task{Status: tasks.StatusBlocked, Responsible: mine, Deadline: &past}, secOverdue},
		{"due today beats in progress", tasks.Task{Status: tasks.StatusInProgress, Responsible: mine, Deadline: &later}, secDueToday},
		{"reviewer", tasks.Task{Status: tasks.StatusAwaitingReview, Reviewer: &me, Responsible: []tasks.Person{other}}, secReview},
		{"blocked", tasks.Task{Status: tasks.StatusBlocked, Responsible: mine}, secBlocked},
		{"start ready", tasks.Task{Status: tasks.StatusAwaitingStart, Responsible: mine, Deadline: &nextWeek}, secStart},
		{"in progress later", tasks.Task{Status: tasks.StatusInProgress, Responsible: mine, Deadline: &nextWeek}, secWork},
		{"in progress undated", tasks.Task{Status: tasks.StatusInProgress, Responsible: mine}, secWork},
		{"email case is ignored", tasks.Task{Status: tasks.StatusInProgress, Responsible: []tasks.Person{{Email: "ME@X"}}}, secWork},
		{"draft stays out", tasks.Task{Status: tasks.StatusDraft, Responsible: mine}, secNone},
		{"awaiting my colleague", tasks.Task{Status: tasks.StatusInProgress, Responsible: []tasks.Person{other}}, secNone},
		{"participant overdue", tasks.Task{Status: tasks.StatusInProgress, Participants: mine, Responsible: []tasks.Person{other}, Deadline: &past}, secOverdue},
		{"participant in progress", tasks.Task{Status: tasks.StatusInProgress, Participants: []tasks.Person{{Email: "ME@X"}}, Responsible: []tasks.Person{other}}, secWork},
		{"reviewer before the review stage", tasks.Task{Status: tasks.StatusInProgress, Reviewer: &me, Responsible: []tasks.Person{other}, Deadline: &past}, secNone},
		{"watcher", tasks.Task{Status: tasks.StatusInProgress, Watchers: mine, Responsible: []tasks.Person{other}, Deadline: &past}, secNone},
		{"owner", tasks.Task{Status: tasks.StatusInProgress, OwnerEmail: "me@x", Responsible: []tasks.Person{other}, Deadline: &past}, secNone},
		{"author without responsibility", tasks.Task{Status: tasks.StatusInProgress, CreatedBy: "me@x", Responsible: []tasks.Person{other}}, secNone},
		{"closed", tasks.Task{Status: tasks.StatusClosed, Responsible: mine, Deadline: &past}, secNone},
		// Handed in for review: the deadline is no longer the doer's.
		{"my work in review past its deadline", tasks.Task{Status: tasks.StatusAwaitingReview, Responsible: mine, Reviewer: &other, Deadline: &past}, secNone},
		{"my work in review due today", tasks.Task{Status: tasks.StatusAwaitingReview, Responsible: mine, Reviewer: &other, Deadline: &later}, secNone},
		{"reviewing past the deadline", tasks.Task{Status: tasks.StatusAwaitingReview, Reviewer: &me, Responsible: []tasks.Person{other}, Deadline: &past}, secReview},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sectionOf(tt.task, "me@x", menuNow, endOfDay); got != tt.want {
				t.Errorf("sectionOf = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildSections_OrderAndSort(t *testing.T) {
	soon := menuNow.AddDate(0, 0, 2)
	far := menuNow.AddDate(0, 0, 9)
	mine := []tasks.Person{me}
	all := []tasks.Task{
		{Title: "undated", Status: tasks.StatusInProgress, Responsible: mine},
		{Title: "far", Status: tasks.StatusInProgress, Responsible: mine, Deadline: &far},
		{Title: "soon", Status: tasks.StatusInProgress, Responsible: mine, Deadline: &soon},
		{Title: "start", Status: tasks.StatusAwaitingStart, Responsible: mine},
	}
	secs := buildSections(all, "me@x", menuNow)
	if len(secs) != 2 || secs[0].Kind != secStart || secs[1].Kind != secWork {
		t.Fatalf("sections = %+v", secs)
	}
	got := []string{secs[1].Tasks[0].Title, secs[1].Tasks[1].Title, secs[1].Tasks[2].Title}
	if strings.Join(got, ",") != "soon,far,undated" {
		t.Errorf("order = %v", got)
	}
	if buildSections(all, "", menuNow) != nil {
		t.Error("no email, no sections")
	}
}

func TestDigestFor_InProgressAloneStaysQuiet(t *testing.T) {
	work := []tasks.Task{{Status: tasks.StatusInProgress, Responsible: []tasks.Person{me}}}
	d := digestFor(work, "me@x", menuNow)
	if !d.empty() {
		t.Errorf("work in progress must not send a digest: %+v", d)
	}
	if len(d.Sections) != 1 {
		t.Errorf("but the menu still lists it: %+v", d.Sections)
	}
	start := []tasks.Task{{Status: tasks.StatusAwaitingStart, Responsible: []tasks.Person{me}}}
	if digestFor(start, "me@x", menuNow).empty() {
		t.Error("a task ready to start must send a digest")
	}
}

func allButtons(v view) []tgbotapi.InlineKeyboardButton {
	var out []tgbotapi.InlineKeyboardButton
	for _, r := range v.rows {
		out = append(out, r...)
	}
	return out
}

func labels(v view) string {
	var out []string
	for _, b := range allButtons(v) {
		out = append(out, b.Text)
	}
	return strings.Join(out, "|")
}

func TestSectionView_LimitAndCount(t *testing.T) {
	b := &Bot{loc: time.UTC, publicURL: "https://ops.test"}
	build := func(n int) []section {
		ts := make([]tasks.Task, n)
		for i := range ts {
			ts[i] = tasks.Task{ID: "T1", Title: "t"}
		}
		return []section{{Kind: secWork, Tasks: ts}}
	}

	v := b.sectionView(secWork, build(7))
	if !strings.Contains(v.text, "показано 5 з 7") {
		t.Errorf("text = %q", v.text)
	}
	if len(v.rows) != 7 { // 5 tasks, the web link, back
		t.Errorf("rows = %d", len(v.rows))
	}
	if u := v.rows[5][0].URL; u == nil || *u != "https://ops.test/work/list" {
		t.Errorf("web link = %v", u)
	}

	v = b.sectionView(secWork, build(5))
	if strings.Contains(v.text, "показано") || len(v.rows) != 6 {
		t.Errorf("exactly the limit needs no web link: %q, %d rows", v.text, len(v.rows))
	}

	if v = b.sectionView(secStart, nil); !strings.Contains(v.text, "порожньо") || len(v.rows) != 1 {
		t.Errorf("empty section: %q, %d rows", v.text, len(v.rows))
	}
}

func TestWebButton_OnlyForPublicURLs(t *testing.T) {
	for _, base := range []string{"", "http://localhost:4200"} {
		b := &Bot{loc: time.UTC, publicURL: base}
		if b.webButton("x", "/today") != nil {
			t.Errorf("%q must yield no button: Telegram refuses the whole message", base)
		}
	}
}

func TestTaskActions(t *testing.T) {
	responsible := &httpx.Claims{Email: "me@x"}
	reviewer := &httpx.Claims{Email: "rev@x"}
	stranger := &httpx.Claims{Email: "nobody@x"}
	rev := &tasks.Person{Email: "rev@x"}
	mine := []tasks.Person{me}
	author := "boss@x"

	tests := []struct {
		name   string
		c      *httpx.Claims
		task   tasks.Task
		wantTo []string
	}{
		{"start", responsible, tasks.Task{Status: tasks.StatusAwaitingStart, CreatedBy: author, Responsible: mine}, []string{tasks.StatusInProgress}},
		{"submit with a reviewer", responsible, tasks.Task{Status: tasks.StatusInProgress, CreatedBy: author, Responsible: mine, Reviewer: rev}, []string{tasks.StatusAwaitingReview}},
		{"close without a reviewer", responsible, tasks.Task{Status: tasks.StatusInProgress, CreatedBy: author, Responsible: mine}, []string{tasks.StatusClosed}},
		{"unblock", responsible, tasks.Task{Status: tasks.StatusBlocked, CreatedBy: author, Responsible: mine}, []string{tasks.StatusInProgress}},
		{"reviewer signs off or returns", reviewer, tasks.Task{Status: tasks.StatusAwaitingReview, CreatedBy: author, Responsible: mine, Reviewer: rev}, []string{tasks.StatusClosed, tasks.StatusAwaitingStart}},
		{"doer can only pull back", responsible, tasks.Task{Status: tasks.StatusAwaitingReview, CreatedBy: author, Responsible: mine, Reviewer: rev}, []string{tasks.StatusAwaitingStart}},
		{"responsible releases", responsible, tasks.Task{Status: tasks.StatusDraft, CreatedBy: author, Responsible: mine}, []string{tasks.StatusAwaitingStart}},
		{"author hands their draft over for acceptance", &httpx.Claims{Email: author}, tasks.Task{Status: tasks.StatusDraft, CreatedBy: author, Responsible: mine}, []string{tasks.StatusAwaitingAcceptance}},
		{"author releases a draft only they do", &httpx.Claims{Email: author}, tasks.Task{Status: tasks.StatusDraft, CreatedBy: author, Responsible: []tasks.Person{{Email: author}}}, []string{tasks.StatusAwaitingStart}},
		{"the one it waits for accepts", responsible, pendingTask(author, mine), []string{actAccept}},
		{"the author waits", &httpx.Claims{Email: author}, pendingTask(author, mine), nil},
		{"author of work under way can't move it", &httpx.Claims{Email: author}, tasks.Task{Status: tasks.StatusAwaitingStart, CreatedBy: author, Responsible: mine}, nil},
		{"ops draft starts directly", responsible, tasks.Task{Status: tasks.StatusDraft, Tags: []string{"ops"}, CreatedBy: "me@x", Responsible: mine}, []string{tasks.StatusInProgress}},
		{"stranger gets nothing", stranger, tasks.Task{Status: tasks.StatusAwaitingStart, CreatedBy: author, Responsible: mine}, nil},
		{"closed task has none", responsible, tasks.Task{Status: tasks.StatusClosed, CreatedBy: author, Responsible: mine}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, a := range taskActions(tt.c, tt.task) {
				got = append(got, a.To)
			}
			if strings.Join(got, ",") != strings.Join(tt.wantTo, ",") {
				t.Errorf("moves = %v, want %v", got, tt.wantTo)
			}
		})
	}
}

func pendingTask(author string, resp []tasks.Person) tasks.Task {
	return tasks.Task{
		Status: tasks.StatusAwaitingAcceptance, CreatedBy: author, Responsible: resp,
		Acceptance: []tasks.AcceptanceEvent{{Kind: tasks.AcceptanceSent, Round: 1, By: author}},
	}
}

func TestSectionOf_Acceptance(t *testing.T) {
	now := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	eod := endOfDayOf(now)
	pending := pendingTask("boss@x", []tasks.Person{me})
	if got := sectionOf(pending, "me@x", now, eod); got != secAccept {
		t.Errorf("waiting for me: %q, want %q", got, secAccept)
	}
	if got := sectionOf(pending, "boss@x", now, eod); got != secNone {
		t.Errorf("the author has nothing to do while it waits: %q", got)
	}
	accepted := pending
	accepted.Acceptance = append(accepted.Acceptance, tasks.AcceptanceEvent{Kind: tasks.AcceptanceAccepted, Round: 1, By: "me@x"})
	if got := sectionOf(accepted, "me@x", now, eod); got == secAccept {
		t.Errorf("already accepted, still asked")
	}
	returned := pending
	returned.Status = tasks.StatusDraft
	returned.Acceptance = append(returned.Acceptance, tasks.AcceptanceEvent{Kind: tasks.AcceptanceReturned, Round: 1, By: "me@x", Reason: tasks.ReturnUnclear, Note: "?"})
	if got := sectionOf(returned, "boss@x", now, eod); got != secReturned {
		t.Errorf("returned to the author: %q, want %q", got, secReturned)
	}
	if got := sectionOf(returned, "me@x", now, eod); got == secReturned || got == secAccept {
		t.Errorf("the one who returned it is done with it: %q", got)
	}
}

func TestDigest_RemindsOfAcceptance(t *testing.T) {
	now := time.Date(2026, 11, 12, 8, 30, 0, 0, time.UTC)
	pending := pendingTask("boss@x", []tasks.Person{me})
	pending.Title = "Налаштувати бекап"
	d := digestFor([]tasks.Task{pending}, "me@x", now)
	if d.empty() || d.AcceptMine != 1 || len(d.TopLines) != 1 {
		t.Errorf("doer digest = %+v", d)
	}
	returned := pending
	returned.Status = tasks.StatusDraft
	returned.Acceptance = append(returned.Acceptance, tasks.AcceptanceEvent{Kind: tasks.AcceptanceReturned, Round: 1, By: "me@x", Reason: tasks.ReturnUnclear})
	if d := digestFor([]tasks.Task{returned}, "boss@x", now); d.empty() || d.Returned != 1 {
		t.Errorf("author digest = %+v", d)
	}
}

func TestAcceptanceAlert(t *testing.T) {
	task := tasks.Task{Title: "A <b>", Status: tasks.StatusDraft}
	ret := tasks.AcceptanceEvent{Kind: tasks.AcceptanceReturned, Round: 1, Reason: tasks.ReturnMissingData, Note: "немає доступу 10.0.0.1"}
	if got := acceptanceAlert(task, ret, "Іван", time.UTC); !strings.Contains(got, "бракує даних") || !strings.Contains(got, "10.0.0.1") || !strings.Contains(got, "A &lt;b&gt;") {
		t.Errorf("return = %q", got)
	}
	task.Restricted = true
	if got := acceptanceAlert(task, ret, "Іван", time.UTC); strings.Contains(got, "10.0.0.1") {
		t.Errorf("a restricted task's comment leaked: %q", got)
	}
	one := tasks.AcceptanceEvent{Kind: tasks.AcceptanceAccepted, Round: 1}
	if got := acceptanceAlert(tasks.Task{Status: tasks.StatusAwaitingAcceptance}, one, "x", time.UTC); got != "" {
		t.Errorf("one acceptance among several is not pushed: %q", got)
	}
	if got := acceptanceAlert(tasks.Task{Status: tasks.StatusAwaitingStart}, one, "x", time.UTC); !strings.Contains(got, "прийнято") {
		t.Errorf("completion = %q", got)
	}
	edited := tasks.AcceptanceEvent{Kind: tasks.AcceptanceSent, Round: 2, Edited: []string{"deadline", "successCriteria"}}
	if got := acceptanceAlert(tasks.Task{}, edited, "x", time.UTC); !strings.Contains(got, "прийміть її ще раз") || !strings.Contains(got, "дедлайн, критерій успіху") || !strings.Contains(got, "не збій") {
		t.Errorf("reset = %q", got)
	}
	again := tasks.AcceptanceEvent{Kind: tasks.AcceptanceSent, Round: 2}
	if got := acceptanceAlert(tasks.Task{}, again, "x", time.UTC); !strings.Contains(got, "раунд 2") {
		t.Errorf("resend = %q", got)
	}
}

func TestTaskActions_ClosingAsksFirst(t *testing.T) {
	c := &httpx.Claims{Email: "me@x"}
	acts := taskActions(c, tasks.Task{Status: tasks.StatusInProgress, Responsible: []tasks.Person{me}})
	if len(acts) != 1 || acts[0].To != tasks.StatusClosed || acts[0].Confirm == "" {
		t.Errorf("actions = %+v", acts)
	}
}

func TestFindAction_RefusesAnythingNotOffered(t *testing.T) {
	c := &httpx.Claims{Email: "me@x"}
	task := tasks.Task{Status: tasks.StatusInProgress, Responsible: []tasks.Person{me}, Reviewer: &other}
	for _, to := range []string{tasks.StatusArchived, tasks.StatusBlocked, tasks.StatusClosed, "nonsense"} {
		if _, ok := findAction(c, task, to); ok {
			t.Errorf("%q must not be accepted", to)
		}
	}
}

func TestCardView(t *testing.T) {
	b := &Bot{loc: time.UTC, publicURL: "https://ops.test"}
	c := &httpx.Claims{Email: "me@x"}
	deadline := menuNow.AddDate(0, 0, 3)
	task := tasks.Task{
		ID: "Tc32d41b2-f27b-456c-8d3e-000000000000", Title: "A <b> task", Status: tasks.StatusInProgress,
		Responsible: []tasks.Person{me}, Deadline: &deadline,
		Why: "secret why", Description: "<p>secret &amp; desc</p>",
	}

	v := b.cardView(c, task, secWork, true)
	for _, want := range []string{"A &lt;b&gt; task", "В роботі", "18.06.2026 12:00", "Me", "secret why", "secret &amp; desc"} {
		if !strings.Contains(v.text, want) {
			t.Errorf("card misses %q: %s", want, v.text)
		}
	}
	if got := labels(v); got != "✅ Закрити|Відкрити в OpsCore ↗|← Назад" {
		t.Errorf("buttons = %s", got)
	}
	if u := v.rows[1][0].URL; u == nil || *u != "https://ops.test/task/Tc32d41b2" {
		t.Errorf("web link = %v", u)
	}

	idLine := "\nID: <code>Tc32d41b2</code>"
	if i, j := strings.Index(v.text, "Виконавець: Me"), strings.Index(v.text, idLine); i < 0 || j < i {
		t.Errorf("the id must follow the assignee: %s", v.text)
	}

	restricted := task
	restricted.Restricted = true
	v = b.cardView(c, restricted, secWork, true)
	if strings.Contains(v.text, "secret") {
		t.Errorf("a restricted card must not carry details: %s", v.text)
	}
	if !strings.Contains(v.text, idLine) {
		t.Errorf("a restricted card still shows the id: %s", v.text)
	}

	unassigned := task
	unassigned.Responsible = nil
	if v := b.cardView(c, unassigned, secWork, true); !strings.Contains(v.text, idLine) {
		t.Errorf("a card without an assignee still shows the id: %s", v.text)
	}

	if !strings.Contains(v.text, "Актуальний дедлайн: 18.06.2026 12:00") || !strings.Contains(v.text, "Початковий дедлайн: 18.06.2026 12:00 · без змін") {
		t.Errorf("an unmoved deadline: %s", v.text)
	}
	moved := task
	first := deadline.AddDate(0, 0, -2)
	moved.OriginalDeadline = &first
	moved.DeadlineChanges = []tasks.DeadlineChange{{From: &first, To: deadline, By: "me@x", At: menuNow}}
	if v := b.cardView(c, moved, secWork, true); !strings.Contains(v.text, "Початковий дедлайн: 16.06.2026 12:00 · перенесено: 1") {
		t.Errorf("a moved deadline: %s", v.text)
	}

	if got := labels(b.cardView(c, task, secWork, false)); strings.Contains(got, "Закрити") {
		t.Errorf("no mover, no moves: %s", got)
	}
	if got := labels(b.cardView(c, task, secNone, true)); !strings.Contains(got, "← Меню") {
		t.Errorf("a card opened from an alert returns to the menu: %s", got)
	}
}

func TestCallbackData(t *testing.T) {
	id := "Tc32d41b2-f27b-456c-8d3e-000000000000"
	for _, d := range []string{
		cbSection(secWork), cbOpen(id), cbCard(id, secOverdue),
		cbConfirm(id, tasks.StatusAwaitingReview, secDueToday),
		cbMove(id, tasks.StatusAwaitingReview, secDueToday),
	} {
		if len(d) > 64 {
			t.Errorf("%q is %d bytes, Telegram allows 64", d, len(d))
		}
	}

	kind, gotID, status, back, ok := parseCallback(cbMove(id, tasks.StatusClosed, secReview))
	if !ok || kind != "a" || gotID != id || status != tasks.StatusClosed || back != secReview {
		t.Errorf("parsed %q %q %q %q %v", kind, gotID, status, back, ok)
	}
	if _, _, _, back, ok := parseCallback(cbCard(id, "zz")); !ok || back != secNone {
		t.Errorf("unknown back section must fall to the menu: %q %v", back, ok)
	}
	for _, bad := range []string{"", "x", "s:zz", "t:", "a:id:closed", "link:other"} {
		if _, _, _, _, ok := parseCallback(bad); ok {
			t.Errorf("%q must not parse", bad)
		}
	}
}

func TestPlainText(t *testing.T) {
	got := plainText("<p>one &amp; two</p>\n<ul><li>three</li></ul>")
	if got != "one & two three" {
		t.Errorf("plainText = %q", got)
	}
}

func TestReleaseRecipients(t *testing.T) {
	chat := map[string]string{"me@x": "1", "other@x": "2", "part@x": "3"}
	task := tasks.Task{
		Responsible:  []tasks.Person{{Email: "ME@x"}, {Email: "other@x"}, {Email: "ghost@x"}},
		Participants: []tasks.Person{{Email: "part@x"}, {Email: "other@x"}},
		CreatedBy:    "boss@x",
	}
	tests := []struct {
		name  string
		actor string
		want  []releaseRecipient
	}{
		{"author outside the task", "boss@x", []releaseRecipient{{"1", "виконавець"}, {"2", "виконавець"}, {"3", "спостерігач"}}},
		{"whoever released hears nothing", "Other@X", []releaseRecipient{{"1", "виконавець"}, {"3", "спостерігач"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := releaseRecipients(chat, task, tt.actor)
			if len(got) != len(tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("got %+v, want %+v", got, tt.want)
				}
			}
		})
	}
}
