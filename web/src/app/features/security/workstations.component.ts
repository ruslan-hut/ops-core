import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';
import { matchesQuery } from '../../../ui/search';
import { bindQueryParams } from '../../core/list-query';
import { TRIGGERS, WorkstationStatus, WorkstationsCheck, WorkstationsStore } from '../../state/workstations.store';
import { flagText, sortStatuses } from './workstation-view';

/**
 * The security section (/security): the office PCs the cleanup script
 * reports from, the last run of each trigger, errors over 30 days and what
 * each PC is missing. The flags are the server's, computed on every read;
 * the daily check sends the same as one notice.
 */
@Component({
  selector: 'op-workstations',
  imports: [
    DatePipe, RouterLink, TranslateModule,
    ButtonComponent, CardComponent, ChipComponent, IconComponent, PageComponent, SearchBoxComponent, ToolbarComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'security.title' | translate">
      <ds-button ngProjectAs="[ds-page-actions]" variant="secondary" size="toolbar" (click)="load()" [loading]="loading()"
                 [ariaLabel]="'security.refresh' | translate">
        <ds-icon ds-button-leading name="refresh" [size]="18" />
        <span class="ds-label-wide">{{ 'security.refresh' | translate }}</span>
      </ds-button>

      <ds-toolbar>
        <ds-search-box size="toolbar" [value]="q()" (valueChange)="q.set($event)"
                       [placeholder]="'security.search' | translate" />
      </ds-toolbar>

      @if (check(); as c) {
        <p class="ws__check ds-hide-phone">
          <ds-icon name="event_repeat" [size]="16" />
          {{ 'security.check.rule' | translate: { n: c.silentWorkdays } }}
          @if (c.lastRunAt) {
            {{ 'security.check.last' | translate: { at: (c.lastRunAt | date: 'dd.MM HH:mm'), n: c.findings ?? 0 } }}
          } @else {
            {{ 'security.check.never' | translate }}
          }
        </p>
      }

      @if (loading() && all().length === 0) {
        <p class="ws__state" role="status">{{ 'common.loading' | translate }}</p>
      } @else if (failed()) {
        <ds-card padding="lg">
          <div class="ws__state">
            <ds-icon name="cloud_off" [size]="32" />
            <span role="alert">{{ 'security.loadFailed' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        </ds-card>
      } @else if (rows().length === 0) {
        <ds-card padding="lg">
          <div class="ws__state">
            <ds-icon name="computer" [size]="32" />
            <span>{{ (q() ? 'security.emptyFiltered' : 'security.empty') | translate }}</span>
          </div>
        </ds-card>
      } @else {
        <div class="ds-table-wrap ds-table-wrap--fit ws__desktop">
          <table class="ds-table ws__table">
            <thead>
              <tr>
                <th>{{ 'security.col.computer' | translate }}</th>
                <th class="ds-table__p2">{{ 'security.col.mode' | translate }}</th>
                @for (t of triggers; track t) {
                  <th [class.ds-table__p2]="t !== 'Scheduled'">{{ ('security.trigger.' + t) | translate }}</th>
                }
                <th class="ds-table__num">{{ 'security.col.errors30d' | translate }}</th>
                <th>{{ 'security.col.flags' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (w of rows(); track w.computer) {
                <tr>
                  <td>
                    <a class="ws__link" [routerLink]="['/security/workstations', w.computer]" [queryParams]="q() ? { q: q() } : null">{{ w.computer }}</a>
                    @if (!w.active) { <ds-chip variant="neutral">{{ 'security.retired' | translate }}</ds-chip> }
                    @if (w.note) { <div class="ws__sub">{{ w.note }}</div> }
                  </td>
                  <td class="ws__sub ds-table__p2">
                    @if (w.lastRun; as r) {
                      <span [class.ws__warn]="w.active && r.mode !== w.expectedMode">{{ r.mode }}</span>
                    } @else { — }
                    <div>{{ 'security.expected' | translate: { mode: w.expectedMode } }}</div>
                  </td>
                  @for (t of triggers; track t) {
                    <td class="ws__sub ds-tabular" [class.ds-table__p2]="t !== 'Scheduled'">
                      @if (w.lastByTrigger[t]; as r) {
                        {{ r.startedAt | date: 'dd.MM HH:mm' }}
                        @if (r.errors > 0) { <span class="ws__warn">· {{ r.errors }}</span> }
                      } @else { — }
                    </td>
                  }
                  <td class="ds-table__num" [class.ws__warn]="w.errors30d > 0">{{ w.errors30d }}</td>
                  <td>
                    <span class="ws__flags">
                      @for (f of w.flags; track f.code) {
                        <ds-chip variant="status" token="blocked">{{ flagLabel(f).key | translate: flagLabel(f).params }}</ds-chip>
                      } @empty {
                        @if (w.active) { <ds-chip variant="status" token="done">{{ 'security.ok' | translate }}</ds-chip> }
                      }
                    </span>
                  </td>
                </tr>
              }
            </tbody>
          </table>
        </div>

        <ul class="ws__mobile">
          @for (w of rows(); track w.computer) {
            <li>
              <a class="ws__card" [routerLink]="['/security/workstations', w.computer]" [queryParams]="q() ? { q: q() } : null">
                <span class="ws__card-head">
                  <span class="ws__card-title">{{ w.computer }}</span>
                  @if (!w.active) {
                    <ds-chip variant="neutral">{{ 'security.retired' | translate }}</ds-chip>
                  } @else if (w.flags.length === 0) {
                    <ds-chip variant="status" token="done">{{ 'security.ok' | translate }}</ds-chip>
                  }
                </span>
                @if (w.note) { <span class="ws__sub">{{ w.note }}</span> }
                <dl class="ws__dl">
                  <dt>{{ 'security.trigger.Scheduled' | translate }}</dt>
                  <dd class="ds-tabular">{{ (w.lastByTrigger['Scheduled']?.startedAt | date: 'dd.MM HH:mm') || '—' }}</dd>
                  <dt>{{ 'security.col.errors30d' | translate }}</dt>
                  <dd class="ds-tabular">{{ w.errors30d }}</dd>
                </dl>
                @if (w.flags.length > 0) {
                  <span class="ws__flags">
                    @for (f of w.flags; track f.code) {
                      <ds-chip variant="status" token="blocked">{{ flagLabel(f).key | translate: flagLabel(f).params }}</ds-chip>
                    }
                  </span>
                }
              </a>
            </li>
          }
        </ul>
      }
    </ds-page>
  `,
  styles: [`
    .ws__check { display: flex; align-items: center; flex-wrap: wrap; gap: 0.375rem; margin: 0; font-size: 0.8125rem; color: var(--text-secondary); }
    .ws__state {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 1.5rem 0; text-align: center; color: var(--text-secondary);
    }
    .ws__link { color: var(--accent-soft-fg); font-weight: 600; text-decoration: none; margin-right: 0.375rem; }
    .ws__link:hover { text-decoration: underline; }
    .ws__link:focus-visible, .ws__card:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .ws__sub { font-size: 0.8125rem; color: var(--text-secondary); }
    .ws__warn { color: var(--status-blocked-fg); font-weight: 600; }
    .ws__table td { vertical-align: top; }
    .ws__flags { display: flex; flex-wrap: wrap; gap: 0.25rem; }
    .ws__desktop { display: none; }
    .ws__mobile { display: flex; flex-direction: column; gap: 0.625rem; list-style: none; margin: 0; padding: 0; }
    .ws__card {
      display: flex; flex-direction: column; gap: 0.5rem; padding: 0.875rem 1rem; font-size: 0.875rem;
      color: var(--text-primary); text-decoration: none; overflow-wrap: anywhere;
      background: var(--surface-raised); border-radius: var(--radius-md); box-shadow: var(--shadow-card);
    }
    .ws__card-head { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; }
    .ws__card-title { font-weight: 500; color: var(--accent); }
    .ws__dl { display: grid; grid-template-columns: auto 1fr; gap: 0.25rem 0.75rem; margin: 0; }
    .ws__dl dt { color: var(--text-secondary); }
    .ws__dl dd { margin: 0; }
    @media (min-width: 768px) {
      .ws__desktop { display: block; }
      .ws__mobile { display: none; }
    }
  `],
})
export class WorkstationsComponent implements OnInit {
  private readonly store = inject(WorkstationsStore);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly triggers = TRIGGERS;
  protected readonly q = signal('');
  protected readonly all = signal<WorkstationStatus[]>([]);
  protected readonly check = signal<WorkstationsCheck | null>(null);
  protected readonly loading = signal(false);
  protected readonly failed = signal(false);

  protected readonly rows = computed(() => {
    const q = this.q();
    return sortStatuses(this.all()).filter((w) => !q || matchesQuery(q, w.computer, w.note ?? ''));
  });

  protected readonly flagLabel = flagText;

  constructor() {
    bindQueryParams([{ key: 'q', get: () => this.q(), set: (v) => this.q.set(v) }]);
  }

  ngOnInit(): void { this.load(); }

  load(): void {
    if (this.loading()) return;
    this.loading.set(true);
    this.failed.set(false);
    this.store.list().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => {
        this.all.set(r.workstations);
        this.check.set(r.check);
        this.loading.set(false);
      },
      error: () => {
        this.check.set(null);
        this.all.set([]);
        this.loading.set(false);
        this.failed.set(true);
      },
    });
  }
}
