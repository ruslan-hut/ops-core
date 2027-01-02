import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { HelpTipComponent, SearchBoxComponent, SegComponent, ToolbarComponent } from '../../../ui';
import type { DsSegOption } from '../../../ui/primitives/seg.component';
import { DsFilter, DsFilterChange, manyValues } from '../../../ui/toolbar-filters';
import { TranslationService } from '../../core/i18n/translation.service';
import { ProjectKind } from '../../shared/models';
import { OrgStore } from '../../state/org.store';
import { modes } from './map-rows';
import { NO_DIRECTION, ProjectFilters, deptKey } from './project-filters';

/** The one toolbar of the Projects section. Every view shows the same scope,
 *  search and project filters; a view's own come after them (`extra`). */
@Component({
  selector: 'op-project-toolbar',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, HelpTipComponent, SearchBoxComponent, SegComponent, ToolbarComponent],
  styles: [`
    :host { display: block; min-width: 0; }
    .scope { --seg-accent: var(--text-primary); display: inline-flex; align-items: center; gap: .25rem; }
    @media (max-width: 1023.98px) { .scope ds-help-tip { display: none; } }
  `],
  template: `
    <ds-toolbar [filters]="list()" (filterChange)="apply($event)" (reset)="reset()">
      <!-- Whose projects: mine (responsible or participant) or all. -->
      <span ngProjectAs="[ds-toolbar-scope]" class="scope">
        <ds-seg [inline]="true" iconOnly="tablet" [options]="scopes()" [value]="filters.scope()"
                [ariaLabel]="'projects.scope.label' | translate" (change)="filters.scope.set($any($event))" />
        <ds-help-tip class="ds-hide-phone" [text]="'fieldHelp.projects.scope' | translate" />
      </span>
      <ds-search-box size="toolbar" [(value)]="filters.query" [placeholder]="'projects.search.placeholder' | translate" />
    </ds-toolbar>
  `,
})
export class ProjectToolbar {
  /** The view's own filters. */
  readonly extra = input<readonly DsFilter[]>([]);
  readonly extraChange = output<DsFilterChange>();
  readonly extraReset = output<void>();

  protected readonly filters = inject(ProjectFilters);
  private readonly org = inject(OrgStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  protected readonly scopes = computed<DsSegOption<'mine' | 'all'>[]>(() => {
    this.i18n.lang();
    const all = this.filters.all();
    return [
      { value: 'mine', icon: 'person', label: this.translate.instant('projects.scope.mine', { count: all.filter(p => this.filters.isMine(p)).length }) },
      { value: 'all', icon: 'public', label: this.translate.instant('projects.scope.all', { count: all.length }) },
    ];
  });

  protected readonly list = computed<DsFilter[]>(() => {
    this.i18n.lang();
    this.org.units(); // re-label once the unit names arrive
    const f = this.filters;
    const t = (key: string) => this.translate.instant(key) as string;
    const all = f.all();
    const ofKind = all.filter(p => f.fits(p, 'kind'));
    const inactive = all.filter(p => p.status !== 'active' && f.fits(p, 'inactive')).length;
    const label = (key: string) => key.startsWith('u:') ? this.org.nameOf(key.slice(2)) : key.slice(2);
    const units = [...new Set([...all.map(deptKey), ...f.units()])].filter(Boolean)
      .map(value => ({ value, label: label(value) })).sort((a, b) => a.label.localeCompare(b.label));
    const directions = [...new Set(all.map(p => p.direction))].filter((d): d is string => !!d).sort()
      .map(value => ({ value, label: value }));
    const out: DsFilter[] = [{
      key: 'kind', kind: 'one', group: 'what', label: t('projects.filters.kind'), value: f.kind() === 'all' ? '' : f.kind(),
      options: (['product', 'initiative'] as const).map(k => ({
        value: k, label: t('projects.kindFilter.' + k), hint: String(ofKind.filter(p => p.kind === k).length),
      })),
    }];
    // Nothing to pick from until a project carries one.
    if (directions.length || f.direction()) {
      out.push({ key: 'direction', kind: 'one', group: 'what', label: t('projects.map.direction'), value: f.direction(),
        options: [...directions, { value: NO_DIRECTION, label: t('projects.map.none') }] });
    }
    if (units.length) {
      out.push({ key: 'unit', kind: 'many', group: 'who', label: t('kanban.deptFilter'), options: units, value: f.units() });
    }
    out.push(
      { key: 'mode', kind: 'one', group: 'state', label: t('projects.map.mode'), value: f.mode(),
        options: modes.map(value => ({ value, label: t('projects.map.modes.' + value) })) },
      { key: 'inactive', kind: 'flag', group: 'state', value: f.inactive(),
        label: inactive ? `${t('projects.showInactive')} · ${inactive}` : t('projects.showInactive') },
    );
    return [...out, ...this.extra()];
  });

  protected apply(change: DsFilterChange): void {
    const f = this.filters;
    if ('kind' in change) f.kind.set((change['kind'] || 'all') as 'all' | ProjectKind);
    if ('direction' in change) f.direction.set(change['direction']);
    if ('unit' in change) f.units.set(manyValues(change['unit']));
    if ('mode' in change) f.mode.set(change['mode']);
    if ('inactive' in change) f.setInactive(change['inactive'] === '1');
    if (this.extra().some(x => x.key in change)) this.extraChange.emit(change);
  }

  protected reset(): void {
    this.filters.reset();
    this.extraReset.emit();
  }
}
