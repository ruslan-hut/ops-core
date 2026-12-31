import {
  ChangeDetectionStrategy, Component, ElementRef, Injector, ViewEncapsulation,
  afterNextRender, computed, inject, input, output, viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ActiveFilter, DsFilter, DsFilterChange, activeFilters, filterSections, manyParam } from '../toolbar-filters';
import { FilterSheetComponent, FilterToggleComponent } from './filter-sheet.component';
import { IconComponent } from './icon.component';
import { MultiSelectComponent } from './multi-select.component';
import { SelectComponent } from './select.component';
import { ToggleChipComponent } from './toggle-chip.component';

/**
 * The one row of controls over a list, always in this order: scope, search,
 * the filters in force as chips, then the Filters button. The fields live in
 * the panel it opens (`<ds-filter-sheet>`), and field, chip and count all
 * come from one description per filter (`ui/toolbar-filters.ts`).
 *
 *   <ds-toolbar [filters]="filters()" (filterChange)="patch($event)" (reset)="reset()">
 *     <ds-seg ds-toolbar-scope … />
 *     <ds-search-box size="toolbar" … />
 *   </ds-toolbar>
 *
 * Two more slots: `ds-toolbar-nav` for a period's previous / next (a row of
 * its own on a phone), and `ds-toolbar-view` for how the same rows are shown —
 * sort, grouping, columns — at the top of the panel, neither counted nor reset.
 *
 * On a phone the chips are off: the button's count stands for them.
 */
