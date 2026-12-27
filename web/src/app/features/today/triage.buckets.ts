/**
 * The team lens of the Today screen: work that exists but is not moving yet.
 *
 * Lifted out of the standalone /triage screen when the two merged. Today and
 * Triage were the same shape — bucketed "needs attention" lists over the same
 * tasks, differing only in filter — so they are now one screen with two
 * lenses, and this is the managerial one. Kept as a pure function next to its
 * personal counterpart in today.component.ts so both stay testable without a
 * TestBed.
 */
import { TaskSummary } from '../../shared/models';

/** One "needs my attention" group, in descending urgency order. */
export interface TriageBucket {
  kind: 'unrouted' | 'noResponsible' | 'noDeadline' | 'aging';
  icon: string;
  tone: 'danger' | 'warn' | 'info';
  tasks: TaskSummary[];
}

/** AGING_DAYS — when a draft sits unassigned for this long it gets
 *  promoted to the "aging" bucket regardless of other missing fields —
 *  by 4 days a backlog row really should have a name on it. */
const AGING_DAYS = 4;

/**
 * buildTriageBuckets — the pure logic. Pulls tasks that fall inside
 * the viewer's zone (process roles cover `process_macro` OR the viewer
 * is admin) AND have a routing gap — no responsible / no deadline / no
 * routing at all / sitting too long. A task lands in exactly one
 * bucket; the most fundamental gap wins.
 *
 * "Unrouted" means BOTH no responsible AND no deadline AND no owner —
 * the task was created and nobody set anything. That's the most urgent
 * triage class: it's an entry in the system pretending to be work.
 */
export function buildTriageBuckets(
  all: TaskSummary[],
  zoneMacros: ReadonlySet<string>,
  isAdmin: boolean,
  now: number,
  myScope: ReadonlySet<string> = new Set(),
): TriageBucket[] {
  const open = (t: TaskSummary) => t.status !== 'closed' && t.status !== 'archived';
  const inMyZone = (t: TaskSummary): boolean => {
    if (isAdmin) return true;
    // Org tree first: work in a unit the caller runs is theirs to route.
    if (t.unitId && myScope.has(t.unitId)) return true;
    // No macro and no unit → untagged work. Chiefs pick it up only when
    // nobody else is going to (no responsible either). That's the "unrouted"
    // class below — still surfaced, but shared across everyone in management.
    if (!t.processMacro) return !t.unitId || myScope.size === 0;
    // TRANSITIONAL: the legacy macro axis. Note this matched processMacro
    // against macro *owners* while the kanban matched ownerRole — two
    // different answers to the same question, now unified on unitId.
    return zoneMacros.has(t.processMacro);
  };

  const hasResp = (t: TaskSummary) => (t.responsible?.length ?? 0) > 0 || !!t.ownerEmail;
  const hasRouting = (t: TaskSummary) => !!t.processMacro || !!t.unitId;
  const ageDays = (t: TaskSummary) => (now - new Date(t.createdAt).getTime()) / 86_400_000;

  const taken = new Set<string>();
  const claim = (ts: TaskSummary[]): TaskSummary[] => {
    const out = ts.filter((t) => !taken.has(t.id));
    out.forEach((t) => taken.add(t.id));
    return out;
  };

  const candidates = all.filter((t) => open(t) && inMyZone(t));
  // Newest gaps surface first inside each bucket — recent ones still
  // have salvage time, ancient ones are usually already toxic.
  const byNewest = (a: TaskSummary, b: TaskSummary) =>
    new Date(b.createdAt).getTime() - new Date(a.createdAt).getTime();

  // 1. Unrouted: zero structural signals — no zone tag, no responsible,
  //    no deadline. The task is a placeholder.
  const unrouted = claim(
    candidates.filter((t) => !hasRouting(t) && !hasResp(t) && !t.deadline).sort(byNewest),
  );
  // 2. Missing a person.
  const noResp = claim(candidates.filter((t) => !hasResp(t)).sort(byNewest));
  // 3. Has a person but no deadline — can't trigger any escalation.
  const noDeadline = claim(candidates.filter((t) => !t.deadline).sort(byNewest));
  // 4. Has everything but sits too long without movement. Drafts that
  //    aged past AGING_DAYS without being unpacked.
  const aging = claim(
    candidates
      .filter((t) => t.status === 'draft' && !t.isUnpacked && ageDays(t) >= AGING_DAYS)
      .sort(byNewest),
  );

  const buckets: TriageBucket[] = [
    { kind: 'unrouted',      icon: 'help_outline',    tone: 'danger', tasks: unrouted },
    { kind: 'noResponsible', icon: 'person_off',      tone: 'warn',   tasks: noResp },
    { kind: 'noDeadline',    icon: 'event_busy',      tone: 'warn',   tasks: noDeadline },
    { kind: 'aging',         icon: 'hourglass_empty', tone: 'info',   tasks: aging },
  ];
  return buckets.filter((b) => b.tasks.length > 0);
}
