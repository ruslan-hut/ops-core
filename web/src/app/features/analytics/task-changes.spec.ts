import { ChangedTask } from '../../state/analytics.store';
import { changeBars, changeListFilter, defaultPeriod, periodPatch } from './task-changes';

const row = (id: string, over: Partial<ChangedTask>): ChangedTask => ({
  taskId: id, title: id, status: 'in_progress', changes: 1, deadlineMoves: 0,
  fields: [], statuses: [], roles: [], editors: [], lastAt: '', ...over,
});

describe('task changes', () => {
  it('scales bars to the longest', () => {
    const bars = changeBars([{ key: 'deadline', changes: 4, tasks: 2 }, { key: 'title', changes: 1, tasks: 1 }], (k) => k.toUpperCase());
    expect(bars.map((b) => [b.label, b.share])).toEqual([['DEADLINE', 1], ['TITLE', 0.25]]);
    expect(changeBars([], (k) => k)).toEqual([]);
  });

  it('narrows the list to what a bar or a person picks', () => {
    const list = [
      row('a', { fields: ['deadline'], statuses: ['in_progress'], roles: ['chief'], editors: ['c@x'] }),
      row('b', { fields: ['title'], statuses: ['draft'], roles: ['author'], editors: ['a@x'] }),
    ];
    expect(changeListFilter(list, null).length).toBe(2);
    expect(changeListFilter(list, { kind: 'field', key: 'deadline' }).map((t) => t.taskId)).toEqual(['a']);
    expect(changeListFilter(list, { kind: 'status', key: 'draft' }).map((t) => t.taskId)).toEqual(['b']);
    expect(changeListFilter(list, { kind: 'role', key: 'chief' }).map((t) => t.taskId)).toEqual(['a']);
    expect(changeListFilter(list, { kind: 'editor', key: 'a@x' }).map((t) => t.taskId)).toEqual(['b']);
  });

  it('defaults to the last 30 days, today included', () => {
    expect(defaultPeriod(new Date(2026, 11, 2))).toEqual({ from: '2026-11-03', to: '2026-12-02' });
  });

  it('ignores a cleared date and swaps a period turned inside out', () => {
    const cur = { from: '2026-11-01', to: '2026-11-30' };
    expect(periodPatch(cur, { from: '' })).toBeNull();
    expect(periodPatch(cur, { to: '2026-10-15' })).toEqual({ from: '2026-10-15', to: '2026-11-01' });
    expect(periodPatch(cur, { unit: undefined })).toEqual({ ...cur, unit: undefined });
  });
});
