package workstations

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

var kyiv = func() *time.Location {
	l, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		panic(err)
	}
	return l
}()

// at is a local Kyiv time in December 2026 (1 Dec is a Tuesday).
func at(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, kyiv).UTC()
}

func run(trigger, mode string, started time.Time, boot *time.Time) Run {
	return Run{Computer: "PC1", Trigger: trigger, Mode: mode, StartedAt: started,
		FinishedAt: started.Add(time.Second), BootTime: boot, ReceivedAt: started.Add(time.Minute)}
}

func ptr(t time.Time) *time.Time { return &t }

func flag(st Status, code string) *Flag {
	for i := range st.Flags {
		if st.Flags[i].Code == code {
			return &st.Flags[i]
		}
	}
	return nil
}

func TestSilentCutoff(t *testing.T) {
	cal := DefaultCalendar(kyiv)
	tests := []struct {
		name string
		now  time.Time
		n    int
		want time.Time
	}{
		{"monday, 2 back is thursday", at(7, 9, 0), 2, at(3, 0, 0)},
		{"wednesday, 2 back is monday", at(9, 9, 0), 2, at(7, 0, 0)},
		{"saturday, 1 back is friday", at(5, 9, 0), 1, at(4, 0, 0)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := cal.silentCutoff(tc.now, tc.n); !got.Equal(tc.want) {
				t.Fatalf("got %v, want %v", got.In(kyiv), tc.want.In(kyiv))
			}
		})
	}
}

func TestEvaluateSilent(t *testing.T) {
	cal := DefaultCalendar(kyiv)
	ws := Workstation{Computer: "PC1", Active: true, ExpectedMode: ModeClean}
	tests := []struct {
		name     string
		last     time.Time
		now      time.Time
		silent   bool
		workdays int
	}{
		{"ran friday, monday morning", at(4, 19, 0), at(7, 9, 0), false, 0},
		{"ran thursday, monday morning", at(3, 19, 0), at(7, 9, 0), false, 0},
		{"ran wednesday, monday morning", at(2, 19, 0), at(7, 9, 0), true, 2},
		{"ran tuesday, monday morning", at(1, 19, 0), at(7, 9, 0), true, 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			last := run(TriggerScheduled, ModeClean, tc.last, nil)
			st := Evaluate(ws, []Run{last}, &last, tc.now, cal, 2)
			f := flag(st, FlagSilent)
			if (f != nil) != tc.silent {
				t.Fatalf("silent = %v, want %v (%+v)", f != nil, tc.silent, st.Flags)
			}
			if f != nil && f.Workdays != tc.workdays {
				t.Fatalf("workdays = %d, want %d", f.Workdays, tc.workdays)
			}
		})
	}
}

