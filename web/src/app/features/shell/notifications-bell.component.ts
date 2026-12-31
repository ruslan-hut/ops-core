import { ChangeDetectionStrategy, Component, ElementRef, OnInit, computed, inject, signal, viewChild } from '@angular/core';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { InboxNotification, NotificationsStore } from '../../state/notifications.store';
import { notificationChangeText } from '../../shared/notification-text';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { dialogOpen } from '../../../ui/overlay';

/**
 * Bell-icon with unread badge + dropdown of the last 10 rows. Sits in
 * the shell header. Driven by NotificationsStore (HTTP cold-load on
 * init + realtime push via RealtimeService dispatch).
 *
 * Click on a row marks it read and (when there's a taskId) deep-links
 * to the kanban with the task panel pre-opened. Outside-click via
 * (document:click) and Esc close the dropdown.
 */
@Component({
  selector: 'op-notifications-bell',
  standalone: true,
  imports: [LiveDatePipe, RouterLink, TranslateModule, IconComponent, ButtonComponent],
  template: `
<div class="nb">
  <button #trigger type="button" class="nb__trigger"
          (click)="toggleOpen($event)"
          [attr.aria-label]="unread() > 0
            ? ('notifications.bellUnread' | translate: { count: badgeText() })
            : ('notifications.bell' | translate)"
          [attr.aria-description]="unread() > 9 ? ('notifications.filter.unread' | translate: { count: unread() }) : null"
          [attr.aria-expanded]="open()"
          aria-controls="nb-panel">
    <ds-icon name="notifications" [size]="20" />
    @if (unread() > 0) {
      <span class="nb__badge ds-tabular">{{ badgeText() }}</span>
    }
  </button>
  @if (open()) {
    <div id="nb-panel" class="nb__panel" role="region"
         [attr.aria-label]="'notifications.title' | translate"
         (click)="$event.stopPropagation()">
      <header class="nb__head">
        <span class="ds-caption">{{ 'notifications.title' | translate }}</span>
        @if (unread() > 0) {
          <ds-button variant="link" size="sm" (click)="markAllRead()">
            {{ 'notifications.markAllRead' | translate }}
          </ds-button>
        }
      </header>
      @if (recent().length === 0) {
        <p class="nb__empty">
          <ds-icon name="inbox" [size]="28" />
          <span>{{ 'notifications.empty' | translate }}</span>
        </p>
      } @else {
        <ul class="nb__list">
          @for (n of recent(); track n.id) {
            <li>
              <button type="button" class="nb__row"
                      [class.nb__row--unread]="!n.readAt"
                      (click)="openRow(n)">
                <span class="nb__row-icon" [class]="iconClass(n.kind)">
                  <ds-icon [name]="iconName(n.kind)" [size]="14" />
                </span>
                <span class="nb__row-main">
                  <span class="nb__row-title">{{ kindLabel(n.kind) | translate }}</span>
                  @if (n.payload.title) {
                    <span class="nb__row-subj">{{ n.payload.title }}</span>
                  }
                  @if (changeText(n); as line) {
                    <span class="nb__row-excerpt">{{ line }}</span>
                  }
                </span>
                <time class="nb__row-time">{{ n.createdAt | date:'d MMM, HH:mm' }}</time>
              </button>
            </li>
          }
        </ul>
        <footer class="nb__foot">
          <a routerLink="/notifications" (click)="open.set(false)">
            {{ 'notifications.viewAll' | translate }}
          </a>
        </footer>
      }
    </div>
  }
</div>
  `,
  styles: [`
    .nb { position: relative; }
    .nb__trigger {
      position: relative;
      width: 36px; height: 36px;
      display: inline-flex; align-items: center; justify-content: center;
      background: transparent; border: none; cursor: pointer;
      color: var(--text-secondary); border-radius: var(--radius-md);
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .nb__trigger:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .nb__badge {
      position: absolute; top: 2px; right: 2px;
      min-width: 16px; height: 16px;
      padding: 0 0.25rem;
      display: inline-flex; align-items: center; justify-content: center;
      background: var(--status-blocked-fg);
      color: var(--surface-canvas);
      border-radius: 999px;
      font-size: 0.625rem; font-weight: 600;
      line-height: 1;
    }
    .nb__panel {
      position: absolute;
      /* Bell lives in the left sidebar's brand row; anchoring the
         panel to the bell's left edge so it grows RIGHT into the
         main content area. The previous right:0 anchored the panel
         off-screen on narrow viewports because the bell sits ~210px
         from the screen edge but the panel is 360px wide.  */
      top: calc(100% + 6px); left: 0;
      width: 360px; max-width: calc(100vw - 1rem);
      background: var(--surface-raised);
      border: 1px solid var(--border-default);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-3);
      z-index: var(--z-dropdown);
      display: flex; flex-direction: column;
      max-height: 480px;
      overflow: hidden;
    }
    /* Mobile: the bell sits at the right end of the top bar, so a panel
       anchored to its left edge ran 360px off-screen. Pin it under the bar
       instead, gutter to gutter, and stop it short of the bottom nav.
       --timer-clearance is set by the shell while the stopwatch pill is
       docked under the bar. */
    @media (max-width: 767.98px) {
      .nb__panel {
        position: fixed;
        top: calc(48px + env(safe-area-inset-top, 0px) + var(--timer-clearance, 0px) + 0.25rem);
        left: calc(0.5rem + env(safe-area-inset-left, 0px));
        right: calc(0.5rem + env(safe-area-inset-right, 0px));
        width: auto;
        max-width: none;
        max-height: calc(100dvh - 48px - 56px - env(safe-area-inset-top, 0px)
                         - env(safe-area-inset-bottom, 0px) - var(--timer-clearance, 0px) - 1rem);
      }
    }
    .nb__head {
      display: flex; align-items: center; justify-content: space-between;
      padding: 0.625rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .nb__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 1.5rem 1rem;
      color: var(--text-muted); font-size: 0.8125rem;
    }
    .nb__list { list-style: none; margin: 0; padding: 0.25rem; overflow-y: auto; }
    .nb__row {
      display: grid;
      grid-template-columns: auto 1fr auto;
      gap: 0.5rem;
      width: 100%;
      padding: 0.5rem 0.625rem;
      background: transparent; border: none; cursor: pointer;
      text-align: left;
      border-radius: var(--radius-sm);
      align-items: start;
    }
    .nb__row:hover { background: var(--surface-sunken); }
    .nb__row--unread { background: var(--accent-soft); }
    .nb__row--unread:hover { background: var(--accent-soft); filter: brightness(0.97); }
    .nb__row-icon {
      width: 24px; height: 24px;
      display: inline-flex; align-items: center; justify-content: center;
      border-radius: 50%;
      background: var(--surface-sunken);
      color: var(--text-secondary);
    }
    .nb__row-icon--mention { background: var(--accent-soft); color: var(--accent); }
    .nb__row-icon--assigned { background: var(--status-ready-bg); color: var(--status-ready-fg); }
    .nb__row-icon--changed { background: var(--status-review-bg); color: var(--status-review-fg); }
    .nb__row-icon--comment { background: var(--accent-soft); color: var(--accent); }
    .nb__row-icon--deadline_soon { background: var(--status-review-bg); color: var(--status-review-fg); }
    .nb__row-icon--deadline_passed { background: var(--status-blocked-bg); color: var(--status-blocked-fg); }
    .nb__row-icon--snooze_due { background: var(--status-review-bg); color: var(--status-review-fg); }
    .nb__row-icon--payment_request_status { background: var(--domain-budget-soft); color: var(--domain-budget); }
    .nb__row-icon--onec_audit_plan, .nb__row-icon--onec_audit_conclusions { background: var(--domain-process-soft); color: var(--domain-process); }
    .nb__row-icon--notice { background: var(--domain-budget-soft); color: var(--domain-budget); }
    .nb__row-main { display: flex; flex-direction: column; min-width: 0; gap: 0.0625rem; }
    .nb__row-title { font-size: 0.75rem; font-weight: 600; color: var(--text-primary); }
    .nb__row-subj { font-size: 0.8125rem; color: var(--text-primary);
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .nb__row-excerpt { font-size: 0.6875rem; color: var(--text-muted);
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .nb__row-time {
      font-size: 0.625rem; color: var(--text-muted);
      flex-shrink: 0;
    }
    .nb__foot {
      padding: 0.5rem 0.875rem;
      border-top: 1px solid var(--border-subtle);
      text-align: center;
    }
    .nb__foot a {
      color: var(--accent);
      font-size: 0.75rem;
      text-decoration: none;
    }
    .nb__foot a:hover { text-decoration: underline; }
  `],
  host: {
    '(document:click)': 'onOutsideClick($event)',
    '(document:keydown.escape)': 'onEsc()',
  },
  changeDetection: ChangeDetectionStrategy.OnPush
})
export class NotificationsBellComponent implements OnInit {
  private readonly store = inject(NotificationsStore);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);

  readonly open = signal(false);

  private readonly trigger = viewChild<ElementRef<HTMLButtonElement>>('trigger');

  readonly unread = computed(() => this.store.unread());
  readonly recent = computed(() => this.store.recent());

  /** Pretty badge text — caps at "9+" so the dot doesn't blow up.
   *  At zero the badge is hidden via *@if (unread() > 0)* in the
   *  template; this just handles the visible range. */
  readonly badgeText = computed(() => {
    const n = this.unread();
    return n > 9 ? '9+' : String(n);
  });

  ngOnInit(): void {
    // Cold-load on first mount so the badge is correct without
    // waiting for a realtime push. Silent on error — the bell stays
    // empty rather than showing a toast that the user can't act on.
    this.store.load(false, 50).subscribe({ error: () => {/* silent */} });
  }

  toggleOpen(ev: MouseEvent): void {
    ev.stopPropagation();
    this.open.update((v) => !v);
  }

  onOutsideClick(_ev: Event): void {
    if (this.open()) this.open.set(false);
  }

  /** Esc closes the panel and hands focus back to the bell — unless a
   *  dialog is up, which owns that key. */
  onEsc(): void {
    if (!this.open() || dialogOpen()) return;
    this.open.set(false);
    this.trigger()?.nativeElement.focus();
  }

  markAllRead(): void {
    this.store.markAllRead().subscribe();
  }

  openRow(n: InboxNotification): void {
    this.store.markRead(n.id).subscribe();
    this.open.set(false);
    if (n.payload?.link) {
      window.open(n.payload.link, '_blank', 'noopener');
    } else if (n.payload?.paymentRequestDraftId) {
      this.router.navigate(['/payment-requests/drafts', n.payload.paymentRequestDraftId]);
    } else if (n.payload?.paymentRequestRef) {
      this.router.navigate(['/payment-requests', n.payload.paymentRequestRef]);
    } else if (n.payload?.auditObjectId) {
      this.router.navigate(['/onec-audit', n.payload.auditObjectId]);
    } else if (n.payload?.taskId) {
      this.router.navigate(['/work', 'board'], { queryParams: { open: n.payload.taskId } });
    } else {
      this.router.navigate(['/notifications']);
    }
  }

  /** The "what happened" line, resolved in the reader's language.
   *  See notification-text.ts — the server sends a key, not a sentence. */
  changeText(n: InboxNotification): string {
    return notificationChangeText(n.payload, this.translate);
  }

  /** Maps notification kind → i18n label. */
  kindLabel(kind: string): string {
    return 'notifications.kind.' + kind;
  }

  iconName(kind: string): string {
    switch (kind) {
      case 'mention': return 'alternate_email';
      case 'assigned': return 'assignment_ind';
      case 'changed': return 'edit_note';
      case 'comment': return 'chat_bubble';
      case 'deadline_soon': return 'schedule';
      case 'deadline_passed': return 'event_busy';
      case 'payment_request_status': return 'request_quote';
      case 'snooze_due': return 'alarm_on';
      case 'onec_audit_plan': return 'checklist';
      case 'onec_audit_conclusions': return 'fact_check';
      case 'notice': return 'inventory_2';
      default: return 'notifications';
    }
  }

  iconClass(kind: string): string {
    return 'nb__row-icon--' + kind;
  }
}