@Component({
  selector: 'ds-toolbar',
  imports: [
    FormsModule, TranslateModule, FilterSheetComponent, FilterToggleComponent, IconComponent,
    MultiSelectComponent, SelectComponent, ToggleChipComponent,
  ],
  encapsulation: ViewEncapsulation.None,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { class: 'ds-tb' },
  template: `
    <div class="ds-tb__row">
      <ng-content select="[ds-toolbar-scope]" />
      <ng-content select="ds-search-box" />
      @if (active().length > 0) {
        <div class="ds-tb__chips" role="group" [attr.aria-label]="'ds.toolbar.active' | translate">
          @for (f of shown(); track f.key) {
            <button type="button" class="ds-tb__chip" [title]="f.label" (click)="remove(f, $index)"
                    [attr.aria-label]="'ds.toolbar.remove' | translate: { filter: f.label === f.text ? f.text : f.label + ': ' + f.text }">
              <span>{{ f.text }}</span><ds-icon name="close" [size]="14" />
            </button>
          }
          @if (active().length > shown().length) {
            <button type="button" class="ds-tb__chip ds-tabular" (click)="sheet.show()"
                    [attr.aria-label]="'ds.toolbar.more' | translate: { count: active().length - shown().length }">
              +{{ active().length - shown().length }}
            </button>
          }
        </div>
      }
      <span class="ds-tb__space"></span>
      <ng-content select="[ds-toolbar-nav]" />
      @if (hasView() || filters().length > 0) { <ds-filter-toggle [sheet]="sheet" /> }
    </div>
    <ds-filter-sheet #sheet="dsFilterSheet" [heading]="'ds.filterSheet.heading' | translate"
                     [count]="active().length" (reset)="reset.emit()">
      <ng-content select="[ds-toolbar-view]" />
      @for (s of sections(); track s.group) {
        <div class="ds-tb__section" [attr.role]="s.group ? 'group' : null"
             [attr.aria-label]="s.group ? ('ds.toolbar.group.' + s.group | translate) : null">
          @if (s.group) { <h3 class="ds-tb__caption">{{ 'ds.toolbar.group.' + s.group | translate }}</h3> }
          <div class="ds-tb__fields">
            @for (f of s.filters; track f.key) {
              @switch (f.kind) {
                @case ('one') {
                  <ds-select [label]="f.label" [help]="f.help" [options]="$any(f.options)" [clearable]="true"
                             [placeholder]="'ds.toolbar.any' | translate"
                             [ngModel]="f.value" (ngModelChange)="set(f.key, $event)" />
                }
                @case ('many') {
                  <ds-multi-select [label]="f.label" [help]="f.help" [options]="$any(f.options)" [placeholder]="'ds.toolbar.any' | translate"
                                   [value]="$any(f.value)" (valueChange)="set(f.key, manyParam($event))" />
                }
                @case ('period') {
                  <div class="ds-tb__period" role="group" [attr.aria-label]="f.label">
                    <span class="ds-tb__label">{{ f.label }}</span>
                    <div class="ds-tb__days">
                      <!-- The native date input prints in the browser's locale and on iOS is
                           an empty box until set, so it sits invisible over a face of ours. -->
                      <label class="ds-tb__day" [class.ds-tb__day--set]="!!f.from">
                        <span class="ds-tabular">{{ f.from ? day(f.from) : ('ds.toolbar.from' | translate) }}</span>
                        <input type="date" [value]="f.from" [max]="f.to" [attr.aria-label]="'ds.toolbar.from' | translate"
                               (click)="openPicker($event)" (change)="set(f.fromKey, $any($event.target).value)" />
                      </label>
                      <span aria-hidden="true">–</span>
                      <label class="ds-tb__day" [class.ds-tb__day--set]="!!f.to">
                        <span class="ds-tabular">{{ f.to ? day(f.to) : ('ds.toolbar.to' | translate) }}</span>
                        <input type="date" [value]="f.to" [min]="f.from" [attr.aria-label]="'ds.toolbar.to' | translate"
                               (click)="openPicker($event)" (change)="set(f.toKey, $any($event.target).value)" />
                      </label>
                    </div>
                  </div>
                }
              }
            }
          </div>
          @if (hasFlags(s.filters)) {
            <div class="ds-tb__flags">
              @for (f of s.filters; track f.key) {
                @if (f.kind === 'flag') {
                  <ds-toggle-chip [title]="f.help ?? ''" [pressed]="f.value" (pressedChange)="set(f.key, $event ? '1' : '')">{{ f.label }}</ds-toggle-chip>
                }
              }
            </div>
          }
        </div>
      }
    </ds-filter-sheet>
  `,
  styles: [`
    .ds-tb { display: flex; flex-direction: column; gap: 0.75rem; min-width: 0; }
    .ds-tb__row { display: flex; align-items: center; gap: 0.5rem; min-width: 0; }
    .ds-tb__row > ds-search-box { flex: 1 1 auto; }
    @container (max-width: 51rem) {
      .ds-tb--stack .ds-tb__row { flex-wrap: wrap; }
      .ds-tb--stack .ds-tb__row > .ds-tb__space { display: none; }
    }
    .ds-tb__row > [ds-toolbar-scope] { flex: none; }
    .ds-tb__chips, .ds-tb__space { display: none; }
    @media (max-width: 767.98px) {
      .ds-tb__row:has(> [ds-toolbar-nav]) { flex-wrap: wrap; justify-content: space-between; }
      .ds-tb__row > [ds-toolbar-nav] { order: 1; flex: 1 1 100%; }
    }
    @media (min-width: 768px) {
      .ds-tb__row > ds-search-box { flex: 0 1 20rem; }
      .ds-tb__chips { display: flex; align-items: center; gap: 0.375rem; min-width: 0; }
      .ds-tb__space { display: block; flex: 1 1 0; }
    }
    .ds-tb__chip {
      display: inline-flex; align-items: center; gap: 0.25rem; min-width: 0; max-width: 14rem; height: 28px;
      padding: 0 0.5rem 0 0.625rem; border: none; border-radius: var(--radius-pill);
      background: var(--accent-soft); color: var(--accent-soft-fg); box-shadow: var(--edge-contrast);
      font-family: var(--font-compact); font-size: 0.8125rem; font-weight: 500; white-space: nowrap; cursor: pointer;
    }
    .ds-tb__chip > span { overflow: hidden; text-overflow: ellipsis; }
    .ds-tb__chip > ds-icon { flex: none; }
    .ds-tb__chip:last-child { flex: none; }
    .ds-tb__chip:hover { color: var(--text-primary); }
    .ds-tb__chip:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }

    .ds-tb__section { display: flex; flex-direction: column; gap: 0.75rem; }
    .ds-tb__caption { margin: 0; font-family: var(--font-compact); font-size: 0.8125rem; font-weight: 600; color: var(--text-primary); }
    .ds-tb__fields { display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.75rem; }
    @media (min-width: 768px) { .ds-tb__fields { grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr)); } }
    .ds-tb__flags { display: flex; flex-wrap: wrap; gap: 0.5rem; }
    .ds-tb__period { display: flex; flex-direction: column; gap: 0.25rem; min-width: 0; }
    .ds-tb__label { font-size: 0.8125rem; font-weight: 500; color: var(--text-secondary); }
    .ds-tb__days { display: flex; align-items: center; gap: 0.375rem; color: var(--text-muted); }
    .ds-tb__day {
      position: relative; flex: 1 1 0; min-width: 0; height: 38px;
      display: flex; align-items: center; padding: 0 0.625rem;
      background: var(--surface-raised); border: 1px solid var(--border-strong); border-radius: var(--radius-md);
      color: var(--text-muted); font-size: 0.875rem; white-space: nowrap; cursor: pointer;
    }
    .ds-tb__day > span { overflow: hidden; text-overflow: ellipsis; }
    .ds-tb__day--set { color: var(--text-primary); }
    .ds-tb__day:focus-within { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
    .ds-tb__day > input {
      position: absolute; inset: 0; width: 100%; height: 100%; min-width: 0;
      margin: 0; padding: 0; border: 0; opacity: 0; cursor: pointer;
      -webkit-appearance: none; appearance: none; font-size: 16px;
    }
  `],
})
export class ToolbarComponent {
  /** None: a row of scope and search, without the Filters button. */
  readonly filters = input<readonly DsFilter[]>([]);
  /** The `ds-toolbar-view` slot is filled: the button stays with no filters. */
  readonly hasView = input(false);
  protected readonly manyParam = manyParam;
  /** Chips on show before the rest fold into "+N". */
  readonly maxChips = input(3);
  /** The changed values by key; '' clears one. */
  readonly filterChange = output<DsFilterChange>();
  readonly reset = output<void>();