func TestEvaluateMissedScheduled(t *testing.T) {
	cal := DefaultCalendar(kyiv)
	ws := Workstation{Computer: "PC1", Active: true, ExpectedMode: ModeClean}
	now := at(9, 9, 30) // Wednesday morning
	tests := []struct {
		name string
		runs []Run
		want []string
	}{
		{
			name: "ran at 19:00 on the day",
			runs: []Run{
				run(TriggerStartup, ModeClean, at(7, 8, 55), ptr(at(7, 8, 50))),
				run(TriggerScheduled, ModeClean, at(7, 19, 0), ptr(at(7, 8, 50))),
				run(TriggerStartup, ModeClean, at(8, 8, 55), ptr(at(8, 8, 50))),
				run(TriggerScheduled, ModeClean, at(8, 19, 0), ptr(at(8, 8, 50))),
				run(TriggerStartup, ModeClean, at(9, 8, 55), ptr(at(9, 8, 50))),
			},
		},
		{
			name: "off at 19:00, caught up at the next start",
			runs: []Run{
				run(TriggerStartup, ModeClean, at(7, 8, 55), ptr(at(7, 8, 50))),
				run(TriggerStartup, ModeClean, at(8, 8, 55), ptr(at(8, 8, 50))),
				run(TriggerScheduled, ModeClean, at(8, 9, 0), ptr(at(8, 8, 50))),
				run(TriggerStartup, ModeClean, at(9, 8, 55), ptr(at(9, 8, 50))),
				run(TriggerScheduled, ModeClean, at(9, 9, 0), ptr(at(9, 8, 50))),
			},
		},
		{
			name: "one catch-up can't answer for two days",
			runs: []Run{
				run(TriggerStartup, ModeClean, at(7, 8, 55), ptr(at(7, 8, 50))),
				run(TriggerStartup, ModeClean, at(8, 8, 55), ptr(at(8, 8, 50))),
				run(TriggerScheduled, ModeClean, at(8, 9, 0), ptr(at(8, 8, 50))),
				run(TriggerStartup, ModeClean, at(9, 8, 55), ptr(at(9, 8, 50))),
			},
			want: []string{"2026-12-08"},
		},
		{
			name: "no daily task at all",
			runs: []Run{
				run(TriggerStartup, ModeClean, at(7, 8, 55), ptr(at(7, 8, 50))),
				run(TriggerStartup, ModeClean, at(8, 8, 55), ptr(at(8, 8, 50))),
				run(TriggerStartup, ModeClean, at(9, 8, 55), ptr(at(9, 8, 50))),
			},
			want: []string{"2026-12-07", "2026-12-08"},
		},
		{
			name: "no start since: not decided yet",
			runs: []Run{
				run(TriggerStartup, ModeClean, at(8, 8, 55), ptr(at(8, 8, 50))),
			},
		},
		{
			name: "boot time alone marks the day",
			runs: []Run{
				run(TriggerManual, ModeClean, at(7, 12, 0), ptr(at(7, 8, 50))),
				run(TriggerLogoff, ModeClean, at(8, 18, 0), ptr(at(8, 8, 50))),
				run(TriggerScheduled, ModeClean, at(8, 19, 0), ptr(at(8, 8, 50))),
				run(TriggerStartup, ModeClean, at(9, 8, 55), ptr(at(9, 8, 50))),
			},
			want: []string{"2026-12-07"},
		},
		{
			name: "a late catch-up beyond the grace does not count",
			runs: []Run{
				run(TriggerStartup, ModeClean, at(7, 8, 55), ptr(at(7, 8, 50))),
				run(TriggerStartup, ModeClean, at(8, 8, 55), ptr(at(8, 8, 50))),
				run(TriggerScheduled, ModeClean, at(8, 19, 0), ptr(at(8, 8, 50))),
				run(TriggerStartup, ModeClean, at(9, 8, 55), ptr(at(9, 8, 50))),
			},
			// The 19:00 run on the 8th is past the 8th's start + grace: it
			// answers for the 8th, not for the 7th.
			want: []string{"2026-12-07"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			last := tc.runs[len(tc.runs)-1]
			st := Evaluate(ws, tc.runs, &last, now, cal, 2)
			var got []string
			if f := flag(st, FlagMissedScheduled); f != nil {
				got = f.Days
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("missed = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestEvaluateModeAndErrors(t *testing.T) {
	cal := DefaultCalendar(kyiv)
	now := at(7, 9, 0)
	last := run(TriggerScheduled, ModeDryRun, at(4, 19, 0), nil)
	last.Errors = 3
	old := run(TriggerScheduled, ModeClean, at(1, 19, 0), nil)
	old.Errors = 2

	st := Evaluate(Workstation{Computer: "PC1", Active: true, ExpectedMode: ModeClean}, []Run{old, last}, &last, now, cal, 2)
	if flag(st, FlagDryRun) == nil {
		t.Fatal("DryRun on a Clean PC not flagged")
	}
	if f := flag(st, FlagErrors); f == nil || f.Errors != 3 {
		t.Fatalf("errors flag = %+v", f)
	}
	if st.Errors30d != 5 || st.Runs30d != 2 {
		t.Fatalf("30d = %d runs / %d errors", st.Runs30d, st.Errors30d)
	}
	if st.LastByTrigger[TriggerScheduled].StartedAt != last.StartedAt {
		t.Fatal("last scheduled is not the latest")
	}

	st = Evaluate(Workstation{Computer: "PC1", Active: true, ExpectedMode: ModeDryRun}, []Run{last}, &last, now, cal, 2)
	if flag(st, FlagDryRun) != nil {
		t.Fatal("DryRun flagged on a PC that should DryRun")
	}
	st = Evaluate(Workstation{Computer: "PC1", Active: false, ExpectedMode: ModeClean}, []Run{last}, &last, at(20, 9, 0), cal, 2)
	if len(st.Flags) != 0 {
		t.Fatalf("retired PC flagged: %+v", st.Flags)
	}
}

func TestReportRun(t *testing.T) {
	// The report the script sent from backup on 04.12.
	const real = `{"runId":"b526907f","computer":"WIN-OFFICE00001","user":"SYSTEM","scope":"AllProfiles","mode":"DryRun","trigger":"Manual","startedAt":"2026-12-04T12:25:55.2215392Z","finishedAt":"2026-12-04T12:25:56.9987099Z","bootTime":"2026-11-17T06:02:48.5000000Z","profiles":12,"deleted":0,"wouldDelete":2875,"errors":0,"skipped":0,"bytes":24218645710,"scriptVersion":"2026-12-04","osVersion":"10.0.17763.0"}`
	var rep Report
	if err := json.Unmarshal([]byte(real), &rep); err != nil {
		t.Fatal(err)
	}
	r, err := rep.Run()
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "cleanup_run|WIN-OFFICE00001|b526907f" || r.Bytes != 24218645710 || r.WouldDelete != 2875 || r.BootTime == nil {
		t.Fatalf("run = %+v", r)
	}

	tests := []struct {
		name, from, to, field string
	}{
		{"bad mode", `"mode":"DryRun"`, `"mode":"Test"`, "mode"},
		{"bad trigger", `"trigger":"Manual"`, `"trigger":"Cron"`, "trigger"},
		{"no run id", `"runId":"b526907f"`, `"runId":""`, "runId"},
		{"run id with a slash", `"runId":"b526907f"`, `"runId":"a/b"`, "runId"},
		{"no computer", `"computer":"WIN-OFFICE00001"`, `"computer":" "`, "computer"},
		{"no start", `"startedAt":"2026-12-04T12:25:55.2215392Z",`, ``, "startedAt"},
		{"finished before started", `"finishedAt":"2026-12-04T12:25:56.9987099Z"`, `"finishedAt":"2026-12-04T12:25:54Z"`, "finishedAt"},
		{"negative errors", `"errors":0`, `"errors":-1`, "errors"},
		{"bad scope", `"scope":"AllProfiles"`, `"scope":"Everyone"`, "scope"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var rep Report
			if err := json.Unmarshal([]byte(strings.Replace(real, tc.from, tc.to, 1)), &rep); err != nil {
				t.Fatal(err)
			}
			_, err := rep.Run()
			inv, ok := err.(*Invalid)
			if !ok || inv.Field != tc.field {
				t.Fatalf("err = %v, want field %s", err, tc.field)
			}
		})
	}

	// A boot time the script couldn't read comes as null.
	if err := json.Unmarshal([]byte(strings.Replace(real, `"2026-11-17T06:02:48.5000000Z"`, `null`, 1)), &rep); err != nil {
		t.Fatal(err)
	}
	if r, err := rep.Run(); err != nil || r.BootTime != nil {
		t.Fatalf("null boot time: %+v %v", r, err)
	}
}
