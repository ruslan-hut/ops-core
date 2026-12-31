import { findRefs } from '../../shared/audit-refs';
import { AuditCard, AuditStatus, CheckStatus, Verdict } from '../../state/onec-audit.store';

export function tooLong(text: string): boolean {
  return text.length > 1250 && new TextEncoder().encode(text.trim()).length > 5000;
}

/** The chip colour (a --status-* token) of an object's status. */
export function statusToken(s: AuditStatus): string {
  switch (s) {
    case 'queued': return 'backlog';
    case 'studying': case 'checking': return 'in_progress';
    case 'plan_review': case 'conclusions_review': return 'review';
    case 'accepted': return 'done';
    case 'dropped': return 'archived';
  }
}

/** The chip colour of a check's status. */
export function checkToken(s: CheckStatus): string {
  switch (s) {
    case 'proposed': return 'review';
    case 'approved': return 'ready';
    case 'rejected': return 'archived';
    case 'done': return 'done';
  }
}

/** The chip colour of a verdict: a logic error is the one that calls for a fix. */
export function verdictToken(v: Verdict): string {
  switch (v) {
    case 'logic_error': return 'blocked';
    case 'user_error': case 'design_conflict': return 'review';
    case 'dead_code': return 'archived';
    case 'undetermined': return 'backlog';
  }
}

/** Whether the object waits for its owner. */
export function waitsForOwner(s: AuditStatus): boolean {
  return s === 'plan_review' || s === 'conclusions_review';
}

/** Every reference a card shows: reports, rationales, conclusions, comments. */
export function cardRefs(card: AuditCard): string[] {
  const texts: (string | undefined)[] = [card.object.acceptance?.comment];
  card.reports.forEach((r) => texts.push(r.markdown));
  card.checks.forEach((c) => {
    texts.push(c.hypothesis, c.rationale, c.conclusion);
    c.comments.forEach((cm) => texts.push(cm.text));
  });
  const out = new Set<string>();
  texts.forEach((t) => findRefs(t).forEach((r) => out.add(r)));
  return [...out];
}

/** Dollars with cents, for run costs. */
export function usd(n: number): string {
  return '$' + n.toFixed(n > 0 && n < 0.01 ? 4 : 2);
}

/** A duration in ms as "1 m 05 s" / "12 s". */
export function duration(ms: number): string {
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s} s`;
  return `${Math.floor(s / 60)} m ${String(s % 60).padStart(2, '0')} s`;
}
