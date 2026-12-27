import { ChangeDetectionStrategy, ChangeDetectorRef, Component, DestroyRef, OnInit, computed, inject, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ConfirmService, ToastService } from '../../../ui';
import {
  Ad, Blogger, BloggerCard, ClaudeViews, INFLUENCE_CURRENCIES, InfluenceDirectoryStore, Romi, Shipping,
} from '../../state/influence.store';
import { SHIP_FIELDS, ShipField, parseShip } from '../../shared/ship-parse';
import { kindLabelKey } from './ad-kind';
import { countryName, fmtDs, fmtN, numOnly } from './ad-table';
import { num } from './ad-card.component';

/** A rename onto a handle another card holds — the pult asks to merge. */
interface MergeAsk { handle: string; ads: number; requests: number }

/** The pult's CUR_BY_COUNTRY: the currency a country's bloggers quote in. */
const CURRENCY_BY_COUNTRY: Record<string, string> = {
  UA: 'UAH', PL: 'PLN', CZ: 'CZK', RO: 'RON', HU: 'HUF', KZ: 'KZT', MD: 'MDL', GE: 'GEL', GB: 'GBP', US: 'USD', CA: 'USD',
};

/** What a card must have before the blogger gets a new ad (REQ in the pult). */
type Req = BloggerCard['missing'][number];

/**
 * Marketing · one blogger's card, the pult's openBlogger field for field and
 * in its order: the request to Claude, Instagram with the link to the page,
 * name, status, type, country and contact, the selection check, then
 * followers and views, terms, delivery details and the results of past ads.
 * Required fields left empty are red, and the card says what it lacks.
 *
 * The list opens it in the section's drawer (Tc67db046); the route
 * /influence/bloggers/:id keeps it on a screen of its own for links. In the
 * drawer its actions are the drawer's foot: save(), newAd(), archive().
 *
 * Three things differ from the pult on purpose. The promo code is the
 * blogger's (C9), so it sits with the terms. Delivery details are sealed
 * (I4): they open with a press that leaves a trace. ROMI by promo code over a
 * period (T68009ef5) follows the results. The fields the pult dropped from
 * its card (city, niche, other prices, experience, notes) are kept as they
 * are and travel back unchanged.
 */
