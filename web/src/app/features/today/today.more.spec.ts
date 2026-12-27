import { signal } from '@angular/core';

import { MORE_LIMIT, blockExpansion, toggleBlock, visibleRows } from './today.more';

const rows = Array.from({ length: 13 }, (_, i) => `T${i}`);

describe('bucket expansion', () => {
  for (const lens of ['mine', 'team'] as const) {
    describe(`${lens} lens`, () => {
      const limit = MORE_LIMIT[lens];

      it('shows the first rows while closed and all of them once open', () => {
        let open: ReadonlySet<string> = new Set();
        expect(visibleRows(rows, limit, open.has('b')).length).toBe(limit);
        expect(rows.length - limit).toBe(lens === 'mine' ? 8 : 5);

        open = toggleBlock(open, 'b');
        expect(visibleRows(rows, limit, open.has('b'))).toEqual(rows);

        open = toggleBlock(open, 'b');
        expect(visibleRows(rows, limit, open.has('b')).length).toBe(limit);
      });
    });
  }

  it('opens one block, not its neighbours', () => {
    const open = toggleBlock(new Set(), 'overdue');
    expect(open.has('overdue')).toBeTrue();
    expect(open.has('dueToday')).toBeFalse();
  });

  it('closes every block when the lens or the day changes', () => {
    const lens = signal('mine');
    const day = signal('today');
    const open = blockExpansion(() => `${lens()}|${day()}`);

    open.update((s) => toggleBlock(s, 'overdue'));
    expect(open().has('overdue')).toBeTrue();

    day.set('week');
    expect(open().size).toBe(0);

    open.update((s) => toggleBlock(s, 'overdue'));
    lens.set('team');
    expect(open().size).toBe(0);
  });
});
