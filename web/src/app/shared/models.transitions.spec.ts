import {
  TRANSITIONS, STATUSES, PRIORITIES, TaskStatus, acceptanceRound, acceptors, allowedTransitions, awaitsAcceptanceBy,
  closesWithoutReview, isOpsTags, lastReturn, roundEdited, acceptedInRound, needsAcceptance, pendingAcceptors, returnedTo,
} from './models';

/**
 * The client TRANSITIONS table is a mirror of the server's
 * api/internal/tasks/transitions.go — the server is authoritative, but
 * the kanban / task-panel pre-validate moves against this copy for UX.
 * If the two drift, the UI offers moves the server then rejects (or
 * hides legal ones). This spec pins the client copy to the COO workflow
 * graph so a server-side change that isn't mirrored here fails loudly.
 *
 * (We hit the drift class for real once: the Wave 4 rename left stale
 * `ready`/`review`/`done` references in the dashboard + Gantt.)
 */
describe('task status TRANSITIONS (client mirror of transitions.go)', () => {
  // Encodes the authoritative COO workflow graph as of Wave 4.
  const expected: Record<TaskStatus, TaskStatus[]> = {
    draft: ['awaiting_acceptance', 'awaiting_start'],
    awaiting_acceptance: ['draft'],
    awaiting_start: ['in_progress', 'draft', 'awaiting_acceptance'],
    in_progress: ['awaiting_review', 'blocked', 'awaiting_start', 'draft', 'awaiting_acceptance'],
    blocked: ['in_progress', 'awaiting_start', 'draft', 'awaiting_acceptance'],
    awaiting_review: ['closed', 'awaiting_start', 'in_progress'],
    closed: ['awaiting_review', 'archived'],
    archived: [],
  };

  it('matches the authoritative COO workflow graph', () => {
    expect(TRANSITIONS).toEqual(expected);
  });

  it('treats archived as a terminal state', () => {
    expect(TRANSITIONS.archived).toEqual([]);
  });

  it('only references statuses that are themselves keys of the table', () => {
    const keys = new Set(Object.keys(TRANSITIONS));
    for (const [from, targets] of Object.entries(TRANSITIONS)) {
      for (const to of targets) {
        expect(keys.has(to))
          .withContext(`${from} → ${to} points at an unknown status`)
          .toBe(true);
      }
    }
  });

  it('never lists a self-transition', () => {
    for (const [from, targets] of Object.entries(TRANSITIONS)) {
      expect(targets).not.withContext(`${from} → ${from}`).toContain(from as TaskStatus);
    }
  });
});

describe('display constant tables (models.ts)', () => {
  it('STATUSES covers every status key in TRANSITIONS exactly once', () => {
    const statusKeys = STATUSES.map((s) => s.key).sort();
    const transitionKeys = (Object.keys(TRANSITIONS) as TaskStatus[]).sort();
    expect(statusKeys).toEqual(transitionKeys);
  });

  it('STATUSES carry i18n labelKeys, not literal labels', () => {
    // labelKey must be a dot-nested translation key (e.g. task.status.draft),
    // never a human-readable literal — toggling language relies on this.
    for (const s of STATUSES) {
      expect(s.labelKey).withContext(`${s.key}`).toMatch(/^[a-z][a-zA-Z]*(\.[a-zA-Z_]+)+$/);
      expect(s.icon).withContext(`${s.key} icon`).toBeTruthy();
    }
  });

  it('PRIORITIES carry i18n labelKeys and icons', () => {
    for (const p of PRIORITIES) {
      expect(p.labelKey).withContext(`${p.key}`).toMatch(/^[a-z][a-zA-Z]*(\.[a-zA-Z_]+)+$/);
      expect(p.icon).withContext(`${p.key} icon`).toBeTruthy();
    }
  });

  it('ops tasks add the shortcuts of transitions.go OpsTransitions, nothing else', () => {
    const qa = { email: 'qa@x', name: 'QA' };
    const ops = (status: TaskStatus) => ({ status, tags: ['infra', ' OPS '], reviewer: qa });
    expect(isOpsTags(['Ops'])).toBeTrue();
    expect(isOpsTags(['devops'])).toBeFalse();
    expect(allowedTransitions(ops('draft'))).toEqual(['awaiting_acceptance', 'awaiting_start', 'in_progress']);
    expect(allowedTransitions(ops('in_progress'))).not.toContain('closed');
    expect(allowedTransitions(ops('archived'))).toEqual([]);
    expect(allowedTransitions({ status: 'draft', tags: [], reviewer: qa })).toEqual(TRANSITIONS.draft);
  });

  it('a task without a reviewer closes straight from work (NoReviewTransitions)', () => {
    const qa = { email: 'qa@x', name: 'QA' };
    const plain = (status: TaskStatus, reviewer: typeof qa | null) => ({ status, tags: [], reviewer });
    expect(allowedTransitions(plain('in_progress', null))).toContain('closed');
    expect(allowedTransitions(plain('blocked', null))).toContain('closed');
    expect(allowedTransitions(plain('in_progress', qa))).not.toContain('closed');
    expect(closesWithoutReview(plain('in_progress', null), 'closed')).toBeTrue();
    expect(closesWithoutReview(plain('in_progress', qa), 'closed')).toBeFalse();
    expect(closesWithoutReview(plain('awaiting_review', null), 'closed')).toBeFalse();
  });
});

