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
      rows: rows.sort((a, b) => modes.indexOf(modeOf(a)) - modes.indexOf(modeOf(b)) || a.name.localeCompare(b.name)),
      agenda: rows.flatMap(p => (p.milestones ?? []).filter(m => !m.doneAt).map(m => ({ p, m })))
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

export function calendarDays(today: Date, offset: number) {
  const monday = today.getDate() - (today.getDay() + 6) % 7 + offset * 7;
  return Array.from({ length: 28 }, (_, i) => {
    const d = new Date(today);
    d.setDate(monday + i);
    return dayKey(d);
  });
}
