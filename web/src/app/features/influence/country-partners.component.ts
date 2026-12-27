import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, inject, input, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Observable, Subscription, finalize, interval } from 'rxjs';
import { ApiService } from '../../core/api.service';
import { ToastService } from '../../../ui';
import { CountryPartner, notifiedCount } from './country-partners';

@Component({
  selector: 'op-country-partners',
  imports: [FormsModule, TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(input)': '$event.stopPropagation()', '(change)': '$event.stopPropagation()' },
  template: `
    @if (rows(); as partners) {
      <h3>{{ key + 'count' | translate }} · {{ partners.length }}@if (partners.length) { · {{ key + 'notifiedCount' | translate }} {{ count() }}}</h3>
      <table class="inf-tbl">
        <thead><tr>
          <th class="inf-num">№</th><th>{{ key + 'partner' | translate }}</th>
          <th>{{ key + 'contact' | translate }}</th><th>{{ key + 'notified' | translate }}</th><th></th>
        </tr></thead>
        <tbody>
          @for (p of partners; track p.id; let i = $index) {
            <tr>
              <td class="inf-num">{{ i + 1 }}</td>
              <td>
                @if (editing === p.id) {
                  <div class="inf-form editor">
                    <input [(ngModel)]="editName" [placeholder]="key + 'name' | translate" [attr.aria-label]="key + 'name' | translate" />
                    <input [(ngModel)]="editShop" [placeholder]="key + 'shop' | translate" [attr.aria-label]="key + 'shop' | translate" />
                    <button class="inf-btn" [disabled]="busy()" (click)="save(p)">{{ 'common.save' | translate }}</button>
                    <button class="inf-btn" (click)="editing = ''">{{ 'common.cancel' | translate }}</button>
                  </div>
                } @else {
                  <button class="partner" [title]="'common.edit' | translate" (click)="edit(p)">
                    <b>{{ p.name || '—' }}</b>@if (p.shop) {<span class="inf-tiny line">{{ p.shop }}</span>}
                  </button>
                }
              </td>
              <td><input type="checkbox" [checked]="p.contact" [disabled]="busy()" [title]="key + 'hasContact' | translate"
                         (click)="$event.preventDefault(); update(p, {contact: !p.contact})" /></td>
              <td><button class="mark" [disabled]="busy()" (click)="update(p, {notified: !p.notified})"
                        [title]="key + (p.notified ? 'unmark' : 'mark') | translate">{{ p.notified ? '✅' : '❌' }}</button>
                  @if (p.notified && p.notifiedAt) { <span class="inf-tiny line">{{ p.notifiedAt.slice(0, 10) }}</span> }
              </td>
              <td>
                @if (confirming === p.id) {
                  <span>{{ key + 'confirm' | translate }}</span>
                  <button class="inf-btn inf-btn--danger" [disabled]="busy()" (click)="remove(p)">{{ 'common.yes' | translate }}</button>
                  <button class="inf-btn inf-btn--ghost" (click)="confirming = ''">{{ 'common.no' | translate }}</button>
                } @else {
                  <button class="mark" [title]="key + 'remove' | translate" (click)="confirming = p.id">×</button>
                }
              </td>
            </tr>
          } @empty {
            <tr><td colspan="5" class="inf-tiny">{{ key + 'empty' | translate }}</td></tr>
          }
        </tbody>
      </table>
      <form class="add inf-form" (ngSubmit)="save()">
        <input name="name" [(ngModel)]="name" [placeholder]="key + 'name' | translate" [attr.aria-label]="key + 'name' | translate" />
        <input name="shop" [(ngModel)]="shop" [placeholder]="key + 'shop' | translate" [attr.aria-label]="key + 'shop' | translate" />
        <button type="submit" class="inf-btn inf-btn--acc" [disabled]="busy()">{{ key + 'add' | translate }}</button>
      </form>
    } @else if (failed()) {
      <button class="inf-btn" (click)="load()">{{ 'common.retry' | translate }}</button>
    } @else { <span class="inf-tiny">{{ 'common.loading' | translate }}</span> }
  `,
  styles: [`
    h3 { margin: 14px 0 8px; border-top: 1px solid var(--border-subtle); padding-top: 12px;
         font-size: 11px; letter-spacing: .08em; text-transform: uppercase; }
    table { width: 100%; }
    .partner, .mark { border: 0; background: transparent; color: inherit; font: inherit; cursor: pointer; }
    .partner { text-align: left; padding: 0; }
    .partner:hover b { text-decoration: underline; }
    .mark { font-size: 16px; }
    .line { display: block; }
    .add.inf-form, .editor { display: flex; flex-wrap: wrap; gap: 8px; }
    .add { margin-top: 8px; }
    .add input { flex: 1 1 160px; }
  `],
})
export class CountryPartnersComponent implements OnInit {
  readonly country = input.required<string>();
  protected readonly key = 'influence.countryPartners.';
  private readonly api = inject(ApiService);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroy = inject(DestroyRef);
  protected readonly rows = signal<CountryPartner[] | null>(null);
  protected readonly count = computed(() => notifiedCount(this.rows() ?? []));
  protected readonly failed = signal(false);
  protected readonly busy = signal(false);
  protected name = '';
  protected shop = '';
  protected editing = '';
  protected editName = '';
  protected editShop = '';
  protected confirming = '';

  private get path(): string { return '/influence/countries/' + this.country() + '/partners'; }

  private reading?: Subscription;

  ngOnInit(): void {
    this.load();
    interval(15000).pipe(takeUntilDestroyed(this.destroy)).subscribe(() => {
      if (!document.hidden && !this.busy() && this.reading?.closed) this.load();
    });
  }

  protected load(): void {
    this.failed.set(false);
    this.reading = this.api.get<CountryPartner[]>(this.path).pipe(takeUntilDestroyed(this.destroy)).subscribe({
      next: rows => this.rows.set(rows),
      error: () => this.failed.set(true),
    });
  }

  protected edit(p: CountryPartner): void {
    this.editing = p.id;
    this.editName = p.name;
    this.editShop = p.shop;
  }

  protected save(p?: CountryPartner): void {
    const name = (p ? this.editName : this.name).trim();
    const shop = (p ? this.editShop : this.shop).trim();
    if (!name && !shop) { this.error(this.key + 'required'); return; }
    if (p) {
      this.update(p, { name, shop }, () => { this.editing = ''; });
    } else {
      this.write(this.api.post<CountryPartner>(this.path, { name, shop }), saved => {
        this.name = this.shop = '';
        this.rows.update(rows => [...(rows ?? []), saved]);
      });
    }
  }

  protected update(p: CountryPartner, patch: Partial<CountryPartner>, done?: () => void): void {
    this.write(this.api.patch<CountryPartner>(this.path + '/' + encodeURIComponent(p.id), patch), saved => {
      this.rows.update(rows => rows?.map(row => row.id === p.id ? saved : row) ?? []);
      done?.();
    });
  }

  protected remove(p: CountryPartner): void {
    this.write(this.api.delete<void>(this.path + '/' + encodeURIComponent(p.id)), () => {
      this.rows.update(rows => rows?.filter(row => row.id !== p.id) ?? []);
      this.confirming = '';
    });
  }

  private write<T>(request: Observable<T>, done: (value: T) => void): void {
    if (this.busy()) return;
    this.reading?.unsubscribe();
    this.busy.set(true);
    request.pipe(takeUntilDestroyed(this.destroy), finalize(() => this.busy.set(false)))
      .subscribe({ next: done, error: () => this.error() });
  }

  private error(key = 'common.error'): void { this.toast.danger(this.translate.instant(key)); }
}