@Component({
  selector: 'op-influence-blogger-edit',
  imports: [FormsModule, TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="be" [class.be--page]="!embedded()">
      @if (!embedded()) {
        <div class="be__top">
          <button type="button" class="inf-btn inf-btn--ghost" (click)="back()">{{ 'influence.bloggers.back' | translate }}</button>
        </div>
      }

      @if (!isNew() && missing().length) {
        <div class="inf-banner inf-banner--bad">
          <b>{{ 'influence.bloggerCard.incomplete' | translate }} </b>{{ 'influence.bloggerCard.incompleteText' | translate: { fields: missingText(missing()) } }}
        </div>
      }
      @if (!isNew()) {
        <div class="be__claude">
          <button type="button" class="inf-btn inf-btn--ghost" (click)="askClaude()">{{ 'influence.bloggerCard.askClaude' | translate }}</button>
        </div>
      }

      <div class="inf-form">
        <div class="inf-form inf-fbox inf-fbox--top">
          <label class="inf-w2" [class.inf-miss]="!!handleError()">
            <span>Instagram *</span>
            <input [placeholder]="'influence.bloggerCard.handlePh' | translate" [(ngModel)]="handle" />
            <span class="inf-hint">{{ (isNew() ? 'influence.bloggerCard.handleHintNew' : 'influence.bloggerCard.handleHint') | translate }}</span>
          </label>
          @if (!isNew()) {
            <div class="inf-w2">
              <a class="inf-btn" [href]="igUrl()" target="_blank" rel="noopener">{{ 'influence.bloggerCard.openIg' | translate }}</a>
            </div>
          } @else {
            <label class="inf-w2 be__ask">
              <input type="checkbox" [(ngModel)]="askOnCreate" />
              <span>{{ 'influence.bloggerCard.askOnCreate' | translate }}</span>
            </label>
          }
          <label>
            <span>{{ 'influence.bloggerCard.name' | translate }}</span>
            <input [placeholder]="'influence.bloggerCard.namePh' | translate" [(ngModel)]="form.name" />
          </label>
          <label>
            <span>{{ 'influence.bloggerCard.status' | translate }}</span>
            <select [(ngModel)]="form.status">
              <option value="">{{ 'influence.bloggerCard.statusNone' | translate }}</option>
              @for (s of statuses; track s) { <option [value]="s">{{ 'influence.bloggerCard.statuses.' + s | translate }}</option> }
            </select>
          </label>
          <label>
            <span>{{ 'influence.bloggerCard.type' | translate }}</span>
            <select [(ngModel)]="form.type">
              <option value="">{{ 'influence.bloggerCard.typeNone' | translate }}</option>
              @for (t of types; track t) { <option [value]="t">{{ 'influence.bloggerCard.types.' + t | translate }}</option> }
            </select>
            <span class="inf-hint">{{ 'influence.bloggerCard.typeHint' | translate }}</span>
          </label>
          <label [class.inf-miss]="miss('country')">
            <span>{{ 'influence.bloggerCard.country' | translate }} *</span>
            <select [(ngModel)]="form.country" (ngModelChange)="onCountry()">
              <option value="">{{ 'influence.adCard.countryNone' | translate }}</option>
              @for (c of countryList(); track c) { <option [value]="c">{{ cname(c) }}</option> }
            </select>
          </label>
          <label>
            <span>{{ 'influence.bloggerCard.contact' | translate }}</span>
            <input [placeholder]="'influence.bloggerCard.contactPh' | translate" [(ngModel)]="form.contact" />
            <span class="inf-hint">{{ 'influence.bloggerCard.contactHint' | translate }}</span>
          </label>
          @if (card()?.criteria?.length) {
            <div class="inf-w2 inf-chips">
              <span class="inf-tiny">{{ 'influence.bloggerCard.criteria' | translate }}</span>
              @for (c of card()!.criteria; track c.key) {
                <span [class]="'inf-pill' + (c.na ? '' : c.ok ? ' inf-pill--ok' : ' inf-pill--bad')">
                  {{ c.na ? '? ' : c.ok ? '&#x2713; ' : '&#x2717; ' }}{{ 'influence.bloggerCard.crit.' + c.key | translate: { min: n0(c.min) } }}
                </span>
              }
            </div>
          }
        </div>

        <div class="inf-form inf-fbox">
          <div class="inf-sect">{{ 'influence.bloggerCard.audienceSect' | translate }}</div>
          <label [class.inf-miss]="miss('followers')">
            <span>{{ 'influence.bloggerCard.followers' | translate }} *</span>
            <input inputmode="numeric" [(ngModel)]="followers" />
            @if (form.followersAt) {
              <span class="inf-hint">{{ 'influence.bloggerCard.followersSrc' | translate: { src: srcText() } }}</span>
            }
          </label>
          <label [class.inf-miss]="miss('avgViews')">
            <span>{{ 'influence.bloggerCard.avgViews' | translate }} *</span>
            <input inputmode="numeric" [(ngModel)]="avgViews" />
            <span class="inf-hint">{{ 'influence.bloggerCard.avgViewsHint' | translate }}</span>
          </label>
          <div class="inf-lblock">
            <span>{{ 'influence.bloggerCard.claudeViews' | translate }}</span>
            <div class="inf-ro-val">
              @if (form.claudeViews; as c) {
                <b>{{ n0(c.avg) }}</b>
                <span class="inf-tiny">{{ claudeText(c) }}</span>
              } @else {
                <span class="inf-muted">—</span>
                <span class="inf-tiny">{{ 'influence.bloggerCard.claudeViewsHint' | translate }}</span>
              }
            </div>
          </div>
          <div class="inf-lblock">
            <span>{{ 'influence.bloggerCard.er' | translate }}</span>
            <div class="inf-ro-val">
              @if (form.er) {
                <b>{{ f1(form.er) }} %</b>
                <span class="inf-tiny">{{ 'influence.bloggerCard.erFromTable' | translate }}</span>
              } @else {
                <span class="inf-muted">{{ 'influence.bloggerCard.erNone' | translate }}</span>
              }
            </div>
          </div>
          <label>
            <span>{{ 'influence.bloggerCard.tiktok' | translate }}</span>
            <input inputmode="numeric" [(ngModel)]="tiktok" />
          </label>
        </div>

        <div class="inf-form inf-fbox">
          <div class="inf-sect">{{ 'influence.bloggerCard.termsSect' | translate }}</div>
          <label>
            <span>{{ 'influence.bloggerCard.currency' | translate }}</span>
            <select [(ngModel)]="form.currency">
              @for (c of currencies; track c) { <option [value]="c">{{ c }}</option> }
            </select>
          </label>
          @if (card()?.price; as p) {
            <label [class.inf-miss]="miss('price')">
              <span>{{ 'influence.bloggerCard.priceUah' | translate: { base: p.currency } }} *</span>
              <input class="inf-roin" readonly [value]="n0(p.value)" />
              <span class="inf-hint">{{ 'influence.bloggerCard.priceFromAd' | translate: { at: dmy(p.at) } }}</span>
            </label>
          } @else {
            <label [class.inf-miss]="miss('price')">
              <span>{{ 'influence.bloggerCard.price' | translate }} *</span>
              <input inputmode="decimal" [(ngModel)]="priceReels" />
              <span class="inf-hint">{{ 'influence.bloggerCard.priceHint' | translate }}</span>
            </label>
          }
          <label class="inf-w2">
            <span>{{ 'influence.bloggerCard.priceNote' | translate }}</span>
            <textarea [(ngModel)]="form.priceNote"></textarea>
            <span class="inf-hint">{{ 'influence.bloggerCard.priceNoteHint' | translate }}</span>
          </label>
          <label class="inf-w2">
            <span>{{ 'influence.bloggers.field.promo' | translate }}</span>
            <input [(ngModel)]="form.promoCode" />
            <span class="inf-hint">{{ 'influence.bloggers.help.promo' | translate }}</span>
          </label>
        </div>

        <div class="inf-form inf-fbox">
          <div class="inf-sect">
            {{ 'influence.bloggerCard.shipSect' | translate }}{{ form.shipAt ? (' · ' + ('influence.bloggerCard.shipUpdated' | translate: { at: dmy(form.shipAt) })) : '' }}
          </div>
          @if (isNew()) {
            <div class="inf-w2 inf-hint">{{ 'influence.bloggerCard.shipAfterCreate' | translate }}</div>
          } @else if (!shippingOpen()) {
            <div class="inf-w2 be__sealed">
              <span class="inf-hint">{{ 'influence.bloggers.shippingSealed' | translate }}</span>
              <button type="button" class="inf-btn inf-btn--ghost" (click)="openShipping()">{{ 'influence.bloggers.shippingShow' | translate }}</button>
            </div>
          } @else {
            <div class="inf-w2 be__shiped">
              <div class="be__shiprow">
                <textarea class="be__raw" [placeholder]="'influence.bloggerCard.shipRawPh' | translate" [(ngModel)]="ship.raw"
                  (keydown.enter)="onRawEnter($event)"></textarea>
                <button type="button" class="inf-btn inf-btn--solid" (click)="useRaw()">{{ 'influence.bloggerCard.shipUse' | translate }}</button>
              </div>
              @if (shipStatus(); as s) { <div class="inf-tiny be__shipstt">{{ s | translate }}</div> }
              <div class="inf-form inf-form--inline be__shipf">
                @for (k of shipFields; track k) {
                  <label [class.inf-w2]="k === 'note' || k === 'addr'" [class.be__shipnote]="k === 'note'">
                    <span>{{ k === 'note' ? '&#x2757; ' : '' }}{{ 'influence.bloggerCard.ship.' + k | translate }}</span>
                    <input [attr.inputmode]="k === 'phone' || k === 'code' ? 'tel' : k === 'email' ? 'email' : null" [(ngModel)]="ship[k]" />
                  </label>
                }
              </div>
            </div>
          }
        </div>
      </div>

      @if (!isNew()) {
        <div class="be__res">
          <div class="be__sect">{{ 'influence.bloggerCard.results' | translate }}</div>
          @if (ads().length) {
            <div class="be__tablewrap">
              <table class="inf-tbl be__restbl">
                <thead>
                  <tr>
                    <th>{{ 'influence.bloggerCard.res.date' | translate }}</th>
                    <th>{{ 'influence.bloggerCard.res.ad' | translate }}</th>
                    <th class="inf-num">{{ 'influence.bloggerCard.res.cost1' | translate }}<br />{{ 'influence.bloggerCard.res.cost2' | translate: { base: ads()[0].base } }}</th>
                    <th class="inf-num">{{ 'influence.bloggerCard.res.views' | translate }}</th>
                    <th class="inf-num">{{ 'influence.bloggerCard.res.cpv1' | translate }}<br />{{ 'influence.bloggerCard.res.cpv2' | translate: { base: ads()[0].base } }}</th>
                    <th>{{ 'influence.bloggerCard.res.content1' | translate }}<br />{{ 'influence.bloggerCard.res.content2' | translate }}</th>
                    <th>{{ 'influence.bloggerCard.res.score1' | translate }}<br />{{ 'influence.bloggerCard.res.score2' | translate }}</th>
                  </tr>
                </thead>
                <tbody>
                  @for (a of ads(); track a.id) {
                    <tr class="inf-click" [title]="'influence.drawer.newWindow' | translate" (click)="openAd(a)">
                      <td>
                        @if (a.publishedAt) { {{ dmyShort(a.publishedAt) }} }
                        @else { <span class="inf-na">{{ a.month.slice(5, 7) }}.{{ a.month.slice(0, 4) }}</span> }
                        @if (kindKey(a.kind); as kk) { <div class="inf-tiny">{{ kk | translate }}</div> }
                      </td>
                      <td>
                        @if (a.postUrl) {
                          <a [href]="a.postUrl" target="_blank" rel="noopener" (click)="$event.stopPropagation()">{{ 'influence.bloggerCard.res.reel' | translate }}</a>
                        } @else {
                          <span class="inf-na">{{ (out(a) ? 'influence.bloggerCard.res.searching' : 'influence.bloggerCard.res.none') | translate }}</span>
                        }
                      </td>
                      <td class="inf-num">@if (a.cost) { {{ sum(a.cost) }} } @else { <span class="inf-na">—</span> }</td>
                      <td class="inf-num">@if (a.measuredFact?.views) { {{ k(a.measuredFact!.views!) }} } @else { <span class="inf-na">—</span> }</td>
                      <td class="inf-num">@if (a.factCpv) { <b>{{ price(a.factCpv) }}</b> } @else { <span class="inf-na">—</span> }</td>
                      <td>@if (a.contentScore) { {{ a.contentScore }} &#x2605; } @else { <span class="inf-na">—</span> }</td>
                      <td>
                        @if (a.score?.value) {
                          <span [class]="'inf-pill inf-pill--' + tone(a.score!.value)">{{ a.score!.preliminary ? '&#x2248; ' : '' }}{{ f1(a.score!.value) }} / 10</span>
                        } @else if (a.stage !== 'planned' && a.stage !== 'cancelled' && !out(a)) {
                          <span class="inf-pill inf-pill--acc">{{ 'influence.ads.stage.' + a.stage | translate }}</span>
                        } @else { <span class="inf-na">—</span> }
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>
          } @else {
            <p class="inf-muted">{{ 'influence.bloggerCard.noAds' | translate }}</p>
          }
        </div>

        @if (form.promoCode) {
          <div class="be__res">
            <div class="be__sect">{{ 'influence.bloggers.sections.romi' | translate }}</div>
            <div class="inf-form inf-form--inline">
              <label>
                <span>{{ 'influence.bloggers.romi.from' | translate }}</span>
                <input type="date" [(ngModel)]="romiFrom" />
              </label>
              <label>
                <span>{{ 'influence.bloggers.romi.to' | translate }}</span>
                <input type="date" [(ngModel)]="romiTo" />
              </label>
              <div class="inf-w2">
                <button type="button" class="inf-btn inf-btn--ghost" (click)="loadRomi()">{{ 'influence.bloggers.romi.show' | translate }}</button>
              </div>
            </div>
            @if (romi(); as r) {
              <p class="be__romi">
                <b>ROMI {{ r.known ? n0(r.value || 0) + ' %' : '—' }}</b>
                <span class="inf-muted"> · {{ 'influence.bloggers.romi.adCost' | translate }} {{ n0(r.adCost) }} · {{ r.ads }}
                  · {{ 'influence.bloggers.romi.documents' | translate }} {{ r.documents }} / {{ r.returns }}</span>
                @if (r.financials) {
                  <span class="inf-muted"> · {{ 'influence.bloggers.romi.profit' | translate }} {{ n0(r.profit || 0) }}
                    · {{ 'influence.bloggers.romi.revenue' | translate }} {{ n0(r.revenue || 0) }}</span>
                } @else {
                  <span class="inf-muted"> · {{ 'influence.bloggers.romi.hidden' | translate }}</span>
                }
              </p>
            }
          </div>
        }
      }

      @if (form.source?.length) {
        <p class="inf-tiny">{{ 'influence.bloggerCard.source' | translate: { src: form.source!.join(', ') } }}</p>
      }
      @if (stampText(); as s) { <div class="inf-stamp">{{ s }}</div> }
      @if (error(); as e) { <div class="inf-msg inf-msg--err" role="alert">{{ e }}</div> }
      @if (mergeAsk(); as m) {
        <div class="inf-msg inf-msg--err be__ask-merge" role="alert">
          <b>{{ 'influence.bloggerCard.mergeTaken' | translate: { h: m.handle } }} </b>{{ 'influence.bloggerCard.mergeText' | translate: { h: m.handle, n: m.ads, r: m.requests } }}
          <div class="be__confirm">
            <button type="button" class="inf-btn inf-btn--solid" [disabled]="saving()" (click)="save(true, true)">{{ 'influence.bloggerCard.mergeDo' | translate }}</button>
            <button type="button" class="inf-btn inf-btn--ghost" (click)="mergeAsk.set(null)">{{ 'influence.bloggerCard.mergeCancel' | translate }}</button>
          </div>
        </div>
      }
      @if (asking()) {
        <div class="inf-msg inf-msg--err be__ask-incomplete" role="alert">
          <b>{{ 'influence.bloggerCard.incomplete' | translate }} </b>{{ 'influence.bloggerCard.saveIncomplete' | translate: { fields: missingText(localMissing()) } }}
          <div class="be__confirm">
            <span>{{ 'influence.bloggerCard.whatNow' | translate }}</span>
            <button type="button" class="inf-btn inf-btn--solid" (click)="fillNow()">{{ 'influence.bloggerCard.fillNow' | translate }}</button>
            <button type="button" class="inf-btn inf-btn--ghost" (click)="save(true)">{{ 'influence.bloggerCard.acceptGaps' | translate }}</button>
          </div>
        </div>
      }

      @if (!embedded()) {
        <div class="be__foot">
          <button type="button" class="inf-btn inf-btn--solid" [disabled]="saving()" (click)="save()">
            {{ (isNew() ? 'influence.bloggers.create' : 'common.save') | translate }}
          </button>
          @if (!isNew()) {
            <button type="button" class="inf-btn inf-btn--acc" [title]="'influence.drawer.newWindow' | translate" (click)="newAd()">{{ 'influence.bloggerCard.newAd' | translate }}</button>
            <button type="button" class="inf-btn inf-btn--danger inf-btn--end" (click)="archive()">{{ 'influence.drawer.delete' | translate }}</button>
          }
        </div>
      }
    </div>
  `,
  styles: [`
    :host { display: block; }
    .be--page { max-width: 600px; padding: 20px 22px; border-radius: 20px; background: #FFFFFF; }
    .be__top { margin-bottom: 12px; }
    .be__claude { margin: 0 0 12px; }
    .be__ask { flex-direction: row !important; align-items: center; gap: 8px !important;
      text-transform: none !important; letter-spacing: 0 !important; font: 300 13px var(--font-sans) !important; color: #000000 !important; }
    .be__sealed { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
    .be__shiped { display: flex; flex-direction: column; gap: 6px; }
    .be__shiprow { display: flex; gap: 8px; align-items: flex-end; }
    .be__shiprow .be__raw { flex: 1; }
    .be__shiprow .inf-btn { flex: 0 0 auto; }
    .be__shipstt { color: #1B6E34; font-weight: 300; }
    .be__raw {
      width: 100%; min-height: 64px; resize: vertical; padding: 8px 10px; border-radius: 12px;
      border: 1px solid rgba(0, 0, 0, 0.2); background: #F6F6F6; color: #000000; font: 300 13px var(--font-sans);
    }
    .be__shipf { gap: 6px 14px; margin-top: 2px; }
    .be__shipnote input { border: 2px solid #A71F1F !important; border-radius: 10px !important; }
    .be__shipnote > span:first-child { color: #A71F1F; font-weight: 700; }
    .be__sect {
      margin-top: 16px; padding-top: 12px; border-top: 1px solid rgba(0, 0, 0, 0.1);
      font: 800 11px var(--font-sans); letter-spacing: 0.08em; text-transform: uppercase;
    }
    .be__tablewrap { margin-top: 8px; padding: 4px; overflow-x: auto; border-radius: 20px; background: #FFFFFF; border: 1px solid rgba(0, 0, 0, 0.12); }
    .be__restbl { width: 100%; }
    .be__restbl.inf-tbl th { padding: 10px 5px 8px; font-size: 10px; text-align: center; }
    .be__restbl.inf-tbl td { padding: 9px 5px; font-size: 12.5px; text-align: center; }
    .be__restbl.inf-tbl th:first-child, .be__restbl.inf-tbl td:first-child { text-align: left; white-space: nowrap; }
    .be__restbl.inf-tbl .inf-num { text-align: right; }
    .be__restbl a { color: inherit; text-decoration: underline; }
    .be__restbl .inf-pill { padding: 2px 5px; font-size: 11px; }
    .be__restbl tr.inf-click:hover td { background: #F6F6F6; }
    .be__romi { margin: 10px 0 0; }
    .be__confirm { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 8px; padding: 8px 12px;
      border-radius: 14px; background: rgba(167, 31, 31, 0.1); color: #A71F1F; font-weight: 800; }
    .be__foot { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 16px; }
  `],
})
export class InfluenceBloggerEditComponent implements OnInit {
  private readonly store = inject(InfluenceDirectoryStore);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly toast = inject(ToastService);
  private readonly confirm = inject(ConfirmService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);
  // The form is a plain object ngModel writes into; an OnPush view does not
  // know a fetch replaced it, hence markForCheck after each load.
  private readonly cdr = inject(ChangeDetectorRef);

  /** Set when the card is opened in the drawer: the blogger's id, or «new». */
  readonly bloggerId = input<string | null>(null);
  /** The country a new card starts with. */
  readonly newCountry = input('');
  /** The card was saved — with the blogger as stored. */
  readonly saved = output<Blogger>();
  /** The blogger was archived; the drawer closes. */
  readonly archived = output<void>();
  protected readonly embedded = computed(() => this.bloggerId() != null);

  protected readonly id = signal('');
  readonly isNew = computed(() => this.id() === 'new');
  readonly saving = signal(false);
  protected readonly error = signal('');
  protected readonly shippingOpen = signal(false);
  protected readonly handleError = signal('');
  protected readonly card = signal<BloggerCard | null>(null);
  protected readonly ads = signal<readonly Ad[]>([]);
  protected readonly countries = signal<string[]>([]);
  /** The save found required fields empty and asks what to do. */
  protected readonly asking = signal(false);
  /** Fields highlighted red: the server's word on load, the card's own after a save attempt. */
  protected readonly missing = signal<Req[]>([]);
  protected readonly localMissing = signal<Req[]>([]);

  /** A new card as the pult starts one: in talks, priced in euro. */
  protected form: Partial<Blogger> = { handle: '', status: 'talks', type: '', country: '', currency: 'EUR' };
  protected handle = '';
  protected followers = '';
  protected avgViews = '';
  protected tiktok = '';
  protected priceReels = '';
  protected askOnCreate = true;
  protected readonly romi = signal<Romi | null>(null);
  protected romiFrom = '';
  protected romiTo = '';
  protected ship: Record<ShipField | 'raw', string> = emptyShip();
  private shipLoaded = '';
  private savedCurrency = '';
  /** The country the card opened with — the pult reads a message against it. */
  private openedCountry = '';
  /** The line under the Use button: an i18n key, empty until pressed. */
  protected readonly shipStatus = signal('');
  /** Set when a rename hit a handle another card holds. */
  protected readonly mergeAsk = signal<MergeAsk | null>(null);

  protected readonly statuses = ['active', 'talks', 'stop'] as const;
  protected readonly types = ['blogger', 'teacher', 'master', 'studio'] as const;
  protected readonly currencies = INFLUENCE_CURRENCIES;
  protected readonly shipFields = SHIP_FIELDS;
  protected readonly n0 = fmtN;
  protected readonly price = numOnly;
  protected readonly cname = countryName;
  protected readonly kindKey = kindLabelKey;
  protected readonly countryList = computed(() => {
    const set = new Set(this.countries());
    return [...set].sort((a, b) => countryName(a).localeCompare(countryName(b), 'uk'));
  });

  ngOnInit(): void {
    const id = this.bloggerId() ?? this.route.snapshot.paramMap.get('id') ?? 'new';
    this.id.set(id);
    if (id === 'new' && this.newCountry()) { this.form.country = this.newCountry(); this.onCountry(); }
    this.store.listCountries().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (cs) => {
        const codes = cs.map((c) => c.code);
        if (this.form.country && !codes.includes(this.form.country)) codes.push(this.form.country);
        this.countries.set(codes);
        this.cdr.markForCheck();
      },
      error: () => undefined,
    });
    if (id === 'new') return;
    this.store.getBlogger(id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (b) => { this.take(b); this.cdr.markForCheck(); },
      error: () => this.toast.danger(this.translate.instant('influence.bloggers.loadFailed')),
    });
    this.store.listAds({ blogger: id }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => {
        const date = (a: Ad) => a.plannedDate || a.month || '';
        this.ads.set([...(r.ads ?? []), ...(r.other ?? [])].sort((x, y) => date(y).localeCompare(date(x))));
        this.cdr.markForCheck();
      },
      error: () => undefined,
    });
  }

  /** What Claude's average is made of, the pult's cvTitle. */
  protected claudeText(c: ClaudeViews): string {
    const t = (k: string, p?: object) => this.translate.instant('influence.bloggerCard.' + k, p);
    return [
      t('claudeUsed', { n: c.used || '?' }) + (c.from ? ` ${fmtDs(c.from)}–${fmtDs(c.to)}` : ''),
      c.cut ? t('claudeCut', { n: c.cut }) : '',
      c.note ?? '',
    ].filter(Boolean).join(' · ');
  }

  private take(b: Blogger): void {
    this.form = { ...b, status: b.status ?? '', type: b.type ?? '', country: b.country ?? '', currency: b.currency || 'EUR' };
    this.savedCurrency = b.currency ?? '';
    this.openedCountry = b.country ?? '';
    this.handle = '@' + b.handle;
    this.followers = b.followers ? fmtN(b.followers) : '';
    this.avgViews = b.avgViews ? fmtN(b.avgViews) : '';
    this.tiktok = b.tiktokViews ? fmtN(b.tiktokViews) : '';
    this.priceReels = b.priceReels ? fmtN(b.priceReels) : '';
    this.card.set(b.card ?? null);
    this.missing.set(b.card?.missing ?? []);
    if (b.country && !this.countries().includes(b.country)) this.countries.set([...this.countries(), b.country]);
  }

  /** A new card, or one without a currency, takes the country's (CUR_BY_COUNTRY). */
  protected onCountry(): void {
    if (this.isNew() || !this.savedCurrency) this.form.currency = CURRENCY_BY_COUNTRY[this.form.country ?? ''] ?? 'EUR';
  }

  protected miss(k: Req): boolean {
    return this.missing().includes(k) || this.localMissing().includes(k);
  }

  protected missingText(list: readonly Req[]): string {
    return list.map((k) => this.translate.instant('influence.bloggerCard.req.' + k)).join(', ');
  }

  protected igUrl(): string {
    return `https://www.instagram.com/${this.form.handle}/`;
  }

  protected srcText(): string {
    const src = this.form.followersSrc === 'manual' || !this.form.followersSrc
      ? this.translate.instant('influence.bloggerCard.byHand')
      : this.form.followersSrc;
    return src;
  }

  /** Claude's look at the page arrives with the Instagram agent (T99c116e0). */
  protected askClaude(): void {
    this.toast.show(this.translate.instant('influence.bloggerCard.askClaudeSoon'));
  }

  protected openAd(a: Ad): void {
    window.open(`/influence/ads?month=${a.month}&ad=${encodeURIComponent(a.id)}`, '_blank', 'noopener');
  }

  protected out(a: Ad): boolean {
    return a.stage === 'published' || a.stage === 'evaluated';
  }

  protected dmy(iso: string): string {
    if (/^\d{4}-\d{2}$/.test(iso)) return `${iso.slice(5, 7)}.${iso.slice(0, 4)}`;
    return iso && iso.length >= 10 ? `${iso.slice(8, 10)}.${iso.slice(5, 7)}.${iso.slice(0, 4)}` : '';
  }

  protected dmyShort(iso: string): string {
    return `${iso.slice(8, 10)}.${iso.slice(5, 7)}.${iso.slice(2, 4)}`;
  }

  protected f1(v: number): string {
    return new Intl.NumberFormat('uk-UA', { maximumFractionDigits: 1 }).format(v);
  }

  protected sum(v: number): string {
    return new Intl.NumberFormat('uk-UA', { maximumFractionDigits: 2 }).format(v);
  }

  /** Views as the pult abbreviates them: thousands and millions. */
  protected k(v: number): string {
    if (v >= 1e6) return this.f1(v / 1e6) + ' ' + this.translate.instant('influence.bloggerCard.mln');
    if (v >= 1e4) return this.f1(v / 1e3) + ' ' + this.translate.instant('influence.bloggerCard.thousand');
    return fmtN(v);
  }

  protected tone(v: number): string {
    return v >= 7 ? 'ok' : v >= 5 ? 'warn' : 'bad';
  }

  protected stampText(): string {
    const at = this.form.updatedAt;
    if (!at || this.isNew()) return '';
    const d = new Date(at);
    const p = (n: number) => String(n).padStart(2, '0');
    const when = `${p(d.getDate())}.${p(d.getMonth() + 1)}.${d.getFullYear()} ${p(d.getHours())}:${p(d.getMinutes())}`;
    return this.translate.instant('influence.adCard.changed', { at: when }) + (this.form.updatedBy ? ' · ' + this.form.updatedBy : '');
  }

  /** The period is picked by hand (Z10); empty means the last thirty days. */
  protected loadRomi(): void {
    this.store.romi(this.id(), this.romiFrom || undefined, this.romiTo || undefined)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (r) => { this.romi.set(r); this.cdr.markForCheck(); },
        error: (e: unknown) => this.toast.danger(this.message(e)),
      });
  }

  /** The required fields as the card now reads them — the pult's missingKeys,
   *  for asking before a save; the server's answer is what the banner shows. */
  private requiredGaps(): Req[] {
    const out: Req[] = [];
    if (!this.form.country) out.push('country');
    if (!(num(this.followers) ?? 0)) out.push('followers');
    if (!(num(this.avgViews) ?? 0) && !this.form.claudeViews) out.push('avgViews');
    if (!this.card()?.price && !(num(this.priceReels) ?? 0)) out.push('price');
    return out;
  }

  /** The pult's save: a card that becomes incomplete asks first — fill it in
   *  now, or accept it with gaps, which then stay red. */
  save(force = false, merge = false): void {
    this.error.set('');
    this.asking.set(false);
    this.mergeAsk.set(null);
    const gaps = this.requiredGaps();
    this.localMissing.set(gaps);
    if (gaps.length && !force && (this.isNew() || !this.missing().length)) {
      this.asking.set(true);
      this.cdr.markForCheck();
      setTimeout(() => document.querySelector('.be__ask-incomplete')?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }));
      return;
    }
    this.saving.set(true);
    const body = bloggerBody({
      ...this.form,
      handle: this.handle,
      followers: num(this.followers) ?? 0,
      avgViews: num(this.avgViews) ?? 0,
      tiktokViews: num(this.tiktok) ?? 0,
      priceReels: this.card()?.price ? this.form.priceReels : num(this.priceReels) ?? 0,
    });
    const req = this.isNew()
      ? this.store.createBlogger(body)
      : this.store.updateBlogger(this.id(), body, merge);
    req.pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (b) => {
        const done = () => {
          this.saving.set(false);
          const key = this.isNew() ? 'influence.bloggerCard.added' : 'influence.bloggers.saved';
          this.toast.success(this.translate.instant(key, { h: b.handle })
            + (gaps.length ? ' · ' + this.translate.instant('influence.bloggerCard.savedGaps') : ''));
          this.saved.emit(b);
          // A merge answers with the card this one folded into.
          if (!this.embedded() && (this.isNew() || b.id !== this.id())) this.router.navigate(['/influence/bloggers', b.id]);
        };
        if (this.shippingOpen() && JSON.stringify(this.ship) !== this.shipLoaded) {
          this.store.saveShipping(b.id, this.ship as Shipping).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
            next: done,
            error: (e: unknown) => { this.saving.set(false); this.error.set(this.message(e)); this.cdr.markForCheck(); },
          });
        } else done();
      },
      error: (e: unknown) => {
        this.saving.set(false);
        const err = (e as { error?: { code?: string; details?: Record<string, unknown> } })?.error;
        const code = err?.code ?? '';
        const d = err?.details ?? {};
        if (code === 'handle_taken' && !this.isNew() && d['bloggerId']) {
          // The pult asks before it merges (save('merge')).
          this.mergeAsk.set({ handle: String(d['handle'] ?? ''), ads: Number(d['ads'] ?? 0), requests: Number(d['requests'] ?? 0) });
          setTimeout(() => document.querySelector('.be__ask-merge')?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }));
        } else if (code === 'promo_conflict') {
          const codes = (d['promos'] as string[] | undefined) ?? [];
          this.error.set(this.translate.instant('influence.bloggers.errors.promo_conflict', { h: d['handle'] ?? '', a: codes[0] ?? '', b: codes[1] ?? '' }));
        } else {
          this.error.set(this.message(e));
        }
        this.handleError.set(/handle/.test(code) ? code : '');
        this.cdr.markForCheck();
      },
    });
  }

  /** The pult's Use button (shipEditor): the message is read in the browser, cell by
   *  cell, every cell overwritten; the original stays in the message box. */
  protected useRaw(): void {
    const t = this.ship.raw.trim();
    if (t.length < 8) { this.shipStatus.set('influence.bloggerCard.shipNeedText'); return; }
    this.ship = { ...parseShip(t, this.openedCountry), raw: this.ship.raw };
    this.shipStatus.set('influence.bloggerCard.shipParsed');
  }

  /** Enter reads the message; Shift+Enter is a new line, as in the pult. */
  protected onRawEnter(e: Event): void {
    if ((e as KeyboardEvent).shiftKey) return;
    e.preventDefault();
    this.useRaw();
  }

  protected fillNow(): void {
    this.asking.set(false);
    setTimeout(() => document.querySelector<HTMLElement>('label.inf-miss input, label.inf-miss select')?.focus());
  }

  /** «+ Ad»: the pult opens a new ad's card in a new window, and only for a
   *  complete card — an incomplete one says what to fill in first. */
  newAd(): void {
    const gaps = this.missing();
    if (gaps.length) {
      this.toast.danger(this.translate.instant('influence.bloggerCard.fillFirst', { h: this.form.handle, fields: this.missingText(gaps) }));
      return;
    }
    window.open(`/influence/ads?newAd=${encodeURIComponent(this.id())}`, '_blank', 'noopener');
    this.toast.show(this.translate.instant('influence.bloggerCard.openedNew'));
  }

  /** The number of the blogger's ads, for the delete question. */
  adCount(): number {
    return this.ads().length;
  }

  /** Delivery details are fetched only when asked for: the request is what
   *  shows up in the server's log as "someone read this address". */
  protected openShipping(): void {
    this.shippingOpen.set(true);
    this.store.getShipping(this.id()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => {
        const s = r.shipping ?? {};
        this.ship = { ...emptyShip(), ...(s as Record<string, string>) };
        this.shipLoaded = JSON.stringify(this.ship);
        this.cdr.markForCheck();
      },
      error: (e: unknown) => this.toast.danger(this.message(e)),
    });
  }

  /** Archives the card; `confirmed` when the drawer already asked in its foot. */
  async archive(confirmed = false): Promise<void> {
    const ok = confirmed || await this.confirm.ask({
      message: this.deleteQuestion(),
      confirmLabel: this.translate.instant('influence.drawer.delete'),
      danger: true,
    });
    if (!ok) return;
    this.store.archiveBlogger(this.id()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        if (this.embedded()) this.archived.emit();
        else this.router.navigate(['/influence/bloggers']);
      },
      error: (e: unknown) => this.toast.danger(this.message(e)),
    });
  }

  /** The pult's question: with ads it suggests the «don't work» status instead. */
  deleteQuestion(): string {
    const n = this.adCount();
    return n
      ? this.translate.instant('influence.bloggerCard.deleteWithAds', { h: this.form.handle, n })
      : this.translate.instant('influence.bloggerCard.deleteQ', { h: this.form.handle });
  }

  protected back(): void {
    this.router.navigate(['/influence/bloggers']);
  }

  /** The server's code is the message: it says which field it refused. */
  private message(e: unknown): string {
    const code = (e as { error?: { code?: string } })?.error?.code;
    const key = code ? 'influence.bloggers.errors.' + code : 'common.error';
    const text = this.translate.instant(key);
    return text === key ? this.translate.instant('common.error') : text;
  }
}

