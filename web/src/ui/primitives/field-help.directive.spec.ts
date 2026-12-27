import { Component } from '@angular/core';
import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { FieldHelpDirective } from './field-help.directive';
import { FieldHelpService } from './field-help.service';
import { HelpTipComponent } from './help-tip.component';
import { TooltipDirective, focusQuietly } from './tooltip.directive';

/**
 * Field help is `[dsTooltip]` with a hover delay, and a field wrapper can
 * hold a control that carries a tooltip of its own. These pin the two
 * behaviours that make that combination bearable: sweeping the pointer
 * across a form shows nothing, and two tooltips never stack.
 */
@Component({
  standalone: true,
  imports: [FieldHelpDirective, TooltipDirective, HelpTipComponent],
  template: `
    <div class="field" [dsFieldHelp]="help">
      <label>Name<ds-help-tip /></label>
      <input class="control" />
      <button class="inner" dsTooltip="Inner reason">x</button>
    </div>
  `,
})
class HostComponent {
  help: string | null = 'What this field is for';
}

describe('FieldHelpDirective', () => {
  let fixture: ComponentFixture<HostComponent>;

  const q = (sel: string): HTMLElement => fixture.nativeElement.querySelector(sel);
  const tips = (): HTMLElement[] => Array.from(document.querySelectorAll<HTMLElement>('.ds-tooltip'));
  const pointer = (el: HTMLElement, type: string): void => {
    el.dispatchEvent(new PointerEvent(type, { pointerType: 'mouse' }));
  };

  it('shows nothing when the app moves focus by itself', () => {
    const control = q('.control') as HTMLInputElement;
    document.body.appendChild(fixture.nativeElement);
    focusQuietly(control);
    expect(document.activeElement).toBe(control);
    expect(tips().length).toBe(0);
    control.blur();
    fixture.nativeElement.remove();
  });

  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [HostComponent] });
    // The preference persists; a test that switched it off must not leak
    // into the next one (Karma runs specs in random order).
    TestBed.inject(FieldHelpService).setEnabled(true);
    fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
  });

  afterEach(() => {
    fixture.destroy();
    try { localStorage.removeItem('opscore.fieldHelp'); } catch { /* private mode */ }
  });

  it('shows the help only after the hover delay', fakeAsync(() => {
    pointer(q('.field'), 'pointerenter');
    tick(100);
    expect(tips().length).toBe(0);
    tick(300);
    expect(tips().map((t) => t.textContent)).toEqual(['What this field is for']);
    pointer(q('.field'), 'pointerleave');
    expect(tips().length).toBe(0);
  }));

  it('shows nothing when the pointer leaves before the delay', fakeAsync(() => {
    pointer(q('.field'), 'pointerenter');
    tick(100);
    pointer(q('.field'), 'pointerleave');
    tick(500);
    expect(tips().length).toBe(0);
  }));

  it('shows at once when the control takes keyboard focus', () => {
    q('.control').dispatchEvent(new FocusEvent('focusin', { bubbles: true }));
    expect(tips().map((t) => t.textContent)).toEqual(['What this field is for']);
  });

  it('keeps a single tooltip when a nested control shows its own', fakeAsync(() => {
    pointer(q('.field'), 'pointerenter');
    tick(400);
    pointer(q('.inner'), 'pointerenter');
    expect(tips().map((t) => t.textContent)).toEqual(['Inner reason']);
  }));

  it('renders nothing for empty help text', () => {
    fixture.componentInstance.help = null;
    fixture.detectChanges();
    q('.control').dispatchEvent(new FocusEvent('focusin', { bubbles: true }));
    expect(tips().length).toBe(0);
  });

  it('shows no help and no info mark while hints are switched off', () => {
    TestBed.inject(FieldHelpService).setEnabled(false);
    fixture.detectChanges();
    expect(q('.ds-help-tip')).toBeNull();
    q('.control').dispatchEvent(new FocusEvent('focusin', { bubbles: true }));
    expect(tips().length).toBe(0);
  });

  it('keeps disabled-reason tooltips while hints are switched off', () => {
    TestBed.inject(FieldHelpService).setEnabled(false);
    pointer(q('.inner'), 'pointerenter');
    expect(tips().map((t) => t.textContent)).toEqual(['Inner reason']);
  });
});
