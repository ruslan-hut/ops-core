package analytics

import (
	"sort"
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// DeadlineSlips is how much the company's deadlines move: the exec
// dashboard's view over every task's deadlineChanges log. Counted over the
// tasks the viewer can read — the whole company for an admin or a root head,
// a chief's own departments otherwise.
type DeadlineSlips struct {
	// Moves in the window, and how many distinct tasks they were on.
	Moves      int `json:"moves"`
	TasksMoved int `json:"tasksMoved"`
	// How the moves came about: edit | request | escalation.
	ByVia map[string]int `json:"byVia"`
	// AvgShiftDays is the mean distance a move pushed the deadline, in days,
	// over moves that had a deadline to move from. Negative = pulled earlier.
	AvgShiftDays float64 `json:"avgShiftDays"`
	// OnTimeOriginal is the share of tasks closed in the window by their
	// first deadline (originalDeadline). Next to taskCompletionRate30d — on
	// time by the deadline in force at closing — the gap is what moving
	// deadlines hides. ClosedWithOriginal is the base it is counted on.
	OnTimeOriginal     float64      `json:"onTimeOriginal"`
	OnTimeCurrent      float64      `json:"onTimeCurrent"`
	ClosedWithOriginal int          `json:"closedWithOriginal"`
	ByUnit             []SlipUnit   `json:"byUnit"`
	ByPerson           []SlipPerson `json:"byPerson"`
	// TopTasks are open tasks whose deadline moved most, all-time.
	TopTasks []SlipTask `json:"topTasks"`
}

type SlipUnit struct {
	UnitID string `json:"unitId"`
	Moves  int    `json:"moves"`
	Tasks  int    `json:"tasks"`
}

// SlipPerson counts moves on the tasks a person is responsible for, in the
// window — whoever pressed the button, it is their work that slid.
type SlipPerson struct {
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
	Moves int    `json:"moves"`
	Tasks int    `json:"tasks"`
}

type SlipTask struct {
	TaskID           string     `json:"taskId"`
	Title            string     `json:"title"`
	UnitID           string     `json:"unitId,omitempty"`
	Moves            int        `json:"moves"`
	OriginalDeadline *time.Time `json:"originalDeadline,omitempty"`
	Deadline         *time.Time `json:"deadline,omitempty"`
	// SlipDays is how far the deadline now sits past the first one.
	SlipDays float64 `json:"slipDays"`
}

func computeSlips(all []tasks.Task, cutoff time.Time) DeadlineSlips {
	out := DeadlineSlips{
		ByVia:    map[string]int{tasks.DeadlineViaEdit: 0, tasks.DeadlineViaRequest: 0, tasks.DeadlineViaEscalation: 0},
		ByUnit:   []SlipUnit{},
		ByPerson: []SlipPerson{},
		TopTasks: []SlipTask{},
	}
	units := map[string]*SlipUnit{}
	people := map[string]*SlipPerson{}
	var shiftSum float64
	var shiftN, closedOrig, onTimeOrig, onTimeCur int

	for _, t := range all {
		moves := tasks.EffectiveMoves(t.DeadlineChanges)
		inWindow := 0
		for _, m := range moves {
			if m.At.Before(cutoff) {
				continue
			}
			inWindow++
			out.ByVia[m.Via]++
			if m.From != nil {
				shiftSum += m.To.Sub(*m.From).Hours() / 24
				shiftN++
			}
		}
		if inWindow > 0 {
			out.Moves += inWindow
			out.TasksMoved++
			u := units[t.UnitID]
			if u == nil {
				u = &SlipUnit{UnitID: t.UnitID}
				units[t.UnitID] = u
			}
			u.Moves += inWindow
			u.Tasks++
			for _, p := range t.Responsible {
				e := strings.ToLower(strings.TrimSpace(p.Email))
				if e == "" {
					continue
				}
				sp := people[e]
				if sp == nil {
					sp = &SlipPerson{Email: e, Name: p.Name}
					people[e] = sp
				}
				sp.Moves += inWindow
				sp.Tasks++
			}
		}

		open := t.Status != tasks.StatusClosed && t.Status != tasks.StatusArchived
		if open && len(moves) > 0 {
			st := SlipTask{TaskID: t.ID, Title: t.Title, UnitID: t.UnitID, Moves: len(moves),
				OriginalDeadline: t.OriginalDeadline, Deadline: t.Deadline}
			if t.OriginalDeadline != nil && t.Deadline != nil {
				st.SlipDays = t.Deadline.Sub(*t.OriginalDeadline).Hours() / 24
			}
			out.TopTasks = append(out.TopTasks, st)
		}

		if t.Status == tasks.StatusClosed && t.OriginalDeadline != nil {
			if doneAt, ok := lastMoveTo(t, tasks.StatusClosed); ok && doneAt.After(cutoff) {
				closedOrig++
				if !doneAt.After(*t.OriginalDeadline) {
					onTimeOrig++
				}
				if t.Deadline == nil || !doneAt.After(*t.Deadline) {
					onTimeCur++
				}
			}
		}
	}

	if shiftN > 0 {
		out.AvgShiftDays = shiftSum / float64(shiftN)
	}
	if closedOrig > 0 {
		out.ClosedWithOriginal = closedOrig
		out.OnTimeOriginal = float64(onTimeOrig) / float64(closedOrig)
		out.OnTimeCurrent = float64(onTimeCur) / float64(closedOrig)
	}
	for _, u := range units {
		out.ByUnit = append(out.ByUnit, *u)
	}
	sort.Slice(out.ByUnit, func(i, j int) bool {
		a, b := out.ByUnit[i], out.ByUnit[j]
		if a.Moves != b.Moves {
			return a.Moves > b.Moves
		}
		return a.UnitID < b.UnitID
	})
	for _, p := range people {
		out.ByPerson = append(out.ByPerson, *p)
	}
	sort.Slice(out.ByPerson, func(i, j int) bool {
		a, b := out.ByPerson[i], out.ByPerson[j]
		if a.Moves != b.Moves {
			return a.Moves > b.Moves
		}
		return a.Email < b.Email
	})
	sort.Slice(out.TopTasks, func(i, j int) bool {
		a, b := out.TopTasks[i], out.TopTasks[j]
		if a.Moves != b.Moves {
			return a.Moves > b.Moves
		}
		if a.SlipDays != b.SlipDays {
			return a.SlipDays > b.SlipDays
		}
		return a.TaskID < b.TaskID
	})
	if len(out.TopTasks) > 10 {
		out.TopTasks = out.TopTasks[:10]
	}
	return out
}
