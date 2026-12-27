import { filterQuery, isFiltered, withFilterParam } from './payment-request-filter';

describe('payment request filter in the URL', () => {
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