describe('acceptance helpers (mirror of tasks/acceptance.go)', () => {
  const base = {
    createdBy: 'Author@x',
    responsible: [{ email: 'author@x', name: 'A' }, { email: 'Dev@x', name: 'D' }, { email: 'qa@x', name: 'Q' }, { email: 'dev@x', name: 'D2' }],
  };

  it('acceptors are the responsible minus the author and the sender, deduped and lower-cased', () => {
    expect(acceptors(base, 'qa@x')).toEqual(['dev@x']);
    expect(acceptors(base, '')).toEqual(['dev@x', 'qa@x']);
    expect(needsAcceptance({ createdBy: 'a@x', responsible: [{ email: 'A@x', name: 'A' }] }, 'a@x')).toBeFalse();
  });

  it('pending acceptors drop whoever accepted in the current round only', () => {
    const t = {
      ...base, status: 'awaiting_acceptance' as TaskStatus,
      acceptance: [
        { kind: 'sent' as const, round: 1, by: 'author@x', at: '' },
        { kind: 'accepted' as const, round: 1, by: 'qa@x', at: '' },
        { kind: 'returned' as const, round: 1, by: 'dev@x', at: '', reason: 'unclear', note: 'n' },
        { kind: 'sent' as const, round: 2, by: 'author@x', at: '' },
        { kind: 'accepted' as const, round: 2, by: 'dev@x', at: '' },
      ],
    };
    expect(acceptanceRound(t)).toBe(2);
    expect(pendingAcceptors(t)).toEqual(['qa@x']);
    expect(awaitsAcceptanceBy(t, 'QA@x')).toBeTrue();
    expect(pendingAcceptors({ ...t, status: 'awaiting_start' })).toEqual([]);
  });

  it('a draft sent back to its author waits for them until it is sent again', () => {
    const ret = { kind: 'returned' as const, round: 1, by: 'dev@x', at: '', reason: 'unclear', note: 'n' };
    const t = { ...base, status: 'draft' as TaskStatus, acceptance: [{ kind: 'sent' as const, round: 1, by: 'author@x', at: '' }, ret] };
    expect(lastReturn(t)).toEqual(ret);
    expect(returnedTo(t, 'author@x')).toBeTrue();
    expect(returnedTo(t, 'dev@x')).toBeFalse();
    expect(lastReturn({ ...t, status: 'awaiting_acceptance' })).toBeUndefined();
  });

  it('an edit after someone accepted reopens the round and says what changed', () => {
    const t = {
      status: 'awaiting_acceptance' as const,
      acceptance: [
        { kind: 'sent' as const, round: 1, by: 'author@x', at: '' },
        { kind: 'accepted' as const, round: 1, by: 'dev@x', at: '' },
      ],
    };
    expect(acceptedInRound(t)).toBeTrue();
    expect(roundEdited(t)).toBeUndefined();
    const reopened = {
      ...t,
      acceptance: [...t.acceptance, { kind: 'sent' as const, round: 2, by: 'author@x', at: '', edited: ['deadline'] }],
    };
    expect(acceptedInRound(reopened)).toBeFalse();
    expect(roundEdited(reopened)).toEqual(['deadline']);
    expect(roundEdited({ ...reopened, status: 'awaiting_start' })).toBeUndefined();
  });
});
