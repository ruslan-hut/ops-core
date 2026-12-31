import { bindQueryParams } from '../../core/list-query';
import { SegComponent } from '../../../ui/primitives/seg.component';
import type { DsSegOption } from '../../../ui/primitives/seg.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { matchesQuery } from '../../../ui/search';
import { ChangeDetectionStrategy, Component, ElementRef, Injector, OnInit, afterNextRender, computed, inject, signal, viewChild } from '@angular/core';
import { DatePipe } from '@angular/common';
import { ActivatedRoute, Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { BpStore } from '../../state/bp.store';
import { OrgStore } from '../../state/org.store';
import { TasksStore } from '../../state/tasks.store';
import { TranslationService } from '../../core/i18n/translation.service';
import { ApiService } from '../../core/api.service';
import { BusinessProcess, BP_STATUSES, BpStatus, BpCandidate } from '../../shared/models';
import { BpFormComponent } from './bp-form.component';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';

@Component({
  selector: 'op-bp',
  imports: [
    DatePipe, TranslateModule,
    BpFormComponent,
    ButtonComponent, CardComponent, IconComponent, PageComponent, SearchBoxComponent, SegComponent, ToolbarComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'bp.title' | translate">
      <ds-button ngProjectAs="[ds-page-actions]" (click)="openCreate()" variant="primary" size="toolbar"
                 [ariaLabel]="'bp.createNew' | translate">
        <ds-icon ds-button-leading name="add" [size]="18" />
        <span class="ds-hide-phone">{{ 'bp.createNew' | translate }}</span>
        <span class="bp__short">{{ 'bp.createShort' | translate }}</span>
      </ds-button>

      @if (missingProcess()) {
        <p role="alert" class="ds-hint">{{ 'dashboard.processMissing' | translate }}</p>
      }
      <ds-toolbar class="bp__toolbar ds-tb--stack">
        <ds-seg ds-toolbar-scope class="bp__scope"
                [options]="statusOptions()" [value]="activeStatus()"
                [ariaLabel]="'bp.statusFilter' | translate"
                (change)="activeStatus.set($any($event))" />
        <ds-search-box size="toolbar" [(value)]="query"
                       [placeholder]="'bp.search.placeholder' | translate" />
      </ds-toolbar>

      @if (store.byStatus()[activeStatus()].length === 0 && loadState() === 'loading') {
        <ds-card padding="lg">
          <p class="bp__empty">{{ 'common.loading' | translate }}</p>
        </ds-card>
      } @else if (store.byStatus()[activeStatus()].length === 0 && loadState() === 'error') {
        <ds-card padding="lg">
          <p class="bp__empty" role="alert">
            <ds-icon name="error" [size]="32" />
            <span>{{ 'common.error' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </p>
        </ds-card>
      } @else if (visible().length === 0) {
        <ds-card padding="lg">
          <p class="bp__empty">
            <ds-icon [name]="query().trim() ? 'search_off' : 'account_tree'" [size]="32" />
            <span>{{ (query().trim() ? 'bp.search.noMatch' : 'bp.empty') | translate }}</span>
          </p>
        </ds-card>
      } @else {
        <div class="bp__grid">
          @for (b of visible(); track b.id) {
            <button (click)="open(b)" class="bp__card" [attr.data-bp-id]="b.id">
              <div class="bp__card-main">
                <div class="bp__card-title">{{ b.title }}</div>
                @if (b.macroProcess) {
                  <div class="bp__card-meta">{{ b.macroProcess }}</div>
                }
                @if (b.ownerUnitIds?.length) {
                  <div class="bp__card-meta">{{ 'bp.fields.owner' | translate }}: {{ ownerNames(b) }}</div>
                }
                @if (taskCountByBp()[b.id] > 0) {
                  <div class="bp__card-meta bp__card-uses">
                    {{ 'bp.usedByTasks' | translate: { count: taskCountByBp()[b.id] } }}
                  </div>
                }
              </div>
              <div class="bp__card-end">
                <div class="bp__score ds-tabular"
                     [class.bp__score--good]="b.score === 7"
                     [class.bp__score--warn]="b.score > 0 && b.score < 7"
                     [class.bp__score--muted]="b.score === 0">
                  {{ b.score }}/7
                </div>
                <div class="bp__bar">
                  <div class="bp__bar-fill"
                       [class.bp__bar-fill--good]="b.score === 7"
                       [class.bp__bar-fill--warn]="b.score > 0 && b.score < 7"
                       [class.bp__bar-fill--muted]="b.score === 0"
                       [style.width.%]="(b.score / 7) * 100"></div>
                </div>
                <div class="bp__card-date">{{ b.updatedAt | date:'d MMM' }}</div>
              </div>
            </button>
          }
        </div>
      }

      @if (editing(); as e) {
        <op-bp-form [bp]="e" (saved)="showSaved($event)" (close)="closeEditor()" />
      }
    </ds-page>
  `,
  styles: [`
    .bp__short { display: none; }
    @media (max-width: 767.98px) { .bp__short { display: inline; } }
    .bp__toolbar { container-type: inline-size; }
    .bp__scope { --seg-accent: var(--text-primary); width: 35rem; }
    @container (max-width: 51rem) {
      .bp__scope { width: 100%; --seg-height: 40px; }
      .bp__toolbar ds-search-box { min-width: 100%; }
    }
    @container (max-width: 34rem) {
      .bp__scope { --seg-columns: repeat(2, minmax(0, 1fr)); }
    }

    .bp__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      color: var(--text-muted); font-size: 0.875rem; padding: 1rem 0;
    }

    .bp__grid {
      display: grid; gap: 0.75rem;
      grid-template-columns: minmax(0, 1fr);
    }
    @media (min-width: 768px) { .bp__grid { grid-template-columns: repeat(auto-fill, minmax(22rem, 1fr)); } }
    .bp__card {
      display: flex; gap: 0.75rem;
      padding: 0.875rem 1rem;
      background: var(--surface-raised);
      border: none;
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-card);
      font: inherit;
      cursor: pointer;
      text-align: left;
      transition: box-shadow var(--motion-base) var(--motion-ease);
    }
    .bp__card:hover { box-shadow: var(--shadow-card-hover); }
    .bp__card:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .bp__card-main  { flex: 1; min-width: 0; }
    .bp__card-title { font-size: 0.9375rem; font-weight: 600; color: var(--text-primary); }
    .bp__card-meta  { font-size: 0.6875rem; color: var(--text-muted); margin-top: 0.125rem; }
    .bp__card-end   { display: flex; flex-direction: column; align-items: flex-end; gap: 0.25rem; flex-shrink: 0; }
    .bp__score      { font-size: 0.6875rem; font-weight: 600; }
    .bp__score--good  { color: var(--status-done-fg); }
    .bp__score--warn  { color: var(--status-review-fg); }
    .bp__score--muted { color: var(--text-muted); }
    .bp__bar        { width: 64px; height: 3px; background: var(--surface-sunken); border-radius: var(--radius-pill); overflow: hidden; }
    .bp__bar-fill   { height: 100%; transition: width var(--motion-base) var(--motion-ease); }
    .bp__bar-fill--good  { background: var(--status-done-fg); }
    .bp__bar-fill--warn  { background: var(--status-review-fg); }
    .bp__bar-fill--muted { background: var(--border-strong); }
    .bp__card-date  { font-size: 0.75rem; color: var(--text-muted); }
    .bp__card-uses  { color: var(--accent); font-weight: 500; }
  `]
})
export class BpComponent implements OnInit {
  readonly store = inject(BpStore);
  private readonly org = inject(OrgStore);
  private readonly tasks = inject(TasksStore);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly api = inject(ApiService);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly editor = viewChild(BpFormComponent);

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);

  protected closeEditor(): void {
    const id = this.editor()?.bp.id;
    this.editing.set(null);
    // A status change replaces the card that opened the CDK focus trap.
    afterNextRender(() => {
      const host = this.host.nativeElement;
      if (document.activeElement !== document.body) return;
      const card = id && host.querySelector<HTMLElement>(`[data-bp-id="${CSS.escape(id)}"]`);
      (card || host.querySelector<HTMLElement>('.bp__card, .bp__scope button'))?.focus();
    }, { injector: this.injector });
  }

  canLeave(): boolean | Promise<boolean> {
    return this.editor()?.canLeave() ?? true;
  }

  protected showSaved(bp: BusinessProcess): void {
    this.activeStatus.set(bp.status);
    if (!matchesQuery(this.query(), bp.title, bp.macroProcess)) this.query.set('');
  }
  readonly statuses = BP_STATUSES;
  readonly activeStatus = signal<BpStatus>('draft');
  readonly query = signal('');

  constructor() {
    bindQueryParams([
      { key: 'status', get: () => this.activeStatus(), set: (v) => {
        if (this.statuses.some((x) => x.key === v)) this.activeStatus.set(v as BpStatus);
      } },
      { key: 'q', get: () => this.query(), set: (v) => this.query.set(v) },
    ]);
  }

  readonly visible = computed(() => {
    const list = this.store.byStatus()[this.activeStatus()];
    const q = this.query();
    return q.trim() ? list.filter((b) => matchesQuery(q, b.title, b.macroProcess)) : list;
  });

  readonly statusOptions = computed<DsSegOption<string>[]>(() => {
    this.i18n.lang();
    return this.statuses.map((s) => ({
      value: s.key,
      label: `${this.translate.instant(s.labelKey)} · ${this.store.byStatus()[s.key].length}`,
    }));
  });
  protected readonly missingProcess = signal(false);
  readonly editing = signal<BusinessProcess | null>(null);

  /** bpId → task count, derived from the global tasks signal so it stays
   *  reactive when a task is created / patched with linkedBpId. */
  readonly taskCountByBp = computed<Record<string, number>>(() => {
    const out: Record<string, number> = {};
    for (const t of this.tasks.tasks()) {
      if (t.linkedBpId) out[t.linkedBpId] = (out[t.linkedBpId] ?? 0) + 1;
    }
    return out;
  });

  /** Owning departments, primary first, as one readable line. */
  ownerNames(b: BusinessProcess): string {
    return (b.ownerUnitIds ?? []).map((u) => this.org.pathOf(u)).join(', ');
  }

  /** "No processes" is only true once the list has answered. */
  protected readonly loadState = signal<'loading' | 'error' | 'ready'>('loading');

  protected load(): void {
    this.loadState.set('loading');
    this.store.load().subscribe({
      next: () => {
        this.loadState.set('ready');
        const id = this.route.snapshot.queryParamMap.get('open');
        if (!id) return;
        const bp = this.store.list().find(b => b.id === id);
        if (bp) {
          this.activeStatus.set(bp.status);
          this.open(bp);
        } else {
          this.missingProcess.set(true);
        }
        void this.router.navigate([], { queryParams: { open: null }, queryParamsHandling: 'merge', replaceUrl: true });
      },
      error: () => this.loadState.set('error'),
    });
  }

  ngOnInit(): void {
    this.org.ensureLoaded().subscribe();
    this.load();
    if (this.tasks.tasks().length === 0) this.tasks.load().subscribe();

    // Phase L4 — when arriving from a dashboard "Create BP" CTA, prefill the
    // form with the candidate's hint and strip the query param so a refresh
    // doesn't re-trigger the prefill.
    const fromCandidate = this.route.snapshot.queryParamMap.get('fromCandidate');
    if (fromCandidate) {
      this.api.get<BpCandidate>(`/bp-candidates/${fromCandidate}`).subscribe({
        next: (c) => this.openCreateFromCandidate(c),
        // Candidate dismissed or expired between dashboard render and click —
        // fall back to an empty create form so the user still gets the
        // affordance they clicked for, instead of an unexplained no-op.
        error: () => this.openCreate()
      });
      this.router.navigate([], { queryParams: {}, replaceUrl: true });
    }
  }

  open(b: BusinessProcess): void { this.editing.set(b); }

  openCreate(): void {
    this.editing.set({
      id: '', title: '', description: '', trigger: '', steps: '',
      ownerUnitIds: [], controlMethod: '', consequences: '', artifactUrl: '',
      status: 'draft', score: 0, createdBy: '', createdAt: '', updatedAt: ''
    });
  }

  private openCreateFromCandidate(c: BpCandidate): void {
    const titles = c.sampleTitles?.join('; ') ?? '';
    const trigger = this.translate.instant('bp.candidate.triggerHint', {
      keywords: c.triggerKeywords.join(', '),
      count: c.sampleTaskIds.length
    });
    this.editing.set({
      id: '',
      title: c.triggerKeywords.join(' / '),
      description: this.translate.instant('bp.candidate.descriptionHint', { titles }),
      trigger,
      steps: '',
      ownerUnitIds: c.suggestedUnitId ? [c.suggestedUnitId] : [],
      controlMethod: '',
      consequences: '',
      artifactUrl: '',
      status: 'draft', score: 0,
      createdBy: '', createdAt: '', updatedAt: ''
    });
  }
}
