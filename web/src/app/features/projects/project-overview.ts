import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, convertToParamMap } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { map } from 'rxjs';
import { ButtonComponent, ConfirmService, IconComponent, PageComponent, SegComponent, TooltipDirective } from '../../../ui';
import { DsFilter, DsFilterChange } from '../../../ui/toolbar-filters';
import { TranslationService } from '../../core/i18n/translation.service';
import { bindQueryParams } from '../../core/list-query';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { OrgStore } from '../../state/org.store';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { TasksStore } from '../../state/tasks.store';
import { Project, ProjectMilestone, TaskSummary } from '../../shared/models';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { TaskPaneHost } from '../work/task-pane';
import { applyWorkFilterChange, workFilterList } from '../work/work-filter-list';
import { WORK_FILTER_KEYS, WorkFilters, reachFilteredTasks, rememberWorkFilters, shownOfTotal } from '../work/work-filters';
import { WorkProjects } from '../work/work-projects';
import { WorkScope } from '../work/work-scope';
import { dayKey, groupProjects } from './map-rows';
import {
  Heat, Period, byPerson, heatLevel, heatOf, heatRanges, milestoneStatus, movePeriod, overviewGrid, periodStart,
  periods, planOf, tasksAt,
} from './overview-grid';
import { OverviewTasks } from './overview-tasks';
import { ProjectFilters, projectFilterBindings } from './project-filters';
import { OPENS_IN_PANEL } from './project-link';
import { ProjectPanel } from './project-panel';
import { ProjectToolbar } from './project-toolbar';
import { PROJECTS_VIEW_PATH, ProjectsView, projectsViewOptions } from './projects-view';

/** The open project's parameter here: `project` is the task filters' own. */
export const OVERVIEW_PROJECT_PARAM = 'card';

/** The total adds up every project, so its levels are this much wider. */
const TOTAL_SHARE = 5;

interface Row { key: string; name: string; heat: Heat }
interface ProjectRow extends Row { project: Project; plan: ReturnType<typeof planOf> }

/** Every project on one screen for a week, a month, a quarter or a year: its
 *  milestones on a line, over cells coloured by how many tasks are due. */
@Component({
  selector: 'op-project-overview',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, TranslateModule, ButtonComponent, IconComponent, PageComponent, SegComponent,
    TooltipDirective, OverviewTasks, ProjectPanel, ProjectToolbar, TaskPanelComponent, WorkProjects],
  providers: [{ provide: OPENS_IN_PANEL, useValue: OVERVIEW_PROJECT_PARAM }],
  templateUrl: './project-overview.html',
  styleUrl: './project-overview.css',
})
export class ProjectOverviewComponent implements TaskPaneHost {
  private readonly store = inject(ProjectsStore);
  protected readonly tasks = inject(TasksStore);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly dialogs = inject(ConfirmService);
  private readonly i18n = inject(TranslationService);
  private readonly destroy = inject(DestroyRef);

  protected readonly mapFailed = signal(false);
  protected readonly failed = computed(() => this.mapFailed() || this.tasks.loadFailed() || this.tasks.queryFailed());
  protected readonly loading = computed(() => !this.store.map() || this.tasks.queryPending()
    || (this.tasks.loading() && !this.tasks.tasks().length));

  protected readonly views = computed(() => {
    this.i18n.lang();
    return projectsViewOptions(k => this.i18n.t(k));
  });

  protected switchView(view: ProjectsView): void {
    void this.router.navigate([PROJECTS_VIEW_PATH[view]]);
  }

  // --- period ---

  protected readonly period = signal<Period>('quarter');
  /** First day of the period shown; empty — the current one. */
  protected readonly from = signal('');
  protected readonly today = signal(dayKey(new Date()));
  protected readonly grid = computed(() => overviewGrid(this.period(), this.from() || this.today()));
  protected readonly current = computed(() => this.grid().from === periodStart(this.period(), this.today()));
  protected readonly periodOptions = computed(() => {
    this.i18n.lang();
    return periods.map(value => ({ value, label: this.i18n.t('projects.overview.periods.' + value) }));
  });
  protected readonly ranges = computed(() => heatRanges(this.grid().step));

