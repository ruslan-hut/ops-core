package timereport

import (
	"strings"
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
)

// labels are the workbook's words. The web client sends its language; the
// server has no dictionary of its own, and two languages fit in a struct.
type labels struct {
	report, team, total, person, email, project, task, status, date        string
	minutes, hours, entries, tasks, comment, source, noProject, hiddenTask string
	timer, manual, projects                                                string
	autoMinutes, autoHours                                                 string
}

var labelsUK = labels{
	report: "Звіт про час", team: "Команда", total: "Разом", person: "Людина", email: "Пошта",
	project: "Проєкт", task: "Задача", status: "Статус", date: "Дата",
	minutes: "Хвилини", hours: "Години", entries: "Записів", tasks: "Задач",
	comment: "Коментар", source: "Джерело", noProject: "Без проєкту", hiddenTask: "Закриті задачі",
	timer: "Таймер", manual: "Вручну", projects: "Проєкти",
	autoMinutes: "В роботі (авто), хв", autoHours: "В роботі (авто), год",
}

var labelsEN = labels{
	report: "Time report", team: "Team", total: "Total", person: "Person", email: "Email",
	project: "Project", task: "Task", status: "Status", date: "Date",
	minutes: "Minutes", hours: "Hours", entries: "Entries", tasks: "Tasks",
	comment: "Comment", source: "Source", noProject: "No project", hiddenTask: "Restricted tasks",
	timer: "Timer", manual: "Manual", projects: "Projects",
	autoMinutes: "In progress (auto), min", autoHours: "In progress (auto), h",
}

func labelsFor(lang string) labels {
	if strings.HasPrefix(strings.ToLower(lang), "en") {
		return labelsEN
	}
	return labelsUK
}

func (l labels) sourceOf(s string) string {
	switch s {
	case "timer":
		return l.timer
	case "manual":
		return l.manual
	}
	return s
}

func (l labels) projectOf(id, name string, hidden bool) string {
	switch {
	case hidden:
		return ""
	case id == "":
		return l.noProject
	case name == "":
		return id
	}
	return name
}

func (l labels) taskOf(title string, hidden bool) string {
	if hidden {
		return l.hiddenTask
	}
	return title
}

func (l labels) title(whose string, p Period) string {
	return l.report + " · " + whose + " · " + p.From.Format("02.01.2006") + "–" + p.To.AddDate(0, 0, -1).Format("02.01.2006")
}

var (
	colMinutes = Col{Kind: ColInt, Width: 10}
	colHours   = Col{Kind: ColHours, Width: 10}
	colCount   = Col{Kind: ColInt, Width: 10}
	colAutoMin = Col{Kind: ColInt, Width: 16}
	colAutoH   = Col{Kind: ColHours, Width: 16}
)

func with(c Col, header string) Col { c.Header = header; return c }

func personSheet(l labels, list string, p Period, rep PersonReport) Sheet {
	whose := rep.Person.Name
	if whose == "" {
		whose = rep.Person.Email
	}
	s := Sheet{Title: l.title(whose, p)}
	switch list {
	case "summary":
		s.Name = l.projects
		s.Cols = []Col{{Header: l.project, Width: 40}, with(colMinutes, l.minutes), with(colHours, l.hours), with(colCount, l.entries),
			with(colAutoMin, l.autoMinutes), with(colAutoH, l.autoHours)}
		for _, pl := range rep.Projects {
			name := l.projectOf(pl.ProjectID, pl.Name, pl.Hidden)
			if pl.Hidden {
				name = l.hiddenTask
			}
			s.Rows = append(s.Rows, []any{name, pl.Minutes, hours(pl.Minutes), pl.Entries, pl.AutoMinutes, hours(pl.AutoMinutes)})
		}
		s.Total = []any{l.total, rep.TotalMinutes, hours(rep.TotalMinutes), rep.Entries, rep.AutoMinutes, hours(rep.AutoMinutes)}
	case "tasks":
		s.Name = l.tasks
		s.Cols = []Col{{Header: l.task, Width: 50}, {Header: l.project, Width: 30}, with(colMinutes, l.minutes), with(colHours, l.hours), with(colCount, l.entries),
			with(colAutoMin, l.autoMinutes), with(colAutoH, l.autoHours)}
		m, n, a := 0, 0, 0
		for _, t := range rep.Tasks {
			s.Rows = append(s.Rows, []any{l.taskOf(t.Title, t.Hidden), l.projectOf(t.ProjectID, t.ProjectName, t.Hidden), t.Minutes, hours(t.Minutes), t.Entries,
				t.AutoMinutes, hours(t.AutoMinutes)})
			m, n, a = m+t.Minutes, n+t.Entries, a+t.AutoMinutes
		}
		s.Total = []any{l.total, nil, m, hours(m), n, a, hours(a)}
	default:
		s.Name = l.entries
		s.Cols = []Col{{Header: l.date, Kind: ColDate, Width: 12}, {Header: l.task, Width: 50}, {Header: l.project, Width: 30},
			with(colMinutes, l.minutes), with(colHours, l.hours), {Header: l.comment, Width: 50}, {Header: l.source, Width: 12}}
		m := 0
		for _, e := range rep.Records {
			s.Rows = append(s.Rows, []any{recordDay(e), l.taskOf(e.TaskTitle, e.Hidden), l.projectOf(e.ProjectID, e.ProjectName, e.Hidden),
				e.Minutes, hours(e.Minutes), e.Comment, l.sourceOf(e.Source)})
			m += e.Minutes
		}
		s.Total = []any{l.total, nil, nil, m, hours(m)}
	}
	return s
}

