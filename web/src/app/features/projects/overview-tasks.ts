import { CdkTrapFocus } from '@angular/cdk/a11y';
import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, computed, effect, inject, input, output, viewChild,
} from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { ButtonComponent, ChipComponent, IconComponent } from '../../../ui';
import { dialogOpen } from '../../../ui/overlay';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TaskSummary } from '../../shared/models';
import { overdueForDoer } from '../../shared/task-overdue';
import { ProjectLink } from './project-link';

/** The tasks behind one count of the overview, beside or over it. */
@Component({
  selector: 'op-overview-tasks',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [CdkTrapFocus, TranslateModule, LiveDatePipe, ButtonComponent, ChipComponent, IconComponent, ProjectLink],
  host: {
    '(document:keydown.escape)': 'onEscape($event)',
    '[class.docked]': 'docked()',
    '[hidden]': 'covered()',
  },
  styleUrls: ['./project-panel.css', './overview-tasks.css'],
  template: `
    @if (!docked()) { <div class="scrim" role="presentation" (click)="closed.emit()"></div> }
    <aside #dialog tabindex="-1" [cdkTrapFocus]="!docked() && !covered()" aria-labelledby="overview-tasks-title"
           [attr.role]="docked() ? null : 'dialog'" [attr.aria-modal]="docked() ? null : 'true'">
      <header>
        <p class="when ds-tabular">{{ when() }}</p>
        <ds-button size="icon" variant="ghost" [ariaLabel]="'common.close' | translate" (click)="closed.emit()">
          <ds-icon name="close" [size]="20" />
        </ds-button>
        <h2 id="overview-tasks-title" class="ds-h2">{{ heading() }} <span class="ds-tabular">{{ tasks().length }}</span></h2>
      </header>
      <ul class="body">
        @for (t of sorted(); track t.id) {
          <li>
            <op-project-link [task]="t.id">{{ t.title }}</op-project-link>
            @if (t.deadline) {
              <time class="ds-tabular" [class.bad]="overdue(t)" [attr.datetime]="t.deadline">{{ t.deadline | date:'d MMM' }}</time>
            }
            <div class="about">
              <ds-chip variant="status" [token]="t.status" size="sm">{{ ('task.status.' + t.status) | translate }}</ds-chip>
              <span>{{ about(t) }}</span>
            </div>
          </li>
        } @empty {
          <li class="ds-hint">{{ 'projects.overview.noTasks' | translate }}</li>
        }
      </ul>
    </aside>
  `,
})
export class OverviewTasks {
  readonly heading = input.required<string>();
  /** The dates, or what else the tasks have in common. */
  readonly when = input.required<string>();
  readonly tasks = input.required<readonly TaskSummary[]>();
  readonly projectNames = input.required<ReadonlyMap<string, string>>();
  /** Beside the screen instead of over it. */
  readonly docked = input(false);
  /** A task opened from here stands in its place. */
  readonly covered = input(false);
  readonly closed = output<void>();

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly dialog = viewChild.required<ElementRef<HTMLElement>>('dialog');
  protected readonly sorted = computed(() => [...this.tasks()].sort((a, b) =>
    (a.deadline ?? '').localeCompare(b.deadline ?? '') || a.title.localeCompare(b.title)));

  constructor() {
    const opener = document.activeElement as HTMLElement | null;
    inject(DestroyRef).onDestroy(() => {
      // Docked, the page around it looks after the focus (ds-page).
      if (!this.docked() && opener?.isConnected && opener !== document.body) opener.focus({ preventScroll: true });
    });
    effect(() => {
      if (this.covered() || this.docked()) return;
      const dialog = this.dialog().nativeElement;
      setTimeout(() => { if (!dialog.contains(document.activeElement)) dialog.focus({ preventScroll: true }); });
    });
  }

  protected overdue(t: TaskSummary): boolean {
    return overdueForDoer(t);
  }

  protected about(t: TaskSummary): string {
    return [this.projectNames().get(t.linkedProjectId ?? ''), ...(t.responsible ?? []).map(p => p.name || p.email)]
      .filter(Boolean).join(' · ');
  }

  protected onEscape(e: Event): void {
    if (this.covered() || dialogOpen()) return;
    const at = e.target instanceof HTMLElement ? e.target : null;
    // Beside the screen, Esc in one of the screen's fields belongs to the field.
    if (this.docked() && at?.matches('input, textarea, select') && !this.host.contains(at)) return;
    this.closed.emit();
  }
}
