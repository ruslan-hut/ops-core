import { BreakpointObserver } from '@angular/cdk/layout';
import { toSignal } from '@angular/core/rxjs-interop';
import { DatePipe, DecimalPipe, NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy, Component, ElementRef, linkedSignal, OnInit, computed, effect, inject, signal, viewChild, viewChildren, afterNextRender, Injector,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import {
  GuideBotStore, GuideMessage, GuideTest, GuideTestResult, GuideVerdict, guideKindToken, guideResultsCsv,
} from '../../state/guide-bot.store';
import { SessionStore } from '../../state/session.store';
import { renderMarkdown } from '../../../ui/file-view';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { ToastService } from '../../../ui/primitives/toast.service';

type GuideView = 'dialog' | 'suite';

/**
 * The bot-guide (Mozok) in the portal: the same engine as the Telegram
 * `/guide`, asked from the browser. Two views: a free dialog, and the
 * test-suite run — each test asked verbatim in a dialog of its own, its
 * answer judged PASS / FAIL with a comment, the protocol kept server-side
 * and exported as CSV. Admin-only for now.
 */
@Component({
  selector: 'op-guide',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    DatePipe, DecimalPipe, NgTemplateOutlet, FormsModule, TranslateModule,
    ButtonComponent, CardComponent, ChipComponent, IconComponent, PageComponent, SegComponent,
  ],
  template: `
    <ds-page [heading]="(narrow()?.matches ? 'guideBot.shortTitle' : 'guideBot.title') | translate" [fill]="view() === 'dialog'">
      <ds-seg ds-page-views [inline]="true" [options]="viewOptions()" [value]="view()" iconOnly="mobile"
              [ariaLabel]="'guideBot.viewLabel' | translate"
              (change)="view.set($any($event))" />
      <div ds-page-actions class="gd__head-actions">
        @if (view() === 'dialog') {
          <ds-button variant="secondary" size="toolbar"
                     [disabled]="store.busy() || !store.messages().length"
                     [ariaLabel]="'guideBot.dialog.new' | translate"
                     (click)="newConversation()">
            <ds-icon ds-button-leading name="add_comment" [size]="18" />
            <span class="ds-label-wide">{{ 'guideBot.dialog.new' | translate }}</span>
          </ds-button>
        } @else {
          @if (canImport()) {
            <input #suiteFile type="file" hidden accept=".xlsx,.csv,.tsv,.json"
                   (change)="importFile(suiteFile)" />
            <ds-button variant="secondary" size="toolbar"
                       [loading]="store.importing()" [disabled]="store.importing() || store.unsettled()"
                       [ariaLabel]="'guideBot.suite.import' | translate"
                       [title]="'guideBot.suite.importHint' | translate"
                       (click)="suiteFile.click()">
              <ds-icon ds-button-leading name="upload_file" [size]="18" />
              <span class="ds-label-wide">{{ 'guideBot.suite.import' | translate }}</span>
            </ds-button>
          }
          <ds-button variant="secondary" size="toolbar"
                     [disabled]="!store.ready() || store.importing() || store.unsettled() || !store.suite()?.tests?.length"
                     [ariaLabel]="'guideBot.suite.export' | translate"
                     (click)="exportCsv()">
            <ds-icon ds-button-leading name="download" [size]="18" />
            <span class="ds-label-wide">{{ 'guideBot.suite.export' | translate }}</span>
          </ds-button>
        }
      </div>

      @if (view() === 'dialog') {
        <section class="gd__dialog">
          <div class="gd__log" #log role="log">
            @for (m of store.messages(); track $index) {
              @if (m.role === 'user') {
                <div class="gd__msg gd__msg--user"><span>{{ m.text }}</span>
                  @if (m.failed) {
                    <div class="gd__test-actions">
                      <span>{{ 'guideBot.askFailed' | translate }}</span>
                      <ds-button size="sm" variant="secondary" [disabled]="store.busy()" (click)="retryQuestion(m)">{{ 'guideBot.retry' | translate }}</ds-button>
                    </div>
                  }
                </div>
              } @else {
                <div class="gd__msg gd__msg--bot">
                  <div class="gd__md ds-md ds-md--flush" [innerHTML]="html(m.text)" (click)="onLinkClick($event)"></div>
                  @if (m.answer; as a) { <ng-container *ngTemplateOutlet="meta; context: { $implicit: a }" /> }
                </div>
              }
            } @empty {
              <div class="gd__empty">
                <ds-icon name="psychology" [size]="32" />
                <p>{{ 'guideBot.dialog.empty' | translate }}</p>
              </div>
            }
            @if (store.busy()) {
              <div class="gd__msg gd__msg--bot gd__thinking">
                <ds-icon name="hourglass_top" [size]="16" />
                @if (store.resetting()) {
                  {{ 'guideBot.resetting' | translate }}
                } @else {
                  <span class="sr-only">{{ 'guideBot.waiting' | translate }}</span>
                  <span aria-hidden="true">{{ 'guideBot.thinking' | translate:{ s: elapsed(store.started()) } }}</span>
                }
              </div>
            }
          </div>
          @if (tooLong()) { <p id="gd-limit" role="alert">{{ 'guideBot.errors.text_too_long' | translate }}</p> }
          <form class="gd__composer" (submit)="send($event)">
            <textarea class="gd__input" name="q" rows="2" [ngModel]="store.draft()" (ngModelChange)="store.draft.set($event)"
                      [attr.aria-invalid]="tooLong()" [attr.aria-describedby]="tooLong() ? 'gd-limit' : null"
                      [placeholder]="'guideBot.dialog.placeholder' | translate"
                      [attr.aria-label]="'guideBot.dialog.placeholder' | translate"
                      (keydown.enter)="onEnter($event)"></textarea>
            <ds-button type="submit" variant="primary" [loading]="store.busy()"
                       [disabled]="store.busy() || tooLong() || !store.draft().trim()"
                       [ariaLabel]="'guideBot.dialog.send' | translate">
              <ds-icon name="send" [size]="18" />
            </ds-button>
          </form>
        </section>
      } @else {
        <section class="gd__suite">
          @if (store.suiteState() === 'error') {
            <div role="alert">{{ 'guideBot.errors.suite' | translate }}
              <ds-button variant="secondary" size="sm" (click)="loadSuite()">{{ 'guideBot.retry' | translate }}</ds-button>
            </div>
          }
          @if (store.resultsState() === 'error') {
            <div role="alert">{{ 'guideBot.errors.results' | translate }}
              <ds-button variant="secondary" size="sm" (click)="loadResults()">{{ 'guideBot.retry' | translate }}</ds-button>
            </div>
          }
          @if (store.ready() && store.suite(); as s) {
            <div class="gd__summary" #suiteTop tabindex="-1" [attr.aria-label]="'guideBot.suite.page' | translate:{ page: page() + 1, pages: pages() }">
              <span class="ds-tabular">{{ 'guideBot.suite.summary' | translate:store.summary() }}</span>
              @for (id of store.failedSaves(); track id) {
                <ds-button size="sm" variant="secondary" (click)="showFailed(id)">
                  {{ 'guideBot.unsaved' | translate }} {{ id }}
                </ds-button>
              }
              @if (s.suite.version) {
                <span class="gd__muted ds-hide-phone">
                  {{ 'guideBot.suite.edition' | translate:{ version: s.suite.version, at: (s.suite.at | date:'dd.MM.yyyy HH:mm') } }}
                </span>
              }
            </div>
            @if (!s.tests.length) {
              <p class="gd__muted">{{ 'guideBot.suite.noTests' | translate }}</p>
            }
            @if (pages() > 1) { <ng-container *ngTemplateOutlet="pager" /> }
            @for (t of pageTests(); track t.id) {
              <ds-card padding="md" class="gd__test">
                <div class="gd__test-head">
                  <ds-chip variant="neutral" size="sm">{{ t.id }}</ds-chip>
                  <span class="gd__muted">{{ t.criterion }}</span>
                  @if (t.retired) {
                    <ds-chip variant="status" size="sm" token="archived">{{ 'guideBot.suite.retired' | translate }}</ds-chip>
                  }
                  @if (result(t.id); as current) {
                    @if (current.question !== t.question) {
                      <ds-chip variant="neutral" size="sm">{{ 'guideBot.outdated' | translate }}</ds-chip>
                    } @else if (current.verdict) {
                      <ds-chip variant="status" size="sm" [token]="current.verdict === 'pass' ? 'done' : 'blocked'">
                        {{ ('guideBot.verdict.' + current.verdict) | translate }}
                      </ds-chip>
                    }
                  }
                </div>
                <p class="gd__question">{{ t.question }}</p>
                <details class="gd__criteria">
                  <summary>{{ 'guideBot.suite.criteria' | translate }}</summary>
                  <dl>
                    @if (t.check) { <dt>{{ 'guideBot.suite.check' | translate }}</dt><dd>{{ t.check }}</dd> }
                    @if (t.expected) { <dt>{{ 'guideBot.suite.expected' | translate }}</dt><dd>{{ t.expected }}</dd> }
                    @if (t.form && t.form !== '—') { <dt>{{ 'guideBot.suite.form' | translate }}</dt><dd>{{ t.form }}</dd> }
                    @if (t.source) { <dt>{{ 'guideBot.suite.source' | translate }}</dt><dd>{{ t.source }}</dd> }
                    @if (t.scenario) { <dt>{{ 'guideBot.suite.scenario' | translate }}</dt><dd>{{ t.scenario }}</dd> }
                    @if (t.origin) { <dt>{{ 'guideBot.suite.origin' | translate }}</dt><dd>{{ t.origin }}</dd> }
                    @if (t.reconcile) { <dt>{{ 'guideBot.suite.reconcile' | translate }}</dt><dd>{{ t.reconcile }}</dd> }
                  </dl>
                </details>
                @if (!t.retired) {
                  <div class="gd__test-actions">
                    <ds-button size="sm" [variant]="result(t.id) ? 'secondary' : 'primary'"
                               [loading]="isRunning(t.id)" [disabled]="isRunning(t.id) || store.pending().has(t.id) || store.importing()" (click)="run(t)">
                      <ds-icon ds-button-leading [name]="result(t.id) ? 'replay' : 'play_arrow'" [size]="16" />
                      {{ (result(t.id) ? 'guideBot.suite.again' : 'guideBot.suite.ask') | translate }}
                    </ds-button>
                    @if (isRunning(t.id)) {
                      <span class="gd__muted" aria-live="off">{{ 'guideBot.thinking' | translate:{ s: elapsed(store.running().get(t.id)) } }}</span>
                    }
                  </div>
                }
                @if (result(t.id); as r) {
                  <div class="gd__answer">
                    @if (r.question !== t.question) {
                      <p>{{ 'guideBot.previous' | translate }} {{ r.question }}</p>
                    }
                    <div class="gd__md ds-md ds-md--flush" [innerHTML]="html(r.answer)" (click)="onLinkClick($event)"></div>
                    <div class="gd__meta">
                      @if (r.kind) {
                        <ds-chip variant="status" size="sm" [token]="kindToken(r.kind)">{{ kindLabel(r.kind) }}</ds-chip>
                      }
                      @if (r.askedAt) { <span class="ds-tabular">{{ r.askedAt | date:'dd.MM.yyyy HH:mm' }}</span> }
                      @if (r.by) { <span>{{ r.by }}</span> }
                    </div>
                  </div>
                  @if (!t.retired && r.question === t.question && !isRunning(t.id) && !store.importing() && !store.conflicts().has(t.id)) {
                    <div class="gd__judge">
                      <ds-seg [manual]="true" [inline]="true" [options]="verdictOptions()" [value]="r.verdict || ''"
                              [ariaLabel]="('guideBot.verdict.label' | translate) + ' ' + t.id"
                              (change)="judge(t, $any($event))" />
                      <input class="gd__comment" type="text" [ngModel]="r.comment || ''" #c
                             [placeholder]="'guideBot.suite.comment' | translate"
                             [attr.aria-label]="('guideBot.suite.comment' | translate) + ' ' + t.id"
                             (blur)="comment(t, c.value)" (keydown.enter)="c.blur()" />
                    </div>
                  } @else if (r.comment) {
                    <p>{{ r.comment }}</p>
                  }
                }
                <div role="status" tabindex="-1" #saveStatus>
                  @if (store.saving().has(t.id)) {
                    {{ 'guideBot.saving' | translate }}
                  } @else if (store.conflicts().has(t.id)) {
                    {{ 'guideBot.errors.result_changed' | translate }}
                    <ds-button variant="secondary" size="sm" (click)="reloadConflict(t.id)">{{ 'guideBot.reload' | translate }}</ds-button>
                  } @else if (store.pending().has(t.id)) {
                    {{ 'guideBot.saveFailed' | translate }}
                    <ds-button variant="secondary" size="sm" (click)="retrySave(t.id)">{{ 'guideBot.retry' | translate }}</ds-button>
                  } @else if (isRunning(t.id)) {
                    <span class="sr-only">{{ 'guideBot.waiting' | translate }}</span>
                  }
                </div>
              </ds-card>
            }
            @if (pages() > 1) { <ng-container *ngTemplateOutlet="pager" /> }
          } @else if (store.suiteState() === 'loading' || store.resultsState() === 'loading') {
            <p class="gd__muted" role="status">{{ 'guideBot.suite.loading' | translate }}</p>
          }
        </section>
      }
    </ds-page>

    <ng-template #pager>
      <nav class="gd__pager" [attr.aria-label]="'guideBot.suite.page' | translate:{ page: page() + 1, pages: pages() }">
        <ds-button variant="ghost" size="sm" [disabled]="page() === 0"
                   [ariaLabel]="'guideBot.suite.prev' | translate" (click)="goPage(page() - 1)">
          <ds-icon name="chevron_left" [size]="18" />
        </ds-button>
        @for (n of pageNumbers(); track n) {
          <ds-button size="sm" [variant]="n === page() ? 'primary' : 'ghost'"
                     [attr.aria-current]="n === page() ? 'page' : null" (click)="goPage(n)">
            <span class="ds-tabular">{{ n + 1 }}</span>
          </ds-button>
        }
        <ds-button variant="ghost" size="sm" [disabled]="page() >= pages() - 1"
                   [ariaLabel]="'guideBot.suite.next' | translate" (click)="goPage(page() + 1)">
          <ds-icon name="chevron_right" [size]="18" />
        </ds-button>
        <span class="gd__muted ds-tabular">{{ 'guideBot.suite.range' | translate:pageRange() }}</span>
      </nav>
    </ng-template>

    <ng-template #meta let-a>
      <div class="gd__meta">
        <ds-chip variant="status" size="sm" [token]="kindToken(a.kind)">{{ kindLabel(a.kind) }}</ds-chip>
        <span class="ds-tabular">{{ 'guideBot.metaLine' | translate:{ calls: a.modelCalls, tools: a.toolCalls, s: (a.durationMs / 1000 | number:'1.1-1') } }}</span>
      </div>
    </ng-template>
  `,
  styles: [`
    .gd__head-actions { display: flex; gap: 0.375rem; margin-left: auto; }
    .gd__muted { color: var(--text-secondary); font-size: 0.8125rem; }

    /* A readable line; the page itself keeps the full width. */
    .gd__dialog { display: flex; flex-direction: column; gap: 0.75rem; flex: 1 1 auto; width: 100%; max-width: 48rem; }
    .gd__log { display: flex; flex-direction: column; gap: 0.75rem; flex: 1 1 auto; min-height: 50dvh; }
    .gd__msg { max-width: 100%; border-radius: var(--radius-md); padding: 0.75rem 0.875rem; overflow-wrap: anywhere; }
    .gd__msg--user { align-self: flex-end; max-width: 85%; background: var(--surface-sunken); white-space: pre-wrap; }
    .gd__msg--bot { align-self: stretch; background: var(--surface-raised); box-shadow: var(--shadow-card); }
    .gd__thinking { display: flex; align-items: center; gap: 0.5rem; color: var(--text-secondary); }
    .gd__empty { display: flex; flex-direction: column; align-items: center; gap: 0.5rem; padding: 3rem 1rem; color: var(--text-secondary); text-align: center; }
    .gd__empty p { margin: 0; max-width: 28rem; }

    .gd__composer {
      position: sticky; bottom: 0; display: flex; gap: 0.5rem; align-items: flex-end;
      padding: 0.5rem 0; background: var(--surface-canvas);
    }
    .gd__input {
      flex: 1 1 auto; min-width: 0; min-height: 40px; max-height: 12rem; resize: vertical;
      padding: 0.5rem 0.625rem; border: 1px solid var(--border-strong); border-radius: var(--radius-sm);
      background: var(--surface-raised); color: var(--text-primary); font: inherit; font-size: 0.9375rem;
    }
    .gd__input:focus-visible, .gd__comment:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }

    .gd__md { min-width: 0; overflow-x: auto; }
    .gd__meta { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin-top: 0.625rem; color: var(--text-secondary); font-size: 0.75rem; }

    .gd__suite { display: flex; flex-direction: column; gap: 0.75rem; }
    .gd__summary { display: flex; flex-wrap: wrap; gap: 0.75rem; align-items: baseline; font-weight: 600; scroll-margin-top: calc(var(--page-head, 0px) + 0.5rem); }
    .gd__question, .gd__criteria, .gd__answer .gd__md { max-width: 48rem; }
    .gd__test { min-width: 0; overflow-wrap: anywhere; }
    .gd__pager { display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem; }
    .gd__pager .gd__muted { font-size: 0.75rem; }
    .gd__test-head { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }
    .gd__question { margin: 0.5rem 0; font-weight: 600; }
    .gd__criteria { font-size: 0.8125rem; color: var(--text-secondary); }
    .gd__criteria summary { cursor: pointer; min-height: 32px; display: flex; align-items: center; }
    .gd__criteria dl { display: grid; grid-template-columns: 1fr; gap: 0.25rem; margin: 0.25rem 0 0; }
    .gd__criteria dt { font-weight: 600; color: var(--text-primary); }
    .gd__criteria dd { margin: 0 0 0.375rem; }
    .gd__test-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin-top: 0.5rem; }
    .gd__answer { margin-top: 0.75rem; padding: 0.75rem; border-radius: var(--radius-md); background: var(--surface-sunken); }
    .gd__judge { display: flex; flex-wrap: wrap; gap: 0.5rem; align-items: center; margin-top: 0.75rem; }
    .gd__comment {
      flex: 1 1 14rem; min-width: 0; height: 40px; padding: 0 0.625rem;
      border: 1px solid var(--border-strong); border-radius: var(--radius-sm);
      background: var(--surface-raised); color: var(--text-primary); font: inherit; font-size: 0.875rem;
    }

    @media (min-width: 768px) {
      .gd__criteria dl { grid-template-columns: 10rem 1fr; column-gap: 0.75rem; }
      .gd__comment { height: 32px; }
    }
  `],
})
export class GuideComponent implements OnInit {
  protected readonly store = inject(GuideBotStore);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);
  private readonly log = viewChild<ElementRef<HTMLElement>>('log');

  protected readonly view = signal<GuideView>('dialog');
  private readonly language = toSignal(this.translate.onLangChange);
  protected readonly narrow = toSignal(inject(BreakpointObserver).observe('(max-width: 767.98px)'));
  protected readonly tooLong = computed(() => Array.from(this.store.draft().trim()).length > 4000);
  private readonly session = inject(SessionStore);
  private readonly suiteTop = viewChild<ElementRef<HTMLElement>>('suiteTop');
  protected readonly canImport = this.session.isGraphEditor;
  protected readonly pageSize = 10;
  protected readonly pages = computed(() => Math.max(1, Math.ceil((this.store.suite()?.tests.length ?? 0) / this.pageSize)));
  protected readonly page = linkedSignal<number, number>({
    source: this.pages,
    computation: (pages, prev) => Math.min(prev?.value ?? 0, pages - 1),
  });
  protected readonly pageTests = computed(() => {
    const start = this.page() * this.pageSize;
    return this.store.suite()?.tests.slice(start, start + this.pageSize) ?? [];
  });
  protected readonly pageNumbers = computed(() => {
    const count = Math.min(3, this.pages());
    const start = Math.max(0, Math.min(this.page() - 1, this.pages() - count));
    return Array.from({ length: count }, (_, i) => start + i);
  });
  protected readonly pageRange = computed(() => {
    const total = this.store.suite()?.tests.length ?? 0;
    const start = this.page() * this.pageSize;
    return { from: total ? start + 1 : 0, to: Math.min(total, start + this.pageSize), total };
  });

  private readonly rendered = signal<Record<string, string>>({});
  private readonly now = signal(Date.now());

  protected elapsed(start?: number | null): number {
    return start ? Math.max(0, Math.floor((this.now() - start) / 1000)) : 0;
  }

  protected readonly viewOptions = computed<DsSegOption<GuideView>[]>(() => {
    this.language();
    return [
      { value: 'dialog', label: this.translate.instant('guideBot.view.dialog'), icon: 'forum' },
      { value: 'suite', label: this.translate.instant('guideBot.view.suite'), icon: 'checklist' },
    ];
  });
  protected readonly verdictOptions = computed<DsSegOption<GuideVerdict>[]>(() => {
    this.language();
    return [
      { value: 'pass', label: this.translate.instant('guideBot.verdict.pass'), icon: 'check_circle' },
      { value: 'fail', label: this.translate.instant('guideBot.verdict.fail'), icon: 'cancel' },
    ];
  });

  constructor() {
    effect(cleanup => {
      if (!this.store.started() && !this.store.running().size) return;
      this.now.set(Date.now());
      const timer = setInterval(() => this.now.set(Date.now()), 1000);
      cleanup(() => clearInterval(timer));
    });
    effect(() => {
      this.store.messages();
      const log = this.log()?.nativeElement;
      queueMicrotask(() => log?.lastElementChild?.scrollIntoView?.({ block: 'nearest' }));
    });
  }

  ngOnInit(): void {
    this.loadSuite();
    this.loadResults();
  }

  protected loadSuite(): void {
    this.store.loadSuite().subscribe({ error: () => this.toast.danger(this.translate.instant('guideBot.errors.suite')) });
  }

  protected loadResults(): void {
    this.store.loadResults().subscribe({ error: () => this.toast.danger(this.translate.instant('guideBot.errors.results')) });
  }

  protected html(text: string): string {
    const cached = this.rendered()[text];
    if (cached !== undefined) return cached;
    renderMarkdown(text).then((h) => this.rendered.update((m) => ({ ...m, [text]: h })));
    return '';
  }

  /** Links in an answer open in a new tab, so the dialog is never lost. */
  protected onLinkClick(ev: MouseEvent): void {
    const a = (ev.target as HTMLElement | null)?.closest?.('a');
    const href = a?.getAttribute('href');
    if (!a || !href) return;
    ev.preventDefault();
    if (/^(https?:|mailto:|\/)/i.test(href)) window.open(href, '_blank', 'noopener');
  }

  protected onEnter(ev: Event): void {
    const k = ev as KeyboardEvent;
    if (k.shiftKey || k.isComposing) return;
    k.preventDefault();
    this.send();
  }

  protected send(ev?: Event): void {
    ev?.preventDefault();
    const text = this.store.draft().trim();
    if (!text || this.store.busy() || this.tooLong()) return;
    this.store.draft.set('');
    this.store.ask(text).subscribe({ error: e => this.failed(e) });
  }

  protected retryQuestion(message: GuideMessage): void {
    this.store.ask(message.text, message).subscribe({ error: e => this.failed(e) });
  }

  protected newConversation(): void {
    this.store.newConversation().subscribe({ error: e => this.failed(e) });
  }

  protected result(id: string): GuideTestResult | undefined {
    return this.store.pending().get(id) ?? this.store.results()[id];
  }

  protected isRunning(id: string): boolean {
    return this.store.running().has(id);
  }

  protected run(t: GuideTest): void {
    this.store.runTest(t).subscribe({ error: e => this.failed(e) });
  }

  protected retrySave(id: string): void {
    this.store.retrySave(id).subscribe({ error: e => this.failed(e) });
  }

  protected judge(t: GuideTest, verdict: GuideVerdict): void {
    this.store.editResult(t, { verdict }).subscribe({ error: e => this.failed(e) });
  }

  protected comment(t: GuideTest, value: string): void {
    const comment = value.trim();
    if ((this.result(t.id)?.comment ?? '') === comment) return;
    this.store.editResult(t, { comment }).subscribe({ error: e => this.failed(e) });
  }

  private readonly injector = inject(Injector);
  private readonly statuses = viewChildren<ElementRef<HTMLElement>>('saveStatus');

  protected showFailed(id: string): void {
    const index = this.store.suite()?.tests.findIndex(t => t.id === id) ?? -1;
    if (index < 0) return;
    this.page.set(Math.floor(index / this.pageSize));
    afterNextRender(() => this.statuses()[index % this.pageSize]?.nativeElement.focus(), { injector: this.injector });
  }

  protected reloadConflict(id: string): void {
    this.store.discard(id);
    this.loadSuite();
    this.loadResults();
  }

  protected goPage(n: number): void {
    this.page.set(Math.max(0, Math.min(n, this.pages() - 1)));
    const top = this.suiteTop()?.nativeElement;
    top?.focus({ preventScroll: true });
    top?.scrollIntoView?.({ block: 'start' });
  }

  protected importFile(input: HTMLInputElement): void {
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;

    this.store.importSuite(file).subscribe({
      next: (m) => {
        this.loadSuite();
        this.toast.success(this.translate.instant('guideBot.suite.imported', {
          version: m.version || file.name, created: m.created, updated: m.updated, unchanged: m.unchanged,
        }));
      },
      error: e => this.failed(e),
    });
  }

  protected exportCsv(): void {
    const s = this.store.suite();
    if (!s || !this.store.ready() || this.store.unsettled() || this.store.importing()) return;
    const blob = new Blob([guideResultsCsv(s.tests, this.store.results())], { type: 'text/csv;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `guide-test-suite-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  }

  protected kindToken(kind: string | undefined): string {
    return guideKindToken(kind);
  }

  protected kindLabel(kind: string | undefined): string {
    const key = `guideBot.kind.${kind || 'error'}`;
    const label = this.translate.instant(key);
    return label === key ? (kind ?? '') : label;
  }

  private failed(e: unknown): void {
    const code = (e as { error?: { code?: string } })?.error?.code;
    const key = code ? `guideBot.errors.${code}` : 'guideBot.errors.generic';
    const msg = this.translate.instant(key);
    this.toast.danger(msg === key ? this.translate.instant('guideBot.errors.generic') : msg);
  }
}
