import { TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';

import { Ad, AdReferrals } from '../../state/influence.store';
import { InfluenceReferralsComponent } from './referrals.component';

describe('InfluenceReferralsComponent', () => {
  function render(ads: Partial<Ad>[]) {
    TestBed.configureTestingModule({ imports: [InfluenceReferralsComponent, TranslateModule.forRoot()] });
    const f = TestBed.createComponent(InfluenceReferralsComponent);
    f.componentRef.setInput('data', { refPct: 10, refPayDays: 35, ads } as AdReferrals);
    f.detectChanges();
    return f;
  }
  const cells = (tr: Element) => Array.from(tr.querySelectorAll('td')).map((td) => td.textContent!.replace(/\s+/g, ' ').trim());

  it('draws no band without rows', () => {
    expect(render([]).nativeElement.querySelector('section')).toBeNull();
  });

  it('writes a row as the pult does and opens its ad', () => {
    const f = render([
      { id: 'a1', bloggerId: 'BL1', bloggerHandle: 'olena', bloggerPromo: 'OLENA10', publishedAt: '2026-11-01T00:00:00Z', cost: 4000, romi: 24.6,
        referral: { sales: 50000, bonus: 5000, min: 3000, pay: 5000, due: '2026-12-06T00:00:00Z', status: 'late' } },
      { id: 'a2', bloggerId: 'BL2', referral: { sales: 0, bonus: 0, min: 0, pay: 0, paid: true, paidAt: '2026-12-01T00:00:00Z', status: 'paid' } },
    ]);
    const rows = Array.from(f.nativeElement.querySelectorAll('tbody tr')) as HTMLElement[];
    expect(cells(rows[0])).toEqual(['@olena', 'OLENA10', '01.11.2026', '50 000 UAH', 'ROMI +25 %', '5 000 UAH', '3 000 UAH', '5 000 UAH', '06.12.2026', 'influence.refs.status.late']);
    expect(cells(rows[1])).toEqual(['@BL2', '—', '—', '—', 'ROMI —', '—', '—', '—', '—', 'influence.refs.status.paid 01.12']);
    expect(rows[0].querySelector('.inf-pill--bad')).not.toBeNull();
    expect(rows[1].querySelector('.inf-pill--ok')).not.toBeNull();

    let opened = '';
    f.componentInstance.openAd.subscribe((id) => (opened = id));
    rows[0].click();
    expect(opened).toBe('a1');
  });
});
