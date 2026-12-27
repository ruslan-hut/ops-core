import { CountryPartner, notifiedCount } from './country-partners';

describe('notifiedCount', () => {
  const partner: CountryPartner = { id: 'one', name: '', shop: 'Store', contact: true, notified: false };
  it('counts each marked shop, including a historical mark without a date', () => {
    expect(notifiedCount([])).toBe(0);
    expect(notifiedCount([partner])).toBe(0);
    expect(notifiedCount([partner, { ...partner, id: 'two', contact: false, notified: true }])).toBe(1);
  });
});
