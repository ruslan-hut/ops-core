import { Component, DestroyRef, OnInit, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { ApiService } from '../../core/api.service';
import { STATUSES, TaskStatus } from '../../shared/models';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { SkeletonComponent } from '../../../ui/primitives/skeleton.component';

interface ResolvedTask {
  id: string;
  title: string;
  status: TaskStatus;
}

/**
 * `/task/:ref` — a task by its id or the leading part of it ("Tc32d41b2"),
 * the short link the task panel copies and the MCP tools hand out. One match
 * opens the task panel on the board in place of this URL; several (a shared
 * prefix) are listed to pick from; none says so.
 */
@Component({
  selector: 'op-task-ref',
  standalone: true,
  imports: [RouterLink, TranslateModule, CardComponent, IconComponent, SkeletonComponent],
  template: `
<div class="tr">
  <header class="tr__head">
    <h1 class="ds-h1">{{ 'taskRef.title' | translate: { ref: ref() } }}</h1>
  </header>

  @switch (state()) {
    @case ('loading') {
      <ds-skeleton height="3rem" />
    }
    @case ('many') {
      <p class="tr__lead">{{ 'taskRef.many' | translate }}</p>
      <ds-card padding="none">
        <ul class="tr__list">
          @for (t of matches(); track t.id) {
            <li>
              <a class="tr__row" [routerLink]="['/work/board']" [queryParams]="{ open: t.id }">
                <span class="tr__id ds-tabular">{{ t.id.slice(0, 9) }}</span>
                <span class="tr__title">{{ t.title }}</span>
                <span class="tr__status ds-caption">{{ statusLabel(t.status) | translate }}</span>
              </a>
            </li>
          }
        </ul>
      </ds-card>
    }
    @default {
      <ds-card padding="lg">
        <div class="tr__empty">
          <ds-icon name="search_off" [size]="32" />
          <p>{{ (state() === 'bad' ? 'taskRef.bad' : 'taskRef.notFound') | translate }}</p>
          <a routerLink="/work/board">{{ 'taskRef.toBoard' | translate }}</a>
        </div>
      </ds-card>
    }
  }
</div>
  `,
  styles: [`
    .tr {
      padding: 1.25rem; display: flex; flex-direction: column; gap: 1rem;
      max-width: 48rem; width: 100%; margin-inline: auto;
    }
    @media (min-width: 768px) { .tr { padding: 2rem; } }
    .tr__lead { color: var(--text-secondary); margin: 0; }
    .tr__list { list-style: none; margin: 0; padding: 0; }
    .tr__list li + li { border-top: 1px solid var(--border-subtle); }
    .tr__row {
      display: grid; grid-template-columns: auto 1fr; gap: 0.25rem 0.75rem;
      align-items: baseline; padding: 0.75rem 1rem; min-height: 40px;
      color: var(--text-primary); text-decoration: none;
    }
    .tr__row:hover { background: var(--surface-sunken); }
    .tr__id { color: var(--text-muted); }
    .tr__title { min-width: 0; overflow-wrap: anywhere; }
    .tr__status { grid-column: 2; color: var(--text-secondary); }
    @media (min-width: 768px) {
      .tr__row { grid-template-columns: auto 1fr auto; }
      .tr__status { grid-column: auto; }
    }
    .tr__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      color: var(--text-secondary); text-align: center;
    }
    .tr__empty p { margin: 0; }
  `],
})
export class TaskRefComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly ref = signal('');
  protected readonly state = signal<'loading' | 'many' | 'none' | 'bad'>('loading');
  protected readonly matches = signal<ResolvedTask[]>([]);

  ngOnInit(): void {
    this.route.paramMap.pipe(takeUntilDestroyed(this.destroyRef)).subscribe((p) => {
      const ref = p.get('ref') ?? '';
      this.ref.set(ref);
      this.resolve(ref);
    });
  }

  protected statusLabel(status: TaskStatus): string {
    return STATUSES.find((s) => s.key === status)?.labelKey ?? status;
  }

  private resolve(ref: string): void {
    this.state.set('loading');
    this.api.get<{ tasks: ResolvedTask[] }>(`/tasks/resolve/${encodeURIComponent(ref)}`).subscribe({
      next: ({ tasks }) => {
        if (tasks.length === 1) {
          // The board with the panel open takes this URL's place, so back
          // returns to wherever the link was clicked.
          void this.router.navigate(['/work/board'], {
            queryParams: { open: tasks[0].id },
            replaceUrl: true,
          });
          return;
        }
        this.matches.set(tasks);
        this.state.set(tasks.length > 1 ? 'many' : 'none');
      },
      error: (err) => this.state.set(err?.status === 400 ? 'bad' : 'none'),
    });
  }
}
