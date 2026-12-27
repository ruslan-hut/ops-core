package tasks

import (
	"reflect"
	"testing"
)

func TestCommentRecipients(t *testing.T) {
	task := Task{
		CreatedBy:    "Author@x",
		Responsible:  []Person{{Email: "resp1@x"}, {Email: "Resp2@x"}, {Email: "resp1@x"}},
		Participants: []Person{{Email: "part@x"}},
	}
	cases := []struct {
		name      string
		task      Task
		author    string
		mentions  []string
		wantResp  []string
		wantInbox []string
	}{
		{
			name: "responsible and creator, participants stay out", task: task, author: "other@x",
			wantResp:  []string{"resp1@x", "resp2@x"},
			wantInbox: []string{"resp1@x", "resp2@x", "author@x"},
		},
		{
			name: "the author hears nothing", task: task, author: "RESP1@x",
			wantResp:  []string{"resp2@x"},
			wantInbox: []string{"resp2@x", "author@x"},
		},
		{
			name: "a mention replaces the comment ping", task: task, author: "other@x",
			mentions:  []string{"resp2@x", "author@x"},
			wantResp:  []string{"resp1@x"},
			wantInbox: []string{"resp1@x"},
		},
		{
			name: "creator who comments is left out", task: task, author: "author@x",
			wantResp:  []string{"resp1@x", "resp2@x"},
			wantInbox: []string{"resp1@x", "resp2@x"},
		},
		{
			name: "creator who is responsible counts once",
			task: Task{CreatedBy: "resp1@x", Responsible: []Person{{Email: "resp1@x"}}}, author: "other@x",
			wantResp:  []string{"resp1@x"},
			wantInbox: []string{"resp1@x"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := commentResponsibleRecipients(c.task, c.author, c.mentions); !reflect.DeepEqual(got, c.wantResp) {
				t.Errorf("responsible: got %v, want %v", got, c.wantResp)
			}
			if got := commentInboxRecipients(c.task, c.author, c.mentions); !reflect.DeepEqual(got, c.wantInbox) {
				t.Errorf("inbox: got %v, want %v", got, c.wantInbox)
			}
		})
	}
}

// A comment's text stays inside a closed project's circle, whoever the task names.
func TestCommentStaysInsideClosedProject(t *testing.T) {
	task := Task{
		CreatedBy:         "gone@x",
		Responsible:       []Person{{Email: "in@x"}, {Email: "out@x"}},
		Watchers:          []Person{{Email: "out2@x"}, {Email: "IN@x"}},
		ProjectRestricted: true,
		ProjectPeople:     []string{"in@x", "author@x"},
	}
	if got := commentResponsibleRecipients(task, "author@x", nil); !reflect.DeepEqual(got, []string{"in@x"}) {
		t.Errorf("responsible recipients: %v", got)
	}
	if got := commentInboxRecipients(task, "author@x", nil); !reflect.DeepEqual(got, []string{"in@x"}) {
		t.Errorf("inbox recipients: %v", got)
	}
	if got := filterMentions([]string{"out2@x", "in@x", "gone@x"}, task); !reflect.DeepEqual(got, []string{"in@x"}) {
		t.Errorf("mentions: %v", got)
	}
	task.ProjectRestricted = false
	if got := commentResponsibleRecipients(task, "author@x", nil); len(got) != 2 {
		t.Errorf("open project lost recipients: %v", got)
	}
}
