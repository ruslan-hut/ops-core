import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed, toObservable, toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { EMPTY, catchError, debounceTime, filter, map, switchMap, tap } from 'rxjs';
import { ButtonComponent, ConfirmService, IconComponent, PageComponent, SegComponent, ToolbarComponent, TooltipDirective } from '../../../ui';
import { DsFilter, DsFilterChange } from '../../../ui/toolbar-filters';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslationService } from '../../core/i18n/translation.service';
import { bindQueryParams } from '../../core/list-query';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { TasksStore } from '../../state/tasks.store';
import { Project, ProjectConflicts, ProjectMilestone } from '../../shared/models';
import { TaskPanelComponent } from '../kanban/task-panel.component';
import { TaskPaneHost } from '../work/task-pane';
import { MapConflictsComponent } from './map-conflicts';
import { PROJECTS_VIEW_PATH, ProjectsView, projectsViewOptions } from './projects-view';
import {
  MapScale, SCALE, calendarDays, dayKey, groupProjects, modes, placeMilestone, relatedProjects, scales,
} from './map-rows';
import { OPENS_IN_PANEL, ProjectLink } from './project-link';
import { ProjectPanel } from './project-panel';

@Component({
  selector: 'op-project-map',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, TranslateModule, LiveDatePipe, ButtonComponent, IconComponent, PageComponent,
    SegComponent, ToolbarComponent, TooltipDirective, MapConflictsComponent, ProjectLink, ProjectPanel, TaskPanelComponent],
  providers: [{ provide: OPENS_IN_PANEL, useValue: 'project' }],
  templateUrl: './project-map.html',
  styleUrl: './project-map.css',
})
export class ProjectMapComponent implements TaskPaneHost {
  private readonly store = inject(ProjectsStore);
  private readonly tasks = inject(TasksStore);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly dialogs = inject(ConfirmService);
  private readonly i18n = inject(TranslationService);
  private readonly destroy = inject(DestroyRef);
  protected readonly state = signal<'loading' | 'error' | 'ready'>('loading');
  protected readonly map = computed(() => this.state() === 'ready' ? this.store.map() : null);
  protected readonly views = computed(() => {
    this.i18n.lang();
    return projectsViewOptions(k => this.i18n.t(k));
  });

  protected switchView(view: ProjectsView): void {
    void this.router.navigate([PROJECTS_VIEW_PATH[view]]);
  }

  private readonly direction = signal('');
  private readonly mode = signal('');
  private readonly mine = signal(false);

  /** The open project (`?project=`) and the task opened over it (`?open=`). */
  protected readonly selected = toSignal(this.route.queryParamMap.pipe(map(q => q.get('project') ?? '')), { initialValue: '' });
  protected readonly task = taskPanelUrlState();
  private readonly taskPanel = viewChild(TaskPanelComponent);
  private readonly projectPanel = viewChild(ProjectPanel);

