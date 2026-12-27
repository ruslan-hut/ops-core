import { Checkin, DeadlineChange, EditRole, Escalation, FieldChange, PeopleChange, SYSTEM_INITIATOR, Task, TaskStatus } from '../../shared/models';

/**
 * One row in the task panel's Activity feed.
 *
 * Check-ins and escalations used to be tabs of their own, which meant a
 * reader had to know which of three places an event had been filed in before
 * they could see what happened to a task. They are all events on one task, so
 * they are all rows in one feed now, newest first.
 *
 * The check-in and escalation rows carry their source object rather than
 * flattened fields: both render rich markup — a check-in has progress, next
 * step, metric and blockers; an escalation carries an inline resolve form —
 * and copying those into the row shape would mean maintaining the same
 * fields twice.
 */
export interface TimelineItem {
  kind: 'comment' | 'history' | 'checkin' | 'escalation' | 'deadline' | 'snooze' | 'people' | 'field' | 'part';
  /** Comment id, used to look up that comment's attachments. */
  id?: string;
  at: string;
  author?: string;
  name?: string;
  text?: string;
  /** A comment changed by its author after posting. */
  edited?: boolean;
  from?: string;
  to?: string;
  reason?: string;
  /** How a deadline row's move came about (DeadlineChange.via), or how a
   *  snooze row did (SnoozeEvent.via: set | cancel | due). For a deadline
   *  row `from` / `to` are ISO dates, not statuses; for a snooze row `to`
   *  is the ISO date the task was deferred to. */
  via?: string;
  /** A part row: which part, and what happened on it. */
  part?: { id: string; title: string };
  action?: 'created' | 'moved' | 'deadline' | 'step';
  /** The checklist item a 'step' row ticked. */
  step?: string;
  checkin?: Checkin;
  escalation?: Escalation;
  /** A resolved escalation row: who resolved it (name, else email; absent
   *  when nothing says), and the deadline move it was resolved with — that
   *  move is shown here and not as a deadline row of its own. */
  resolvedBy?: string;
  resolvedBySystem?: boolean;
  deadlineMove?: { from?: string; to: string };
  /** A people row: which list changed, who was added and taken off. */
  people?: PeopleChange;
  /** A field row: which field, from what to what. */
  change?: FieldChange;
  /** The task's status when a change was made, and the capacity it was
   *  made in — on deadline, people and field rows that recorded them. */
  status?: TaskStatus;
  role?: EditRole;
}

/** One day of the feed: its local date (YYYY-MM-DD) and its rows. */
export interface TimelineDay {
  day: string;
  items: TimelineItem[];
}