func teamSheet(l labels, list string, p Period, rep TeamReport, rows []Row, ps []piece, members []auth.User, names map[string]string) Sheet {
	s := Sheet{Title: l.title(l.team, p)}
	nameOf := map[string]string{}
	for _, u := range members {
		nameOf[strings.ToLower(u.Email)] = u.Name
	}
	switch list {
	case "summary":
		s.Name = l.team
		s.Cols = []Col{{Header: l.person, Width: 30}, {Header: l.email, Width: 30}, with(colMinutes, l.minutes), with(colHours, l.hours),
			with(colCount, l.entries), with(colCount, l.tasks), with(colAutoMin, l.autoMinutes), with(colAutoH, l.autoHours)}
		for _, pl := range rep.People {
			s.Rows = append(s.Rows, []any{pl.Name, pl.Email, pl.Minutes, hours(pl.Minutes), pl.Entries, pl.Tasks, pl.AutoMinutes, hours(pl.AutoMinutes)})
		}
		s.Total = []any{l.total, nil, rep.TotalMinutes, hours(rep.TotalMinutes), rep.Entries, nil, rep.AutoMinutes, hours(rep.AutoMinutes)}
	case "tasks":
		s.Name = l.tasks
		s.Cols = []Col{{Header: l.person, Width: 30}, {Header: l.task, Width: 50}, {Header: l.project, Width: 30},
			with(colMinutes, l.minutes), with(colHours, l.hours), with(colCount, l.entries), with(colAutoMin, l.autoMinutes), with(colAutoH, l.autoHours)}
		for _, pl := range rep.People {
			for _, t := range byTask(piecesOf(ps, pl.Email), names) {
				s.Rows = append(s.Rows, []any{pl.Name, l.taskOf(t.Title, t.Hidden), l.projectOf(t.ProjectID, t.ProjectName, t.Hidden),
					t.Minutes, hours(t.Minutes), t.Entries, t.AutoMinutes, hours(t.AutoMinutes)})
			}
		}
		s.Total = []any{l.total, nil, nil, rep.TotalMinutes, hours(rep.TotalMinutes), rep.Entries, rep.AutoMinutes, hours(rep.AutoMinutes)}
	default:
		s.Name = l.entries
		s.Cols = []Col{{Header: l.date, Kind: ColDate, Width: 12}, {Header: l.person, Width: 30}, {Header: l.task, Width: 50},
			{Header: l.project, Width: 30}, with(colMinutes, l.minutes), with(colHours, l.hours), {Header: l.comment, Width: 50}, {Header: l.source, Width: 12}}
		for _, e := range records(rows, names) {
			who := nameOf[e.Author]
			if who == "" {
				who = e.Name
			}
			s.Rows = append(s.Rows, []any{recordDay(e), who, l.taskOf(e.TaskTitle, e.Hidden), l.projectOf(e.ProjectID, e.ProjectName, e.Hidden),
				e.Minutes, hours(e.Minutes), e.Comment, l.sourceOf(e.Source)})
		}
		s.Total = []any{l.total, nil, nil, nil, rep.TotalMinutes, hours(rep.TotalMinutes)}
	}
	return s
}

func piecesOf(ps []piece, email string) []piece {
	var out []piece
	for _, p := range ps {
		if p.author == email {
			out = append(out, p)
		}
	}
	return out
}

func recordDay(e Record) time.Time {
	d, err := time.Parse(time.DateOnly, e.Date)
	if err != nil {
		return time.Time{}
	}
	return excelDay(d)
}