  protected setPeriod(value: string): void {
    const period = periods.find(p => p === value) ?? 'quarter';
    // What is on screen stays on screen, and today does when it was there.
    const { from, to } = this.grid();
    const anchor = this.today() >= from && this.today() <= to ? this.today() : from;
    this.period.set(period);
    this.show(periodStart(period, anchor));
  }

  protected move(way: number): void {
    this.show(movePeriod(this.period(), this.grid().from, way));
  }

  private show(start: string): void {
    this.from.set(start === periodStart(this.period(), this.today()) ? '' : start);
  }

  private format(day: string, options: Intl.DateTimeFormatOptions): string {
    return new Date(day + 'T12:00:00').toLocaleDateString(this.i18n.lang(), options);
  }

  private range(from: string, to: string): string {
    return this.format(from, { day: 'numeric', month: 'short', ...(from.slice(0, 4) !== to.slice(0, 4) && { year: 'numeric' }) })
      + ' – ' + this.format(to, { day: 'numeric', month: 'short', year: 'numeric' });
  }

  protected readonly periodLabel = computed(() => {
    const { period, from, to } = this.grid();
    const year = from.slice(0, 4);
    switch (period) {
      case 'week': return this.range(from, to);
      case 'month': return this.format(from, { month: 'long', year: 'numeric' });
      case 'quarter': return this.i18n.t('projects.overview.quarterOf', { n: Math.ceil(Number(from.slice(5, 7)) / 3), year });
      default: return year;
    }
  });

