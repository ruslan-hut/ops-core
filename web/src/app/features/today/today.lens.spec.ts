import { DEFAULT_TODAY_LENS, lensFromParam, lensQueryParams } from './today.lens';

describe('lensFromParam', () => {
  it('defaults to the personal lens', () => {
    expect(lensFromParam(null, true)).toBe(DEFAULT_TODAY_LENS);
    expect(lensFromParam('', true)).toBe('mine');
  });

  it('reads the team lens for someone who may see it', () => {
    expect(lensFromParam('team', true)).toBe('team');
  });

  it('refuses the team lens for someone who may not', () => {
    // The chip only renders for chiefs, so an employee who lands on
    // ?lens=team would otherwise be stuck looking at an empty list with no
    // control to leave it.
    expect(lensFromParam('team', false)).toBe('mine');
  });

  it('falls back rather than rendering nothing for an unknown value', () => {
    expect(lensFromParam('nonsense', true)).toBe('mine');
    expect(lensFromParam('MINE', true)).toBe('mine');
    expect(lensFromParam('Team', true)).toBe('mine');
  });
});

describe('lensQueryParams', () => {
  it('expresses the default lens as an absent param', () => {
    // /today is the canonical landing URL and what the Telegram digest
    // links to — it should not grow a ?lens=mine tail.
    expect(lensQueryParams('mine')).toEqual({ lens: null });
  });

  it('names the team lens explicitly', () => {
    expect(lensQueryParams('team')).toEqual({ lens: 'team' });
  });
});