  protected select(id: string | null): void {
    // As the task panel's: opening adds a step to go back from, closing does not.
    void this.router.navigate([], { relativeTo: this.route, queryParams: { project: id, open: null },
      queryParamsHandling: 'merge', replaceUrl: !id });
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

  protected readonly scale = signal<MapScale>('quarter');
  protected readonly scaleOptions = computed(() => {
    this.i18n.lang();
    return scales.map(value => ({ value, label: this.i18n.t('projects.map.scales.' + value) }));
  });
  /** In weeks from the one the scale opens on. */
  protected readonly offset = signal(0);
  protected readonly placeMilestone = placeMilestone;
  protected readonly today = signal(dayKey(new Date()));
  protected readonly days = computed(() => {
    const { weeks, before } = SCALE[this.scale()];
    return calendarDays(new Date(this.today() + 'T12:00:00'), this.offset() - before, weeks);
  });
  protected readonly weeks = computed(() => this.days().filter((_, i) => i % 7 === 0));
  /** The axis: a column per week under its month, or per day under its week. */
  protected readonly cells = computed(() => this.scale() === 'month' ? this.days() : this.weeks());
  protected readonly current = computed(() => this.days().includes(this.today())
    ? this.cells().filter(c => c <= this.today()).at(-1) : undefined);
  protected readonly spans = computed(() => {
    if (this.scale() === 'month') return this.weeks().map(start => ({ start, cells: 7 }));
    const months: { start: string; cells: number }[] = [];
    for (const start of this.weeks()) {
      const last = months.at(-1);
      if (last?.start.slice(0, 7) === start.slice(0, 7)) last.cells++; else months.push({ start, cells: 1 });
    }
    return months;
  });

  protected move(way: number): void {
    this.offset.update(o => o + way * SCALE[this.scale()].step);
  }

  protected setScale(scale: string): void {
    this.scale.set(scale === 'month' ? 'month' : 'quarter');
    this.offset.set(0);
  }

  /** Groups whose projects without milestones are shown. */
  protected readonly unfolded = signal<ReadonlySet<string>>(new Set());

  protected toggleFold(name: string): void {
    this.unfolded.update(open => {
      const next = new Set(open);
      if (!next.delete(name)) next.add(name);
      return next;
    });
  }

  protected rowsOf(group: { name: string; rows: Project[] }): Project[] {
    return this.unfolded().has(group.name) ? group.rows
      : group.rows.filter(p => p.milestones?.length || p.id === this.selected() || this.linked().has(p.id));
  }

  protected readonly names = computed(() => new Map(this.map()?.projects.map(p => [p.id, p.name])));
  protected readonly groups = computed(() => groupProjects(this.map()?.projects ?? [], this.direction(),
    this.mode(), this.mine(), this.session.user()?.email ?? ''));
  protected readonly hasMilestones = computed(() => this.groups().some(g => g.rows.some(p => p.milestones?.length)));
  private readonly visible = computed(() => new Set(this.groups().flatMap(g => g.rows.map(p => p.id))));
  private readonly relations = computed(() => this.visible().has(this.selected())
    ? relatedProjects(this.map()?.relations ?? [], this.selected()) : []);
  protected readonly linked = computed(() => new Set(this.relations().map(r => r.other)));
  /** The milestones the open project's relations name, on both sides. */
  protected readonly tied = computed(() => new Set(this.relations().flatMap(r => [r.fromMilestoneId, r.toMilestoneId])));
  protected readonly only = computed(() => this.direction() || this.mode() || this.mine() ? this.visible() : null);
  protected readonly conflicts = signal<ProjectConflicts | null>(null);
  protected readonly conflictsFailed = signal(false);
  protected readonly decisions = computed(() => {
    const all = this.map()?.decisions ?? [];
    const only = this.only();
    return all.filter(d => !only || d.projectIds.some(id => only.has(id)))
      .sort((a, b) => b.date.localeCompare(a.date) || b.createdAt.localeCompare(a.createdAt)).slice(0, 10);
  });

  protected readonly filters = computed<DsFilter[]>(() => {
    this.i18n.lang();
    const t = (key: string) => this.i18n.t('projects.map.' + key);
    const names = new Set((this.map()?.projects ?? []).map(p => p.direction).filter((d): d is string => !!d));
    return [
      { key: 'direction', kind: 'one', group: 'what', label: t('direction'), value: this.direction(),
        options: [...Array.from(names).sort().map(value => ({ value, label: value })), { value: ' ', label: t('none') }] },
      { key: 'mode', kind: 'one', group: 'state', label: t('mode'), value: this.mode(),
        options: modes.map(value => ({ value, label: t('modes.' + value) })) },
      { key: 'mine', kind: 'flag', group: 'who', label: t('mine'), value: this.mine() },
    ];
  });

  constructor() {
    const timer = setInterval(() => this.today.set(dayKey(new Date())), 60000);
    this.destroy.onDestroy(() => clearInterval(timer));
    bindQueryParams([
      { key: 'direction', get: this.direction, set: v => this.direction.set(v) },
      { key: 'mode', get: this.mode, set: v => this.mode.set(v) },
      { key: 'mine', get: () => this.mine() ? '1' : '', set: v => this.mine.set(v === '1') },
      { key: 'scale', get: this.scale, set: v => this.setScale(v) },
    ]);
    // Every change of the map, an event's included, can settle or raise a conflict.
    toObservable(this.map).pipe(
      filter(map => !!map?.projects.length),
      debounceTime(300),
      switchMap(() => this.readConflicts()),
      takeUntilDestroyed(),
    ).subscribe();
    this.load();
  }

  protected readConflicts() {
    return this.store.loadConflicts().pipe(
      tap(found => {
        this.conflicts.set(found);
        this.conflictsFailed.set(false);
        // Tasks are named from the list. Without it they show their references.
        if (found.items.some(c => c.taskIds?.length) && !this.tasks.tasks().length && !this.tasks.loading()) {
          this.tasks.load().subscribe({ error: () => undefined });
        }
      }),
      catchError(() => {
        this.conflicts.set(null);
        this.conflictsFailed.set(true);
        return EMPTY;
      }),
    );
  }

  protected retryConflicts(): void {
    this.readConflicts().pipe(takeUntilDestroyed(this.destroy)).subscribe();
  }

  protected load(): void {
    this.state.set('loading');
    this.store.loadMap().pipe(takeUntilDestroyed(this.destroy)).subscribe({
      next: () => this.state.set('ready'),
      error: () => this.state.set('error'),
    });
  }

  protected apply(change: DsFilterChange): void {
    if ('direction' in change) this.direction.set(change['direction']);
    if ('mode' in change) this.mode.set(change['mode']);
    if ('mine' in change) this.mine.set(change['mine'] === '1');
  }

  protected reset(): void {
    this.apply({ direction: '', mode: '', mine: '' });
  }

  protected status(m: ProjectMilestone): string {
    return m.doneAt ? 'done' : m.date.slice(0, 10) < this.today() ? 'late' : 'planned';
  }
}
