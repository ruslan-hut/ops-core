import { Project, TaskSummary } from './models';

/**
 * The colour a task is marked with. A task in a project wears the project's
 * colour and nothing else: the mark says "these cards are one body of work",
 * so a task overriding its project would say the opposite. A task that
 * belongs to no project wears its own (`TaskSummary.color`), which is why the panel
 * offers the picker only there. Mirrors the rule documented on
 * `tasks.Task.Color` — the server stores both fields and resolves nothing,
 * so a task keeps its own colour while filed in a project and gets it back
 * when it leaves.
 *
 * `project` is the task's project as the store holds it — undefined while it
 * hasn't loaded, which reads as unmarked rather than as the task's own
 * colour, so a card never flashes the wrong mark on the way in.
 */
export function taskColor(t: TaskSummary, project: Project | undefined): string {
  if (t.linkedProjectId) return project?.color ?? '';
  return t.color ?? '';
}
