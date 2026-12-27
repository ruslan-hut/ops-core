import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { InfluenceBloggerEditComponent } from './blogger-edit.component';
import { InfluenceDrawerComponent } from './drawer.component';

import { ButtonComponent, ChipComponent, IconComponent } from '../../../ui';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { Blogger, InfluenceDirectoryStore } from '../../state/influence.store';
import { countryName } from './ad-table';
import { InfluenceHeadComponent } from './head.component';

/**
 * Marketing · bloggers — the module's central directory: one card per
 * Instagram account, with the promo code that ties sales back to it. A row
 * opens the card in the section's drawer, as the pult does (Tc67db046).
 */
@Component({
  selector: 'op-influence-bloggers',
  standalone: true,
  imports: [
    DecimalPipe, FormsModule, TranslateModule, SelectComponent,
    ButtonComponent, ChipComponent, IconComponent, SearchBoxComponent, InfluenceHeadComponent,
    InfluenceBloggerEditComponent, InfluenceDrawerComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="bl">
      <div class="inf-filters">
        <div class="inf-fblock bl__find">
          <span class="inf-flbl">{{ 'influence.filter.search' | translate }}</span>
          <ds-search-box class="bl__search" [value]="query()" (valueChange)="setQuery($event)"
                         [placeholder]="'influence.bloggers.search' | translate" />
        </div>
        <div class="inf-fblock">
          <span class="inf-flbl">{{ 'influence.bloggers.field.country' | translate }}</span>
          <ds-select class="bl__country" [options]="countryOptions()" [clearable]="true"
                     [placeholder]="'influence.bloggers.allCountries' | translate"
                     [ariaLabel]="'influence.bloggers.field.country' | translate"
                     [ngModel]="country()" (ngModelChange)="setCountry($event)" />
        </div>
        <ds-button size="sm" [variant]="status() === 'active' ? 'primary' : 'secondary'"
                   (click)="toggleActive()">
          {{ 'influence.bloggers.onlyActive' | translate }}
        </ds-button>
        <span class="inf-grow"></span>
        <span class="inf-tiny inf-onpage">{{ 'influence.bloggers.count' | translate: { n: rows().length } }}</span>
        <ds-button size="sm" variant="primary" (click)="open.set('new')">
          {{ 'influence.bloggers.add' | translate }}
        </ds-button>
      </div>

      <section class="inf-band">
        <op-inf-head icon="funnel" label="influence.views.bloggers" sub="influence.bloggers.sub" />
      @if (loading() && rows().length === 0) {
        <p class="inf-state">{{ 'common.loading' | translate }}</p>
      } @else if (failed()) {
        <div class="inf-empty">
          <p>{{ 'influence.bloggers.loadFailed' | translate }}</p>
          <div class="inf-empty__row">
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        </div>
      } @else if (rows().length === 0) {
        <div class="inf-empty">
          <h2>{{ 'influence.bloggers.emptyTitle' | translate }}</h2>
          <p>{{ 'influence.bloggers.empty' | translate }}</p>
        </div>
      } @else {
          <div class="inf-wrap">
          <table class="inf-tbl">
            <thead>
              <tr>
                <th>{{ 'influence.bloggers.field.handle' | translate }}</th>
                <th>{{ 'influence.bloggers.field.country' | translate }}</th>
                <th>{{ 'influence.bloggers.field.status' | translate }}</th>
                <th class="inf-num">{{ 'influence.bloggers.field.followers' | translate }}</th>
                <th class="inf-num">{{ 'influence.bloggers.field.avgViews' | translate }}</th>
                <th class="inf-num">{{ 'influence.bloggers.field.price' | translate }}</th>
                <th>{{ 'influence.bloggers.field.promo' | translate }}</th>
                <th>{{ 'influence.bloggers.field.shipping' | translate }}</th>
              </tr>
            </thead>
            <tbody>
              @for (b of rows(); track b.id) {
                <tr class="inf-click" [class.bl__on]="open() === b.id" (click)="open.set(b.id)">
                  <td>
                    <span class="bl__handle">&#64;{{ b.handle }}</span>
                    @if (b.name) { <span class="bl__name">{{ b.name }}</span> }
                  </td>
                  <td>{{ b.country || '—' }}</td>
                  <td>
                    @if (b.status) {
                      <ds-chip variant="neutral" size="sm">{{ 'influence.bloggers.status.' + b.status | translate }}</ds-chip>
                    } @else { <span class="inf-na">—</span> }
                  </td>
                  <td class="inf-num">{{ b.followers ? (b.followers | number) : '—' }}</td>
                  <td class="inf-num">
                    {{ b.avgViews || b.claudeViews?.avg ? (b.avgViews || b.claudeViews?.avg | number: '1.0-0') : '—' }}
                    @if (b.claudeViews; as c) { <div class="inf-tiny">Claude {{ c.avg | number: '1.0-0' }}</div> }
                  </td>
                  <td class="inf-num">
                    @if (b.priceReels) { {{ b.priceReels | number: '1.0-2' }} {{ b.currency }} } @else { — }
                  </td>
                  <td>
                    @if (b.promoCode) {
                      <span>{{ b.promoCode }}</span>
                    } @else { <span class="inf-na">—</span> }
                  </td>
                  <td>
                    @if (b.hasShipping) {
                      <ds-icon name="local_shipping" [size]="16" />
                    } @else { <span class="inf-na">—</span> }
                  </td>
                </tr>
              }
            </tbody>
          </table>
          </div>
      }
      </section>

      @if (open(); as id) {
        <op-inf-drawer #drawer [heading]="title(id)" (closed)="open.set('')" (save)="card.save()">
          <op-influence-blogger-edit #card [bloggerId]="id" [newCountry]="country()" (saved)="onSaved()" (archived)="onArchived()" />
          <ng-container drawerFoot>
            <button type="button" class="inf-btn inf-btn--solid" [disabled]="card.saving()" (click)="card.save()">
              {{ (card.isNew() ? 'influence.bloggers.create' : 'common.save') | translate }}
            </button>
            @if (!card.isNew()) {
              <button type="button" class="inf-btn inf-btn--acc" [title]="'influence.drawer.newWindow' | translate" (click)="card.newAd()">
                {{ 'influence.bloggerCard.newAd' | translate }}
              </button>
              <button type="button" class="inf-btn inf-btn--danger inf-btn--end" (click)="askArchive(drawer, card)">
                {{ 'influence.drawer.delete' | translate }}
              </button>
            }
          </ng-container>
        </op-inf-drawer>
      }
    </div>
  `,
  styles: [`
    .bl { display: flex; flex-direction: column; gap: 20px; }
    .bl__find { flex: 1 1 18rem; max-width: 26rem; }
    .bl__search { flex: 1 1 auto; min-width: 0; }
    .bl__country { width: 11rem; }
    .bl__handle { display: block; color: var(--text-primary); font-weight: 700; }
    .bl__name { display: block; font-size: 12px; color: var(--text-secondary); }
    .bl__on > td { background: #F6F6F6; }
  `]
})
export class InfluenceBloggersComponent implements OnInit {
  private readonly store = inject(InfluenceDirectoryStore);
  private readonly destroyRef = inject(DestroyRef);
  private readonly translate = inject(TranslateService);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);

  protected readonly rows = signal<readonly Blogger[]>([]);
  protected readonly loading = signal(false);
  protected readonly failed = signal(false);
  protected readonly query = signal('');
  protected readonly status = signal<'' | 'active'>('');
  protected readonly country = signal('');
  protected readonly countryOptions = signal<DsSelectOption[]>([]);
  /** The card open in the drawer: a blogger's id, «new», or none. */
  protected readonly open = signal('');

  ngOnInit(): void {
    this.country.set(this.route.snapshot.queryParamMap.get('country') ?? '');
    this.store.listCountries().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (rows) => this.countryOptions.set(rows.map((c) => ({ value: c.code, label: countryName(c.code) }))),
      error: () => undefined,
    });
    // A card asked for from another one opens here in a new window, as the
    // pult's openNew: ?open=<blogger id>.
    const open = this.route.snapshot.queryParamMap.get('open');
    if (open) {
      this.open.set(open);
      this.router.navigate([], { queryParams: { open: null }, queryParamsHandling: 'merge', replaceUrl: true });
    }
    this.load();
  }

  protected load(): void {
    this.loading.set(true);
    this.failed.set(false);
    this.store
      .listBloggers({ q: this.query() || undefined, country: this.country() || undefined, status: this.status() || undefined, limit: 1000 })
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (rows) => { this.rows.set(rows); this.loading.set(false); },
        error: () => { this.failed.set(true); this.loading.set(false); },
      });
  }

  protected setQuery(v: string): void {
    this.query.set(v);
    this.load();
  }

  protected setCountry(v: string | null): void {
    this.country.set(v ?? '');
    this.router.navigate([], { queryParams: { country: v || null }, queryParamsHandling: 'merge', replaceUrl: true });
    this.load();
  }

  protected toggleActive(): void {
    this.status.set(this.status() === 'active' ? '' : 'active');
    this.load();
  }

  /** The pult's title: «@handle», or the new-blogger title for a new one. */
  protected title(id: string): string {
    if (id === 'new') return this.translate.instant('influence.bloggers.newTitle');
    const b = this.rows().find((r) => r.id === id);
    return b ? '@' + b.handle : '';
  }

  /** Saved, the card closes as the pult's does; the list takes the change. */
  protected onSaved(): void {
    this.open.set('');
    this.load();
  }

  /** The pult asks in the drawer's foot, not in a dialog over it. */
  protected async askArchive(drawer: InfluenceDrawerComponent, card: InfluenceBloggerEditComponent): Promise<void> {
    const ok = await drawer.ask(card.deleteQuestion(), this.translate.instant('influence.drawer.delete'));
    if (ok) await card.archive(true);
  }

  protected onArchived(): void {
    this.open.set('');
    this.load();
  }
}