  private readonly translate = inject(TranslateService);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly lang = toSignal(this.translate.onLangChange);
  /** The panel, for a host that closes it or asks whether it is open. */
  readonly sheet = viewChild.required(FilterSheetComponent);

  protected readonly sections = computed(() => filterSections(this.filters()));
  protected readonly active = computed<ActiveFilter[]>(() => {
    this.lang();
    return activeFilters(this.filters(), (iso) => this.day(iso));
  });
  protected readonly shown = computed(() => this.active().slice(0, this.maxChips()));

  protected set(key: string, value: string | null): void {
    this.filterChange.emit({ [key]: value ?? '' });
  }

  protected hasFlags(filters: readonly DsFilter[]): boolean {
    return filters.some((f) => f.kind === 'flag');
  }

  /** "1 Dec", with the year only when it is not the current one. */
  protected day(iso: string): string {
    const d = new Date(`${iso}T00:00:00`);
    if (Number.isNaN(d.getTime())) return iso;
    const year = d.getFullYear() === new Date().getFullYear() ? undefined : 'numeric';
    return new Intl.DateTimeFormat(this.translate.currentLang || 'uk', { day: 'numeric', month: 'short', year }).format(d);
  }

  /** The chip goes with its press, so the focus moves to its neighbour. */
  protected remove(f: ActiveFilter, at: number): void {
    this.filterChange.emit(f.clear);
    afterNextRender(() => {
      const left = this.host.querySelectorAll<HTMLElement>('.ds-tb__chip');
      (left[Math.min(at, left.length - 1)] ?? this.host.querySelector<HTMLElement>('.ds-ft__btn'))?.focus();
    }, { injector: this.injector });
  }

  /** Desktop browsers open the calendar only from their own icon, which is hidden here. */
  protected openPicker(ev: Event): void {
    const el = ev.target as HTMLInputElement & { showPicker?: () => void };
    try { el.showPicker?.(); } catch { /* not supported / not allowed */ }
  }
}