function emptyShip(): Record<ShipField | 'raw', string> {
  return { country: '', name: '', surname: '', code: '', phone: '', city: '', zip: '', addr: '', email: '', note: '', raw: '' };
}

/** What a save sends: the fields the server takes (it refuses any other), the
 *  numbers as numbers — a number field hands back text once it is typed in. */
export function bloggerBody(f: Partial<Blogger>): Record<string, unknown> {
  const n = (v: unknown): number => (v === '' || v == null || !Number.isFinite(+v) ? 0 : +v);
  return {
    handle: f.handle ?? '', name: f.name ?? '', status: f.status ?? '', type: f.type ?? '',
    country: f.country ?? '', city: f.city ?? '', niche: f.niche ?? '', contact: f.contact ?? '',
    followers: Math.round(n(f.followers)), avgViews: n(f.avgViews), tiktokViews: n(f.tiktokViews), er: n(f.er),
    currency: f.currency ?? '', priceReels: n(f.priceReels), priceCollab: n(f.priceCollab),
    pricePost: n(f.pricePost), priceStories: n(f.priceStories), priceNote: f.priceNote ?? '',
    quality: f.quality ?? '', rating: Math.round(n(f.rating)), contentManual: n(f.contentManual),
    longTerm: !!f.longTerm, notes: f.notes ?? '', promoCode: f.promoCode ?? '',
  };
}
