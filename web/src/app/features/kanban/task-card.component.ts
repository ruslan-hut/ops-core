import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { TaskSummary, isClosedStatus } from '../../shared/models';
import { taskColor } from '../../shared/task-color';
import { PlaybooksStore } from '../../state/playbooks.store';
import { ProjectsStore } from '../../state/projects.store';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PrioDotComponent } from '../../../ui/primitives/prio-dot.component';
import { markClass } from '../../../ui/colors';
import { deadlineOnDoer, overdueForDoer, reviewOverdue } from '../../shared/task-overdue';

const DAY_MS = 24 * 60 * 60 * 1000;

@Component({
  selector: 'op-task-card',
  standalone: true,
  imports: [LiveDatePipe, RouterLink, TranslateModule, ButtonComponent, ChipComponent, IconComponent, PrioDotComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="tcard"
         [class]="markClass(color())"
         [class.tcard--banded]="!!projectName()"
         [class.tcard--selected]="selected()"
         [class.tcard--grab]="grabbable()"
         [class.tcard--settled]="settled()"
         [class.tcard--corner]="showCheckbox() || (settled() && task().status === 'closed')">
      @if (showCheckbox()) {
        <span class="tcard__check" [class.tcard__check--on]="selected()">
          @if (selected()) { <ds-icon name="check" [size]="12" /> }
        </span>
      }

      @if (settled() && task().status === 'closed') {
        <svg class="tcard__done" viewBox="0 0 24 24" aria-hidden="true">
          <path class="tcard__done-path" d="M5 12.5l4.5 4.5L19 7.5" fill="none" />
        </svg>
      }

      <!-- The project as the card's top edge: a band in the project's colour,
           flush with the card's border, its name on one line. It is the
           first thing a reader of the board sorts by, and a band reads where
           a 3px stripe did not. -->
      @if (projectName(); as pn) {
        <div class="tcard__band">
          @if (!color()) { <ds-icon name="folder" [size]="12" /> }
          <span class="tcard__band-name">{{ pn }}</span>
        </div>
      }

      <ds-prio-dot class="tcard__prio" [priority]="task().priority" />

      @if (task().restricted || task().kpiBonus || isOverdue() || reviewLate()) {
      <div class="tcard__chips">
        @if (task().restricted) {
          <ds-chip variant="access" token="restricted" size="sm" [attr.title]="'task.restricted' | translate"
                   [attr.aria-label]="'task.restricted' | translate">
            <ds-icon name="lock" [size]="12" />
          </ds-chip>
        }
        @if (task().kpiBonus) {
          <ds-chip variant="neutral" size="sm">\${{ task().kpiBonus }}</ds-chip>
        }
        @if (reviewLate()) {
          <ds-chip variant="status" token="blocked" size="sm">{{ 'kanban.card.reviewOverdue' | translate }}</ds-chip>
        }
        @if (isOverdue()) {
          <ds-chip variant="status" token="blocked" size="sm">
            @if (daysOverdue() > 0) {
              {{ 'kanban.card.overdueDays' | translate: { count: daysOverdue() } }}
            } @else {
              {{ 'kanban.card.overdue' | translate }}
            }
          </ds-chip>
        }
      </div>
      }

      <!-- The card opens on a click anywhere; this button is that same click for
           the keyboard and a screen reader. -->
      <button type="button" class="tcard__title" [attr.data-task]="task().id"
              [attr.tabindex]="tabStop() ? 0 : -1"
              aria-keyshortcuts="M" [attr.aria-pressed]="showCheckbox() ? selected() : null">{{ task().title }}</button>

      @if (task().processName) {
        <div class="tcard__meta">{{ task().processName }}</div>
      }
      @if (task().deadline) {
        <div class="tcard__meta tcard__meta--deadline ds-tabular" [class.tcard__meta--soon]="dueSoon()">
          <ds-icon name="event" [size]="12" />
          @switch (dueDay()) {
            @case ('today') { {{ 'kanban.card.dueToday' | translate:{ time: (task().deadline | date:'HH:mm') } }} }
            @case ('tomorrow') { {{ 'kanban.card.dueTomorrow' | translate:{ time: (task().deadline | date:'HH:mm') } }} }
            @default { {{ task().deadline | date:'d MMM, HH:mm' }} }
          }
        </div>
      }

      <!-- Who is on it. The card carried priority, deadline, process and
           project but never the assignee, so a chief scanning the board could
           not tell whose card was whose without opening each one. -->
      @if (assignee(); as who) {
        <div class="tcard__who">
          <span class="tcard__avatar" aria-hidden="true">{{ initials(who) }}</span>
          <span class="tcard__who-name">{{ who }}</span>
          @if (extraAssignees() > 0) {
            <span class="tcard__who-more">+{{ extraAssignees() }}</span>
          }
        </div>
      }

      @if (task().status === 'blocked' && task().blockedReason) {
        <div class="tcard__blocked">
          <ds-icon name="block" [size]="12" />
          <span class="tcard__blocked-text">{{ task().blockedReason }}</span>
        </div>
      }

      @if (task().linkedRunId) {
        <a class="tcard__run" [routerLink]="['/runs', task().linkedRunId]" draggable="false" [attr.tabindex]="tabStop() ? 0 : -1"
           (click)="$event.stopPropagation()">
          <ds-icon name="rocket_launch" [size]="12" />
          <span class="tcard__run-name">{{ runName() || ('kanban.card.run' | translate) }}</span>
        </a>
      }

      @if (task().steps.length) {
        <div class="tcard__progress">
          <div class="tcard__progress-label">
            {{ 'kanban.card.stepsCount' | translate:{ done: doneCount(), total: task().steps.length } }}
          </div>
          <div class="tcard__bar">
            <div class="tcard__bar-fill" [style.width.%]="progress()"></div>
          </div>
        </div>
      }

      @if (decision(); as d) {
        <div class="tcard__answer" (click)="$event.stopPropagation()">
          <ds-button variant="primary" size="toolbar" [tabStop]="tabStop()" [disabled]="busy()" (click)="accept.emit()">
            {{ (d === 'accept' ? 'myTasks.accept.take' : 'myTasks.review.accept') | translate }}
          </ds-button>
          @let back = (d === 'accept' ? 'myTasks.accept.return' : 'myTasks.review.return') | translate;
          <ds-button variant="secondary" size="icon" [ariaLabel]="back" [title]="back"
                     [tabStop]="tabStop()" [disabled]="busy()" (click)="sendBack.emit()">
            <ds-icon name="undo" [size]="16" />
          </ds-button>
        </div>
      }
    </div>
  `,
  styles: [`
    .tcard__who {
      display: flex; align-items: center; gap: 0.375rem;
      margin-top: 0.375rem; min-width: 0;
    }
    .tcard__avatar {
      width: 18px; height: 18px; flex-shrink: 0;
      display: flex; align-items: center; justify-content: center;
      border-radius: var(--radius-pill);
      background: var(--accent-soft); color: var(--accent-soft-fg);
      font-family: var(--font-compact-narrow);
      font-weight: 600; font-size: 0.5625rem; text-transform: uppercase;
    }
    .tcard__who-name {
      font-size: 0.75rem; color: var(--text-secondary);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .tcard__who-more { font-size: 0.6875rem; color: var(--text-muted); flex-shrink: 0; }

    /* No border. The card is told apart from the lane by the surface step
       alone — the lane is a sunken well, the card the raised plane — because
       a border on every card, inside a bordered column, inside a gap, put
       four vertical lines between two neighbouring cards. */
    .tcard {
      position: relative;
      background: var(--surface-raised);
      border-radius: var(--radius-md);
      padding: var(--density-card-y) 0.75rem;
      box-shadow: var(--shadow-card);
      cursor: pointer;
      transition: box-shadow var(--motion-fast) var(--motion-ease),
                  transform var(--motion-fast) var(--motion-ease),
                  background var(--motion-fast) var(--motion-ease);
    }
    /* The project's colour as the card's left edge. A stripe rather than a
       border or a tinted background: the border is already spoken for by the
       selected state and the settle flash, and a wash on seven lanes of cards
       both muddies the status chips and turns the board into a mosaic. Drawn
       as a pseudo-element so a marked card doesn't sit 2px narrower than an
       unmarked one, and invisible (transparent) when there is no mark. */
    .tcard::before {
      content: ''; position: absolute; inset: 0 auto 0 0;
      width: 3px; background: var(--mark, transparent);
      border-radius: var(--radius-md) 0 0 var(--radius-md);
      pointer-events: none;
    }
    .tcard:hover {
      background: var(--surface-raised-hover);
      box-shadow: var(--shadow-card-hover);
      transform: translateY(-1px);
    }
    .tcard--grab { cursor: grab; }
    .tcard--grab:active { cursor: grabbing; }
    .tcard:has(.tcard__title:focus-visible) { outline: 2px solid var(--accent); outline-offset: 2px; }
    /* Selection is the one place a ring is the right answer: it has to beat
       the surface step, and inset keeps the card its own width. */
    .tcard--selected {
      box-shadow: inset 0 0 0 2px var(--accent), var(--shadow-card);
    }

    /* Settle flash — one soft accent pulse right after an optimistic
       status move, so the card visibly "lands" in its new column. */
    .tcard--settled { animation: tcard-settle var(--motion-slow) var(--motion-ease); }
    @keyframes tcard-settle {
      from { background: var(--accent-soft); }
      to   { background: var(--surface-raised); }
    }

    /* Completion moment — a check stroke draws itself in the corner
       when the card lands in "closed". Restrained on purpose: an ops
       tool, not a game; but the close should *feel* like something. */
    .tcard__done {
      position: absolute; top: 0.5rem; right: 1.75rem;
      width: 18px; height: 18px;
      pointer-events: none;
    }
    .tcard__done-path {
      stroke: var(--status-done-fg);
      stroke-width: 2.5; stroke-linecap: round; stroke-linejoin: round;
      stroke-dasharray: 24;
      stroke-dashoffset: 0;
      animation: tcard-done-draw var(--motion-slow) var(--motion-ease);
    }
    @keyframes tcard-done-draw {
      from { stroke-dashoffset: 24; }
      to   { stroke-dashoffset: 0; }
    }

    .tcard__check {
      position: absolute; top: 0.5rem; right: 1.75rem;
      width: 16px; height: 16px;
      display: inline-flex; align-items: center; justify-content: center;
      border: 2px solid var(--border-strong);
      border-radius: var(--radius-sm);
      background: var(--surface-canvas);
      color: var(--accent-fg);
    }
    .tcard__check--on {
      background: var(--accent);
      border-color: var(--accent);
    }

    .tcard__chips { display: flex; gap: 0.25rem; flex-wrap: wrap; margin-bottom: 0.375rem; padding-right: 1rem; }
    /* The checkbox / done-check sit absolute in the top-right corner, on
       the chip row — keep the chips out from under them. */
    .tcard--corner .tcard__chips { padding-right: 3rem; }
    /* The priority dot owns the corner and never moves; the checkbox and
       the done-check sit to its left. The first line of chips or title
       keeps clear of them. */
    .tcard__prio { position: absolute; top: 0.6875rem; right: 0.6875rem; }
    .tcard__title { padding-right: 1rem; }
    .tcard--corner .tcard__title { padding-right: 3rem; }
    .tcard__title {
      font-size: 0.875rem; font-weight: 500;
      color: var(--text-primary);
      line-height: 1.3;
      overflow-wrap: anywhere;
      display: block; width: 100%;
      background: none; border: none; padding-block: 0; padding-left: 0;
      font-family: inherit; text-align: left; cursor: inherit;
    }
    .tcard__title:focus-visible { outline: none; }
    .tcard__meta {
      font-size: 0.6875rem; color: var(--text-muted); margin-top: 0.25rem;
      display: inline-flex; align-items: center; gap: 0.25rem;
    }
    .tcard__meta--deadline { color: var(--text-secondary); }
    .tcard__meta--soon { color: var(--priority-high-fg); font-weight: 600; }
    .tcard__answer { display: flex; gap: 0.375rem; margin-top: 0.5rem; }

    .tcard__progress { margin-top: 0.5rem; }
    .tcard__progress-label { font-size: 0.625rem; color: var(--text-muted); margin-bottom: 0.1875rem; }
    .tcard__bar {
      height: 3px; background: var(--surface-sunken);
      border-radius: var(--radius-pill); overflow: hidden;
    }
    .tcard__bar-fill {
      height: 100%; background: var(--accent);
      transition: width var(--motion-base) var(--motion-ease);
    }

    /* Blocked-reason preview — the board should answer "why is this
       stuck" without opening the task. Single line, ellipsised; the
       full text lives in the panel. */
    .tcard__blocked {
      margin-top: 0.375rem;
      display: flex; align-items: center; gap: 0.25rem;
      padding: 0.1875rem 0.375rem;
      font-size: 0.6875rem;
      color: var(--status-blocked-fg);
      background: var(--status-blocked-bg);
      border-radius: var(--radius-sm);
      max-width: 100%;
    }
    .tcard__blocked-text {
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }

    .tcard__run {
      margin-top: 0.25rem;
      display: inline-flex; align-items: center; gap: 0.25rem;
      font-size: 0.6875rem; color: var(--accent);
      text-decoration: none; cursor: pointer;
      max-width: 100%; overflow: hidden;
    }
    .tcard__run:hover { text-decoration: underline; }
    .tcard__run:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; border-radius: var(--radius-sm); }
    .tcard__run-name {
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }
    /* The project band. Negative margins pull it over the card's padding,
       so the colour is the card's top edge, not a box in it.
       An uncoloured project gets a solid neutral from the border scale: the
       sunken surface sat too close to the card to read as a band, and a warm
       grey stays apart from slate. The priority dot, the
       checkbox and the done-check sit on the band, on its right. */
    .tcard__band {
      display: flex; align-items: center; gap: 0.25rem;
      margin: calc(-1 * var(--density-card-y)) -0.75rem 0.5rem;
      padding: 0.25rem 2rem 0.25rem 0.75rem;
      min-height: 1.5rem;
      border-radius: var(--radius-md) var(--radius-md) 0 0;
      background: var(--mark, var(--border-strong));
      color: var(--mark-on, var(--text-primary));
      font-size: 0.6875rem; font-weight: 600; line-height: 1;
    }
    .tcard--corner .tcard__band { padding-right: 3.25rem; }
    .tcard__band-name {
      min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }
    .tcard--banded::before { display: none; }
    .tcard--banded .tcard__prio { top: 0.375rem; }
    .tcard--banded .tcard__check,
    .tcard--banded .tcard__done { top: 0.125rem; }
    .tcard--banded .tcard__chips,
    .tcard--banded .tcard__title { padding-right: 0; }
  `]
})
export class TaskCardComponent {
  private readonly pbStore = inject(PlaybooksStore);
  private readonly projectsStore = inject(ProjectsStore);

  readonly task = input.required<TaskSummary>();
  /** The board's clock: what "today" and "overdue" are measured against. */
  readonly now = input.required<number>();
  readonly selected = input(false);
  readonly showCheckbox = input(false);
  /** The reader may drag it — only then does it look draggable. */
  readonly grabbable = input(false);
  /** What the task waits for from the reader: taking it on, or signing the
   *  finished work off. */
  readonly decision = input<'accept' | 'review' | null>(null);
  /** The board is one tab stop: the title of its current card. */
  readonly tabStop = input(true);
  readonly busy = input(false);
  /** True right after an optimistic status move — plays the settle flash. */
  readonly settled = input(false);
  readonly accept = output<void>();
  readonly sendBack = output<void>();

  /** The first responsible person's display name, falling back to the
   *  explicit owner_email. Empty when nobody is on the task — which the
   *  template reads as "don't render the row". */
  protected readonly assignee = computed(() => {
    const first = (this.task().responsible ?? [])[0];
    if (first) return first.name || first.email;
    return this.task().ownerEmail ?? '';
  });

  /** How many assignees beyond the first, for the "+N" affordance. */
  protected readonly extraAssignees = computed(() => Math.max(0, (this.task().responsible ?? []).length - 1));

  /** Two-letter initials; falls back to the email's local part. */
  protected initials(input: string): string {
    if (!input) return '?';
    const base = input.includes('@') ? input.split('@')[0] : input;
    const parts = base.split(/[\s.\-_]+/).filter(Boolean);
    if (parts.length === 0) return base.slice(0, 2);
    if (parts.length === 1) return parts[0].slice(0, 2);
    return parts[0][0] + parts[1][0];
  }

  /** The run's name; empty until the runs have loaded, or when the reader
   *  can't see this one. */
  protected readonly runName = computed(() =>
    this.pbStore.runs().find((r) => r.id === this.task().linkedRunId)?.name ?? '');

  /** The colour mark the card wears: the project's, or the task's own when
   *  it belongs to none (shared/task-color.ts). */
  protected readonly color = computed(() =>
    taskColor(this.task(), this.projectsStore.byId(this.task().linkedProjectId ?? '')));

  protected readonly markClass = markClass;

  /** Project name for the card badge — resolved from ProjectsStore.
   *  Empty when the task isn't linked to a project or the project
   *  isn't loaded yet (the badge then doesn't render). */
  protected readonly projectName = computed(() => {
    const id = this.task().linkedProjectId;
    return id ? this.projectsStore.byId(id)?.name ?? '' : '';
  });

  protected readonly doneCount = computed(() => this.task().steps.filter((s) => s.done).length);
  protected readonly progress = computed(() => {
    const total = this.task().steps.length;
    return total === 0 ? 0 : (this.doneCount() / total) * 100;
  });

  protected readonly isOverdue = computed(() => overdueForDoer(this.task(), this.now()));
  protected readonly reviewLate = computed(() => reviewOverdue(this.task(), this.now()));

  /** Whole 24-hour spans past the deadline; 0 within the first, so the chip
   *  stays a plain "overdue". */
  protected readonly daysOverdue = computed(() => {
    const d = this.task().deadline;
    return d ? Math.max(0, Math.floor((this.now() - Date.parse(d)) / DAY_MS)) : 0;
  });

  /** Today and tomorrow are said in words while the task is open. */
  protected readonly dueDay = computed<'today' | 'tomorrow' | 'later'>(() => {
    const d = this.task().deadline;
    if (!d || isClosedStatus(this.task().status)) return 'later';
    const day = new Date(d).toDateString();
    const next = new Date(this.now());
    if (day === next.toDateString()) return 'today';
    next.setDate(next.getDate() + 1);
    return day === next.toDateString() ? 'tomorrow' : 'later';
  });

  /** Due within a day, and still the doers' to keep. */
  protected readonly dueSoon = computed(() => {
    const d = this.task().deadline;
    if (!d || !deadlineOnDoer(this.task())) return false;
    const left = Date.parse(d) - this.now();
    return left >= 0 && left < DAY_MS;
  });
}
