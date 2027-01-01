import { Subscription, finalize } from 'rxjs';
import { bindQueryParams } from '../../core/list-query';
import { FilterSheetComponent, FilterToggleComponent } from '../../../ui/primitives/filter-sheet.component';
import { DatePipe } from '@angular/common';
import {
  ChangeDetectionStrategy, Component, DestroyRef, linkedSignal, OnDestroy, OnInit,
  computed, inject, signal
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import {
  LogEntry, LogLevel, LogLevelFilter, LogMinute, LogsStore
} from '../../state/logs.store';

import { CardComponent } from '../../../ui/primitives/card.component';
import { scrollBehavior } from '../../../ui/scroll';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { SkeletonComponent } from '../../../ui/primitives/skeleton.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { copyText } from '../../shared/clipboard';

const POLL_MS = 2000;
const SEARCH_DEBOUNCE_MS = 300;
/** Past this scroll depth new rows are counted into the "N new" pill
 *  instead of silently shifting the row the admin is reading. */
const SCROLL_PIN_PX = 240;
const LEVELS: LogLevel[] = ['error', 'warn', 'info', 'debug'];
/** Level → status-palette token for <ds-chip>. Mirrors the --log-* aliases. */
const LEVEL_TOKEN: Record<LogLevel, string> = {
  debug: 'archived', info: 'ready', warn: 'review', error: 'blocked'
};
/** Attrs the compact HTTP row already shows, so they're not repeated as pills. */
const HTTP_KEYS = new Set(['method', 'path', 'status', 'dur_ms', 'req_id']);
const MAX_PILLS = 3;

interface Bar {
  x: number;
  t: number;
  total: number;
  segs: { level: LogLevel; y: number; h: number }[];
}

/**
 * Logs — the admin window onto the API's own log.
 *
 * The server keeps the last few thousand records in memory (and a daily
 * JSONL file on disk for SSH); this screen reads the in-memory ring. Live
 * mode polls with a seq cursor, so each tick carries only what's new.
 */
@Component({
  selector: 'op-logs',
  providers: [LogsStore],
  host: { '(window:scroll)': 'onScroll()' },
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    DatePipe, TranslateModule,
    CardComponent, ButtonComponent, IconComponent, ChipComponent, PageComponent,
    SearchBoxComponent, FilterSheetComponent, FilterToggleComponent, SegComponent, SkeletonComponent
  ],
  template: `
    <ds-page [heading]="'logs.title' | translate">
        <div ds-page-actions class="logs__actions">
          <ds-button
            [variant]="live() ? 'primary' : 'secondary'"
            size="sm"
            [ariaLabel]="(live() ? 'logs.actions.pause' : 'logs.actions.resume') | translate"
            (click)="toggleLive()">
            @if (live()) {
              <span ds-button-leading class="logs__pulse" aria-hidden="true"></span>
            } @else {
              <ds-icon ds-button-leading name="play_arrow" [size]="18" />
            }
            {{ (live() ? 'logs.actions.live' : 'logs.actions.paused') | translate }}
          </ds-button>
          <ds-button variant="secondary" size="sm" (click)="reload()"
                     [loading]="store.loading()" [disabled]="store.loading()">
            <ds-icon ds-button-leading name="refresh" [size]="18" />
            <span class="ds-label-wide">{{ 'logs.actions.refresh' | translate }}</span>
          </ds-button>
          <ds-button variant="ghost" size="sm" (click)="exportJsonl()"
                     [disabled]="!store.entries().length || store.loading() || store.error() || search() !== filters().q">
            <ds-icon ds-button-leading name="download" [size]="18" />
            <span class="ds-label-wide">{{ 'logs.actions.export' | translate }}</span>
          </ds-button>
        </div>

      <p class="logs__lede ds-hide-phone">{{ 'logs.lede' | translate }}</p>

      <div class="logs__toolbar">
        <ds-search-box class="logs__search" [value]="search()" (valueChange)="onSearch($event)"
                       [placeholder]="'logs.filters.search' | translate" />
        <ds-filter-toggle class="logs__toggle" [sheet]="sheet" />
      </div>
      <ds-filter-sheet #sheet="dsFilterSheet" [heading]="'logs.filters.heading' | translate" [pinned]="true"
                       [count]="(filters().level === 'all' ? 0 : 1) + (filters().hideHttp ? 1 : 0)" (reset)="resetFilters()">
        <!-- ── Overview: level tiles + last-hour activity ─────────── -->
        <div class="logs__overview">
          <div class="logs__tiles">
            @for (lvl of levels; track lvl) {
              <button type="button" class="logs__tile logs__tile--{{ lvl }}"
                      [class.logs__tile--active]="filters().level === lvl"
                      [attr.aria-pressed]="filters().level === lvl"
                      (click)="toggleLevelTile(lvl)">
                <span class="logs__tile-label">{{ 'logs.level.' + lvl | translate }}</span>
                <span class="ds-metric ds-tabular logs__tile-value">{{ byLevel()[lvl] }}</span>
              </button>
            }
          </div>

          <ds-card padding="md" class="logs__chart-card">
            <div class="logs__chart-head">
              <span class="logs__tile-label">{{ 'logs.chart.title' | translate }}</span>
              <span class="logs__chart-meta ds-tabular">
                {{ 'logs.chart.buffered' | translate: { count: store.bufferedTotal(), capacity: store.capacity() } }}
              </span>
            </div>
            <svg class="logs__chart" viewBox="0 0 600 64" preserveAspectRatio="none"
                 role="img" [attr.aria-label]="'logs.chart.title' | translate">
              @for (b of bars(); track b.t) {
                <g>
                  <title>{{ b.t | date: 'HH:mm' }} · {{ 'logs.chart.tooltip' | translate: { count: b.total } }}</title>
                  <rect class="logs__bar-hit" [attr.x]="b.x" y="0" width="10" height="64" />
                  @for (s of b.segs; track s.level) {
                    <rect class="logs__bar logs__bar--{{ s.level }}"
                          [attr.x]="b.x" [attr.y]="s.y" width="10" [attr.height]="s.h" rx="1" />
                  }
                </g>
              }
            </svg>
            <div class="logs__chart-axis ds-tabular">
              <span>{{ 'logs.chart.hourAgo' | translate }}</span>
              <span>{{ 'logs.chart.now' | translate }}</span>
            </div>
          </ds-card>
        </div>

        <!-- ── Toolbar ─────────────────────────────────────────────── -->
        <div class="logs__toolbar">
          <ds-seg class="logs__seg" [options]="levelOptions()" [value]="filters().level"
                  [inline]="true" [ariaLabel]="'logs.filters.level' | translate"
                  (change)="setLevel($event)" />
          <ds-button [variant]="filters().hideHttp ? 'primary' : 'secondary'" size="sm"
                     [attr.aria-pressed]="filters().hideHttp"
                     (click)="toggleHttp()">
            <ds-icon ds-button-leading [name]="filters().hideHttp ? 'visibility_off' : 'http'" [size]="18" />
            {{ 'logs.filters.hideHttp' | translate }}
          </ds-button>
          @if (store.file(); as f) {
            <span class="logs__file" [title]="f.path ?? ''">
              <ds-icon [name]="f.enabled ? 'description' : 'terminal'" [size]="16" />
              <span class="logs__file-text">
                {{ f.enabled
                  ? ('logs.file.enabled' | translate: { path: f.path })
                  : ('logs.file.disabled' | translate) }}
              </span>
            </span>
          }
        </div>
      </ds-filter-sheet>
      @if (store.error() && store.entries().length) {
        <div role="alert" class="ds-body-sm">
          {{ 'logs.list.stale' | translate }}
          <ds-button size="sm" variant="secondary" [disabled]="store.loading()" (click)="reload()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
      @if (store.gap()) {
        <p role="status" class="ds-hint">{{ 'logs.list.gap' | translate }}</p>
      }

      <!-- ── Stream ──────────────────────────────────────────────── -->
      <ds-card padding="none">
        @if (pending() > 0) {
          <button type="button" class="logs__new" (click)="jumpToTop()">
            <ds-icon name="arrow_upward" [size]="16" />
            {{ 'logs.list.newEntries' | translate: { count: pending() } }}
          </button>
        }

        @if (store.loading() && !store.entries().length) {
          <div class="logs__skeleton">
            @for (i of skeletonRows; track i) {
              <ds-skeleton height="1.25rem" />
            }
          </div>
        } @else if (store.error() && !store.entries().length) {
          <div class="logs__empty">
            <ds-icon name="cloud_off" [size]="32" />
            <p>{{ 'logs.list.error' | translate }}</p>
            <ds-button variant="secondary" size="sm" (click)="reload()">
              {{ 'logs.actions.refresh' | translate }}
            </ds-button>
          </div>
        } @else if (!store.entries().length) {
          <div class="logs__empty">
            <ds-icon name="receipt_long" [size]="32" />
            <p>{{ (hasFilters() ? 'logs.list.emptyFiltered' : 'logs.list.empty') | translate }}</p>
          </div>
        } @else {
          <ol class="logs__list ds-mono" role="list">
            @for (e of store.entries(); track e.seq) {
              <li class="logs__row logs__row--{{ e.level }}"
                  [class.logs__row--open]="isOpen(e.seq)">
                <button type="button" class="logs__line"
                        [attr.aria-expanded]="isOpen(e.seq)"
                        (click)="toggleOpen(e.seq)">
                  <span class="logs__time ds-tabular" [title]="e.time | date: 'yyyy-MM-dd HH:mm:ss.SSS'">
                    {{ e.time | date: 'HH:mm:ss.SSS' }}
                  </span>
                  <span class="logs__level">
                    <ds-chip variant="status" [token]="levelToken(e.level)">
                      {{ 'logs.level.' + e.level | translate }}
                    </ds-chip>
                  </span>
                  <span class="logs__body">
                    @if (isHttp(e)) {
                      <span class="logs__http">
                        <span class="logs__method">{{ e.attrs!['method'] }}</span>
                        <span class="logs__path">{{ e.attrs!['path'] }}</span>
                        <ds-chip variant="status" [token]="httpToken(e)">{{ e.attrs!['status'] }}</ds-chip>
                        <span class="logs__dur ds-tabular">{{ e.attrs!['dur_ms'] }} ms</span>
                      </span>
                    } @else {
                      <span class="logs__msg">{{ e.msg }}</span>
                    }
                    @for (p of pills(e); track p.key) {
                      <span class="logs__pill"><span class="logs__pill-key">{{ p.key }}</span>={{ p.value }}</span>
                    }
                    @if (extraPills(e) > 0) {
                      <span class="logs__pill logs__pill--more">
                        {{ 'logs.list.more' | translate: { count: extraPills(e) } }}
                      </span>
                    }
                  </span>
                  <ds-icon class="logs__chevron" [name]="isOpen(e.seq) ? 'expand_less' : 'expand_more'" [size]="18" />
                </button>

                @if (isOpen(e.seq)) {
                  <div class="logs__detail">
                    <pre class="logs__json">{{ pretty(e) }}</pre>
                    <ds-button variant="secondary" size="sm" (click)="copy(e)">
                      <ds-icon ds-button-leading name="content_copy" [size]="16" />
                      {{ 'logs.actions.copy' | translate }}
                    </ds-button>
                  </div>
                }
              </li>
            }
          </ol>

          @if (store.hasOlder()) {
            <div class="logs__more">
              <ds-button variant="ghost" size="sm" [loading]="loadingOlder()" [disabled]="loadingOlder() || store.loading() || store.error()" (click)="loadOlder()">
                <ds-icon ds-button-leading name="expand_more" [size]="18" />
                {{ 'logs.list.loadOlder' | translate }}
              </ds-button>
            </div>
          }
        }
      </ds-card>
    </ds-page>
  `,
  styles: [`
    .logs__actions { display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; }
    .logs__lede { margin: 0; color: var(--text-secondary); font-size: 0.875rem; max-width: 70ch; }

    .logs__pulse {
      width: 0.5rem; height: 0.5rem; border-radius: 50%;
      background: currentColor;
      box-shadow: 0 0 0 0 currentColor;
      animation: logs-pulse 1.6s ease-out infinite;
    }
    @keyframes logs-pulse {
      0%   { box-shadow: 0 0 0 0 currentColor; opacity: 1; }
      70%  { box-shadow: 0 0 0 0.375rem transparent; opacity: 0.7; }
      100% { box-shadow: 0 0 0 0 transparent; opacity: 1; }
    }
    @media (prefers-reduced-motion: reduce) { .logs__pulse { animation: none; } }

    /* Overview */
    .logs__overview { display: grid; grid-template-columns: 1fr; gap: 0.75rem; }
    @media (min-width: 1024px) { .logs__overview { grid-template-columns: minmax(0, 1fr) minmax(0, 1.4fr); } }
    .logs__tiles { display: grid; grid-template-columns: repeat(2, 1fr); gap: 0.75rem; }
    @media (min-width: 768px) { .logs__tiles { grid-template-columns: repeat(4, 1fr); } }
    @media (min-width: 1024px) { .logs__tiles { grid-template-columns: repeat(2, 1fr); } }
    .logs__tile {
      display: flex; flex-direction: column; align-items: flex-start; gap: 0.25rem;
      padding: 0.75rem 0.875rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-left: 3px solid var(--tile-accent);
      border-radius: var(--radius-md);
      color: var(--text-primary);
      text-align: left;
      cursor: pointer;
      transition: border-color var(--motion-fast, 120ms) ease, background var(--motion-fast, 120ms) ease;
    }
    .logs__tile:hover { border-color: var(--border-strong); border-left-color: var(--tile-accent); }
    .logs__tile:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .logs__tile--active { background: var(--tile-bg); border-color: var(--tile-border); border-left-color: var(--tile-accent); }
    .logs__tile--error { --tile-accent: var(--log-error-fg); --tile-bg: var(--log-error-bg); --tile-border: var(--log-error-border); }
    .logs__tile--warn  { --tile-accent: var(--log-warn-fg);  --tile-bg: var(--log-warn-bg);  --tile-border: var(--log-warn-border); }
    .logs__tile--info  { --tile-accent: var(--log-info-fg);  --tile-bg: var(--log-info-bg);  --tile-border: var(--log-info-border); }
    .logs__tile--debug { --tile-accent: var(--log-debug-fg); --tile-bg: var(--log-debug-bg); --tile-border: var(--log-debug-border); }
    .logs__tile-label {
      font-family: var(--font-compact-narrow);
      font-size: 0.6875rem; letter-spacing: 0.06em; text-transform: uppercase;
      color: var(--text-muted);
    }
    .logs__tile-value { font-size: 1.75rem; line-height: 1; }

    .logs__chart-head { display: flex; justify-content: space-between; align-items: baseline; gap: 0.5rem; flex-wrap: wrap; margin-bottom: 0.5rem; }
    .logs__chart-meta { font-size: 0.75rem; color: var(--text-muted); }
    .logs__chart { display: block; width: 100%; height: 72px; }
    .logs__bar-hit { fill: transparent; }
    .logs__bar { transition: opacity var(--motion-fast, 120ms) ease; }
    .logs__bar--error { fill: var(--log-error-fg); }
    .logs__bar--warn  { fill: var(--log-warn-fg); }
    .logs__bar--info  { fill: var(--log-info-fg); opacity: 0.75; }
    .logs__bar--debug { fill: var(--log-debug-fg); opacity: 0.5; }
    .logs__chart g:hover .logs__bar { opacity: 1; }
    .logs__chart g:hover .logs__bar-hit { fill: var(--surface-sunken); }
    .logs__chart-axis { display: flex; justify-content: space-between; font-size: 0.6875rem; color: var(--text-muted); margin-top: 0.25rem; }

    /* Toolbar */
    .logs__toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }
    .logs__seg { max-width: 100%; overflow-x: auto; }
    .logs__search { flex: 1 1 0; min-width: 0; max-width: 28rem; }
    @media (min-width: 768px) { .logs__toggle { display: none; } }
    .logs__file {
      display: inline-flex; align-items: center; gap: 0.375rem;
      max-width: 100%;
      padding: 0.25rem 0.625rem;
      border-radius: var(--radius-pill);
      background: var(--surface-sunken);
      color: var(--text-secondary);
      font-size: 0.75rem;
    }
    .logs__file-text { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

    /* Stream */
    /* Fixed, not sticky: the page scrolls, not the card. Sits under the
       mobile top bar's layer so menus and drawers still cover it. */
    .logs__new {
      position: fixed; top: 4.5rem; left: 50%; transform: translateX(-50%);
      z-index: var(--z-dropdown);
      max-width: calc(100vw - 1.5rem);
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem;
      padding: 0.3125rem 0.75rem;
      border: none; border-radius: var(--radius-pill);
      background: var(--accent); color: var(--text-inverse);
      font-size: 0.75rem; font-weight: 500;
      box-shadow: var(--shadow-2);
      cursor: pointer;
    }
    .logs__list { list-style: none; margin: 0; padding: 0; font-size: 0.8125rem; }
    .logs__row { border-bottom: 1px solid var(--border-subtle); border-left: 3px solid transparent; }
    .logs__row:last-child { border-bottom: none; }
    .logs__row--warn  { border-left-color: var(--log-warn-fg); }
    .logs__row--error { border-left-color: var(--log-error-fg); background: color-mix(in srgb, var(--log-error-bg) 35%, transparent); }
    .logs__row--open { background: var(--surface-sunken); }
    .logs__row--debug .logs__msg { color: var(--text-secondary); }

    .logs__line {
      display: grid;
      grid-template-columns: auto auto 1fr auto;
      grid-template-areas: "time level . chev" "body body body body";
      align-items: center;
      column-gap: 0.625rem; row-gap: 0.25rem;
      width: 100%;
      padding: 0.5rem 0.75rem;
      background: transparent; border: none;
      color: var(--text-primary);
      font: inherit; text-align: left;
      cursor: pointer;
    }
    .logs__line:hover { background: var(--surface-sunken); }
    .logs__line:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    @media (min-width: 768px) {
      .logs__line {
        grid-template-columns: 7.5rem 4.5rem minmax(0, 1fr) auto;
        grid-template-areas: "time level body chev";
        padding: 0.375rem 0.875rem;
      }
    }
    .logs__time { grid-area: time; color: var(--text-muted); font-size: 0.75rem; }
    .logs__level { grid-area: level; }
    .logs__chevron { grid-area: chev; color: var(--text-muted); }
    .logs__body { grid-area: body; display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem; min-width: 0; }
    .logs__msg { overflow-wrap: anywhere; }
    .logs__http { display: inline-flex; align-items: center; gap: 0.5rem; min-width: 0; flex-wrap: wrap; }
    .logs__method { font-weight: 600; color: var(--text-secondary); }
    .logs__path { overflow-wrap: anywhere; }
    .logs__dur { color: var(--text-muted); font-size: 0.75rem; }
    .logs__pill {
      display: inline-block; max-width: 100%;
      padding: 0 0.375rem;
      border-radius: var(--radius-sm);
      background: var(--surface-sunken);
      color: var(--text-secondary);
      font-size: 0.75rem;
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }
    .logs__row--open .logs__pill { background: var(--surface-raised); }
    .logs__pill-key { color: var(--text-muted); }
    .logs__pill--more { color: var(--text-muted); }

    .logs__detail { display: flex; flex-direction: column; align-items: flex-start; gap: 0.5rem; padding: 0 0.75rem 0.75rem; }
    @media (min-width: 768px) { .logs__detail { padding-left: 13.25rem; } }
    .logs__json {
      margin: 0; width: 100%;
      padding: 0.75rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
      font-size: 0.75rem;
      white-space: pre-wrap; overflow-wrap: anywhere;
      max-height: 24rem; overflow: auto;
    }

    .logs__more { display: flex; justify-content: center; padding: 0.5rem; border-top: 1px solid var(--border-subtle); }
    .logs__skeleton { display: flex; flex-direction: column; gap: 0.625rem; padding: 1rem; }
    .logs__empty { display: flex; flex-direction: column; align-items: center; gap: 0.5rem; padding: 2.5rem 1rem; color: var(--text-muted); font-size: 0.875rem; text-align: center; }
    .logs__empty p { margin: 0; }
  `]
})
export class LogsComponent implements OnInit, OnDestroy {
  protected readonly store = inject(LogsStore);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly levels = LEVELS;
  protected readonly skeletonRows = [0, 1, 2, 3, 4, 5, 6, 7];

