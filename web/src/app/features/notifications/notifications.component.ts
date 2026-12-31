import { ChangeDetectionStrategy, Component, OnInit, computed, effect, inject, signal, untracked, viewChild } from '@angular/core';
import { Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Observable } from 'rxjs';

import { ownFailure } from '../../core/api-error.interceptor';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslationService } from '../../core/i18n/translation.service';
import { bindQueryParams } from '../../core/list-query';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { CATEGORY_ICONS, NOTIFICATION_CATEGORIES, NotificationCategory, notificationCategory } from '../../shared/notification-category';
import { notificationChangeText } from '../../shared/notification-text';
import { InboxNotification, NotificationsStore } from '../../state/notifications.store';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { TaskPaneHost } from '../work/task-pane';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';

type Section = NotificationCategory | 'all';
type ReadAction = { kind: 'one'; id: string } | { kind: 'bulk'; section: Section; ids?: string[] };
type ReadFilter = 'all' | 'unread';

/** The most rows the server answers with. */
const LIMIT = 200;

/**
 * The inbox: every notification by section — what it is about — with the task
 * it names opened beside the list. Other records (a payment request, a 1C
 * audit object, a link) open on their own page.
 */
@Component({
  selector: 'op-notifications',
  imports: [
    LiveDatePipe, TranslateModule, ButtonComponent, CardComponent, IconComponent, PageComponent, SegComponent, TaskPanelComponent,
  ],
  template: `
<ds-page #frame="dsPage" [heading]="'notifications.title' | translate" [pane]="openTaskId()">
  <ds-seg ngProjectAs="[ds-page-views]" [inline]="true" [options]="filterOptions()" [value]="filter()"
          [ariaLabel]="'notifications.title' | translate" (change)="setFilter($event)" />
  @if (canMark()) {
    <ds-button ngProjectAs="[ds-page-actions]" variant="secondary" size="toolbar" (click)="markAllRead()"
               [ariaLabel]="markLabel() | translate">
      <ds-icon ds-button-leading name="done_all" [size]="18" />
      {{ markLabel() | translate }}
    </ds-button>
  }

  <div class="notif">
    <div class="notif__body">
      <nav class="notif__nav" [attr.aria-label]="'notifications.categories' | translate">
        @for (c of sections(); track c.key) {
          <button type="button" class="notif__cat" [class.notif__cat--on]="c.key === section()"
                  [attr.aria-current]="c.key === section() ? 'true' : null" (click)="setSection(c.key)">
            <ds-icon [name]="c.icon" [size]="18" />
            <span class="notif__cat-name">{{ 'notifications.category.' + c.key | translate }}</span>
            @if (c.unread > 0) {
              <span class="notif__cat-count ds-tabular"
                    [attr.aria-label]="'notifications.filter.unread' | translate: { count: c.unread }">{{ c.unread }}</span>
            }
          </button>
        }
      </nav>

      <div class="notif__main">
        @if (failedRead(); as action) {
          <div class="notif__stale notif__failure" role="alert">
            <span>
              @if (action.kind === 'one') {
                {{ 'notifications.readFailed' | translate }}
              } @else if (action.section === 'all') {
                {{ 'notifications.readAllFailed' | translate }}
              } @else {
                {{ 'notifications.readSectionFailed' | translate: { section: ('notifications.category.' + action.section | translate) } }}
              }
            </span>
            <ds-button variant="secondary" size="sm" (click)="sendRead(action)">{{ 'common.retry' | translate }}</ds-button>
          </div>
        }
        @if (visible().length === 0) {
          <ds-card padding="lg">
            @switch (loadState()) {
              @case ('loading') { <p class="notif__empty">{{ 'common.loading' | translate }}</p> }
              @case ('error') {
                <div class="notif__empty" role="alert">
                  <ds-icon name="error" [size]="32" />
                  <span>{{ 'common.error' | translate }}</span>
                  <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
                </div>
              }
              @default {
                <p class="notif__empty">
                  <ds-icon name="inbox" [size]="32" />
                  <span>{{ emptyKey() | translate }}</span>
                </p>
              }
            }
          </ds-card>
        } @else {
          @if (loadState() === 'error') {
            <div class="notif__stale" role="alert">
              <span>{{ 'common.error' | translate }}</span>
              <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
            </div>
          }
          <ul class="notif__list">
            @for (n of visible(); track n.id) {
              <li class="notif__li" [class.notif__li--unread]="!n.readAt" [class.notif__li--open]="n.id === shownId()"
                  [attr.data-record]="n.id === shownId() ? n.payload.taskId : null">
                <button type="button" class="notif__row" [attr.aria-current]="n.id === shownId() ? 'true' : null"
                        (click)="openRow(n)">
                  <span class="notif__icon" [class]="iconClass(n.kind)">
                    <ds-icon [name]="iconName(n.kind)" [size]="16" />
                  </span>
                  <span class="notif__text">
                    <span class="notif__subj">
                      @if (!n.readAt) {
                        <span class="notif__dot" role="img" [attr.aria-label]="'notifications.unreadMark' | translate"></span>
                      }{{ n.payload.title || ('notifications.kind.' + n.kind | translate) }}
                    </span>
                    <span class="notif__what" [class.notif__what--lines]="n.kind === 'notice'">
                      @if (n.payload.title) {<span class="notif__kind">{{ 'notifications.kind.' + n.kind | translate }}</span>}
                      @if (changeText(n); as line) {<span>{{ line }}</span>}
                      @if (n.payload.objectKey) {<span class="ds-mono notif__key">{{ n.payload.objectKey }}</span>}
                    </span>
                  </span>
                  <span class="notif__actor">{{ n.payload.actorName || n.payload.actorEmail }}</span>
                  <time class="notif__time ds-tabular" [attr.datetime]="n.createdAt">{{ n.createdAt | date: 'd MMM, HH:mm' }}</time>
                </button>
                <span class="notif__verb">
                  @if (!n.readAt) {
                    <button type="button" class="notif__mark" (click)="markRead(n)"
                            [attr.aria-label]="'notifications.markRead' | translate"
                            [title]="'notifications.markRead' | translate">
                      <ds-icon name="check" [size]="18" />
                    </button>
                  }
                </span>
              </li>
            }
          </ul>
        }
        @if (capped()) {
          <p class="ds-hint notif__limit">{{ 'notifications.limit' | translate: { count: limit } }}</p>
        }
      </div>
    </div>
  </div>

  <div ngProjectAs="[ds-page-pane]" class="notif__pane">
    @if (frame.measured()) {
      @for (id of openTaskId() ? [openTaskId()!] : []; track id) {
        <op-task-panel [taskId]="id" [embedded]="true" [docked]="frame.docked()" [siblings]="taskIds()"
                       (close)="panel.close()" (switchTo)="panel.open($event)" />
      }
    }
  </div>
</ds-page>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: [`
    .notif { container: notif / inline-size; min-width: 0; }
    .notif__pane { display: contents; }
    .notif__body { display: flex; flex-direction: column; gap: 0.75rem; min-width: 0; }
    .notif__main { flex: 1 1 0; min-width: 0; }

    /* The sections: a strip over the list, a column beside it where the list
       can spare the room. The page is measured, not the window — a docked
       task narrows it. */
    .notif__nav { display: flex; gap: 0.25rem; overflow-x: auto; scrollbar-width: none; }
    .notif__nav::-webkit-scrollbar { display: none; }
    .notif__cat {
      display: inline-flex; align-items: center; gap: 0.5rem; flex: none;
      min-height: 2.25rem; padding: 0.25rem 0.75rem;
      background: transparent; border: none; border-radius: var(--radius-md); cursor: pointer;
      font-family: var(--font-compact); font-size: 0.875rem; color: var(--text-secondary); white-space: nowrap; text-align: left;
      transition: background var(--motion-fast) var(--motion-ease), color var(--motion-fast) var(--motion-ease);
    }
    .notif__cat:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .notif__cat:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .notif__cat--on, .notif__cat--on:hover { background: var(--accent-soft); color: var(--accent-soft-fg); font-weight: 600; }
    .notif__cat-count { font-size: 0.8125rem; font-weight: 600; }
    @container notif (min-width: 1000px) {
      .notif__body { flex-direction: row; align-items: flex-start; gap: 1.5rem; }
      .notif__nav {
        position: sticky; top: var(--page-head, 0px);
        flex: 0 0 13rem; flex-direction: column; overflow: visible;
      }
      .notif__cat-name { flex: 1 1 auto; }
    }

    .notif__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      margin: 0; padding: 2rem 1rem; color: var(--text-muted); font-size: 0.875rem;
    }
    .notif__stale { display: flex; align-items: center; gap: 0.75rem; margin-bottom: 0.75rem; font-size: 0.875rem; color: var(--text-secondary); }
    .notif__failure {
      padding: 0.75rem; background: var(--status-review-bg); color: var(--status-review-fg);
      border-radius: var(--radius-md); justify-content: space-between;
    }
    .notif__failure ds-button { flex: none; }
    .notif__limit { margin: 0.75rem 0 0; }

    .notif__list {
      list-style: none; margin: 0; padding: 0; overflow: clip;
      background: var(--surface-raised); border-radius: var(--radius-lg); box-shadow: var(--shadow-card);
    }
    .notif__li { display: flex; align-items: center; }
    .notif__li + .notif__li { border-top: 1px solid var(--border-subtle); }
    .notif__li:hover { background: var(--surface-sunken); }
    .notif__li--open, .notif__li--open:hover { background: var(--accent-soft); }

    .notif__row {
      display: grid; align-items: start; gap: 0.125rem 0.75rem;
      grid-template: "icon text text" auto "icon time actor" auto / auto auto minmax(0, 1fr);
      flex: 1; min-width: 0; padding: 0.75rem 0.5rem 0.75rem 0.875rem;
      background: transparent; border: none; cursor: pointer; text-align: left; font: inherit; color: inherit;
    }
    .notif__row:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; border-radius: var(--radius-sm); }
    .notif__icon { grid-area: icon; }
    .notif__text { grid-area: text; display: flex; flex-direction: column; gap: 0.125rem; min-width: 0; }
    .notif__actor { grid-area: actor; min-width: 0; font-size: 0.8125rem; color: var(--text-muted); overflow-wrap: anywhere; }
    .notif__time { grid-area: time; font-size: 0.8125rem; color: var(--text-muted); white-space: nowrap; }
    @container notif (min-width: 640px) {
      .notif__row {
        align-items: center; gap: 0.75rem; padding-block: 0.625rem;
        grid-template: "icon text actor time" auto / auto minmax(0, 1fr) 11rem 6.5rem;
      }
      .notif__time { text-align: right; }
    }

    .notif__subj { font-size: 0.9375rem; color: var(--text-primary); overflow-wrap: anywhere; }
    .notif__li--unread .notif__subj { font-weight: 600; }
    .notif__dot {
      display: inline-block; width: 8px; height: 8px; margin-right: 0.5rem; vertical-align: 0.0625rem;
      border-radius: 50%; background: var(--accent);
    }
    .notif__what { font-size: 0.8125rem; color: var(--text-secondary); overflow-wrap: anywhere; }
    .notif__what > span + span::before { content: '·'; margin: 0 0.375rem; color: var(--text-muted); }
    .notif__kind { color: var(--text-muted); }
    .notif__key { font-size: 0.75rem; }
    /* A batch of notices is a line per event. */
    .notif__what--lines { display: flex; flex-direction: column; white-space: pre-line; }
    .notif__what--lines > span + span::before { content: none; }

    .notif__icon {
      width: 32px; height: 32px;
      display: inline-flex; align-items: center; justify-content: center;
      border-radius: 50%;
      background: var(--surface-sunken); color: var(--text-secondary);
    }
    .notif__icon--mention, .notif__icon--comment { background: var(--accent-soft); color: var(--accent); }
    .notif__icon--assigned { background: var(--status-ready-bg); color: var(--status-ready-fg); }
    .notif__icon--changed, .notif__icon--deadline_soon, .notif__icon--snooze_due { background: var(--status-review-bg); color: var(--status-review-fg); }
    .notif__icon--deadline_passed { background: var(--status-blocked-bg); color: var(--status-blocked-fg); }
    .notif__icon--payment_request_status, .notif__icon--notice { background: var(--domain-budget-soft); color: var(--domain-budget); }
    .notif__icon--onec_audit_plan, .notif__icon--onec_audit_conclusions { background: var(--domain-process-soft); color: var(--domain-process); }

    .notif__verb { flex: none; width: 2.75rem; display: flex; justify-content: center; }
    .notif__mark {
      display: inline-flex; align-items: center; justify-content: center;
      width: 32px; height: 32px;
      background: transparent; border: none; cursor: pointer;
      color: var(--text-muted); border-radius: var(--radius-sm);
      opacity: 0;
      transition: opacity var(--motion-fast) var(--motion-ease), color var(--motion-fast) var(--motion-ease);
    }
    .notif__li:hover .notif__mark, .notif__mark:focus-visible { opacity: 1; }
    .notif__mark:hover { color: var(--status-done-fg); background: var(--surface-raised); }
    .notif__mark:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    /* Touch has no hover — the verb must stay visible. */
    @media (hover: none) { .notif__mark { opacity: 1; } }
  `]
})
export class NotificationsPageComponent implements OnInit, TaskPaneHost {
  protected readonly store = inject(NotificationsStore);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  private readonly taskPanel = viewChild(TaskPanelComponent);
  hasUnsaved(): boolean { return !!this.taskPanel()?.hasUnsaved(); }
  protected readonly panel = taskPanelUrlState();
  protected readonly openTaskId = this.panel.openTaskId;

  protected readonly limit = LIMIT;
  protected readonly filter = signal<ReadFilter>('all');
  protected readonly section = signal<Section>('all');

  /** Local, not the store's `loading`: the bell polls the same store, and
   *  its refreshes must not flip this page back to a spinner. */
  protected readonly loadState = signal<'loading' | 'error' | 'ready'>('loading');

  /** Rows read by opening them. Under "Unread" they stay until the filter or
   *  the section changes: a row that leaves under the pointer looks lost. */
  private readonly kept = signal<ReadonlySet<string>>(new Set());

  /** The row the open task was opened from — a task may have several. */
  private readonly shown = signal<string | null>(null);
  protected readonly shownId = computed(() => (this.openTaskId() ? this.shown() : null));
  private pressed: InboxNotification | null = null;

  private readonly rows = computed(() => this.store.rows().map((n) => ({ n, category: notificationCategory(n) })));

  private readonly inSection = computed(() => {
    const section = this.section();
    return this.rows().filter((r) => section === 'all' || r.category === section).map((r) => r.n);
  });

  protected readonly visible = computed(() => {
    if (this.filter() === 'all') return this.inSection();
    const kept = this.kept();
    return this.inSection().filter((n) => !n.readAt || kept.has(n.id));
  });

  /** "All" and the sections that have rows; the chosen one stays. */
  protected readonly sections = computed(() => {
    const rows = this.rows();
    const list: { key: Section; icon: string; unread: number }[] =
      [{ key: 'all', icon: CATEGORY_ICONS.all, unread: this.store.unread() }];
    for (const key of NOTIFICATION_CATEGORIES) {
      const own = rows.filter((r) => r.category === key);
      if (own.length === 0 && key !== this.section()) continue;
      list.push({ key, icon: CATEGORY_ICONS[key], unread: own.filter((r) => !r.n.readAt).length });
    }
    return list;
  });

  private readonly unread = computed(() => this.sections().find((s) => s.key === this.section())?.unread ?? 0);
  protected readonly canMark = computed(() => this.unread() > 0);
  protected readonly capped = computed(() => this.store.rows().length >= LIMIT);
  protected readonly markLabel = computed(() =>
    (this.section() === 'all' ? 'notifications.markAllRead' : 'notifications.markCategoryRead'));
  protected readonly emptyKey = computed(() => {
    const unread = this.filter() === 'unread';
    if (this.section() === 'all') return unread ? 'notifications.emptyUnread' : 'notifications.empty';
    return unread ? 'notifications.emptyCategoryUnread' : 'notifications.emptyCategory';
  });

  protected readonly filterOptions = computed<DsSegOption<ReadFilter>[]>(() => {
    this.i18n.lang();
    return [
      { value: 'all', label: this.translate.instant('notifications.filter.all') },
      { value: 'unread', label: this.translate.instant('notifications.filter.unread', { count: this.unread() }) },
    ];
  });

  /** The tasks of the list, in its order: what previous / next walk. */
  protected readonly taskIds = computed(() =>
    [...new Set(this.visible().map((n) => n.payload?.taskId).filter((id): id is string => !!id))]);

  constructor() {
    bindQueryParams([
      { key: 'section', get: () => this.section(), set: (v) => this.section.set(this.asSection(v)) },
      { key: 'unread', get: () => (this.filter() === 'unread' ? '1' : ''), set: (v) => this.filter.set(v ? 'unread' : 'all') },
    ]);
    // Follows the address, not the press: a refused question leaves the task
    // that was open, and its row, as they were.
    effect(() => {
      const id = this.openTaskId();
      this.loadState();
      untracked(() => {
        const pressed = this.pressed;
        this.pressed = null;
        if (!id) return this.shown.set(null);
        if (pressed?.payload.taskId === id) return this.show(pressed);
        const own = this.visible().filter((n) => n.payload?.taskId === id);
        // The list was read again: the row stays the one it was.
        if (!own.some((n) => n.id === this.shown())) this.show(own[0]);
      });
    });
  }

  ngOnInit(): void { this.load(); }

  protected load(): void {
    this.loadState.set('loading');
    this.store.load(false, LIMIT).subscribe({
      next: () => this.loadState.set('ready'),
      error: () => this.loadState.set('error'),
    });
  }

  protected setFilter(f: ReadFilter): void {
    this.kept.set(new Set());
    this.filter.set(f);
  }

  protected setSection(s: Section): void {
    this.kept.set(new Set());
    this.section.set(s);
  }

  private asSection(v: string): Section {
    return NOTIFICATION_CATEGORIES.find((c) => c === v) ?? 'all';
  }

  protected readonly failedRead = signal<ReadAction | null>(null);

  protected markAllRead(): void {
    const section = this.section();
    // Only the global action includes unread items outside the loaded history.
    const ids = section === 'all' ? undefined : this.inSection().filter((n) => !n.readAt).map((n) => n.id);
    if (ids && !ids.length) return;
    this.sendRead({ kind: 'bulk', section, ids });
  }

  protected markRead(n: InboxNotification): void {
    this.sendRead({ kind: 'one', id: n.id });
  }

  protected sendRead(action: ReadAction): void {
    // Capture the original selection: changing the filter must never retarget a retry.
    const failed = this.failedRead();
    if (failed && this.retries(action, failed)) this.failedRead.set(null);
    const request: Observable<unknown> = action.kind === 'one'
      ? this.store.markRead(action.id, ownFailure())
      : this.store.markAllRead(action.ids, ownFailure());
    request.subscribe({ error: () => this.failedRead.set(action) });
  }

  private retries(action: ReadAction, failed: ReadAction): boolean {
    if (action.kind === 'one') return failed.kind === 'one' && failed.id === action.id;
    if (!action.ids) return true;
    return failed.kind === 'one' ? action.ids.includes(failed.id) : failed.section === action.section;
  }

  private show(n: InboxNotification | undefined): void {
    this.shown.set(n?.id ?? null);
    if (n) this.see(n);
  }

  private see(n: InboxNotification): void {
    if (n.readAt) return;
    this.kept.update((cur) => new Set(cur).add(n.id));
    this.markRead(n);
  }

  protected openRow(n: InboxNotification): void {
    const p = n.payload;
    if (p?.taskId && !p.link && !p.paymentRequestDraftId && !p.paymentRequestRef && !p.auditObjectId) {
      if (this.openTaskId() === p.taskId) return this.show(n);
      this.pressed = n;
      return this.panel.open(p.taskId);
    }
    this.see(n);
    if (p?.link) {
      window.open(p.link, '_blank', 'noopener');
    } else if (p?.paymentRequestDraftId) {
      void this.router.navigate(['/payment-requests/drafts', p.paymentRequestDraftId]);
    } else if (p?.paymentRequestRef) {
      void this.router.navigate(['/payment-requests', p.paymentRequestRef]);
    } else if (p?.auditObjectId) {
      void this.router.navigate(['/onec-audit', p.auditObjectId]);
    }
  }

  /** The "what happened" line, resolved in the reader's language.
   *  See notification-text.ts — the server sends a key, not a sentence. */
  protected changeText(n: InboxNotification): string {
    this.i18n.lang();
    return notificationChangeText(n.payload, this.translate);
  }

  protected iconName(kind: string): string {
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
  protected iconClass(kind: string): string { return 'notif__icon--' + kind; }
}
