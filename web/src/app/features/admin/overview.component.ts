import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Observable, catchError, forkJoin, of } from 'rxjs';

import { AdminStore } from '../../state/admin.store';
import { AiStore } from '../../state/ai.store';
import { IntegrationsStore } from '../../state/integrations.store';
import { UsersStore } from '../../state/users.store';
import { TranslationService } from '../../core/i18n/translation.service';
import { ButtonComponent, EyebrowComponent, IconComponent, SectionComponent, StatusDotComponent } from '../../../ui';
import { AttentionItem, Fact, OverviewInput, buildOverview } from './overview';

/** The log read's cap — what `buildOverview` needs to know a full read. */
const LOG_CAP = 200;

/**
 * Administration overview: the state of every part of the installation on one
 * screen, and what needs a look. Read-only by design — every tile leads to
 * the page where the thing is changed — which is also why it is the page a
 * phone opens on.
 */
@Component({
  selector: 'op-admin-overview',
  imports: [DatePipe, RouterLink, TranslateModule, ButtonComponent, EyebrowComponent, IconComponent, SectionComponent, StatusDotComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ov">
      <header class="ov__head">
        <div>
          <ds-eyebrow class="ds-hide-phone" domain="admin" scope="org" />
          <h1 class="ds-h1 ov__title">{{ 'adminOverview.title' | translate }}</h1>
        </div>
        <div class="ov__refresh">
          @if (loadedAt(); as at) {
            <span class="ov__at ds-tabular ds-hide-phone">{{ 'adminOverview.loadedAt' | translate: { at: (at | date: 'HH:mm:ss') } }}</span>
          }
          <ds-button variant="secondary" size="sm" (click)="load()" [loading]="loading()" [disabled]="loading()">
            <ds-icon ds-button-leading name="refresh" [size]="18" />
            <span class="ds-label-wide">{{ 'adminOverview.refresh' | translate }}</span>
          </ds-button>
        </div>
      </header>

      @if (overview(); as o) {
        <div class="ov__grid">
          @for (t of o.tiles; track t.key) {
            <a class="ov__tile" [routerLink]="t.link" [attr.data-state]="t.state">
              <div class="ov__tile-head">
                <ds-status-dot [state]="t.state" />
                <span class="ov__tile-label">{{ 'adminOverview.tiles.' + t.key | translate }}</span>
                <span class="ov__tile-state">{{ 'adminOverview.state.' + t.state | translate }}</span>
              </div>
              <div class="ov__metric ds-tabular" [class.ov__metric--text]="isText(t.metric)">{{ t.metric ?? '—' }}</div>
              <div class="ov__metric-label">{{ 'adminOverview.metric.' + t.key | translate }}</div>
              @if (t.facts.length) {
                <ul class="ov__facts">
                  @for (f of t.facts; track f.key) {
                    <li [class.ov__fact--mono]="f.key === 'logLastError'">{{ fact(f) }}</li>
                  }
                </ul>
              }
            </a>
          }
        </div>

        <ds-section [heading]="'adminOverview.attention.title' | translate: { n: o.attention.length }">
          @if (o.attention.length === 0) {
            <div class="ov__calm">
              <ds-icon name="check_circle" [size]="20" />
              <span>{{ 'adminOverview.attention.none' | translate }}</span>
            </div>
          } @else {
            <ul class="ov__list">
              @for (a of o.attention; track $index) {
                <li>
                  <a class="ov__row" [routerLink]="a.link">
                    <ds-status-dot [state]="a.state" [label]="'adminOverview.state.' + a.state | translate" />
                    <span class="ov__row-text">{{ attention(a) }}</span>
                    <span class="ov__row-tile ds-hide-phone">{{ 'adminOverview.tiles.' + a.tile | translate }}</span>
                    <ds-icon class="ov__row-go" name="chevron_right" [size]="18" />
                  </a>
                </li>
              }
            </ul>
          }
        </ds-section>
      } @else if (loading()) {
        <div class="ov__empty">{{ 'common.loading' | translate }}</div>
      }
    </div>
  `,
  styles: [`
    .ov { padding: 1.25rem; display: flex; flex-direction: column; gap: 1.5rem; max-width: 1280px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .ov { padding: 2rem; } }
    .ov__head { display: flex; align-items: center; justify-content: space-between; gap: 1rem; }
    @media (min-width: 768px) { .ov__head { align-items: flex-end; } }
    .ov__title { margin: 0.125rem 0 0; }
    .ov__refresh { display: flex; align-items: center; gap: 0.75rem; }
    .ov__at { color: var(--text-muted); font-size: 0.75rem; }

    .ov__grid { display: grid; grid-template-columns: 1fr; gap: 0.75rem; }
    @media (min-width: 768px) { .ov__grid { grid-template-columns: repeat(2, 1fr); } }
    @media (min-width: 1024px) { .ov__grid { grid-template-columns: repeat(4, 1fr); } }

    .ov__tile {
      display: flex; flex-direction: column; min-width: 0;
      padding: 0.875rem 1rem;
      background: var(--surface-raised);
      border-radius: var(--radius-lg);
      box-shadow: var(--shadow-card);
      color: inherit; text-decoration: none;
      transition: box-shadow var(--motion-fast) var(--motion-ease);
    }
    .ov__tile:hover { box-shadow: var(--shadow-card-hover); }
    .ov__tile:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .ov__tile-head { display: flex; align-items: center; gap: 0.5rem; min-width: 0; }
    .ov__tile-label {
      flex: 1 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
      font-family: var(--font-compact-narrow); font-weight: 600;
      font-size: 0.6875rem; letter-spacing: 0.06em; text-transform: uppercase;
      color: var(--text-secondary);
    }
    .ov__tile-state { flex: none; font-family: var(--font-compact); font-size: 0.75rem; color: var(--text-muted); }
    .ov__tile[data-state="ok"] .ov__tile-state { color: var(--status-done-fg); }
    .ov__tile[data-state="warn"] .ov__tile-state { color: var(--status-review-fg); }
    .ov__tile[data-state="fail"] .ov__tile-state { color: var(--status-blocked-fg); font-weight: 600; }

    .ov__metric {
      margin-top: 0.5rem;
      font-family: var(--font-display); font-weight: 600; font-size: 1.75rem; line-height: 1.1;
      color: var(--text-primary);
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }
    .ov__metric--text { font-size: 1.0625rem; line-height: 1.6; }
    .ov__metric-label { color: var(--text-muted); font-size: 0.75rem; }
    .ov__facts { list-style: none; margin: 0.5rem 0 0; padding: 0; display: flex; flex-direction: column; gap: 0.125rem; }
    .ov__facts li { font-size: 0.75rem; color: var(--text-secondary); overflow-wrap: anywhere; }
    .ov__fact--mono {
      font-family: var(--font-mono); font-size: 0.6875rem;
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }

    .ov__list {
      list-style: none; margin: 0; padding: 0.25rem 0;
      background: var(--surface-raised); border-radius: var(--radius-lg); box-shadow: var(--shadow-card);
    }
    .ov__row {
      display: flex; align-items: center; gap: 0.625rem;
      min-height: 2.5rem; padding: 0.375rem 1rem;
      color: var(--text-primary); text-decoration: none; font-size: 0.875rem;
    }
    .ov__row:hover { background: var(--surface-sunken); }
    .ov__row:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .ov__row-text { flex: 1 1 auto; min-width: 0; }
    .ov__row-tile { flex: none; color: var(--text-muted); font-size: 0.75rem; }
    .ov__row-go { flex: none; color: var(--text-muted); }
    .ov__calm { display: flex; align-items: center; gap: 0.5rem; color: var(--status-done-fg); font-size: 0.875rem; }
    .ov__empty { text-align: center; padding: 2rem 1rem; color: var(--text-muted); font-size: 0.8125rem; }
  `]
})
export class AdminOverviewComponent implements OnInit {
  private readonly admin = inject(AdminStore);
  private readonly integrations = inject(IntegrationsStore);
  private readonly ai = inject(AiStore);
  private readonly users = inject(UsersStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  protected readonly loading = signal(false);
  protected readonly loadedAt = signal<Date | null>(null);
  private readonly input = signal<OverviewInput | null>(null);

  protected readonly overview = computed(() => {
    const input = this.input();
    const at = this.loadedAt();
    return input && at ? buildOverview(input, at) : null;
  });

  ngOnInit(): void { this.load(); }

  load(): void {
    this.loading.set(true);
    // Each read stands alone: one failing shows its tile as unknown and
    // leaves the rest of the board readable.
    const soft = <T>(o: Observable<T>) => o.pipe(catchError(() => of(null)));
    forkJoin({
      system: soft(this.admin.loadSystem()),
      onec: soft(this.integrations.loadHealth()),
      settings: soft(this.integrations.loadSettings()),
      ai: soft(this.ai.loadAdmin()),
      users: soft(this.users.load()),
      logs: soft(this.admin.loadRecentProblems()),
    }).subscribe((r) => {
      this.input.set({ ...r, logCap: LOG_CAP });
      this.loadedAt.set(new Date());
      this.loading.set(false);
    });
  }

  protected isText(metric: string | number | null): boolean {
    return typeof metric === 'string' && !/^[\d$.,/+]+$/.test(metric);
  }

  protected fact(f: Fact): string {
    this.i18n.lang();
    const params: Record<string, string | number> = { ...(f.params ?? {}) };
    if (f.ageHours !== undefined) params['age'] = this.ageLabel(f.ageHours);
    return this.translate.instant('adminOverview.facts.' + f.key, params);
  }

  protected attention(a: AttentionItem): string {
    this.i18n.lang();
    const params: Record<string, string | number> = { ...(a.params ?? {}) };
    if (typeof params['entity'] === 'string') {
      params['entity'] = this.translate.instant('integrations.entity.' + params['entity']);
    }
    return this.translate.instant('adminOverview.attention.' + a.key, params);
  }

  private ageLabel(hours: number): string {
    if (hours < 1) return this.translate.instant('integrations.age.minutes');
    if (hours < 48) return this.translate.instant('integrations.age.hours', { n: Math.round(hours) });
    return this.translate.instant('integrations.age.days', { n: Math.round(hours / 24) });
  }
}
