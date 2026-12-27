import { Task } from '../../shared/models';
import { insertMention, mentionAt, mentionAudience, mentionMatches } from './task-mentions';

const task = (over: Partial<Task>): Task => ({
  id: 'T1', title: 't', status: 'in_progress', responsible: [], watchers: [], createdBy: 'boss@x', ...over,
} as Task);

describe('task mentions', () => {
  it('audience is everyone on the task, deduped case-insensitively, by name', () => {
    const a = mentionAudience(task({
      responsible: [{ email: 'Nadia@X', name: 'Nadia' }],
      participants: [{ email: 'nadia@x', name: 'Nadia' }, { email: 'anna@x', name: 'Anna' }],
    }));
    expect(a.map((p) => p.email)).toEqual(['anna@x', 'boss@x', 'nadia@x']);
  });

  it('finds the @fragment before the cursor and drops it after a space', () => {
    expect(mentionAt('hi @nad', 7)).toEqual({ at: 3, fragment: 'nad' });
    expect(mentionAt('hi @nad ', 8)).toBeNull();
    expect(mentionAt('no tag here', 5)).toBeNull();
  });

  it('matches by name or email and inserts the first name', () => {
    const people = [{ email: 'nadia@x', name: 'Nadia Koval' }, { email: 'anna@x', name: 'Anna' }];
    expect(mentionMatches(people, 'nad').map((p) => p.email)).toEqual(['nadia@x']);
    expect(mentionMatches(people, 'ANNA').map((p) => p.email)).toEqual(['anna@x']);
    const r = insertMention('look @na here', { at: 5, fragment: 'na' }, people[0]);
    expect(r.text).toBe('look @Nadia  here');
    expect(r.cursor).toBe('look @Nadia '.length);
  });
});
