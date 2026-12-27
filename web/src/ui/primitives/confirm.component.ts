import {
  ChangeDetectionStrategy, Component, ElementRef, ViewChild, ViewEncapsulation,
  effect, inject, signal,
} from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from './button.component';
import { ModalComponent } from './modal.component';
import { ConfirmService } from './confirm.service';

/**
 * Renders whatever `ConfirmService` currently has pending.
 *
 * Mounted once, next to `<ds-toast-host>` in the app root — a routed screen
 * must never own this, or a dialog would die with the navigation that a
 * "leave without saving?" question is trying to prevent.
 */
@Component({
  selector: 'ds-confirm-host',
  standalone: true,
  imports: [ModalComponent, ButtonComponent],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (dialogs.current(); as req) {
      <ds-modal [open]="true" size="sm" (closed)="cancel()"
                [ariaLabel]="req.opts.title || req.opts.message || ''">
        <div class="ds-confirm">
          @if (req.opts.title) {
            <h2 class="ds-h3 ds-confirm__title">{{ req.opts.title }}</h2>
          }

          @if (req.kind === 'confirm') {
            <p class="ds-confirm__msg">{{ req.opts.message }}</p>
          } @else {
            @if (req.opts.message) {
              <p class="ds-confirm__msg">{{ req.opts.message }}</p>
            }
            <label class="ds-confirm__field">
              @if (req.opts.label) {
                <span class="ds-caption">{{ req.opts.label }}</span>
              }
              @if (req.opts.multiline) {
                <textarea #field rows="4"
                          class="ds-confirm__input ds-confirm__input--multiline"
                          [value]="value()"
                          [attr.maxlength]="req.opts.maxlength ?? null"
                          [attr.placeholder]="req.opts.placeholder ?? null"
                          (input)="onInput($event)"></textarea>
              } @else {
                <input #field type="text" class="ds-confirm__input"
                       [value]="value()"
                       [attr.maxlength]="req.opts.maxlength ?? null"
                       [attr.placeholder]="req.opts.placeholder ?? null"
                       (input)="onInput($event)"
                       (keydown.enter)="onEnter($event)" />
              }
            </label>
          }

          <div #actions class="ds-confirm__actions">
            <ds-button variant="ghost" size="sm" (click)="cancel()">
              {{ req.opts.cancelLabel || t('common.cancel') }}
            </ds-button>
            <ds-button size="sm"
                       [variant]="acceptVariant()"
                       [disabled]="blocked()"
                       (click)="accept()">
              {{ req.opts.confirmLabel || t('common.confirm') }}
            </ds-button>
          </div>
        </div>
      </ds-modal>
    }
  `,
  styles: [`
    .ds-confirm { display: flex; flex-direction: column; gap: 0.75rem; padding: 1.25rem; }
    .ds-confirm__title { margin: 0; }
    /* pre-wrap: some callers pass a list of conflicting rows as newlines. */
    .ds-confirm__msg {
      margin: 0;
      font-size: 0.875rem;
      line-height: 1.5;
      color: var(--text-secondary);
      white-space: pre-wrap;
    }
    .ds-confirm__field { display: flex; flex-direction: column; gap: 0.25rem; }
    .ds-confirm__input {
      width: 100%;
      padding: 0.5rem 0.625rem;
      background: var(--surface-canvas);
      color: var(--text-primary);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-sm);
      font: inherit;
      font-size: 0.875rem;
    }
    .ds-confirm__input:focus { outline: none; border-color: var(--accent); }
    .ds-confirm__input--multiline { resize: vertical; min-height: 5rem; }
    .ds-confirm__actions {
      display: flex; flex-wrap: wrap; gap: 0.5rem; justify-content: flex-end;
      margin-top: 0.25rem;
    }
  `]
})
export class ConfirmHostComponent {
  protected readonly dialogs = inject(ConfirmService);
  private readonly translate = inject(TranslateService);

  @ViewChild('field') private field?: ElementRef<HTMLInputElement | HTMLTextAreaElement>;
  @ViewChild('actions') private actions?: ElementRef<HTMLElement>;

  protected readonly value = signal('');

  constructor() {
    // Seed the field from `value` each time a new dialog opens, and put the
    // caret in it. A confirm has no field, so focus goes to a button: left
    // on the trigger behind the dialog, a second Enter re-fired that trigger
    // and queued a duplicate confirm. A danger confirm lands on Cancel, so
    // the reflex Enter is the harmless answer.
    //
    // A macrotask, not a microtask: ds-modal's focus trap auto-captures
    // after its first render and would otherwise take focus back.
    effect(() => {
      const req = this.dialogs.current();
      this.value.set(req?.kind === 'prompt' ? (req.opts.value ?? '') : '');
      if (!req) return;
      setTimeout(() => {
        const el = this.field?.nativeElement;
        if (el) {
          el.focus();
          el.select?.();
          return;
        }
        const buttons = this.actions?.nativeElement.querySelectorAll('button');
        if (!buttons || buttons.length === 0) return;
        const danger = req.kind === 'confirm' && !!req.opts.danger;
        (danger ? buttons[0] : buttons[buttons.length - 1]).focus();
      });
    });
  }

  protected t(key: string): string { return this.translate.instant(key); }

  protected acceptVariant(): 'primary' | 'danger' {
    const req = this.dialogs.current();
    return req?.kind === 'confirm' && req.opts.danger ? 'danger' : 'primary';
  }

  /** A required prompt cannot be accepted blank — that is the dialog form of
   *  every `if (!answer) return;` the call sites used to write. */
  protected blocked(): boolean {
    const req = this.dialogs.current();
    if (req?.kind !== 'prompt') return false;
    return (req.opts.required ?? true) && this.value().trim().length === 0;
  }

  protected onInput(ev: Event): void {
    this.value.set((ev.target as HTMLInputElement | HTMLTextAreaElement).value);
  }

  protected onEnter(ev: Event): void {
    ev.preventDefault();
    if (!this.blocked()) this.accept();
  }

  protected accept(): void {
    this.dialogs.accept(this.value());
  }

  protected cancel(): void {
    this.dialogs.dismiss();
  }
}