  protected readonly live = signal(true);
  protected readonly pending = linkedSignal(() => {
    this.store.windowVersion();
    return 0;
  });
  protected readonly loadingOlder = signal(false);
  private readonly open = linkedSignal<ReadonlySet<number>>(() => {
    this.store.windowVersion();
    return new Set<number>();
  });

  protected readonly filters = this.store.filters;

  private timer: ReturnType<typeof setInterval> | null = null;
  private searchTimer: ReturnType<typeof setTimeout> | null = null;
  private request?: Subscription;
  protected readonly search = signal('');

  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.filters().q, set: (q) => this.store.setFilters({ q }) },
      { key: 'level', get: () => this.filters().level === 'all' ? '' : this.filters().level,
        set: (v) => this.store.setFilters({ level: LEVELS.find(l => l === v) ?? 'all' }) },
      { key: 'hideHttp', get: () => this.filters().hideHttp ? '1' : '',
        set: (v) => this.store.setFilters({ hideHttp: v === '1' }) },
    ]);
    this.search.set(this.filters().q);
  }

  protected resetFilters(): void {
    this.store.setFilters({ level: 'all', hideHttp: false });
    this.reload();
  }

  private readonly lang = signal(this.translate.currentLang);
  protected readonly levelOptions = computed<DsSegOption<LogLevelFilter>[]>(() => {
    // Re-read on language change: the seg shows plain strings.
    this.lang();
    return (['all', 'debug', 'info', 'warn', 'error'] as LogLevelFilter[]).map((v) => ({
      value: v,
      label: this.translate.instant('logs.filters.levels.' + v)
    }));
  });

  protected readonly byLevel = computed<Record<LogLevel, number>>(() =>
    this.store.stats()?.byLevel ?? { debug: 0, info: 0, warn: 0, error: 0 });

  protected readonly hasFilters = computed(() => {
    const f = this.filters();
    return f.level !== 'all' || !!f.q.trim() || f.hideHttp;
  });

  /** Stacked per-minute bars, error at the bottom so it's never hidden by a
   *  tall info column. Scaled to the busiest minute in the hour. */
  protected readonly bars = computed<Bar[]>(() => {
    const mins: LogMinute[] = this.store.stats()?.perMinute ?? [];
    const max = Math.max(1, ...mins.map((m) => m.debug + m.info + m.warn + m.error));
    const H = 64;
    return mins.map((m, i) => {
      const total = m.debug + m.info + m.warn + m.error;
      let y = H;
      const segs: Bar['segs'] = [];
      for (const level of LEVELS) {
        const n = m[level];
        if (!n) continue;
        const h = Math.max(1.5, (n / max) * H);
        y -= h;
        segs.push({ level, y: Math.max(0, y), h });
      }
      return { x: i * 10, t: m.t, total, segs };
    });
  });

  ngOnInit(): void {
    this.translate.onLangChange
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe((e) => this.lang.set(e.lang));
    this.reload();
    this.startTimer();
    document.addEventListener('visibilitychange', this.onVisibility);
  }

  ngOnDestroy(): void {
    this.stopTimer();
    if (this.searchTimer) clearTimeout(this.searchTimer);
    this.request?.unsubscribe();
    document.removeEventListener('visibilitychange', this.onVisibility);
  }

  protected onScroll(): void {
    if (window.scrollY < SCROLL_PIN_PX && this.pending()) this.pending.set(0);
  }

  protected reload(): void {
    this.pending.set(0);
    this.request?.unsubscribe();
    if (this.searchTimer) clearTimeout(this.searchTimer);
    if (this.search() !== this.filters().q) this.store.setFilters({ q: this.search() });
    this.request = this.store.load().subscribe({ error: () => undefined });
  }

  protected toggleLive(): void {
    this.live.update((v) => !v);
    if (this.live()) {
      this.tick();
      this.startTimer();
    } else {
      this.stopTimer();
    }
  }

  protected setLevel(level: LogLevelFilter): void {
    this.store.setFilters({ level });
    this.reload();
  }

  protected toggleLevelTile(level: LogLevel): void {
    this.setLevel(this.filters().level === level ? 'all' : level);
  }

  protected toggleHttp(): void {
    this.store.setFilters({ hideHttp: !this.filters().hideHttp });
    this.reload();
  }

  protected onSearch(q: string): void {
    if (this.searchTimer) clearTimeout(this.searchTimer);
    this.search.set(q);
    this.searchTimer = setTimeout(() => this.reload(), SEARCH_DEBOUNCE_MS);
  }

  protected loadOlder(): void {
    if (this.loadingOlder() || this.store.loading()) return;
    const req = this.store.loadOlder();
    if (!req) return;
    this.request?.unsubscribe();
    this.loadingOlder.set(true);
    this.request = req.pipe(finalize(() => this.loadingOlder.set(false))).subscribe({
      error: () => this.toast.danger(this.translate.instant('logs.list.error')),
    });
  }

  protected jumpToTop(): void {
    this.pending.set(0);
    window.scrollTo({ top: 0, behavior: scrollBehavior() });
  }

  protected isOpen(seq: number): boolean {
    return this.open().has(seq);
  }

  protected toggleOpen(seq: number): void {
    this.open.update((s) => {
      const next = new Set(s);
      if (next.has(seq)) next.delete(seq); else next.add(seq);
      return next;
    });
  }

  protected levelToken(level: LogLevel): string {
    return LEVEL_TOKEN[level] ?? 'archived';
  }

  protected isHttp(e: LogEntry): boolean {
    return e.msg === 'http' && !!e.attrs && 'method' in e.attrs && 'path' in e.attrs;
  }

  protected httpToken(e: LogEntry): string {
    const s = Number(e.attrs?.['status'] ?? 0);
    if (s >= 500) return 'blocked';
    if (s >= 400) return 'review';
    if (s >= 300) return 'ready';
    return 'done';
  }

  protected pills(e: LogEntry): { key: string; value: string }[] {
    return this.pillKeys(e).slice(0, MAX_PILLS).map((key) => ({ key, value: short(e.attrs![key]) }));
  }

  protected extraPills(e: LogEntry): number {
    return Math.max(0, this.pillKeys(e).length - MAX_PILLS);
  }

  protected pretty(e: LogEntry): string {
    return JSON.stringify({ time: e.time, level: e.level, msg: e.msg, ...(e.attrs ?? {}) }, null, 2);
  }

  protected copy(e: LogEntry): void {
    copyText(this.pretty(e)).then((ok) => ok
      ? this.toast.success(this.translate.instant('logs.toast.copied'))
      : this.toast.warning(this.translate.instant('logs.toast.copyFailed')));
  }

  protected exportJsonl(): void {
    const lines = this.store.entries()
      .map((e) => JSON.stringify({ time: e.time, level: e.level, msg: e.msg, ...(e.attrs ?? {}) }))
      .join('\n');
    const blob = new Blob([lines + '\n'], { type: 'application/x-ndjson' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `opscore-logs-${new Date().toISOString().replace(/[:.]/g, '-')}.jsonl`;
    a.click();
    URL.revokeObjectURL(url);
    this.toast.success(this.translate.instant('logs.toast.exported', { count: this.store.entries().length }));
  }

  private pillKeys(e: LogEntry): string[] {
    if (!e.attrs) return [];
    const keys = Object.keys(e.attrs);
    return this.isHttp(e) ? keys.filter((k) => !HTTP_KEYS.has(k)) : keys;
  }

  private readonly onVisibility = (): void => {
    if (document.visibilityState === 'visible' && this.live()) this.tick();
  };

  private startTimer(): void {
    this.stopTimer();
    if (!this.live()) return;
    this.timer = setInterval(() => this.tick(), POLL_MS);
  }

  private stopTimer(): void {
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
  }

  private tick(): void {
    if ((this.request && !this.request.closed) || document.visibilityState !== 'visible') return;
    this.request = this.store.poll().subscribe({
      next: (added) => {
        if (added > 0 && window.scrollY >= SCROLL_PIN_PX) this.pending.update((n) => n + added);
      },
      error: () => undefined,
    });
  }
}

function short(v: unknown): string {
  const s = typeof v === 'string' ? v : JSON.stringify(v);
  return s && s.length > 80 ? s.slice(0, 79) + '…' : (s ?? '');
}
