import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { Task } from '../../shared/models';
import { PermissionService } from '../../core/permissions.service';
import { NO_PARTS } from '../../shared/task-parts';
import { TasksStore } from '../../state/tasks.store';
import { PeopleStore } from '../../state/people.store';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { DsPerson, PersonPickerComponent } from '../../../ui/primitives/person-picker.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { overdueForDoer } from '../../shared/task-overdue';

/**
 * <op-task-parts [task] [canAdd]> — a task split between people, on the task's
 * Overview: "Parts · 1 of 2", a progress bar, then one row per part — who,
 * what, status, deadline; a row opens the part. When every part is done it
 * offers to finish the whole job. "+ Part" adds one more person's piece in
 * place (person, what, by when) without the full form. Renders nothing for a
 * task with no parts that the reader can't add to.
 *
 * The counts come from the server (TasksStore.loadParts), so progress and the
 * "finished" offer are about every part there is, while the rows are the parts
 * this reader may open; the gap between the two is stated rather than hidden.
 * Whoever renders this block loads it — the panel does it for the open task.
 */
@Component({
  selector: 'op-task-parts',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [LiveDatePipe, FormsModule, TranslateModule, ChipComponent, IconComponent, ButtonComponent, PersonPickerComponent],
  template: `
    @if (summary().total > 0 || canAdd()) {
      <section class="pt">
        <header class="pt__head">
          <ds-icon name="call_split" [size]="16" />
          <span class="pt__title">{{ 'taskParts.title' | translate }}</span>
          @if (summary().total > 0) {
            <span class="pt__count ds-tabular">{{ 'taskParts.progress' | translate:{ done: summary().done, total: summary().total } }}</span>
          }
          @if (canAdd() && !adding()) {
            <button type="button" class="pt__add" (click)="startAdd()">
              <ds-icon name="add" [size]="16" />{{ 'taskParts.add' | translate }}
            </button>
          }
        </header>

        @if (summary().total > 0) {
          <div class="pt__bar" role="progressbar" [attr.aria-valuenow]="summary().done" [attr.aria-valuemax]="summary().total">
            <span [style.width.%]="summary().total ? summary().done * 100 / summary().total : 0"></span>
          </div>
          <ul class="pt__list">
            @for (p of parts(); track p.id) {
              <li>
                <button type="button" class="pt__row" (click)="open.emit(p.id)">
                  <span class="pt__avatar" [attr.title]="who(p)">{{ initials(p) }}</span>
                  <span class="pt__main">
                    <span class="pt__who">{{ who(p) }}</span>
                    <span class="pt__what">{{ p.title }}</span>
                  </span>
                  <ds-chip variant="status" [token]="p.status" size="sm">{{ ('task.status.' + p.status) | translate }}</ds-chip>
                  @if (p.deadline) {
                    <span class="pt__due ds-tabular" [class.pt__due--late]="late(p)">{{ p.deadline | date:'EEE dd.MM' }}</span>
                  }
                </button>
              </li>
            }
          </ul>
          @if (summary().hidden > 0) {
            <p class="pt__hidden">{{ 'taskParts.hidden' | translate:{ count: summary().hidden } }}</p>
          }
          @if (summary().open === 0 && !parentDone() && canFinish()) {
            <div class="pt__done">
              <ds-icon name="task_alt" [size]="18" />
              <span>{{ 'taskParts.allDone' | translate }}</span>
              <ds-button variant="primary" size="sm" (click)="finish.emit()">{{ 'taskParts.finish' | translate }}</ds-button>
            </div>
          }
        } @else if (!adding() && loaded()) {
          <p class="pt__empty">{{ 'taskParts.empty' | translate }}</p>
        }

        @if (adding() && canAdd()) {
          <form class="pt__form" (submit)="submit($event)">
            <ds-person-picker class="pt__person" [people]="assignablePeople()" [value]="person()"
                              [multiple]="false" [replaceable]="true"
                              [placeholder]="'taskParts.who' | translate" [ariaLabel]="'taskParts.who' | translate"
                              (valueChange)="person.set($event)" />
            <input class="pt__input" name="partTitle" [(ngModel)]="title" [placeholder]="'taskParts.what' | translate"
                   [attr.aria-label]="'taskParts.what' | translate" autocomplete="off" />
            <input class="pt__input pt__input--date" type="date" name="partDue" [(ngModel)]="due"
                   [attr.aria-label]="'taskParts.due' | translate" />
            <div class="pt__form-actions">
              <ds-button variant="ghost" size="sm" type="button" (click)="adding.set(false)">{{ 'common.cancel' | translate }}</ds-button>
              <ds-button variant="primary" size="sm" type="submit" [loading]="busy()"
                         [disabled]="person().length === 0 || !title.trim()">{{ 'taskParts.create' | translate }}</ds-button>
            </div>
          </form>
        }
      </section>
    }
  `,
  styles: [`
    :host { display: block; }
    .pt { display: grid; gap: 0.625rem; padding: 0.875rem; border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md); background: var(--surface-raised); }
    .pt__head { display: flex; align-items: center; gap: 0.5rem; color: var(--text-secondary); }
    .pt__title { font-family: var(--font-display); font-weight: 600; font-size: 0.8125rem;
      letter-spacing: 0.04em; text-transform: uppercase; }
    .pt__count { font-size: 0.8125rem; color: var(--text-muted); }
    .pt__add { margin-left: auto; display: inline-flex; align-items: center; gap: 0.25rem; min-height: 32px;
      padding: 0 0.625rem; border: 1px dashed var(--border-default); border-radius: var(--radius-pill);
      background: none; color: var(--accent); font: inherit; font-size: 0.8125rem; font-weight: 600; cursor: pointer; }
    .pt__add:hover { border-color: var(--accent); }
    .pt__bar { height: 6px; border-radius: 999px; background: var(--surface-sunken); overflow: hidden; }
    .pt__bar span { display: block; height: 100%; background: var(--status-done-fg); transition: width var(--motion-base) var(--motion-ease); }
    .pt__list { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.375rem; }
    .pt__row { width: 100%; display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center;
      gap: 0.25rem 0.625rem; padding: 0.5rem 0.625rem; border: 1px solid var(--border-subtle); border-radius: var(--radius-md);
      background: var(--surface-canvas); font: inherit; color: inherit; text-align: left; cursor: pointer; }
    .pt__row:hover { border-color: var(--accent); }
    .pt__avatar { grid-row: span 2; width: 32px; height: 32px; border-radius: 50%; display: grid; place-items: center;
      background: var(--accent-soft); color: var(--accent); font-weight: 700; font-size: 0.75rem; }
    .pt__main { display: grid; min-width: 0; }
    .pt__who { font-size: 0.75rem; color: var(--text-muted); }
    .pt__what { font-size: 0.875rem; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .pt__due { grid-column: 3; font-size: 0.75rem; color: var(--text-muted); justify-self: end; }
    .pt__due--late { color: var(--status-blocked-fg); font-weight: 600; }
    @media (min-width: 768px) {
      .pt__row { grid-template-columns: auto minmax(0, 1fr) auto 5.5rem; }
      .pt__avatar { grid-row: auto; }
      .pt__due { grid-column: auto; }
    }
    .pt__empty { margin: 0; font-size: 0.8125rem; color: var(--text-muted); }
    .pt__hidden { margin: 0; font-size: 0.75rem; color: var(--text-muted); }
    .pt__done { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; padding: 0.5rem 0.75rem;
      border-radius: var(--radius-md); background: var(--status-done-bg); color: var(--status-done-fg); font-size: 0.875rem; }
    .pt__done span { flex: 1; min-width: 10rem; }
    .pt__form { display: grid; gap: 0.5rem; }
    @media (min-width: 768px) { .pt__form { grid-template-columns: 14rem minmax(0, 1fr) 9rem; } .pt__form-actions { grid-column: 1 / -1; } }
    .pt__input { height: 40px; padding: 0 0.625rem; border: 1px solid var(--border-strong); border-radius: var(--radius-md);
      background: var(--surface-raised); color: var(--text-primary); font: inherit; font-size: 0.875rem; min-width: 0; }
    .pt__input:focus { outline: none; border-color: var(--accent); }
    .pt__form-actions { display: flex; justify-content: flex-end; gap: 0.5rem; }
  `],
})
export class TaskPartsComponent {
  readonly task = input.required<Task>();
  /** Whoever manages the task may add parts. */
  readonly canAdd = input(false);
  /** Whoever may finish the whole job sees the "finish" offer. */
  readonly canFinish = input(false);
  readonly open = output<string>();
  readonly finish = output<void>();