  protected readonly columns = computed(() => {
    const { cells, days, step, period, from } = this.grid();
    const today = days.includes(this.today()) ? cells.filter(c => c <= this.today()).at(-1) : undefined;
    return cells.map((key, i) => ({
      key,
      index: i + 1,
      current: key === today,
      weekend: step === 1 && [0, 6].includes(new Date(key + 'T12:00:00').getDay()),
      label: step === 1 ? this.format(key, { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' })
        : this.range(key, days[i * 7 + 6]),
      top: step === 1 ? this.format(key, { weekday: period === 'month' ? 'narrow' : 'short' }) : '',
      day: period === 'year' ? '' : String(Number(key.slice(8))),
      // The first week can start in the month before the period.
      month: key < from ? from.slice(0, 7) : key.slice(0, 7),
    }));
  });

  protected readonly months = computed(() => {
    const out: { key: string; label: string; cells: number }[] = [];
    if (this.grid().step === 1) return out;
    for (const c of this.columns()) {
      const last = out.at(-1);
      if (last?.key === c.month) last.cells++;
      else out.push({ key: c.month, cells: 1, label: this.format(c.month + '-01', { month: this.period() === 'year' ? 'short' : 'long' }) });
    }
    return out;
  });

  protected readonly now = computed(() => {
    const at = this.grid().days.indexOf(this.today());
    return at < 0 ? null : (at + .5) * 100 / this.grid().days.length;
  });

  // --- tasks ---

  protected readonly filters = inject(ProjectFilters);
  protected readonly wf = rememberWorkFilters(new WorkFilters(), { url: false });
  private readonly workFilters = workFilterList(this.wf);
  /** The Work filters, named apart from the projects' own. */
  protected readonly taskFilters = computed<DsFilter[]>(() => {
    this.i18n.lang();
    return this.workFilters().map(f => ({ ...f, label: this.i18n.t('projects.overview.taskFilters.' + f.key) }));
  });
  private readonly match = computed(() => {
    const picked = this.wf.matcher(new Set(this.session.scope()));
    return (t: TaskSummary) => t.status !== 'closed' && t.status !== 'archived' && picked(t);
  });
  private readonly served = reachFilteredTasks(this.wf, {
    scope: signal<WorkScope>('all'), match: this.match, extra: signal({ open: '1' }), search: false,
  });
  /** Projects on screen, before the task filters. One picked by name is shown
   *  whatever the project filters say. */
  private readonly projects = computed(() => {
    const picked = new Set(this.wf.projects());
    return picked.size ? this.filters.all().filter(p => picked.has(p.id) && this.filters.found(p)) : this.filters.visible();
  });
  private readonly open = computed(() => {
    const tasks = this.matching();
    if (this.wf.projects().length ? !this.filters.query().trim() : !this.filters.narrowed()) return tasks;
    const shown = new Set(this.projects().map(p => p.id));
    return tasks.filter(t => shown.has(t.linkedProjectId ?? ''));
  });
  private readonly matching = computed(() => {
    const match = this.match();
    return this.served() ? (this.tasks.filtered() ?? []).filter(t => t.status !== 'closed' && t.status !== 'archived')
      : this.tasks.tasks().filter(match);
  });
  protected readonly shown = computed(() => this.failed() || this.loading() ? null : shownOfTotal(this.tasks));

  protected applyFilter(change: DsFilterChange): void {
    applyWorkFilterChange(this.wf, change);
  }

  // --- rows ---

  protected readonly total = computed(() => heatOf(this.open(), this.grid()));
  protected readonly unfolded = signal(false);
  protected readonly people = computed<Row[]>(() => {
    const names = new Map<string, string>();
    for (const t of this.open()) for (const p of t.responsible ?? []) if (p.email && p.name) names.set(p.email.toLowerCase(), p.name);
    const picked = this.wf.people();
    return [...byPerson(this.open())].filter(([email]) => !picked.length || picked.includes(email))
      .map(([email, tasks]) => ({ key: 'u:' + email, name: names.get(email) ?? email, heat: heatOf(tasks, this.grid()) }))
      .sort((a, b) => b.heat.period.length - a.heat.period.length || a.name.localeCompare(b.name));
  });

  private readonly byProject = computed(() => {
    const out = new Map<string, TaskSummary[]>();
    for (const t of this.open()) {
      const id = t.linkedProjectId ?? '';
      const list = out.get(id);
      if (list) list.push(t); else out.set(id, [t]);
    }
    return out;
  });

  protected readonly groups = computed(() => {
    const tasks = this.byProject();
    const narrowed = this.wf.count() > this.wf.projects().length;
    return groupProjects(this.projects(), p => this.filters.directionOf(p)).map(({ name, rows }) => ({
      name,
      rows: rows.filter(p => !narrowed || tasks.has(p.id)).map((project): ProjectRow => ({
        key: 'p:' + project.id, name: project.name, project,
        heat: heatOf(tasks.get(project.id) ?? [], this.grid()), plan: planOf(project, this.grid()),
      })),
    })).filter(g => g.rows.length);
  });

  /** What the total holds past the projects above: no project, or one that is
   *  not active. */
  protected readonly rest = computed<Row[]>(() => {
    this.i18n.lang();
    const known = new Set(this.projects().map(p => p.id));
    const other = [...this.byProject()].filter(([id]) => id && !known.has(id)).flatMap(([, tasks]) => tasks);
    return [
      { key: 'none', name: this.i18n.t('workFilters.noProject'), tasks: this.byProject().get('') ?? [] },
      { key: 'other', name: this.i18n.t('projects.overview.inactive'), tasks: other },
    ].filter(r => r.tasks.length).map(r => ({ key: r.key, name: r.name, heat: heatOf(r.tasks, this.grid()) }));
  });

  protected readonly names = computed(() => new Map(this.filters.all().map(p => [p.id, p.name])));

  protected clearFilters(): void {
    this.filters.clear();
    this.wf.reset();
  }

  protected level(count: number, share: number): number {
    return heatLevel(count, this.grid().step, share);
  }

  protected readonly TOTAL_SHARE = TOTAL_SHARE;

  protected status(m: ProjectMilestone): string {
    return milestoneStatus(m, this.today());
  }

  protected milestoneLabel(m: ProjectMilestone): string {
    return [m.title, this.format(m.date.slice(0, 10), { day: 'numeric', month: 'short', year: 'numeric' }),
      this.i18n.t('projects.map.' + this.status(m))].join(', ');
  }

  // --- panels ---

  private readonly query = toSignal(this.route.queryParamMap.pipe(
    map(q => ({ card: q.get(OVERVIEW_PROJECT_PARAM) ?? '', cell: q.get('cell') ?? '' }))), { initialValue: { card: '', cell: '' } });
  protected readonly selected = computed(() => this.query().card);
  protected readonly task = taskPanelUrlState();
  private readonly taskPanel = viewChild(TaskPanelComponent);
  private readonly projectPanel = viewChild(ProjectPanel);

  /** The count whose tasks are listed: `?cell=<row>~<column>`. None when the
   *  period no longer has that column. */
  protected readonly cell = computed(() => {
    const [row, column] = this.query().cell.split('~');
    if (this.selected() || !column) return null;
    const found = row === 'all' ? { name: this.i18n.t('projects.overview.total'), heat: this.total() }
      : [...this.people(), ...this.rest(), ...this.groups().flatMap(g => g.rows)].find(r => r.key === row);
    const own = column === 'late' || column === 'undated' ? this.i18n.t('projects.overview.' + column)
      : column === 'period' ? this.periodLabel() : this.columns().find(c => c.key === column)?.label;
    return found && own ? { id: row + '~' + column, name: found.name, when: own, tasks: tasksAt(found.heat, column) } : null;
  });

  protected select(card: string | null): void {
    this.openPane(card, null);
  }

  protected selectCell(row: string, column: string): void {
    const id = row + '~' + column;
    this.openPane(null, this.cell()?.id === id ? null : id);
  }

  protected closeCell(): void {
    this.openPane(null, null);
  }

  private openPane(card: string | null, cell: string | null): void {
    // As the task panel's: opening adds a step to go back from, closing does not.
    void this.router.navigate([], { relativeTo: this.route, queryParams: { [OVERVIEW_PROJECT_PARAM]: card, cell, open: null },
      queryParamsHandling: 'merge', replaceUrl: !card && !cell });
  }

  hasUnsaved(): boolean {
    return !!this.taskPanel()?.hasUnsaved();
  }

  canLeave(): boolean | Promise<boolean> {
    const panel = this.projectPanel();
    if (panel?.busy()) return false;
    return !panel?.dirty() || this.dialogs.ask({
      message: this.i18n.t('ds.modal.discardBody'), confirmLabel: this.i18n.t('ds.modal.discard'),
      cancelLabel: this.i18n.t('ds.modal.keepEditing'), danger: true,
    });
  }

  constructor() {
    const timer = setInterval(() => this.today.set(dayKey(new Date())), 60000);
    this.destroy.onDestroy(() => clearInterval(timer));
    const params = this.route.snapshot.queryParams;
    // `q` searches the projects here, not the tasks.
    this.wf.applyParams(convertToParamMap(Object.fromEntries(WORK_FILTER_KEYS.filter(k => k in params).map(k => [k, params[k]]))));
    const work = computed(() => {
      const p: Record<string, string> = {};
      this.wf.writeParams(p);
      return p;
    });
    bindQueryParams([
      ...projectFilterBindings(this.filters),
      ...WORK_FILTER_KEYS.map(key => ({ key, initial: '', get: () => work()[key] ?? '', set: () => undefined })),
      { key: 'period', get: this.period, set: v => this.period.set(periods.find(p => p === v) ?? 'quarter') },
      { key: 'from', get: this.from, set: v => { if (/^\d{4}-\d\d-\d\d$/.test(v) && !isNaN(Date.parse(v))) this.from.set(v); } },
    ]);
    // Unit names label the filter; without them it shows a placeholder.
    inject(OrgStore).ensureLoaded().pipe(takeUntilDestroyed()).subscribe({ error: () => undefined });
    this.load();
  }

  protected load(): void {
    this.mapFailed.set(false);
    this.store.loadMap().pipe(takeUntilDestroyed(this.destroy)).subscribe({ error: () => this.mapFailed.set(true) });
    if (this.tasks.queryFailed()) this.tasks.retryQuery();
    else if ((!this.tasks.tasks().length || this.tasks.loadFailed()) && !this.tasks.loading()) {
      this.tasks.load().subscribe({ error: () => undefined });
    }
  }
}
