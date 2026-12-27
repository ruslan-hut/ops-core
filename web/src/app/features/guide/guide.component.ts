import { DatePipe, DecimalPipe, NgTemplateOutlet } from '@angular/common';
import {
  Component, ElementRef, OnDestroy, OnInit, computed, effect, inject, signal, viewChild,
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import {
  GuideBotStore, GuideTest, GuideTestResult, GuideVerdict, guideKindToken, guideResultsCsv,
} from '../../state/guide-bot.store';
import { SessionStore } from '../../state/session.store';
import { renderMarkdown } from '../../../ui/file-view';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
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
  standalone: true,
  imports: [
    DatePipe, DecimalPipe, NgTemplateOutlet, FormsModule, TranslateModule,
    ButtonComponent, CardComponent, ChipComponent, EyebrowComponent, IconComponent, SegComponent,
  ],
  template: `
    <div class="gd">
      <header class="gd__head">
        <div class="gd__title-wrap">
          <ds-eyebrow domain="admin" class="ds-hide-phone" />
          <h1 class="ds-h1 gd__title">{{ 'guideBot.title' | translate }}</h1>
        </div>
        <ds-seg [inline]="true" [options]="viewOptions()" [value]="view()" iconOnly="mobile"
                [ariaLabel]="'guideBot.viewLabel' | translate"
                (change)="view.set($any($event))" />
        @if (view() === 'dialog') {
          <ds-button variant="secondary" size="sm" class="gd__head-action"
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
            <ds-button variant="secondary" size="sm" class="gd__head-action"
                       [loading]="importing()" [disabled]="importing()"
                       [ariaLabel]="'guideBot.suite.import' | translate"
                       [title]="'guideBot.suite.importHint' | translate"
                       (click)="suiteFile.click()">
              <ds-icon ds-button-leading name="upload_file" [size]="18" />
              <span class="ds-label-wide">{{ 'guideBot.suite.import' | translate }}</span>
            </ds-button>
          }
          <ds-button variant="secondary" size="sm"
                     [disabled]="!store.suite()?.tests?.length"
                     [ariaLabel]="'guideBot.suite.export' | translate"
                     (click)="exportCsv()">
            <ds-icon ds-button-leading name="download" [size]="18" />
            <span class="ds-label-wide">{{ 'guideBot.suite.export' | translate }}</span>
          </ds-button>
        }
      </header>

      @if (view() === 'dialog') {
        <section class="gd__dialog">
          <div class="gd__log" #log aria-live="polite">
            @for (m of store.messages(); track $index) {
              @if (m.role === 'user') {
                <div class="gd__msg gd__msg--user">{{ m.text }}</div>
              } @else {
                <div class="gd__msg gd__msg--bot">
                  <div class="gd__md" [innerHTML]="html(m.text)" (click)="onLinkClick($event)"></div>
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
                {{ 'guideBot.thinking' | translate:{ s: elapsed() } }}
              </div>
            }
          </div>
          <form class="gd__composer" (submit)="send($event)">
            <textarea class="gd__input" name="q" rows="2" [(ngModel)]="draft"
                      [placeholder]="'guideBot.dialog.placeholder' | translate"
                      [attr.aria-label]="'guideBot.dialog.placeholder' | translate"
                      (keydown.enter)="onEnter($event)"></textarea>
            <ds-button type="submit" variant="primary" [loading]="store.busy()"
                       [disabled]="store.busy() || !draft.trim()"
                       [ariaLabel]="'guideBot.dialog.send' | translate">
              <ds-icon name="send" [size]="18" />
            </ds-button>
          </form>
        </section>
      } @else {
        <section class="gd__suite">
          @if (store.suite(); as s) {
            <div class="gd__summary" #suiteTop>
              <span class="ds-tabular">{{ 'guideBot.suite.summary' | translate:store.summary() }}</span>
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
              <ds-card padding="md" class="gd__test" [class.gd__test--retired]="t.retired">
                <div class="gd__test-head">
                  <ds-chip variant="neutral" size="sm">{{ t.id }}</ds-chip>
                  <span class="gd__muted">{{ t.criterion }}</span>
                  @if (t.retired) {
                    <ds-chip variant="status" size="sm" token="archived">{{ 'guideBot.suite.retired' | translate }}</ds-chip>
                  }
                  @if (result(t.id)?.verdict; as v) {
                    <ds-chip variant="status" size="sm" [token]="v === 'pass' ? 'done' : 'blocked'">
                      {{ ('guideBot.verdict.' + v) | translate }}
                    </ds-chip>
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
                <div class="gd__test-actions">
                  <ds-button size="sm" [variant]="result(t.id) ? 'secondary' : 'primary'"
                             [loading]="isRunning(t.id)" [disabled]="isRunning(t.id)" (click)="run(t)">
                    <ds-icon ds-button-leading [name]="result(t.id) ? 'replay' : 'play_arrow'" [size]="16" />
                    {{ (result(t.id) ? 'guideBot.suite.again' : 'guideBot.suite.ask') | translate }}
                  </ds-button>
                  @if (isRunning(t.id)) {
                    <span class="gd__muted">{{ 'guideBot.thinking' | translate:{ s: elapsed() } }}</span>
                  }
                </div>
                @if (result(t.id); as r) {
                  <div class="gd__answer">
                    <div class="gd__md" [innerHTML]="html(r.answer)" (click)="onLinkClick($event)"></div>
                    <div class="gd__meta">
                      @if (r.kind) {
                        <ds-chip variant="status" size="sm" [token]="kindToken(r.kind)">{{ kindLabel(r.kind) }}</ds-chip>
                      }
                      @if (r.askedAt) { <span class="ds-tabular">{{ r.askedAt | date:'dd.MM.yyyy HH:mm' }}</span> }
                      @if (r.by) { <span>{{ r.by }}</span> }
                    </div>
                  </div>
                  <div class="gd__judge">
                    <ds-seg [manual]="true" [inline]="true" [options]="verdictOptions()" [value]="r.verdict || ''"
                            [ariaLabel]="'guideBot.verdict.label' | translate"
                            (change)="judge(t, $any($event))" />
                    <input class="gd__comment" type="text" [ngModel]="r.comment || ''" #c
                           [placeholder]="'guideBot.suite.comment' | translate"
                           [attr.aria-label]="'guideBot.suite.comment' | translate"
                           (blur)="comment(t, c.value)" (keydown.enter)="c.blur()" />
                  </div>
                }
              </ds-card>
            }
            @if (pages() > 1) { <ng-container *ngTemplateOutlet="pager" /> }
          } @else {
            <p class="gd__muted">{{ 'guideBot.suite.loading' | translate }}</p>
          }
        </section>
      }
    </div>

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
    .gd { display: flex; flex-direction: column; gap: 1rem; padding: 1rem; max-width: 56rem; margin: 0 auto; min-height: 100%; }
    .gd__head { display: flex; align-items: center; gap: 0.75rem; flex-wrap: wrap; }
    .gd__title-wrap { flex: 1 1 auto; min-width: 0; }
    .gd__title { margin: 0; }
    .gd__muted { color: var(--text-secondary); font-size: 0.8125rem; }

    .gd__dialog { display: flex; flex-direction: column; gap: 0.75rem; flex: 1 1 auto; }
    .gd__log { display: flex; flex-direction: column; gap: 0.75rem; flex: 1 1 auto; }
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

    .gd__md { font-size: 0.9375rem; line-height: 1.55; }
    .gd__md > :first-child { margin-top: 0; }
    .gd__md > :last-child { margin-bottom: 0; }
    .gd__md p, .gd__md ul, .gd__md ol, .gd__md table, .gd__md blockquote { margin: 0 0 0.625em; }
    .gd__md ul, .gd__md ol { padding-left: 1.25rem; }
    .gd__md h1, .gd__md h2, .gd__md h3, .gd__md h4 { font-size: 1rem; margin: 0.875em 0 0.375em; }
    .gd__md a { color: var(--accent); }
    .gd__md code { font-size: 0.875em; background: var(--surface-sunken); border-radius: var(--radius-sm); padding: 0 0.25em; }
    .gd__md table { border-collapse: collapse; display: block; overflow-x: auto; }
    .gd__md th, .gd__md td { padding: 0.25rem 0.5rem; border-bottom: 1px solid var(--border-subtle); text-align: left; }
    .gd__meta { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin-top: 0.625rem; color: var(--text-secondary); font-size: 0.75rem; }

    .gd__suite { display: flex; flex-direction: column; gap: 0.75rem; }
    .gd__summary { display: flex; flex-wrap: wrap; gap: 0.75rem; align-items: baseline; font-weight: 600; }
    .gd__note { margin: 0; color: var(--text-secondary); font-size: 0.8125rem; }
    .gd__test--retired { opacity: 0.65; }
    .gd__pager { display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem; }
    .gd__pager .gd__muted { margin-left: 0.5rem; }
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
      .gd { padding: 1.5rem; }
      .gd__criteria dl { grid-template-columns: 10rem 1fr; column-gap: 0.75rem; }
      .gd__comment { height: 32px; }
    }
  `],
})
export class GuideComponent implements OnInit, OnDestroy {
  protected readonly store = inject(GuideBotStore);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);
  private readonly log = viewChild<ElementRef<HTMLElement>>('log');

  protected readonly view = signal<GuideView>('dialog');
  protected draft = '';

  private readonly session = inject(SessionStore);
  private readonly suiteTop = viewChild<ElementRef<HTMLElement>>('suiteTop');
  /** Loading a suite edition is the graph editors' (and admins') job. */
  protected readonly canImport = this.session.isGraphEditor;
  protected readonly importing = signal(false);

  /** The suite in pages of ten, in key order (the store sorts). */
  protected readonly pageSize = 10;
  protected readonly page = signal(0);
  protected readonly pages = computed(() => Math.max(1, Math.ceil((this.store.suite()?.tests.length ?? 0) / this.pageSize)));
  protected readonly pageTests = computed(() => {
    const tests = this.store.suite()?.tests ?? [];
    const p = Math.min(this.page(), this.pages() - 1);
    return tests.slice(p * this.pageSize, (p + 1) * this.pageSize);
  });
  protected readonly pageNumbers = computed(() => Array.from({ length: this.pages() }, (_, i) => i));
  protected readonly pageRange = computed(() => {
    const total = this.store.suite()?.tests.length ?? 0;
    const p = Math.min(this.page(), this.pages() - 1);
    return { from: total ? p * this.pageSize + 1 : 0, to: Math.min(total, (p + 1) * this.pageSize), total };
  });

  /** Rendered Markdown per answer text — renderMarkdown is async (lazy
   *  `marked`), so the template reads a cache filled on demand. */
  private readonly rendered = signal<Record<string, string>>({});

  /** Seconds since the oldest pending question, for the "thinking" line. */
  protected readonly elapsed = signal(0);
  private tick: ReturnType<typeof setInterval> | null = null;
  private pendingSince = 0;

  protected readonly viewOptions = computed<DsSegOption<GuideView>[]>(() => [
    { value: 'dialog', label: this.translate.instant('guideBot.view.dialog'), icon: 'forum' },
    { value: 'suite', label: this.translate.instant('guideBot.view.suite'), icon: 'checklist' },
  ]);
  protected readonly verdictOptions = computed<DsSegOption<GuideVerdict>[]>(() => [
    { value: 'pass', label: this.translate.instant('guideBot.verdict.pass'), icon: 'check_circle' },
    { value: 'fail', label: this.translate.instant('guideBot.verdict.fail'), icon: 'cancel' },
  ]);

  constructor() {
    // Keep the newest message in view and drive the elapsed counter while
    // anything is being answered.
    effect(() => {
      const waiting = this.store.busy() || this.store.running().size > 0;
      this.store.messages();
      if (waiting && !this.tick) {
        this.pendingSince = Date.now();
        this.elapsed.set(0);
        this.tick = setInterval(() => this.elapsed.set(Math.round((Date.now() - this.pendingSince) / 1000)), 1000);
      } else if (!waiting && this.tick) {
        clearInterval(this.tick);
        this.tick = null;
      }
      queueMicrotask(() => {
        const el = this.log()?.nativeElement;
        const last = el?.lastElementChild as HTMLElement | null | undefined;
        last?.scrollIntoView?.({ block: 'nearest' });
      });
    });
  }

  ngOnInit(): void {
    this.store.loadSuite().subscribe({ error: () => this.toast.danger(this.translate.instant('guideBot.errors.suite')) });
    this.store.loadResults().subscribe({ error: () => this.toast.danger(this.translate.instant('guideBot.errors.results')) });
  }

  ngOnDestroy(): void {
    if (this.tick) clearInterval(this.tick);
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
    const text = this.draft.trim();
    if (!text || this.store.busy()) return;
    this.draft = '';
    this.store.ask(text).subscribe({ error: (e) => this.failed(e) });
  }

  protected newConversation(): void {
    this.store.newConversation()?.subscribe({ error: (e) => this.failed(e) });
  }

  protected result(id: string): GuideTestResult | undefined {
    return this.store.results()[id];
  }

  protected isRunning(id: string): boolean {
    return this.store.running().has(id);
  }

  protected run(t: GuideTest): void {
    this.store.runTest(t).subscribe({ error: (e) => this.failed(e) });
  }

  protected judge(t: GuideTest, verdict: GuideVerdict): void {
    const r = this.result(t.id);
    if (!r) return;
    this.store.saveResult(t.id, { ...this.body(r), verdict }).subscribe({ error: (e) => this.failed(e) });
  }

  protected comment(t: GuideTest, value: string): void {
    const r = this.result(t.id);
    if (!r || (r.comment ?? '') === value.trim()) return;
    this.store.saveResult(t.id, { ...this.body(r), comment: value }).subscribe({ error: (e) => this.failed(e) });
  }

  protected goPage(n: number): void {
    this.page.set(Math.max(0, Math.min(n, this.pages() - 1)));
    this.suiteTop()?.nativeElement.scrollIntoView?.({ block: 'start' });
  }

  protected importFile(input: HTMLInputElement): void {
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    this.importing.set(true);
    this.store.importSuite(file).subscribe({
      next: (m) => {
        this.importing.set(false);
        this.toast.success(this.translate.instant('guideBot.suite.imported', {
          version: m.version || file.name, created: m.created, updated: m.updated, unchanged: m.unchanged,
        }));
      },
      error: (e) => { this.importing.set(false); this.failed(e); },
    });
  }

  protected exportCsv(): void {
    const s = this.store.suite();
    if (!s) return;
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

  private body(r: { question: string; answer: string; kind?: string; verdict?: GuideVerdict; comment?: string; askedAt?: string }) {
    return {
      question: r.question, answer: r.answer, kind: r.kind ?? '',
      verdict: r.verdict ?? '' as GuideVerdict, comment: r.comment ?? '', askedAt: r.askedAt,
    };
  }

  private failed(e: unknown): void {
    const code = (e as { error?: { code?: string } })?.error?.code;
    const key = code ? `guideBot.errors.${code}` : 'guideBot.errors.generic';
    const msg = this.translate.instant(key);
    this.toast.danger(msg === key ? this.translate.instant('guideBot.errors.generic') : msg);
  }
}
