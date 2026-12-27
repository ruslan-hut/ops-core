import { OverdueFields, addWorkday, deadlineOnDoer, overdueForDoer, reviewDueAt, reviewOverdue } from './task-overdue';

// 7 Dec 2026 is a Monday; local time, as the helper counts.
const at = (d: number, h: number) => new Date(2026, 11, d, h, 0, 0, 0).getTime();
const iso = (ms: number) => new Date(ms).toISOString();
type T = OverdueFields;

describe('task-overdue', () => {
  it('adds a working day, skipping the weekend', () => {
    expect(addWorkday(at(7, 15))).toBe(at(8, 15));
    expect(addWorkday(at(11, 15))).toBe(at(14, 15));
    expect(addWorkday(at(12, 15))).toBe(at(14, 15));
  });

  it('counts the deadline against the doer only while the work is theirs', () => {
    const cases: Array<[string, T, number, boolean]> = [
      ['in work, past deadline', { status: 'in_progress', deadline: iso(at(8, 16)) }, at(8, 17), true],
      ['in work, before deadline', { status: 'in_progress', deadline: iso(at(8, 16)) }, at(8, 12), false],
      ['in review, past deadline', { status: 'awaiting_review', deadline: iso(at(8, 16)) }, at(9, 17), false],
      ['closed, past deadline', { status: 'closed', deadline: iso(at(8, 16)) }, at(9, 17), false],
      ['undated', { status: 'blocked' }, at(9, 17), false],
    ];
    for (const [name, t, now, want] of cases) {
      expect(overdueForDoer(t, now)).withContext(name).toBe(want);
    }
    expect(deadlineOnDoer({ status: 'awaiting_review' })).toBeFalse();
    expect(deadlineOnDoer({ status: 'blocked' })).toBeTrue();
  });

  it('makes a review late past max(deadline, hand-in + a working day)', () => {
    const cases: Array<[string, T, number, boolean]> = [
      ['handed in an hour before, deadline just passed',
        { status: 'awaiting_review', deadline: iso(at(8, 16)), reviewRequestedAt: iso(at(8, 15)) }, at(8, 17), false],
      ['handed in an hour before, a day later',
        { status: 'awaiting_review', deadline: iso(at(8, 16)), reviewRequestedAt: iso(at(8, 15)) }, at(9, 16), true],
      ['handed in early, before the deadline',
        { status: 'awaiting_review', deadline: iso(at(11, 16)), reviewRequestedAt: iso(at(7, 10)) }, at(10, 10), false],
      ['handed in after the deadline, within the day',
        { status: 'awaiting_review', deadline: iso(at(8, 16)), reviewRequestedAt: iso(at(9, 10)) }, at(9, 18), false],
      ['handed in after the deadline, past the day',
        { status: 'awaiting_review', deadline: iso(at(8, 16)), reviewRequestedAt: iso(at(9, 10)) }, at(10, 11), true],
      ['handed in friday, monday morning',
        { status: 'awaiting_review', deadline: iso(at(11, 16)), reviewRequestedAt: iso(at(11, 15)) }, at(14, 9), false],
      ['not in review', { status: 'in_progress', deadline: iso(at(8, 16)) }, at(10, 10), false],
    ];
    for (const [name, t, now, want] of cases) {
      expect(reviewOverdue(t, now)).withContext(name).toBe(want);
    }
    expect(reviewDueAt({ status: 'awaiting_review', deadline: iso(at(8, 16)) })).toBe(at(8, 16));
  });
});
