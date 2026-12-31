import {
  Component, ElementRef, EventEmitter, HostListener, Input, Output, ViewChild, ViewEncapsulation, inject
} from '@angular/core';
import { CdkTrapFocus } from '@angular/cdk/a11y';
import { TranslateService } from '@ngx-translate/core';
import { ButtonComponent } from './button.component';
import { isTopModal } from '../overlay';

export type DsModalSize = 'sm' | 'md' | 'lg' | 'xl' | 'full';

@Component({
  selector: 'ds-modal',
  standalone: true,
  imports: [ButtonComponent, CdkTrapFocus],
  encapsulation: ViewEncapsulation.None,
  template: `
    @if (open) {
      <div #scrim class="ds-modal__scrim" (click)="onScrim()" role="presentation">
        <div
          class="ds-modal__panel"
          [class]="'ds-modal__panel--' + size"
          role="dialog"
          aria-modal="true"
          cdkTrapFocus
          [cdkTrapFocusAutoCapture]="true"
          [attr.aria-label]="ariaLabelledby ? null : ariaLabel"
          [attr.aria-labelledby]="ariaLabelledby || null"
          (click)="$event.stopPropagation()"
        >
          <ng-content></ng-content>
        </div>

        @if (confirming) {
          <div class="ds-modal__guard" role="alertdialog" aria-modal="true"
               cdkTrapFocus
               [cdkTrapFocusAutoCapture]="true"
               [attr.aria-label]="t('ds.modal.discardBody')"
               (click)="$event.stopPropagation()">
            <div class="ds-modal__guard-card">
              <p class="ds-modal__guard-text">{{ t('ds.modal.discardBody') }}</p>
              <div class="ds-modal__guard-actions">
                <ds-button variant="secondary" size="sm" (click)="keepEditing()">
                  {{ t('ds.modal.keepEditing') }}
                </ds-button>
                <ds-button variant="danger" size="sm" (click)="discard()">
                  {{ t('ds.modal.discard') }}
                </ds-button>
              </div>
            </div>
          </div>
        }
      </div>
    }
  `,
  styles: [`
    .ds-modal__scrim {
      position: fixed;
      inset: 0;
      z-index: var(--z-modal);
      background: var(--overlay-scrim);
      backdrop-filter: blur(4px);
      display: flex;
      align-items: center;
      justify-content: center;
      padding: 1rem;
      animation: ds-modal-fade var(--motion-base) var(--motion-ease);
    }
    .ds-modal__panel {
      position: relative;
      background: var(--surface-overlay);
      color: var(--text-primary);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-lg);
      box-shadow: var(--shadow-4);
      max-height: calc(100vh - 2rem);
      max-height: calc(100dvh - 2rem);
      overflow: auto;
      width: 100%;
      animation: ds-modal-rise var(--motion-base) var(--motion-ease);
    }
    .ds-modal__panel--sm { max-width: 360px; }
    .ds-modal__panel--md { max-width: 520px; }
    .ds-modal__panel--lg { max-width: 720px; }
    .ds-modal__panel--xl { max-width: 960px; }
    .ds-modal__panel--full { max-width: 1400px; }

    @keyframes ds-modal-fade { from { opacity: 0; } to { opacity: 1; } }
    @keyframes ds-modal-rise {
      from { opacity: 0; transform: translateY(8px) scale(0.98); }
      to   { opacity: 1; transform: translateY(0)   scale(1); }
    }

    /* Discard guard — sits above the dialog while the close needs
       confirming. A layer over the whole scrim, so it is always in view no
       matter how far the form behind it is scrolled. */
    .ds-modal__guard {
      position: absolute;
      inset: 0;
      z-index: 4;
      display: flex;
      align-items: center;
      justify-content: center;
      padding: 1rem;
      background: var(--overlay-scrim-soft);
      animation: ds-modal-fade var(--motion-fast) var(--motion-ease);
    }
    .ds-modal__guard-card {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: center;
      gap: 0.5rem 1rem;
      max-width: 26rem;
      padding: 0.875rem 1rem;
      background: var(--surface-overlay);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-4);
    }
    .ds-modal__guard-text { margin: 0; font-size: 0.875rem; }
    .ds-modal__guard-actions { display: flex; gap: 0.5rem; }

    /* Section helpers used inside the panel — keep modal markup tidy.
       Header and footer are sticky so long forms scroll under them and the
       actions stay reachable; free-form modal content is unaffected. */
    .ds-modal__header {
      display: flex; align-items: center; justify-content: space-between;
      padding: 1rem 1.25rem;
      border-bottom: 1px solid var(--border-subtle);
      position: sticky; top: 0; z-index: 2;
      background: var(--surface-overlay);
    }
    .ds-modal__body { padding: 1.25rem; }
    .ds-modal__footer {
      display: flex; align-items: center; justify-content: flex-end; gap: 0.5rem;
      padding: 0.875rem 1.25rem;
      border-top: 1px solid var(--border-subtle);
      background: var(--surface-sunken);
      position: sticky; bottom: 0; z-index: 2;
    }
  `]
})
export class ModalComponent {
  @Input() set open(v: boolean) {
    this._open = v;
    if (!v) this.confirming = false;
  }
  get open(): boolean { return this._open; }
  private _open = false;

  @Input() size: DsModalSize = 'md';
  @Input() closeOnScrim = true;
  /** When true, Esc and scrim clicks ask before closing instead of dropping
   *  the user's input on the floor. Bind it to a dirty check so an untouched
   *  dialog still closes instantly. `closed` fires only after the discard is
   *  confirmed. */
  @Input() confirmClose = false;
  @Input() ariaLabel?: string;
  /** Id of a heading inside the dialog that names it. Preferred over
   *  `ariaLabel` when the dialog already shows its title. */
  @Input() ariaLabelledby?: string;
  @Output() readonly closed = new EventEmitter<void>();

  protected confirming = false;

  @ViewChild('scrim') private scrim?: ElementRef<HTMLElement>;

  private readonly translate = inject(TranslateService);

  protected t(key: string): string { return this.translate.instant(key); }

  protected onScrim(): void {
    if (this.closeOnScrim) this.requestClose();
  }

  @HostListener('document:keydown.escape')
  protected onEsc(): void {
    if (!this.open) return;
    // A dialog raised from this one (confirm over a form) owns Esc first.
    if (this.scrim && !isTopModal(this.scrim.nativeElement)) return;
    if (this.confirming) {
      // Second escape backs out of the prompt, never past it — closing a
      // dirty dialog always takes an explicit discard.
      this.confirming = false;
      return;
    }
    this.requestClose();
  }

  /** Custom footer actions use the same discard guard as Escape and the scrim. */
  requestClose(): void {
    if (this.confirmClose) {
      this.confirming = true;
      return;
    }
    this.closed.emit();
  }

  protected keepEditing(): void {
    this.confirming = false;
  }

  protected discard(): void {
    this.confirming = false;
    this.closed.emit();
  }
}
