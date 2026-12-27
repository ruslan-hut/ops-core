import { Task, TaskStatus, returnsToPrep } from './models';
import { statusRoute } from './status-route';

const shape = (over: Partial<Task>) => ({ status: 'draft', tags: [], reviewer: null, ...over } as Pick<Task, 'status' | 'tags' | 'reviewer'>);
const reviewer = { email: 'r@x', name: 'R' };
const any = () => true;

describe('statusRoute', () => {
  it('walks a draft without a reviewer straight to closed', () => {
    expect(statusRoute(shape({}), 'closed', any)).toEqual({ path: ['awaiting_start', 'in_progress', 'closed'] });
  });

  it('goes through review when there is a reviewer', () => {
    expect(statusRoute(shape({ reviewer }), 'closed', any))
      .toEqual({ path: ['awaiting_start', 'in_progress', 'awaiting_review', 'closed'] });
  });

  it('names the reviewer when the sign-off is not the caller\'s', () => {
    const doer = (from: TaskStatus, to: TaskStatus) => !(from === 'awaiting_review' && to === 'closed');
    expect(statusRoute(shape({ reviewer }), 'closed', doer)).toEqual({ block: 'reviewer' });
    expect(statusRoute(shape({ reviewer }), 'awaiting_review', doer))
      .toEqual({ path: ['awaiting_start', 'in_progress', 'awaiting_review'] });
  });

  it('does not point the reviewer at themselves when an earlier step is what they lack', () => {
    const signsOnly = (from: TaskStatus, to: TaskStatus) => from === 'awaiting_review' && to === 'closed';
    expect(statusRoute(shape({ reviewer }), 'closed', signsOnly)).toEqual({ block: 'noRights' });
    expect(statusRoute(shape({ status: 'awaiting_review', reviewer }), 'closed', signsOnly)).toEqual({ path: ['closed'] });
  });

  it('takes the ops shortcut', () => {
    expect(statusRoute(shape({ tags: ['ops'] }), 'closed', any)).toEqual({ path: ['in_progress', 'closed'] });
  });

  it('blocks a draft by starting it first', () => {
    expect(statusRoute(shape({}), 'blocked', any)).toEqual({ path: ['awaiting_start', 'in_progress', 'blocked'] });
  });

  it('never sends reviewed work back on the way somewhere else', () => {
    const t = shape({ status: 'awaiting_review', reviewer });
    // Sent back, it waits for the doer to start it: never straight into work.
    const notDoer = (from: TaskStatus, to: TaskStatus) => !(from === 'awaiting_review' && to === 'in_progress');
    expect(statusRoute(t, 'awaiting_start', any)).toEqual({ path: ['awaiting_start'] });
    expect(statusRoute(t, 'in_progress', notDoer)).toEqual({ block: 'inReview' });
    // The doer takes their hand-in back, and only as the whole move.
    expect(statusRoute(t, 'in_progress', any)).toEqual({ path: ['in_progress'] });
    expect(statusRoute(t, 'blocked', any)).toEqual({ block: 'inReview' });
  });

  it('reopens a closed task only as the whole move', () => {
    const t = shape({ status: 'closed', reviewer });
    expect(statusRoute(t, 'awaiting_review', any)).toEqual({ path: ['awaiting_review'] });
    expect(statusRoute(t, 'in_progress', any)).toEqual({ block: 'reopen' });
  });

  it('archives a closed task as the single move it is', () => {
    expect(statusRoute(shape({ status: 'closed' }), 'archived', any)).toEqual({ path: ['archived'] });
    expect(statusRoute(shape({ status: 'in_progress' }), 'archived', any)).toEqual({ block: 'noRights' });
  });

  it('refuses a denied move instead of detouring around it', () => {
    // On an ops task draft -> in_progress -> awaiting_start would reach the
    // same status past the release gate.
    const noRelease = (from: TaskStatus, to: TaskStatus) => !(from === 'draft' && to === 'awaiting_start');
    expect(statusRoute(shape({ tags: ['ops'] }), 'awaiting_start', noRelease)).toEqual({ block: 'noRights' });
  });

  it('returns accepted work to preparation only as the whole move', () => {
    expect(statusRoute(shape({ status: 'in_progress' }), 'draft', any)).toEqual({ path: ['draft'] });
    expect(statusRoute(shape({ status: 'blocked' }), 'awaiting_acceptance', any)).toEqual({ path: ['awaiting_acceptance'] });
    expect(statusRoute(shape({ status: 'awaiting_start' }), 'awaiting_acceptance', any)).toEqual({ path: ['awaiting_acceptance'] });
  });

  it('never takes a return to preparation as a step on the way', () => {
    // A draft nobody else accepts: release then return would reach acceptance
    // past the send gate.
    const noSend = (from: TaskStatus, to: TaskStatus) => !(from === 'draft' && to === 'awaiting_acceptance');
    expect(statusRoute(shape({}), 'awaiting_acceptance', noSend)).toEqual({ block: 'noRights' });
    // Through awaiting_start, or through a return to draft.
    const noDirect = (from: TaskStatus, to: TaskStatus) => !(from === 'in_progress' && to === 'draft');
    expect(statusRoute(shape({ status: 'in_progress' }), 'draft', noDirect)).toEqual({ block: 'noRights' });
    const noAcc = (from: TaskStatus, to: TaskStatus) => !(from === 'awaiting_start' && to === 'awaiting_acceptance');
    expect(statusRoute(shape({ status: 'awaiting_start' }), 'awaiting_acceptance', noAcc)).toEqual({ block: 'noRights' });
    // Nor out of review or closed.
    expect(statusRoute(shape({ status: 'awaiting_review', reviewer }), 'draft', any)).toEqual({ block: 'inReview' });
    expect(statusRoute(shape({ status: 'closed', reviewer }), 'draft', any)).toEqual({ block: 'reopen' });
  });

  it('no route anywhere has a return inside it', () => {
    const all: TaskStatus[] = ['draft', 'awaiting_acceptance', 'awaiting_start', 'in_progress', 'awaiting_review', 'blocked', 'closed', 'archived'];
    for (const from of all) {
      for (const rev of [null, reviewer]) {
        for (const to of all) {
          const r = statusRoute(shape({ status: from, reviewer: rev }), to, any);
          if (!('path' in r) || r.path.length < 2) continue;
          let prev = from;
          for (const step of r.path) {
            expect(returnsToPrep(prev, step)).withContext(`${from} -> ${to}: ${r.path.join(' -> ')}`).toBeFalse();
            prev = step;
          }
        }
      }
    }
  });

  it('marks the current status and moves nobody may make', () => {
    expect(statusRoute(shape({}), 'draft', any)).toEqual({ block: 'current' });
    expect(statusRoute(shape({}), 'in_progress', () => false)).toEqual({ block: 'noRights' });
  });
});
