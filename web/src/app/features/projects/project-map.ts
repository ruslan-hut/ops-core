import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed, toObservable } from '@angular/core/rxjs-interop';
import { Router, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { EMPTY, catchError, debounceTime, filter, switchMap, tap } from 'rxjs';
import { ButtonComponent, IconComponent, PageComponent, SegComponent, ToolbarComponent, TooltipDirective } from '../../../ui';
import { DsFilter, DsFilterChange } from '../../../ui/toolbar-filters';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslationService } from '../../core/i18n/translation.service';
import { bindQueryParams } from '../../core/list-query';
import { ProjectsStore } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { TasksStore } from '../../state/tasks.store';
import { ProjectConflicts, ProjectMilestone } from '../../shared/models';
import { MapConflictsComponent } from './map-conflicts';
import { PROJECTS_VIEW_PATH, ProjectsView, projectsViewOptions } from './projects-view';
import { calendarDays, dayKey, groupProjects, modes, relatedProjects } from './map-rows';

@Component({
  selector: 'op-project-map',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, TranslateModule, LiveDatePipe, ButtonComponent, IconComponent, PageComponent,
    SegComponent, ToolbarComponent, TooltipDirective, MapConflictsComponent],
  templateUrl: './project-map.html',
  styleUrl: './project-map.css',
})
export class ProjectMapComponent {
  private readonly store = inject(ProjectsStore);
  private readonly tasks = inject(TasksStore);
  private readonly session = inject(SessionStore);
  private readonly router = inject(Router);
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
  protected readonly selected = signal('');
  protected readonly offset = signal(0);
  protected readonly today = signal(dayKey(new Date()));
  protected readonly days = computed(() => calendarDays(new Date(this.today() + 'T12:00:00'), this.offset()));
  protected readonly weeks = computed(() => this.days().filter((_, i) => i % 7 === 0));
  protected readonly names = computed(() => new Map(this.map()?.projects.map(p => [p.id, p.name])));
  protected readonly groups = computed(() => groupProjects(this.map()?.projects ?? [], this.direction(),
    this.mode(), this.mine(), this.session.user()?.email ?? ''));
  protected readonly hasMilestones = computed(() => this.groups().some(g => g.rows.some(p => p.milestones?.length)));
  private readonly visible = computed(() => new Set(this.groups().flatMap(g => g.rows.map(p => p.id))));
  protected readonly relations = computed(() => this.visible().has(this.selected())
    ? relatedProjects(this.map()?.relations ?? [], this.selected()) : []);
  protected readonly linked = computed(() => new Set(this.relations().map(r => r.other)));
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
