package playbooks

import (
	"time"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// The snapshot uses step IDs. The task workflow gates on actual task IDs.
func launchPlan(steps []PlaybookStep, ids map[string]string) ([]LaunchStep, map[string][]string, bool) {
	if len(steps) != len(ids) {
		return nil, nil, false
	}
	plan := make([]LaunchStep, 0, len(steps))
	links := make(map[string][]string, len(steps))
	for _, s := range steps {
		row := LaunchStep{ID: s.ID, Title: s.Title, OwnerRole: s.OwnerRole, OwnerUnitID: s.OwnerUnitID,
			OffsetDays: s.OffsetDays, DurationDays: s.DurationDays}
		seen := make(map[string]bool)
		for _, dep := range s.DependsOn {
			if ids[dep] == "" || dep == s.ID {
				return nil, nil, false
			}
			if !seen[dep] {
				links[s.ID] = append(links[s.ID], ids[dep])
				row.DependsOn = append(row.DependsOn, dep)
				seen[dep] = true
			}
		}
		plan = append(plan, row)
	}
	return plan, links, true
}

// Legacy runs have no historical template. Use only visible linked tasks
// and their actual in-run edges, never today's edited template.
func legacyPlan(visible []tasks.Task) []LaunchStep {
	ids := make(map[string]string, len(visible))
	for _, t := range visible {
		ids[t.ID] = stepKey(t)
	}
	plan := make([]LaunchStep, 0, len(visible))
	for _, t := range visible {
		row := LaunchStep{ID: ids[t.ID], Title: t.Title}
		for _, id := range t.DependsOn {
			if dep := ids[id]; dep != "" {
				row.DependsOn = append(row.DependsOn, dep)
			}
		}
		plan = append(plan, row)
	}
	return plan
}

func stepKey(t tasks.Task) string {
	if t.StepID != "" {
		return t.StepID
	}
	return t.ID
}

// visible must already be filtered by tasks.CanView. No task information
// (including its contribution to counts) is derived from hidden tasks.
func buildRunDetail(run PlaybookRun, visible []tasks.Task, email string, now time.Time) runDetail {
	plan := run.LaunchSteps
	if len(plan) == 0 {
		plan = legacyPlan(visible)
	}
	d := runDetail{
		Run: run, Legacy: len(run.LaunchSteps) == 0,
		Playbook: playbookRef{ID: run.PlaybookID, Name: run.PlaybookName},
		Steps:    make([]runStepInfo, 0, len(plan)),
		Summary:  runSummary{Total: len(visible), ByStatus: map[string]int{}},
	}
	summary := &d.Summary
	refs := make(map[string]*runTaskRef, len(visible))
	for _, t := range visible {
		summary.ByStatus[t.Status]++
		if t.Status == tasks.StatusBlocked {
			summary.BlockedCount++
		}
		if t.OverdueForDoer(now) {
			summary.OverdueCount++
		}
		ref := &runTaskRef{ID: t.ID, Status: t.Status, Mine: t.IsMine(email), Responsible: t.Responsible}
		if len(t.Responsible) > 0 {
			ref.ResponsibleEmail = t.Responsible[0].Email
		}
		if t.Deadline != nil {
			ds := t.Deadline.Format(time.RFC3339)
			ref.Deadline = &ds
			if t.DeadlineOnDoer() && (summary.NearestDeadline == nil || t.Deadline.Before(*summary.NearestDeadline)) {
				summary.NearestDeadline = t.Deadline
			}
		}
		refs[stepKey(t)] = ref
	}
	if summary.Total > 0 {
		summary.CompletionPct = 100 * float64(summary.ByStatus[tasks.StatusClosed]) / float64(summary.Total)
	}
	for _, s := range plan {
		row := runStepInfo{StepID: s.ID, StepTitle: s.Title, OffsetDays: s.OffsetDays, DurationDays: s.DurationDays,
			OwnerRole: s.OwnerRole, OwnerUnitID: s.OwnerUnitID, Task: refs[s.ID], DependsOn: []runDepInfo{}}
		for _, id := range s.DependsOn {
			dep := runDepInfo{StepID: id}
			if r := refs[id]; r != nil {
				dep.TaskStatus = r.Status
			}
			row.DependsOn = append(row.DependsOn, dep)
		}
		d.Steps = append(d.Steps, row)
	}
	return d
}
