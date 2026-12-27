import { Task, TimeEntry } from './models';
import { entryFlag, justLoggedEntry } from './time-entry';

const entry = (over: Partial<TimeEntry>): TimeEntry => ({
  id: 'e', author: 'a@x', name: 'A', minutes: 30, source: 'timer', at: '2026-12-01T10:00:00Z', ...over,
});

describe('time entries', () => {
  it('finds the caller\'s newest timer entry', () => {
    const t = {
      timeEntries: [
        entry({ id: 'old', at: '2026-12-01T09:00:00Z' }),
        entry({ id: 'new', at: '2026-12-01T11:00:00Z' }),
        entry({ id: 'manual', source: 'manual', at: '2026-12-01T12:00:00Z' }),
        entry({ id: 'other', author: 'b@x', at: '2026-12-01T13:00:00Z' }),
      ],
    } as Task;
    expect(justLoggedEntry(t, ' A@x ')?.id).toBe('new');
    expect(justLoggedEntry(t, '')).toBeNull();
    expect(justLoggedEntry({} as Task, 'a@x')).toBeNull();
  });

  it('flags cut, auto-stopped and overlong timer entries', () => {
    expect(entryFlag(entry({ truncated: true, autoStopped: 'end_of_day', minutes: 600 }))).toBe('truncated');
    expect(entryFlag(entry({ autoStopped: 'end_of_day' }))).toBe('autoStopped');
    expect(entryFlag(entry({ minutes: 8781 }))).toBe('long');
    expect(entryFlag(entry({ minutes: 600 }))).toBeNull();
    expect(entryFlag(entry({ minutes: 900, source: 'manual' }))).toBeNull();
  });
});
