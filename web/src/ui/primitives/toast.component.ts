import { Component, ViewEncapsulation, inject } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';
import { ToastService } from './toast.service';
import { ButtonComponent } from './button.component';
import { IconComponent } from './icon.component';

/**
 * Mount this once in the app shell — it renders all queued toasts.
 *   <ds-toast-host />
 */
@Component({
  selector: 'ds-toast-host',
  standalone: true,
  imports: [ButtonComponent, IconComponent],
  encapsulation: ViewEncapsulation.None,
  template: `
    <div class="ds-toast-host" role="region" aria-live="polite"
         (mouseenter)="toasts.hold('hover', true)"
         (mouseleave)="toasts.hold('hover', false)"
         (focusin)="toasts.hold('focus', true)"
         (focusout)="onFocusOut($event)">
      @for (t of toasts.toasts(); track t.id) {
        <!-- Errors interrupt (role=alert); everything else waits its turn
             in the polite region. -->
        <div class="ds-toast" [class]="'ds-toast--' + t.variant"
             [attr.role]="t.variant === 'danger' ? 'alert' : null">
          <ds-icon [name]="iconFor(t.variant)" [size]="20" />
          <div class="ds-toast__msg ds-body-sm">{{ t.message }}</div>
          @if (t.actionLabel) {
            <ds-button
              variant="link"
              size="sm"
              (click)="t.onAction?.(); toasts.dismiss(t.id)"
            >{{ t.actionLabel }}</ds-button>
          }
          <button type="button" class="ds-toast__close" (click)="toasts.dismiss(t.id)"
                  [attr.aria-label]="closeLabel()">
            <ds-icon name="close" [size]="16" />
          </button>
        </div>
      }
    </div>
  `,
  styles: [`
    /* Top centre, in the band above the page header: the page action sits top
       right and the quick-create FAB bottom right, and a toast pinned to either
       corner covered them. The host is mounted outside the shell, so the timer
       pill that shares this band is detected with :has(). */
    .ds-toast-host {
      position: fixed;
      top: calc(0.5rem + env(safe-area-inset-top, 0px));
      left: 50%;
      transform: translateX(-50%);
      z-index: var(--z-toast);
      display: flex;
      flex-direction: column;
      gap: 0.5rem;
      /* R5: never wider than the viewport it is pinned to. */
      width: min(380px, calc(100vw - 1.5rem));
    }
    :root:has(.shell--timer) .ds-toast-host {
      top: calc(3.5rem + env(safe-area-inset-top, 0px));
    }
    /* Mobile: below the fixed top bar (48px) that carries search and the bell,
       and below the timer pill docked under it while a clock runs. */
    @media (max-width: 767.98px) {
      .ds-toast-host {
        top: calc(48px + 0.5rem + env(safe-area-inset-top, 0px));
        left: calc(0.75rem + env(safe-area-inset-left, 0px));
        right: calc(0.75rem + env(safe-area-inset-right, 0px));
        transform: none;
        width: auto;
      }
      :root:has(.shell--timer) .ds-toast-host {
        top: calc(48px + 3.25rem + 0.5rem + env(safe-area-inset-top, 0px));
      }
    }
    .ds-toast {
      display: flex;
      align-items: center;
      flex-wrap: wrap;
      gap: 0.5rem;
      padding: 0.625rem 0.75rem;
      background: var(--surface-overlay);
      color: var(--text-primary);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-3);
      animation: ds-toast-in var(--motion-base) var(--motion-ease);
    }
    .ds-toast__msg { flex: 1; min-width: 0; }
    .ds-toast__close {
      background: transparent;
      border: none;
      color: var(--text-muted);
      cursor: pointer;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      padding: 0.125rem;
      border-radius: var(--radius-sm);
    }
    .ds-toast__close:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .ds-toast--success { border-left: 3px solid var(--status-done-fg); }
    .ds-toast--danger  { border-left: 3px solid var(--status-blocked-fg); }
    .ds-toast--warning { border-left: 3px solid var(--status-review-fg); }
    .ds-toast--info    { border-left: 3px solid var(--accent); }

    @keyframes ds-toast-in {
      from { opacity: 0; transform: translateY(-8px); }
      to   { opacity: 1; transform: translateY(0); }
    }
  `]
})
export class ToastHostComponent {
  protected readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);

  protected closeLabel(): string { return this.translate.instant('common.close'); }

  /** Focus moving between two toasts is not focus leaving the stack. */
  protected onFocusOut(e: FocusEvent): void {
    const host = e.currentTarget as HTMLElement;
    if (e.relatedTarget instanceof Node && host.contains(e.relatedTarget)) return;
    this.toasts.hold('focus', false);
  }

  protected iconFor(v: string): string {
    switch (v) {
      case 'success': return 'check_circle';
      case 'danger':  return 'error';
      case 'warning': return 'warning';
      default:        return 'info';
    }
  }
}