/** The local calendar day of an instant, as YYYY-MM-DD. */
export function localDay(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

/** Splits a feed into days in the reader's own time zone, keeping its order:
 *  a day header, then only the time on each row. */
export function groupByDay(items: readonly TimelineItem[]): TimelineDay[] {
  const out: TimelineDay[] = [];
  for (const item of items) {
    const day = localDay(item.at);
    const last = out[out.length - 1];
    if (last && last.day === day) last.items.push(item);
    else out.push({ day, items: [item] });
  }
  return out;
}

/** Which kinds the feed is showing. `all` is the default. */
export type TimelineFilter = 'all' | 'comment' | 'checkin' | 'escalation' | 'history' | 'parts';

/**
 * Merges every event on a task into one feed, newest first.
 *
 * Sorting on the ISO timestamp as a string is deliberate and safe: the server
 * emits UTC RFC-3339 throughout, which sorts lexicographically. It is also
 * what the comment/history feed already did, so the merge changes no ordering
 * that was previously correct.
 */
export function buildTimeline(t: Task, filter: TimelineFilter = 'all', parts: readonly Task[] = []): TimelineItem[] {
  const items: TimelineItem[] = [];
  const folded = foldEscalationDeadlines(t);
  const known = knownNames(t);

  if (filter === 'all' || filter === 'comment') {
    for (const c of t.comments ?? []) {
      items.push({ kind: 'comment', id: c.id, at: c.at, author: c.author, name: c.name, text: c.text, edited: !!c.editedAt });
    }
  }
  if (filter === 'all' || filter === 'checkin') {
    for (const c of t.checkins ?? []) {
      items.push({ kind: 'checkin', id: c.id, at: c.at, author: c.author, name: c.name, checkin: c });
    }
  }
  if (filter === 'all' || filter === 'escalation') {
    for (const e of t.escalations ?? []) {
      const item: TimelineItem = {
        kind: 'escalation', id: e.id, at: e.createdAt,
        author: e.initiator, name: e.initiatorName, escalation: e,
      };
      if (e.resolvedAt) {
        const move = folded.byEscalation.get(e.id);
        const email = e.resolvedBy || move?.by;
        item.resolvedBySystem = email === SYSTEM_INITIATOR;
        if (!item.resolvedBySystem) {
          item.resolvedBy = e.resolvedByName || move?.byName || known.get((email ?? '').trim().toLowerCase()) || email || undefined;
        }
        if (move) item.deadlineMove = { from: move.from, to: move.to };
      }
      items.push(item);
    }
  }
  if (filter === 'all' || filter === 'history') {
    for (const h of t.history ?? []) {
      items.push({
        kind: 'history', at: h.at, author: h.by,
        name: h.byName || known.get((h.by ?? '').trim().toLowerCase()),
        // A status move out of nothing is a creation, not a transition —
        // `from: ''` would render an empty "→" arm.
        from: h.from || undefined, to: h.to, reason: h.reason,
      });
    }
    // Deadline moves are part of what happened to the task, filed with the
    // status moves rather than as a kind of their own.
    for (const d of t.deadlineChanges ?? []) {
      if (folded.moves.has(d)) continue;
      items.push({
        kind: 'deadline', at: d.at, author: d.by,
        name: d.byName || known.get((d.by ?? '').trim().toLowerCase()),
        from: d.from, to: d.to, via: d.via, reason: d.reason, status: d.status, role: d.role,
      });
    }
    // Edits of what the task says: title, content, priority, dates, tags,
    // project, unit, BP.
    for (const f of t.fieldChanges ?? []) {
      items.push({
        kind: 'field', at: f.at, author: f.by,
        name: f.byName || known.get((f.by ?? '').trim().toLowerCase()),
        change: f, status: f.status, role: f.role,
      });
    }
    // Who was put on the task or taken off it, filed with the status moves:
    // reassigning work is as much a part of its story.
    for (const p of t.peopleChanges ?? []) {
      items.push({
        kind: 'people', at: p.at, author: p.by,
        name: p.byName || known.get((p.by ?? '').trim().toLowerCase()),
        people: p, status: p.status, role: p.role,
      });
    }
    // Deferrals, filed with the status moves for the same reason: "why was
    // this not touched for a week" is answered here. The `due` row is the
    // server's own, so it has no author.
    for (const s of t.snoozeLog ?? []) {
      items.push({
        kind: 'snooze', at: s.at, author: s.by,
        name: s.byName || known.get((s.by ?? '').trim().toLowerCase()),
        to: s.until, via: s.via, reason: s.reason,
      });
    }
  }

  if (filter === 'all' || filter === 'parts') items.push(...partRows(parts));

  return items.sort((a, b) => b.at.localeCompare(a.at));
}

/** How far apart an escalation's resolution and the deadline move it made may
 *  be and still be one act. The server stamps both with one instant now; rows
 *  written before that were a few milliseconds apart. */
export const ESCALATION_FOLD_MS = 5000;

/**
 * Pairs each resolved escalation with the deadline move it was resolved with
 * (via escalation, at its resolution's time), one to one, nearest first. The
 * move stays in the task's data — deadline logs and counts read it — and is
 * shown once, inside the escalation's row. A move nothing pairs with stays a
 * deadline row of its own.
 */
export function foldEscalationDeadlines(t: Task): { byEscalation: Map<string, DeadlineChange>; moves: Set<DeadlineChange> } {
  const byEscalation = new Map<string, DeadlineChange>();
  const moves = new Set<DeadlineChange>();
  const candidates: { esc: string; move: DeadlineChange; gap: number }[] = [];
  for (const e of t.escalations ?? []) {
    if (!e.resolvedAt) continue;
    const resolved = Date.parse(e.resolvedAt);
    for (const d of t.deadlineChanges ?? []) {
      if (d.via !== 'escalation') continue;
      const gap = Math.abs(Date.parse(d.at) - resolved);
      if (gap <= ESCALATION_FOLD_MS) candidates.push({ esc: e.id, move: d, gap });
    }
  }
  candidates.sort((a, b) => a.gap - b.gap);
  for (const c of candidates) {
    if (byEscalation.has(c.esc) || moves.has(c.move)) continue;
    byEscalation.set(c.esc, c.move);
    moves.add(c.move);
  }
  return { byEscalation, moves };
}

/**
 * What happened on a task's parts, for the whole job's feed: each part's
 * creation, status moves, deadline moves and ticked checklist items, tagged
 * with the part. A tick shows its latest state only — the server keeps who
 * ticked an item and when, not every untick before it.
 */
export function partRows(parts: readonly Task[]): TimelineItem[] {
  const out: TimelineItem[] = [];
  for (const p of parts) {
    const part = { id: p.id, title: p.title };
    const known = knownNames(p);
    const nameOf = (email?: string, name?: string) => name || known.get((email ?? '').trim().toLowerCase());
    for (const h of p.history ?? []) {
      out.push({
        kind: 'part', part, at: h.at, author: h.by, name: nameOf(h.by, h.byName),
        action: h.from ? 'moved' : 'created', from: h.from || undefined, to: h.to, reason: h.reason,
      });
    }
    for (const d of p.deadlineChanges ?? []) {
      out.push({ kind: 'part', part, at: d.at, author: d.by, name: nameOf(d.by, d.byName), action: 'deadline', from: d.from, to: d.to, reason: d.reason });
    }
    for (const st of p.steps ?? []) {
      if (st.done && st.doneAt) {
        out.push({ kind: 'part', part, at: st.doneAt, author: st.doneBy, name: nameOf(st.doneBy), action: 'step', step: st.title });
      }
    }
  }
  return out;
}

/** Email → display name from the people the task itself names. Covers a
 *  history entry the server could not stamp with a name. */
function knownNames(t: Task): Map<string, string> {
  const out = new Map<string, string>();
  const add = (email?: string, name?: string) => {
    const e = (email ?? '').trim().toLowerCase();
    const n = (name ?? '').trim();
    if (e && n && !out.has(e)) out.set(e, n);
  };
  for (const p of [...(t.responsible ?? []), ...(t.participants ?? []), ...(t.watchers ?? [])]) add(p.email, p.name);
  for (const c of [...(t.comments ?? []), ...(t.checkins ?? [])]) add(c.author, c.name);
  for (const e of t.escalations ?? []) add(e.initiator, e.initiatorName);
  return out;
}

/** Per-kind counts for the filter chips, so a reader can see there are two
 *  escalations without switching to find out. History is excluded: it is
 *  noise that is always present, and a count on it says nothing. */
export function timelineCounts(t: Task): Record<'comment' | 'checkin' | 'escalation', number> {
  return {
    comment: t.comments?.length ?? 0,
    checkin: t.checkins?.length ?? 0,
    escalation: t.escalations?.length ?? 0,
  };
}

const ENTITIES: Record<string, string> = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'", nbsp: ' ' };

/** A long field's text as the activity quote shows it: the description is
 *  stored as HTML, why and success criteria may be either. Block ends and
 *  <br> become line breaks, list items start with "- ", other tags go, a tag
 *  the server's cut left open at the end goes too, and entities are decoded
 *  once — `&amp;gt;` reads `&gt;`. Plain text passes through. Never bound as
 *  HTML: the quote is text. */
export function quoteText(s: string): string {
  if (!/[<&]/.test(s)) return s.trim();
  return s
    .replace(/<br\s*\/?>/gi, '\n')
    .replace(/<li\b[^>]*>/gi, '\n- ')
    .replace(/<\/(p|div|h[1-6]|blockquote|pre|tr|ul|ol)\s*>/gi, '\n')
    .replace(/<\/?[a-z!][^>]*>/gi, '')
    .replace(/<\/?[a-z][^>]*$/i, '')
    .replace(/&(#x[0-9a-f]+|#\d+|[a-z]+);/gi, (m, e: string) => {
      if (e[0] === '#') {
        const code = e[1] === 'x' || e[1] === 'X' ? parseInt(e.slice(2), 16) : parseInt(e.slice(1), 10);
        return Number.isFinite(code) && code > 0 && code <= 0x10ffff ? String.fromCodePoint(code) : m;
      }
      return ENTITIES[e.toLowerCase()] ?? m;
    })
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}