  private readonly tasks = inject(TasksStore);
  protected readonly people = inject(PeopleStore);
  private readonly perms = inject(PermissionService);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);

  /** Who the picker offers: the people the caller may put work on, plus the
   *  people of the job's project — a part stays in it. */
  protected readonly assignablePeople = computed<DsPerson[]>(() =>
    this.people.assignableIn(this.perms.assignableCircle(this.task().projectPeople)));

  /** What the server says about this job's parts — rows for this reader,
   *  counts for every part. */
  protected readonly summary = computed(() => this.tasks.partsById()[this.task().id] ?? NO_PARTS);
  /** False until the answer is in, so a job that has parts doesn't show the
   *  "split it between people" invitation for the length of one request. */
  protected readonly loaded = computed(() => !!this.tasks.partsById()[this.task().id]);
  protected readonly parts = computed(() => this.summary().parts);
  protected readonly parentDone = computed(() => ['closed', 'archived', 'awaiting_review'].includes(this.task().status));

  protected readonly adding = signal(false);
  protected readonly busy = signal(false);
  protected readonly person = signal<{ email: string; name: string }[]>([]);
  protected title = '';
  protected due = '';

  protected who(t: Task): string {
    return (t.responsible ?? []).map((p) => p.name || p.email).join(', ') || '—';
  }
  protected initials(t: Task): string {
    const n = (t.responsible?.[0]?.name || t.responsible?.[0]?.email || '?').trim();
    return n.split(/\s+/).slice(0, 2).map((w) => w[0]).join('').toUpperCase();
  }
  protected late(t: Task): boolean {
    return overdueForDoer(t);
  }

  protected startAdd(): void {
    this.person.set([]);
    this.title = '';
    const d = this.task().deadline;
    this.due = d ? isoDay(new Date(d)) : '';
    this.adding.set(true);
  }

  protected submit(ev: Event): void {
    ev.preventDefault();
    const who = this.person()[0];
    const title = this.title.trim();
    if (!who || !title || this.busy()) return;
    const parent = this.task();
    let deadline = parent.deadline;
    if (this.due) {
      const [y, m, d] = this.due.split('-').map(Number);
      const at = parent.deadline ? new Date(parent.deadline) : null;
      deadline = new Date(y, m - 1, d, at ? at.getHours() : 18, at ? at.getMinutes() : 0).toISOString();
    }
    if (parent.deadline && deadline && Date.parse(deadline) > Date.parse(parent.deadline)) {
      this.toasts.warning(this.translate.instant('taskParts.afterParent'));
      return;
    }
    this.busy.set(true);
    this.tasks.create({
      title, why: '', successCriteria: '', deadline, parentId: parent.id,
      responsible: [{ email: who.email, name: who.name || who.email }],
      priority: parent.priority,
    }).subscribe({
      next: () => {
        this.busy.set(false);
        this.adding.set(false);
        this.toasts.success(this.translate.instant('taskParts.added', { name: who.name || who.email }));
        // The server adds the doer to the job's participants — whoever does a
        // part reads the whole — and broadcasts the job's own update.
        this.tasks.loadParts(parent.id).subscribe({ error: () => { /* the part stands */ } });
      },
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('common.error'));
      },
    });
  }
}

function isoDay(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}
