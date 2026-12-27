import { Component, Input, computed, inject, signal } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TaskSummary } from '../../shared/models';
import { OrgStore } from '../../state/org.store';
import { ProjectsStore } from '../../state/projects.store';
import { TranslationService } from '../../core/i18n/translation.service';
import { DsSelectOption } from '../../../ui/primitives/select.component';
import { MultiSelectComponent } from '../../../ui/primitives/multi-select.component';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';
import { MY_ZONE, NO_PROJECT, WorkFilters } from './work-filters';

/**
 * The shared filter fields of the board and the task list: people, tags,
 * units, projects — one `ds-multi-select` each, in one grid, so every field
 * has the same shape and the sheet stays the same size however many tags or
 * projects the company has. Options come from the tasks the host has loaded:
 * a value that matches nothing on screen is not offered.
 *
 * The host owns the `WorkFilters` and its own extra controls (sort, saved
 * views, grouping); this renders only the fields.
 */
@Component({
  selector: 'op-work-filter-fields',
  standalone: true,
  imports: [TranslateModule, MultiSelectComponent, FieldHelpDirective, HelpTipComponent],
  template: `
    <div class="wff">
      @if (peopleOptions().length || filters.people().length) {
        <div class="wff__field" [dsFieldHelp]="'fieldHelp.workFilters.people' | translate">
          <span class="ds-caption wff__label">{{ 'workFilters.people' | translate }}<ds-help-tip /></span>
          <ds-multi-select [options]="peopleOptions()" [value]="filters.people()"
                           [placeholder]="'workFilters.peoplePlaceholder' | translate"
                           [ariaLabel]="'workFilters.people' | translate"
                           (valueChange)="filters.people.set($event)" />
        </div>
      }
      @if (tagOptions().length || filters.tags().length) {
        <div class="wff__field" [dsFieldHelp]="'fieldHelp.workFilters.tags' | translate">
          <span class="ds-caption wff__label">{{ 'workFilters.tags' | translate }}<ds-help-tip /></span>
          <ds-multi-select [options]="tagOptions()" [value]="filters.tags()"
                           [placeholder]="'workFilters.tagsPlaceholder' | translate"
                           [ariaLabel]="'workFilters.tags' | translate"
                           (valueChange)="filters.tags.set($event)" />
        </div>
      }
      @if (unitOptions().length || filters.units().length) {
        <div class="wff__field" [dsFieldHelp]="'fieldHelp.workFilters.units' | translate">
          <span class="ds-caption wff__label">{{ 'workFilters.units' | translate }}<ds-help-tip /></span>
          <ds-multi-select [options]="unitOptions()" [value]="filters.units()"
                           [placeholder]="'workFilters.unitsPlaceholder' | translate"
                           [ariaLabel]="'workFilters.units' | translate"
                           (valueChange)="filters.units.set($event)" />
        </div>
      }
      @if (projectOptions().length || filters.projects().length) {
        <div class="wff__field" [dsFieldHelp]="'fieldHelp.workFilters.projects' | translate">
          <span class="ds-caption wff__label">{{ 'workFilters.projects' | translate }}<ds-help-tip /></span>
          <ds-multi-select [options]="projectOptions()" [value]="filters.projects()"
                           [placeholder]="'workFilters.projectsPlaceholder' | translate"
                           [ariaLabel]="'workFilters.projects' | translate"
                           (valueChange)="filters.projects.set($event)" />
        </div>
      }
    </div>
  `,
  styles: [`
    :host { display: block; }
    .wff { display: grid; grid-template-columns: 1fr; gap: 0.75rem 1rem; }
    @media (min-width: 768px) { .wff { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
    .wff__field { display: flex; flex-direction: column; gap: 0.25rem; min-width: 0; }
    .wff__label { color: var(--text-muted); display: inline-flex; align-items: center; gap: 0.25rem; }
  `],
})
export class WorkFilterFieldsComponent {
  @Input({ required: true }) filters!: WorkFilters;
  /** The tasks the host shows, before these filters — the source of options. */
  @Input({ required: true }) set tasks(v: TaskSummary[]) { this.taskList.set(v ?? []); }
  /** Offer "my zone" among the units — only to someone who heads a unit. */
  @Input() set showZone(v: boolean) { this.zone.set(v); }

  private readonly org = inject(OrgStore);
  private readonly projects = inject(ProjectsStore);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);

  private readonly taskList = signal<TaskSummary[]>([]);
  private readonly zone = signal(false);

  /** Everyone responsible for a loaded task, by name. */
  protected readonly peopleOptions = computed<DsSelectOption[]>(() => {
    const byEmail = new Map<string, string>();
    for (const t of this.taskList()) {
      for (const p of t.responsible ?? []) {
        const e = (p.email ?? '').toLowerCase();
        if (e && !byEmail.has(e)) byEmail.set(e, p.name || p.email);
      }
    }
    return [...byEmail]
      .map(([email, name]) => ({ value: email, label: name, hint: email }))
      .sort((a, b) => a.label.localeCompare(b.label));
  });

  protected readonly tagOptions = computed<DsSelectOption[]>(() => {
    const set = new Set<string>();
    for (const t of this.taskList()) for (const tag of t.tags ?? []) set.add(tag);
    return [...set].sort().map((tag) => ({ value: tag, label: `#${tag}` }));
  });

  /** Units owning a loaded task, by the name 1C gives them; "my zone" first. */
  protected readonly unitOptions = computed<DsSelectOption[]>(() => {
    this.org.units(); // re-label once the unit names arrive
    this.i18n.lang();
    const set = new Set<string>();
    for (const t of this.taskList()) if (t.unitId) set.add(t.unitId);
    const units = [...set]
      .map((id) => ({ value: id, label: this.org.nameOf(id) }))
      .sort((a, b) => a.label.localeCompare(b.label));
    return this.zone()
      ? [{ value: MY_ZONE, label: this.translate.instant('workFilters.myZone') }, ...units]
      : units;
  });

  /** Projects of the loaded tasks, by name; "no project" when some have none. */
  protected readonly projectOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    const names = new Map(this.projects.projects().map((p) => [p.id, p.name] as const));
    const ids = new Set<string>();
    let orphan = false;
    for (const t of this.taskList()) {
      if (t.linkedProjectId) ids.add(t.linkedProjectId); else orphan = true;
    }
    const opts = [...ids]
      .filter((id) => names.has(id))
      .map((id) => ({ value: id, label: names.get(id)! }))
      .sort((a, b) => a.label.localeCompare(b.label));
    return orphan
      ? [...opts, { value: NO_PROJECT, label: this.translate.instant('workFilters.noProject') }]
      : opts;
  });
}
