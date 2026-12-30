import { Signal, computed, inject } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';

import { TranslationService } from '../../core/i18n/translation.service';
import { TaskSummary } from '../../shared/models';
import { OrgStore } from '../../state/org.store';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { TasksStore } from '../../state/tasks.store';
import type { DsSelectOption } from '../../../ui/primitives/select.component';
import { DsFilter, DsFilterChange, manyValues } from '../../../ui/toolbar-filters';
import { MY_ZONE, NO_PROJECT, WorkFilters } from './work-filters';

/** The four axes by the field's key, which is the URL's too. */
const AXES = { responsible: 'people', role: 'units', project: 'projects', tag: 'tags' } as const;

/** What a filter change says about the shared axes. */
export function applyWorkFilterChange(wf: WorkFilters, change: DsFilterChange): void {
  for (const [key, axis] of Object.entries(AXES)) {
    if (key in change) wf[axis].set(manyValues(change[key]));
  }
}

/** Everyone responsible for one of the tasks, by name. */
function peopleOptions(tasks: readonly TaskSummary[]): DsSelectOption[] {
  const byEmail = new Map<string, string>();
  for (const t of tasks) {
    for (const p of t.responsible ?? []) {
      const e = (p.email ?? '').toLowerCase();
      if (e && !byEmail.has(e)) byEmail.set(e, p.name || p.email);
    }
  }
  return [...byEmail]
    .map(([email, name]) => ({ value: email, label: name, hint: email }))
    .sort((a, b) => a.label.localeCompare(b.label));
}

/**
 * The filters the board, the table and the timeline share, for `<ds-toolbar>`.
 * Options come from the loaded tasks: a value that matches nothing on screen is
 * not offered, and an axis with neither options nor a pick has no field.
 * Call in an injection context.
 */
export function workFilterList(wf: WorkFilters): Signal<DsFilter[]> {
  const tasks = inject(TasksStore);
  const org = inject(OrgStore);
  const projects = inject(ProjectsStore);
  const session = inject(SessionStore);
  const translate = inject(TranslateService);
  const i18n = inject(TranslationService);

  const people = computed(() => peopleOptions(tasks.tasks()));
  const tags = computed<DsSelectOption[]>(() =>
    [...new Set(tasks.tasks().flatMap((t) => t.tags ?? []))].sort().map((tag) => ({ value: tag, label: `#${tag}` })));

  /** Units by the name 1C gives them; "my zone" first, for who heads one. */
  const units = computed<DsSelectOption[]>(() => {
    org.units(); // re-label once the unit names arrive
    i18n.lang();
    const ids = new Set(tasks.tasks().map((t) => t.unitId).filter((id): id is string => !!id));
    const list = [...ids]
      .map((id) => ({ value: id, label: org.nameOf(id) }))
      .sort((a, b) => a.label.localeCompare(b.label));
    return session.scope().length > 0
      ? [{ value: MY_ZONE, label: translate.instant('workFilters.myZone') }, ...list]
      : list;
  });

  const projectList = computed<DsSelectOption[]>(() => {
    i18n.lang();
    const names = new Map(projects.projects().map((p) => [p.id, p.name] as const));
    const ids = new Set(tasks.tasks().map((t) => t.linkedProjectId ?? ''));
    const list = [...ids]
      .filter((id) => names.has(id))
      .map((id) => ({ value: id, label: names.get(id)! }))
      .sort((a, b) => a.label.localeCompare(b.label));
    return ids.has('')
      ? [...list, { value: NO_PROJECT, label: translate.instant('workFilters.noProject') }]
      : list;
  });

  return computed<DsFilter[]>(() => {
    i18n.lang();
    const field = (
      key: keyof typeof AXES, group: DsFilter['group'], options: DsSelectOption[],
    ): DsFilter => ({
      kind: 'many', key, group, options, value: wf[AXES[key]](),
      label: translate.instant(`workFilters.${AXES[key]}`),
      help: translate.instant(`fieldHelp.workFilters.${AXES[key]}`),
    });
    return [
      field('responsible', 'who', people()),
      field('role', 'who', units()),
      field('project', 'what', projectList()),
      field('tag', 'what', tags()),
    ].filter((f) => f.kind === 'many' && (f.options.length > 0 || f.value.length > 0));
  });
}
