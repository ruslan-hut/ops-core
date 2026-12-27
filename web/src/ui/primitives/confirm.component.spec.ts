import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';

import { ConfirmHostComponent } from './confirm.component';
import { ConfirmService } from './confirm.service';

/**
 * These cover the contract the 26 migrated call sites depend on — above all
 * that a dismissed dialog resolves the way the native call it replaced did,
 * because a promise that never settles would hang the caller silently, which
 * is worse than the unstyled dialog we removed.
 */
describe('ConfirmService + ConfirmHostComponent', () => {
  let fixture: ComponentFixture<ConfirmHostComponent>;
  let dialogs: ConfirmService;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [ConfirmHostComponent, TranslateModule.forRoot()],
    }).compileComponents();
    fixture = TestBed.createComponent(ConfirmHostComponent);
    dialogs = TestBed.inject(ConfirmService);
    fixture.detectChanges();
  });

  const buttons = (): HTMLButtonElement[] =>
    Array.from(fixture.nativeElement.querySelectorAll('.ds-confirm__actions button'));
  const cancelBtn = () => buttons()[0];
  const acceptBtn = () => buttons()[1];
  const field = (): HTMLInputElement | HTMLTextAreaElement =>
    fixture.nativeElement.querySelector('.ds-confirm__input');
  const message = (): string =>
    fixture.nativeElement.querySelector('.ds-confirm__msg')?.textContent?.trim() ?? '';

  function type(text: string): void {
    const el = field();
    el.value = text;
    el.dispatchEvent(new Event('input'));
    fixture.detectChanges();
  }

  it('renders nothing until something is asked', () => {
    expect(fixture.nativeElement.querySelector('.ds-confirm')).toBeNull();
  });

  it('ask() resolves true on accept and shows the message', async () => {
    const answer = dialogs.ask({ message: 'Delete this?' });
    fixture.detectChanges();
    expect(message()).toBe('Delete this?');

    acceptBtn().click();
    fixture.detectChanges();
    await expectAsync(answer).toBeResolvedTo(true);
    expect(fixture.nativeElement.querySelector('.ds-confirm')).toBeNull();
  });

  it('ask() resolves false on cancel — the native confirm() contract', async () => {
    const answer = dialogs.ask({ message: 'Delete this?' });
    fixture.detectChanges();
    cancelBtn().click();
    fixture.detectChanges();
    await expectAsync(answer).toBeResolvedTo(false);
  });

  it('prompt() resolves the typed value', async () => {
    const answer = dialogs.prompt({ label: 'Name' });
    fixture.detectChanges();
    type('Weekly report');
    acceptBtn().click();
    fixture.detectChanges();
    await expectAsync(answer).toBeResolvedTo('Weekly report');
  });

  it('prompt() resolves null on cancel, so `?? ""` still collapses it', async () => {
    const answer = dialogs.prompt({ label: 'Name' });
    fixture.detectChanges();
    cancelBtn().click();
    fixture.detectChanges();
    await expectAsync(answer).toBeResolvedTo(null);
  });

  it('pre-fills from `value` — the second argument of the native prompt()', () => {
    dialogs.prompt({ label: 'Template name', value: 'Quarterly close' });
    fixture.detectChanges();
    expect(field().value).toBe('Quarterly close');
  });

  it('blocks accept while a required field is blank', () => {
    dialogs.prompt({ label: 'Reason' });
    fixture.detectChanges();
    expect(acceptBtn().disabled).toBe(true);

    type('   ');
    expect(acceptBtn().disabled).toBe(true);

    type('Waiting on legal');
    expect(acceptBtn().disabled).toBe(false);
  });

  it('allows an empty answer when required is false', async () => {
    const answer = dialogs.prompt({ label: 'Lesson learned', required: false });
    fixture.detectChanges();
    expect(acceptBtn().disabled).toBe(false);

    acceptBtn().click();
    fixture.detectChanges();
    await expectAsync(answer).toBeResolvedTo('');
  });

  it('renders a textarea when multiline is set', () => {
    dialogs.prompt({ label: 'Reason', multiline: true });
    fixture.detectChanges();
    expect(field().tagName).toBe('TEXTAREA');
  });

  it('queues a second request instead of dropping it', async () => {
    const first = dialogs.ask({ message: 'First?' });
    const second = dialogs.ask({ message: 'Second?' });
    fixture.detectChanges();
    expect(message()).toBe('First?');

    acceptBtn().click();
    fixture.detectChanges();
    await expectAsync(first).toBeResolvedTo(true);

    expect(message()).toBe('Second?');
    cancelBtn().click();
    fixture.detectChanges();
    await expectAsync(second).toBeResolvedTo(false);
  });

  it('marks the accept button danger only for a destructive confirm', () => {
    dialogs.ask({ message: 'Purge?', danger: true });
    fixture.detectChanges();
    expect(acceptBtn().className).toContain('danger');
  });
});
