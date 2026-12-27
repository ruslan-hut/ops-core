import { Task } from './models';
import { taskSnoozeDue, taskSnoozed } from './task-snooze';

/** Both answers come off the clock, never off `snoozeWokeAt`: the server's
 *  sweeper runs every five minutes, and a task promised back at noon must
 *  read as back at noon. The two are never both true. */
describe('task snooze', () => {
  const NOW = new Date('2026-11-14T12:00:00Z').getTime();
  const at = (ms: number) => new Date(NOW + ms).toISOString();
  const t = (over: Partial<Task>) => over as Task;

  const cases: [string, Partial<Task>, boolean, boolean][] = [
    ['never deferred', {}, false, false],
    ['asleep', { snoozedUntil: at(3_600_000) }, true, false],
    ['due, sweeper has not run', { snoozedUntil: at(-60_000) }, false, true],
    ['due, reminder sent', { snoozedUntil: at(-60_000), snoozeWokeAt: at(-30_000) }, false, true],
    ['exactly now', { snoozedUntil: at(0) }, false, true],
  ];

  for (const [name, over, asleep, due] of cases) {
    it(name, () => {
      expect(taskSnoozed(t(over), NOW)).toBe(asleep);
      expect(taskSnoozeDue(t(over), NOW)).toBe(due);
    });
  }
});
