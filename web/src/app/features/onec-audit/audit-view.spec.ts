import { AuditCard } from '../../state/onec-audit.store';
import { cardRefs, duration, statusToken, usd, waitsForOwner } from './audit-view';

const A = '8f1c2d3e-0000-4000-8000-00000000000a';

describe('audit view', () => {
  it('colours and waiting', () => {
    expect(statusToken('plan_review')).toBe('review');
    expect(statusToken('accepted')).toBe('done');
    expect(statusToken('dropped')).toBe('archived');
    expect(waitsForOwner('dropped')).toBeFalse();
    expect(waitsForOwner('conclusions_review')).toBeTrue();
    expect(waitsForOwner('checking')).toBeFalse();
  });

  it('collects the references of a card once', () => {
    const card = {
      object: { acceptance: { state: 'returned', comment: `User:${A}` } },
      reports: [{ markdown: `Catalog.Warehouses:${A} and Catalog.Warehouses:${A}` }],
      checks: [{ hypothesis: 'h', conclusion: `Document.Receipt:${A}`, comments: [{ text: `User:${A}` }] }],
      versions: [], runs: [],
    } as unknown as AuditCard;
    expect(cardRefs(card).sort()).toEqual([`Catalog.Warehouses:${A}`, `Document.Receipt:${A}`, `User:${A}`].sort());
  });

  it('formats money and time', () => {
    expect(usd(0.4213)).toBe('$0.42');
    expect(usd(0.0042)).toBe('$0.0042');
    expect(duration(12_400)).toBe('12 s');
    expect(duration(65_000)).toBe('1 m 05 s');
  });
});
