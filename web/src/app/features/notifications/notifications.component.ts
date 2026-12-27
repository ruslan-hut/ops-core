import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { InboxNotification, NotificationsStore } from '../../state/notifications.store';
import { TranslationService } from '../../core/i18n/translation.service';
import { notificationChangeText } from '../../shared/notification-text';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';

/**
 * Full inbox page — used when the bell-dropdown's 10 rows aren't
 * enough. Adds a unread/all toggle and a "mark all read" action.
 * Click on a row marks it read and deep-links to /work/board?open=<id>
 * when the row carries a taskId; otherwise stays on the list.
 */
@Component({
  selector: 'op-notifications',
  standalone: true,
  imports: [DatePipe, TranslateModule, CardComponent, ButtonComponent, IconComponent, SegComponent, EyebrowComponent],
  template: `
<div class="notif">
  <header class="notif__head">
    <div>
      <ds-eyebrow domain="overview" scope="personal" />
      <h1 class="ds-h1 notif__title">{{ 'notifications.title' | translate }}</h1>
    </div>
    <div class="notif__actions">
      <ds-seg
        [options]="filterOptions()"
        [value]="filter()"
        (change)="setFilter($event)" />
      @if (store.unread() > 0) {
        <ds-button variant="secondary" size="sm" (click)="markAllRead()">
          <ds-icon ds-button-leading name="done_all" [size]="16" />
          {{ 'notifications.markAllRead' | translate }}
        </ds-button>
      }
    </div>
  </header>

  <ds-card>
    @if (visible().length === 0 && loadState() === 'loading') {
      <p class="notif__empty">{{ 'common.loading' | translate }}</p>
    } @else if (visible().length === 0 && loadState() === 'error') {
      <p class="notif__empty" role="alert">
        <ds-icon name="error" [size]="32" />
        <span>{{ 'common.error' | translate }}</span>
        <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
      </p>
    } @else if (visible().length === 0) {
      <p class="notif__empty">
        <ds-icon name="inbox" [size]="32" />
        <span>{{ filter() === 'unread' ? ('notifications.emptyUnread' | translate) : ('notifications.empty' | translate) }}</span>
      </p>
    } @else {
      <ul class="notif__list">
        @for (n of visible(); track n.id) {
          <li class="notif__li" [class.notif__li--unread]="!n.readAt">
            <button type="button" class="notif__row"
                    (click)="openRow(n)">
              <span class="notif__row-icon" [class]="iconClass(n.kind)">
                <ds-icon [name]="iconName(n.kind)" [size]="16" />
              </span>
              <span class="notif__row-main">
                <span class="notif__row-title">{{ ('notifications.kind.' + n.kind) | translate }}</span>
                @if (n.payload.title) {
                  <span class="notif__row-subj">{{ n.payload.title }}</span>
                }
                @if (n.payload.actorName || n.payload.actorEmail) {
                  <span class="notif__row-actor ds-caption">
                    {{ n.payload.actorName || n.payload.actorEmail }}
                  </span>
                }
                @if (changeText(n); as line) {
                  <span class="notif__row-excerpt" [class.notif__row-excerpt--lines]="n.kind === 'notice'">{{ line }}</span>
                }
                @if (n.payload.objectKey) {
                  <span class="notif__row-actor ds-caption ds-mono">{{ n.payload.objectKey }}</span>
                }
              </span>
              <time class="notif__row-time ds-tabular">{{ n.createdAt | date:'d MMM, HH:mm' }}</time>
            </button>
            @if (!n.readAt) {
              <button type="button" class="notif__mark"
                      (click)="markRead(n)"
                      [attr.aria-label]="'notifications.markRead' | translate"
                      [title]="'notifications.markRead' | translate">
                <ds-icon name="check" [size]="16" />
              </button>
            }
          </li>
        }
      </ul>
    }
  </ds-card>
</div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [`
    .notif { padding: 1.25rem; display: flex; flex-direction: column; gap: 1rem; max-width: 920px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .notif { padding: 2rem; } }

    .notif__head {
      display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between;
      gap: 0.875rem;
    }
    .notif__title { margin: 0.125rem 0 0; }
    .notif__actions { display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; }

    .notif__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 3rem 1rem; color: var(--text-muted); font-size: 0.875rem;
    }
    .notif__list { list-style: none; margin: 0; padding: 0; }

    .notif__li {
      display: flex; align-items: center;
      border-bottom: 1px solid var(--border-subtle);
    }
    .notif__list li:last-child.notif__li { border-bottom: none; }
    .notif__li--unread { background: var(--accent-soft); }
    .notif__li--unread:hover { filter: brightness(0.97); }
    .notif__row {
      display: grid;
      grid-template-columns: auto minmax(0, 1fr) auto;
      gap: 0.75rem;
      flex: 1; min-width: 0;
      padding: 0.75rem 0;
      background: transparent; border: none; cursor: pointer;
      text-align: left;
      align-items: start;
    }
    .notif__row:hover { background: var(--surface-sunken); }
    .notif__mark {
      flex-shrink: 0;
      display: inline-flex; align-items: center; justify-content: center;
      width: 32px; height: 32px;
      margin: 0 0.375rem;
      background: transparent; border: none; cursor: pointer;
      color: var(--text-muted);
      border-radius: var(--radius-sm);
      opacity: 0;
      transition: opacity var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .notif__li:hover .notif__mark { opacity: 1; }
    .notif__mark:hover { color: var(--status-done-fg); background: var(--surface-sunken); }
    /* Touch has no hover — the verb must stay visible. */
    @media (hover: none) { .notif__mark { opacity: 1; } }
    .notif__row-icon {
      width: 32px; height: 32px;
      display: inline-flex; align-items: center; justify-content: center;
      border-radius: 50%;
      background: var(--surface-sunken); color: var(--text-secondary);
    }
    .notif__row-icon--mention { background: var(--accent-soft); color: var(--accent); }
    .notif__row-icon--assigned { background: var(--status-ready-bg); color: var(--status-ready-fg); }
    .notif__row-icon--changed { background: var(--status-review-bg); color: var(--status-review-fg); }
    .notif__row-icon--comment { background: var(--accent-soft); color: var(--accent); }
    .notif__row-icon--deadline_soon { background: var(--status-review-bg); color: var(--status-review-fg); }
    .notif__row-icon--deadline_passed { background: var(--status-blocked-bg); color: var(--status-blocked-fg); }
    .notif__row-icon--snooze_due { background: var(--status-review-bg); color: var(--status-review-fg); }
    .notif__row-icon--payment_request_status { background: var(--domain-budget-soft); color: var(--domain-budget); }
    .notif__row-icon--onec_audit_plan, .notif__row-icon--onec_audit_conclusions { background: var(--domain-process-soft); color: var(--domain-process); }
    .notif__row-icon--notice { background: var(--domain-budget-soft); color: var(--domain-budget); }
    .notif__row-main { display: flex; flex-direction: column; min-width: 0; gap: 0.0625rem; }
    .notif__row-title { font-size: 0.75rem; font-weight: 600; color: var(--text-muted); text-transform: uppercase; letter-spacing: 0.04em; }
    .notif__row-subj { font-size: 0.9375rem; font-weight: 500; color: var(--text-primary); overflow-wrap: anywhere; }
    .notif__row-actor { color: var(--text-muted); }
    .notif__row-excerpt { font-size: 0.8125rem; color: var(--text-secondary); overflow-wrap: anywhere; }
    .notif__row-excerpt--lines { white-space: pre-line; }
    .notif__row-time {
      font-size: 0.6875rem; color: var(--text-muted); flex-shrink: 0;
      white-space: nowrap;
    }
  `]
})
export class NotificationsPageComponent implements OnInit {
  protected readonly store = inject(NotificationsStore);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  protected readonly filter = signal<'all' | 'unread'>('all');

  protected readonly filterOptions = computed<DsSegOption<'all' | 'unread'>[]>(() => {
    this.i18n.lang();
    const unread = this.store.unread();
    return [
      { value: 'all',    label: this.translate.instant('notifications.filter.all') },
      { value: 'unread', label: this.translate.instant('notifications.filter.unread', { count: unread }) },
    ];
  });

  protected readonly visible = computed(() => {
    const all = this.store.rows();
    if (this.filter() === 'unread') return all.filter((n) => !n.readAt);
    return all;
  });

  /** Local, not the store's `loading`: the bell polls the same store, and
   *  its refreshes must not flip this page back to a spinner. */
  protected readonly loadState = signal<'loading' | 'error' | 'ready'>('loading');

  ngOnInit(): void { this.load(); }

  protected load(): void {
    this.loadState.set('loading');
    this.store.load(false, 200).subscribe({
      next: () => this.loadState.set('ready'),
      error: () => this.loadState.set('error'),
    });
  }

  setFilter(f: 'all' | 'unread'): void { this.filter.set(f); }

  markAllRead(): void { this.store.markAllRead().subscribe(); }

  /** Triage verb: clear the row without opening the task. */
  markRead(n: InboxNotification): void { this.store.markRead(n.id).subscribe(); }

  openRow(n: InboxNotification): void {
    this.store.markRead(n.id).subscribe();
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
    }
  }

  /** The "what happened" line, resolved in the reader's language.
   *  See notification-text.ts — the server sends a key, not a sentence. */
  changeText(n: InboxNotification): string {
    return notificationChangeText(n.payload, this.translate);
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
  iconClass(kind: string): string { return 'notif__row-icon--' + kind; }
}
