import { TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';

import en from '../../../../public/assets/i18n/en.json';
import uk from '../../../../public/assets/i18n/uk.json';
import { PaymentBankAccess } from '../../shared/models';
import { PaymentBankBadgeComponent } from './payment-bank-badge.component';

function render(access: PaymentBankAccess | undefined) {
  TestBed.configureTestingModule({ imports: [PaymentBankBadgeComponent, TranslateModule.forRoot()] });
  const fixture = TestBed.createComponent(PaymentBankBadgeComponent);
  fixture.componentRef.setInput('access', access);
  fixture.detectChanges();
  return fixture.nativeElement as HTMLElement;
}

const tip = () => document.querySelector('.ds-tooltip')?.textContent;

describe('PaymentBankBadgeComponent', () => {
  it('is green for a connected account', () => {
    const el = render('connected');
    expect(el.textContent).toContain('paymentRequests.bankAccess.connected.label');
    expect(el.querySelector('.ds-icon')!.textContent).toBe('check_circle');
    expect(el.querySelector<HTMLElement>('.ds-chip')!.style.getPropertyValue('--chip-bg')).toBe('var(--status-done-bg)');
  });

  it('is neutral with an icon for one that is not', () => {
    const el = render('not_connected');
    expect(el.textContent).toContain('paymentRequests.bankAccess.not_connected.label');
    expect(el.querySelector('.ds-icon')!.textContent).toBe('link_off');
    expect(el.querySelector<HTMLElement>('.ds-chip')!.style.getPropertyValue('--chip-bg')).toBe('');
  });

  it('is not there without an answer', () => {
    const el = render(undefined);
    expect(el.children.length).toBe(0);
    expect(el.textContent!.trim()).toBe('');
  });

  it('explains itself on keyboard focus and on a tap', () => {
    const badge = render('not_connected').querySelector<HTMLElement>('.pbb')!;
    expect(badge.tabIndex).toBe(0);
    badge.dispatchEvent(new FocusEvent('focusin'));
    expect(tip()).toBe('paymentRequests.bankAccess.not_connected.hint');
    badge.dispatchEvent(new FocusEvent('focusout'));
    expect(tip()).toBeUndefined();
    badge.dispatchEvent(new PointerEvent('pointerdown', { pointerType: 'touch' }));
    badge.dispatchEvent(new PointerEvent('pointerleave', { pointerType: 'touch' }));
    expect(tip()).toBe('paymentRequests.bankAccess.not_connected.hint');
  });

  it('has its texts in both dictionaries', () => {
    for (const dict of [uk, en]) {
      for (const state of ['connected', 'not_connected'] as const) {
        const texts = dict.paymentRequests.bankAccess[state];
        expect(texts.label).toBeTruthy();
        expect(texts.hint).toBeTruthy();
      }
    }
  });
});
