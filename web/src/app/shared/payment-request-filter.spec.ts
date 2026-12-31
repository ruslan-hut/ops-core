import { filterQuery, isFiltered, recheckPeriod, validPeriod, withFilterParam } from './payment-request-filter';

describe('payment request filter in the URL', () => {
  it('includes today in Kyiv and counts calendar days across DST', () => {
    expect(recheckPeriod(new Date('2026-03-29T21:15:00Z'))).toEqual({ since: '2026-03-17', through: '2026-03-30' });
  });

  it('validates calendar dates and inclusive bounds', () => {
    expect(validPeriod({ from: '2026-02-29' })).toBe(false);
    expect(validPeriod({ to: '2026-04' })).toBe(false);
    expect(validPeriod({ from: '2026-04-02', to: '2026-04-01' })).toBe(false);
    expect(validPeriod({ from: '2026-04-02', to: '2026-04-02' })).toBe(true);
    expect(validPeriod({ to: '2024-02-29' })).toBe(true);
  });

  it('writes only what narrows the list', () => {
    expect(filterQuery({})).toEqual({});
    expect(filterQuery({ q: ' 879 ', remarks: true, mine: false, from: '2026-12-01' }))
      .toEqual({ q: '879', remarks: '1', from: '2026-12-01' });
  });

  it('reads back what it wrote', () => {
    const f = { q: '1 200,00', applicant: 'a1', cash: 'c1', status: 'ready', from: '2026-12-01', to: '2026-12-07', mine: true, remarks: true, deleted: true };
    let back = {};
    for (const [k, v] of Object.entries(filterQuery(f))) {
      back = withFilterParam(back, k as never, v);
    }
    expect(back).toEqual(f);
  });

  it('reads a flag only as 1', () => {
    expect(withFilterParam({}, 'remarks', 'yes').remarks).toBeUndefined();
    expect(withFilterParam({ remarks: true }, 'remarks', '').remarks).toBeUndefined();
  });

  it('knows when the list is narrowed', () => {
    expect(isFiltered({})).toBeFalse();
    expect(isFiltered({ q: '  ' })).toBeFalse();
    expect(isFiltered({ deleted: true })).toBeTrue();
    expect(isFiltered({ cash: 'c1' })).toBeTrue();
    expect(isFiltered({ status: 'ready' })).toBeTrue();
  });
});
