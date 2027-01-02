import { Project, ProjectRelation } from '../../shared/models';

export const modes = ['focus', 'normal', 'paused', 'retiring'] as const;

export function modeOf(p: Project) {
  return p.mode || 'normal';
}

export function groupProjects(projects: Project[], direction: string, mode: string, mine: boolean, email: string) {
  const parents = new Map(projects.map(p => [p.id, p.direction]));
  const groups = new Map<string, Project[]>();
  for (const p of projects) {
    const name = p.direction || parents.get(p.parentId ?? '') || '';
    if (direction && name !== direction.trim()) continue;
    if (mode && modeOf(p) !== mode) continue;
    if (mine && (!email || ![...(p.responsible ?? []), ...(p.participants ?? [])]
      .some(person => person.email?.toLowerCase() === email.toLowerCase()))) continue;
    const rows = groups.get(name) ?? [];
    rows.push(p);
    groups.set(name, rows);
  }
  return [...groups].sort(([a], [b]) => Number(!a) - Number(!b) || a.localeCompare(b))
    .map(([name, rows]) => ({
      name,
      rows: rows.sort((a, b) => Number(!a.milestones?.length) - Number(!b.milestones?.length)
        || modes.indexOf(modeOf(a)) - modes.indexOf(modeOf(b)) || a.name.localeCompare(b.name)),
      agenda:rows.flatMap(p => (p.milestones ?? []).filter(m => !m.doneAt).map(m => ({ p, m })))
        .sort((a, b) => a.m.date.localeCompare(b.m.date))
    }));
}

export function relatedProjects(relations: ProjectRelation[], id: string) {
  return relations.filter(r => r.from === id || r.to === id)
    .map(r => ({ ...r, other: r.from === id ? r.to : r.from }));
}

export function dayKey(date: Date): string {
  return [date.getFullYear(), String(date.getMonth() + 1).padStart(2, '0'), String(date.getDate()).padStart(2, '0')].join('-');
}

export const scales = ['quarter', 'month'] as const;
export type MapScale = typeof scales[number];

/** Weeks on screen, how many of them have passed, and how far an arrow moves. */
export const SCALE: Record<MapScale, { weeks: number; before: number; step: number }> = {
  quarter: { weeks: 16, before: 1, step: 4 },
  month: { weeks: 4, before: 0, step: 1 },
};

/** Where a milestone and its title stand in a grid of `total` day columns. The
 *  title runs on after the point, or before it near the right edge. */
export function placeMilestone(day: number, title: string, total: number) {
  // A day is about 7px wide on the quarter and 27px on the month.
  const wanted = Math.ceil((title.length * 7.5 + 28) * total / 740);
  const before = day + wanted > total && day + 1 >= total / 2;
  const span = Math.min(wanted, before ? day + 1 : total - day);
  return { before, column: `${before ? day + 2 - span : day + 1} / span ${span}` };
}

export function calendarDays(today: Date, weekOffset: number, weeks: number) {
  const monday = today.getDate() - (today.getDay() + 6) % 7 + weekOffset * 7;
  return Array.from({ length: weeks * 7 }, (_, i) => {
    const d = new Date(today);
    d.setDate(monday + i);
    return dayKey(d);
  });
}
