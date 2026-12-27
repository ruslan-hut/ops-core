import { openPartsRefused, splitProblem } from './task-parts';

describe('task-parts', () => {
  it('refuses a split with a part that says nothing', () => {
    expect(splitProblem([{ email: 'a@x', name: 'A', title: '  ', deadline: '' }], null)).toBe('noTitle');
  });

  it('refuses a part due after the whole job', () => {
    const parts = [{ email: 'a@x', name: 'A', title: 'mine', deadline: '2026-12-02T18:00:00Z' }];
    expect(splitProblem(parts, '2026-12-01T18:00:00Z')).toBe('afterParent');
    expect(splitProblem(parts, '2026-12-03T18:00:00Z')).toBeNull();
  });

  it('reads the open-part count out of the server refusal', () => {
    expect(openPartsRefused({ error: { code: 'parts_open', details: { open: 3 } } })).toBe(3);
    // Refused without a count: there is at least one.
    expect(openPartsRefused({ error: { code: 'parts_open' } })).toBe(1);
  });

  it('leaves every other error alone', () => {
    expect(openPartsRefused({ error: { code: 'not_authorized' } })).toBeNull();
    expect(openPartsRefused(null)).toBeNull();
    expect(openPartsRefused(new Error('offline'))).toBeNull();
  });
});
