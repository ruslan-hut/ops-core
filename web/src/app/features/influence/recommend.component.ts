import { ChangeDetectionStrategy, Component, DestroyRef, inject, input, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ToastService } from '../../../ui';
import { InfluenceFormulaSettings, InfluenceDirectoryStore, RecRow, Recommendation } from '../../state/influence.store';
import { countryName, fmt1, fmtN, fmtPct, numOnly, pluralUk } from './ad-table';
import { InfluenceHeadComponent } from './head.component';
import { InfluenceDrawerComponent } from './drawer.component';
import { InfluenceBloggerEditComponent } from './blogger-edit.component';

/**
 * Plan / fact · the pult's Claude recommendations and the draft of their
 * principles (renderPlanning). The pick is the server's
 * (GET /influence/ads/recommend, Recommend in recommend.go); this lays it out
 * as the pult does: a card per country, the goal reached or a table of whom to
 * add, the total, and why the others are left out. A row opens the blogger's
 * card; the add button puts them in the month's plan as the pult's addPlanLine.
 */
@Component({
  selector: 'op-influence-recommend',
  imports: [TranslateModule, InfluenceHeadComponent, InfluenceDrawerComponent, InfluenceBloggerEditComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="inf-band">
      <op-inf-head icon="pie" label="influence.rec.title" sub="influence.rec.sub" />
      @if (yearMode()) {
        <p class="inf-muted rec__p">{{ 'influence.rec.year' | translate }}</p>
      } @else if (recs().length === 0) {
        <p class="inf-muted rec__p">{{ 'influence.rec.none' | translate }}</p>
      } @else {
        @for (r of recs(); track r.country) {
          <div class="rec__card">
            <h3 class="rec__head"><span class="rec__cc">{{ r.country }}</span> {{ cname(r.country) }}</h3>
            @if (r.done) {
              <div class="rec__done">
                <span class="rec__chk" aria-hidden="true">✓</span>
                <span><b>{{ 'influence.rec.doneTitle' | translate }}</b>{{ 'influence.rec.doneText' | translate: { goal: k(r.goalViews ?? 0), plan: k(r.plannedViews) } }}</span>
              </div>
            } @else {
              <p class="rec__sum">{{ sumLine(r) }}</p>
              @if (r.rows.length > 0) {
                <div class="rec__wrap">
                  <table class="inf-tbl rec__tbl">
                    <thead>
                      <tr>
                        <th class="inf-num">{{ 'influence.rec.col.n' | translate }}</th>
                        <th>{{ 'influence.rec.col.blogger' | translate }}</th>
                        <th>{{ 'influence.rec.col.why' | translate }}</th>
                        <th class="inf-num">{{ 'influence.rec.col.views' | translate }}</th>
                        <th class="inf-num">{{ 'influence.rec.col.cpv' | translate }}<br />{{ r.currency }}</th>
                        <th class="inf-num">{{ 'influence.rec.col.budget' | translate }}<br />{{ r.currency }}</th>
                        <th class="inf-num">{{ 'influence.rec.col.content1' | translate }}<br />{{ 'influence.rec.col.content2' | translate }}</th>
                        <th></th>
                      </tr>
                    </thead>
                    <tbody>
                      @for (x of r.rows; track x.bloggerId; let i = $index) {
                        <tr class="inf-click" (click)="openBlogger(x)">
                          <td class="rec__nn inf-num">{{ i + 1 }}</td>
                          <td>
                            <div class="rec__who">
                              <a [href]="igUrl(x)" target="_blank" rel="noopener" (click)="$event.stopPropagation()">{{ '@' + x.handle }}</a>
                              @if (x.name) { <span>{{ x.name }}</span> }
                            </div>
                          </td>
                          <td class="rec__why">{{ why(r, x) }}</td>
                          <td class="inf-num"><b>{{ n(x.views) }}</b><div class="inf-tiny">{{ src(x) }}</div></td>
                          <td class="inf-num">{{ money(x.cpv) }}</td>
                          <td class="inf-num">{{ money(x.price) }}</td>
                          <td class="inf-num">
                            @if (x.content; as c) {
                              <b>{{ f1(c.value) }} ★</b>
                              <div class="inf-tiny">{{ c.manual ? ('influence.rec.manual' | translate) : collab(c.n) }}</div>
                            } @else {
                              <span class="inf-na">—</span>
                            }
                          </td>
                          <td>
                            <button type="button" class="inf-btn inf-btn--acc" [disabled]="adding().has(x.bloggerId)"
                                    (click)="add($event, x)">{{ 'influence.rec.add' | translate }}</button>
                          </td>
                        </tr>
                      }
                    </tbody>
                    <tfoot>
                      <tr>
                        <td class="rec__nn"></td>
                        <td>{{ 'influence.rec.total' | translate }}</td>
                        <td></td>
                        <td class="inf-num"><b>{{ n(r.totalViews) }}</b></td>
                        <td class="inf-num">{{ r.totalCpv != null ? money(r.totalCpv) : '—' }}</td>
                        <td class="inf-num"><b>{{ money(r.totalBudget) }}</b></td>
                        <td></td>
                        <td></td>
                      </tr>
                    </tfoot>
                  </table>
                </div>
              } @else {
                <p class="inf-muted rec__p">{{ 'influence.rec.empty' | translate }}</p>
              }
              @if (skipLine(r); as s) { <p class="inf-tiny rec__skip">{{ s }}</p> }
            }
          </div>
        }
      }
    </section>

    <section class="inf-band">
      <op-inf-head icon="bulb" label="influence.principles.title" sub="influence.principles.sub" />
      <div class="rec__card">
        <ol class="rec__princ">
          @for (p of principles(); track $index) { <li>{{ p }}</li> }
        </ol>
      </div>
    </section>

    @if (bloggerOpen(); as id) {
      <op-inf-drawer [heading]="bloggerTitle()" (closed)="bloggerOpen.set('')" (save)="card.save()">
        <op-influence-blogger-edit #card [bloggerId]="id" (saved)="onBloggerSaved()" (archived)="onBloggerSaved()" />
        <ng-container drawerFoot>
          <button type="button" class="inf-btn inf-btn--solid" [disabled]="card.saving()" (click)="card.save()">
            {{ 'common.save' | translate }}
          </button>
        </ng-container>
      </op-inf-drawer>
    }
  `,
  styles: [`
    :host { display: contents; }
    .rec__p { margin: 0; }
    /* The pult's .card.glass; the table inside it has no panel of its own
       (.tablewrap), unlike a table standing in a band. */
    .rec__card {
      margin-bottom: 12px; padding: 16px 18px; border-radius: 20px;
      background: var(--mk-glass);
      border: 1px solid rgba(255, 255, 255, 0.9);
      box-shadow: var(--mk-rim), var(--mk-lift);
      -webkit-backdrop-filter: var(--mk-blur); backdrop-filter: var(--mk-blur);
    }
    .rec__wrap { overflow-x: auto; border-radius: 20px; padding: 6px 8px; }
    /* The pult's plain .tbl tfoot: bold on a hairline, no fill. */
    .rec__tbl tfoot td { font-weight: 800; border-top: 1px solid rgba(0, 0, 0, 0.1); border-bottom: 0; background: transparent; }
    .rec__head {
      margin: 0 2px 6px; font-size: 14px; font-weight: 800;
      text-transform: uppercase; letter-spacing: 0.04em;
    }
    .rec__cc {
      display: inline-block; min-width: 26px; padding: 0 5px; border-radius: 6px; vertical-align: 1px;
      font-size: 10px; font-weight: 800; line-height: 1.7; letter-spacing: 0.06em; text-align: center;
      background: #EDEDED; color: var(--text-secondary); box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.1);
    }
    .rec__done {
      display: flex; align-items: center; gap: 10px; padding: 10px 14px; border-radius: 14px;
      border: 2px solid #1B6E34; background: #E1F0E5; color: #1B6E34; font-size: 13.5px;
    }
    .rec__chk {
      flex: none; width: 26px; height: 26px; border-radius: 50%; background: #1B6E34; color: #FFFFFF;
      display: inline-flex; align-items: center; justify-content: center; font-size: 15px; font-weight: 800; line-height: 1;
    }
    .rec__sum { margin: 0 0 10px; font-size: 14px; }
    .rec__tbl th { background: #F6F6F6; }
    .rec__tbl th + th, .rec__tbl td + td { border-left: 1px solid rgba(0, 0, 0, 0.1); }
    .rec__tbl tr.inf-click:hover td:first-child { background: #F6F6F6; }
    .rec__tbl tbody td:first-child, .rec__tbl tfoot td:first-child { background: #F6F6F6; }
    .rec__nn { width: 22px; color: var(--text-secondary); font-variant-numeric: tabular-nums; }
    .rec__who { display: flex; flex-direction: column; min-width: 0; }
    .rec__who a { font-weight: 800; color: inherit; text-decoration: none; align-self: flex-start; max-width: 100%; }
    .rec__who a:hover { color: #A71F1F; text-decoration: underline; }
    .rec__who span { color: var(--text-secondary); font-size: 12px; }
    .rec__why { min-width: 220px; max-width: 360px; font-size: 12.5px; color: #000000; }
    .rec__skip { margin: 8px 0 0; }
    .rec__princ { margin: 0; padding-left: 20px; list-style: decimal; line-height: 1.55; font-size: 13.5px; }
    .rec__princ li { margin: 4px 0; }
  `],
})
export class InfluenceRecommendComponent {
  private readonly store = inject(InfluenceDirectoryStore);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);
  private readonly destroyRef = inject(DestroyRef);

  readonly settings = input<InfluenceFormulaSettings | null>(null);
  readonly month = input.required<string>();
  readonly monthLower = input('');
  readonly yearMode = input(false);
  /** The cards, the countries ordered by their Ukrainian name as the pult does. */
  readonly recs = input<Recommendation[]>([]);
  /** A blogger was added to the plan or their card saved: the screen reloads. */
  readonly changed = output<void>();

  protected readonly adding = signal<ReadonlySet<string>>(new Set());
  protected readonly bloggerOpen = signal('');
  private bloggerHandle = '';

  protected principles(): string[] {
    const v = this.translate.instant('influence.principles.items', this.settings() ?? {});
    return Array.isArray(v) ? v : [];
  }

  protected cname(c: string): string { return countryName(c); }
  protected n(v: number): string { return fmtN(Math.round(v)); }
  protected f1(v: number): string { return fmt1(v); }
  protected money(v: number): string { return numOnly(v); }
  protected igUrl(x: RecRow): string { return `https://www.instagram.com/${x.handle}/`; }

  /** The pult's fmtK: whole up to ten thousand, then thousands and millions. */
  protected k(v: number): string {
    const a = Math.abs(v);
    if (a >= 1e6) return fmt1(v / 1e6) + ' ' + this.translate.instant('influence.bloggerCard.mln');
    if (a >= 1e4) return fmt1(v / 1e3) + ' ' + this.translate.instant('influence.bloggerCard.thousand');
    return fmtN(v);
  }

  protected sumLine(r: Recommendation): string {
    const t = (key: string, p?: object) => this.translate.instant('influence.rec.' + key, p);
    if (r.gap == null) return t('noGoal');
    let s = t('gap', { gap: this.k(r.gap) });
    if (r.left != null) s += t('left', { left: numOnly(r.left) + ' ' + r.currency });
    s += '. ' + (r.picked > 0 ? t('picked', { n: r.picked, views: this.k(r.pickedViews) }) : t('nobody'));
    return s;
  }

  protected why(r: Recommendation, x: RecRow): string {
    const t = (key: string, p?: object) => this.translate.instant('influence.rec.why.' + key, p);
    const o: string[] = [];
    if (r.goalCpv) o.push(x.goalDiff <= 0 ? t('below', { pct: fmtPct(-x.goalDiff) }) : t('above', { pct: fmtPct(x.goalDiff) }));
    o.push(x.times
      ? t('worked', { n: x.times, times: t('times.' + pluralUk(x.times)) }) + (x.effective ? t('effective', { n: x.effective }) : '')
      : t('test'));
    if (x.longTerm) o.push(t('longTerm'));
    if (x.recent) o.push(t('recent'));
    return o.join('; ') + '.';
  }

  protected src(x: RecRow): string {
    return this.translate.instant('influence.rec.src.' + x.viewsSrc, { n: x.viewsN ?? 0 });
  }

  protected collab(n: number): string {
    return this.translate.instant('influence.rec.collab.' + pluralUk(n), { n });
  }

  protected skipLine(r: Recommendation): string {
    const parts = (['stop', 'incomplete', 'bad', 'noData'] as const)
      .filter((k) => r.skipped[k] > 0)
      .map((k) => this.translate.instant('influence.rec.skip.' + k, { n: r.skipped[k] }));
    return parts.length ? this.translate.instant('influence.rec.skip.prefix') + parts.join(' · ') : '';
  }

  protected openBlogger(x: RecRow): void {
    this.bloggerHandle = x.handle;
    this.bloggerOpen.set(x.bloggerId);
  }

  protected bloggerTitle(): string { return '@' + this.bloggerHandle; }

  protected onBloggerSaved(): void {
    this.bloggerOpen.set('');
    this.changed.emit();
  }

  private done(id: string): void {
    this.adding.update((s) => { const n = new Set(s); n.delete(id); return n; });
  }

  /** Add to plan: one ad at the month's end, the price and the expected views
   *  the pick was counted with, the deal of the blogger's latest ad. */
  protected add(ev: Event, x: RecRow): void {
    ev.stopPropagation();
    const m = this.month();
    const [y, mo] = m.split('-').map(Number);
    const end = `${m}-${String(new Date(Date.UTC(y, mo, 0)).getUTCDate()).padStart(2, '0')}`;
    this.adding.update((s) => new Set(s).add(x.bloggerId));
    this.store.createAd({
      bloggerId: x.bloggerId, month: m, planFrom: `${m}-01`, plannedDate: end, count: 1,
      price: x.planPrice, currency: x.planCurrency, expectedViews: Math.round(x.views),
      ...(x.deal ? { deal: x.deal } : {}),
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.done(x.bloggerId);
        this.toast.success(this.translate.instant('influence.who.form.added', { h: x.handle, month: this.monthLower() }));
        this.changed.emit();
      },
      error: () => {
        this.done(x.bloggerId);
        this.toast.danger(this.translate.instant('common.error'));
      },
    });
  }
}
