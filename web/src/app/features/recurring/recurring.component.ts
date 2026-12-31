import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslationService } from '../../core/i18n/translation.service';
import { bindQueryParams } from '../../core/list-query';
import { SegComponent } from '../../../ui/primitives/seg.component';
import type { DsSegOption } from '../../../ui/primitives/seg.component';
import { SearchBoxComponent } from '../../../ui/primitives/search-box.component';
import { matchesQuery } from '../../../ui/search';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';
import { scrollIntoView } from '../../../ui/scroll';
import { ChangeDetectionStrategy, Component, ElementRef, Injector, OnInit, afterNextRender, computed, inject, signal, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { RecurringStore, RecurringUpsert } from '../../state/recurring.store';
import { SessionStore } from '../../state/session.store';
import { PeopleStore } from '../../state/people.store';
import { Person, PRIORITIES, Priority, Recurring, RecurringSchedule, WEEKDAYS } from '../../shared/models';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { NgTemplateOutlet } from '@angular/common';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';

import { FieldHelpDirective, HelpTipComponent, PersonPickerComponent } from '../../../ui';

import { LibraryAction, LibraryViewHost, ownedBy } from '../library/library.view';

@Component({
  selector: 'op-recurring',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    LiveDatePipe, SegComponent, SearchBoxComponent, ToolbarComponent,
    FormsModule, RouterLink, TranslateModule,
    CardComponent, ButtonComponent, NgTemplateOutlet, ChipComponent, IconComponent,
    FieldHelpDirective, HelpTipComponent, PersonPickerComponent,
  ],
  template: `
    <div class="rec">
      <!-- Toolbar only: the page header belongs to the Library screen, with
           this view's button in it (headerAction). Nothing to narrow while
           the educational empty state is up. -->
      @if (!showIntro()) {
        <ds-toolbar class="ds-tb--stack">
          <span ngProjectAs="[ds-toolbar-scope]" class="rec__scope">
            <ds-seg [inline]="true" [options]="scopeOptions()"
                    [value]="onlyMine() ? 'mine' : 'all'"
                    [ariaLabel]="'library.scope.label' | translate"
                    (change)="onlyMine.set($event === 'mine')" />
            <ds-help-tip class="ds-hide-phone" [text]="'fieldHelp.recurring.onlyMine' | translate" />
          </span>
          <ds-search-box size="toolbar" [(value)]="query"
                         [placeholder]="'recurring.search.placeholder' | translate" />
        </ds-toolbar>
      }

      @if (loadFailed() && store.list().length) {
        <div role="alert" class="ds-body-sm">
          {{ 'library.stale' | translate }}
          <ds-button size="sm" variant="secondary" (click)="reload()">{{ 'errors.retry' | translate }}</ds-button>
        </div>
      }

      @if (showForm()) {
        <form #formEl (submit)="submit($event)" class="rec__form">
          <p class="ds-hint rec__intro-hint">{{ 'recurring.hints.intro' | translate }}</p>
          <div class="rec__row rec__row--2">
            <label class="rec__field">
              <span class="ds-caption">{{ 'recurring.fields.title' | translate }} *</span>
              <input required [(ngModel)]="f.title" name="title" class="rec__input" />
              <p class="ds-hint">{{ 'recurring.hints.title' | translate }}</p>
            </label>
            <label class="rec__field">
              <span class="ds-caption">{{ 'task.fields.priority' | translate }}</span>
              <select [(ngModel)]="f.priority" name="prio" class="rec__input">
                @for (p of priorities; track p.key) {
                  <option [value]="p.key">{{ p.labelKey | translate }}</option>
                }
              </select>
              <p class="ds-hint">{{ 'recurring.hints.priority' | translate }}</p>
            </label>
          </div>

          <label class="rec__field" [dsFieldHelp]="'fieldHelp.taskNew.why' | translate">
            <span class="ds-caption">{{ 'recurring.fields.why' | translate }}<ds-help-tip /></span>
            <textarea [(ngModel)]="f.why" name="why" rows="2" class="rec__input rec__textarea"></textarea>
            <p class="ds-hint">{{ 'recurring.hints.why' | translate }}</p>
          </label>

          <label class="rec__field" [dsFieldHelp]="'fieldHelp.taskNew.successCriteria' | translate">
            <span class="ds-caption">{{ 'recurring.fields.successCriteria' | translate }}<ds-help-tip /></span>
            <input [(ngModel)]="f.successCriteria" name="crit" class="rec__input" />
            <p class="ds-hint">{{ 'recurring.hints.successCriteria' | translate }}</p>
          </label>

          @if (canAssign()) {
            <!-- Admins and chiefs author routines for their people, so they
                 pick who the spawned tasks land on. Everyone else's routine
                 is theirs; the server enforces the same line. -->
            <div class="rec__field" [dsFieldHelp]="'fieldHelp.recurring.responsible' | translate">
              <span class="ds-caption">{{ 'recurring.fields.responsible' | translate }} *<ds-help-tip /></span>
              <ds-person-picker [people]="people.assignableOptions()"
                                [value]="responsible()"
                                [ariaLabel]="'recurring.fields.responsible' | translate"
                                [placeholder]="'recurring.addResponsible' | translate"
                                (valueChange)="responsible.set($event)" />
              <p class="ds-hint">{{ 'recurring.hints.responsible' | translate }}</p>
            </div>
          }

          <div class="rec__row rec__row--3">
            <label class="rec__field" [dsFieldHelp]="'fieldHelp.recurring.schedule' | translate">
              <span class="ds-caption">{{ 'recurring.fields.schedule' | translate }}<ds-help-tip /></span>
              <select [(ngModel)]="f.schedule" name="sched" class="rec__input">
                <option value="daily">{{ 'recurring.schedule.daily' | translate }}</option>
                <option value="weekdays">{{ 'recurring.schedule.weekdays' | translate }}</option>
                <option value="weekly">{{ 'recurring.schedule.weekly' | translate }}</option>
              </select>
              <p class="ds-hint">{{ 'recurring.hints.schedule' | translate }}</p>
            </label>

            @if (f.schedule === 'weekly') {
              <label class="rec__field" [dsFieldHelp]="'fieldHelp.recurring.weekday' | translate">
                <span class="ds-caption">{{ 'recurring.fields.weekday' | translate }}<ds-help-tip /></span>
                <select [(ngModel)]="f.weekday" name="wd" class="rec__input">
                  @for (d of weekdays; track d.idx) {
                    <option [ngValue]="d.idx">{{ d.shortKey | translate }}</option>
                  }
                </select>
              </label>
            }

            <label class="rec__field" [dsFieldHelp]="'fieldHelp.recurring.time' | translate">
              <span class="ds-caption">{{ 'recurring.fields.time' | translate }} *<ds-help-tip /></span>
              <input required type="time" [(ngModel)]="f.time" name="time" class="rec__input" />
              <p class="ds-hint">{{ 'recurring.hints.time' | translate }}</p>
            </label>
          </div>

          <label class="rec__check">
            <input type="checkbox" [(ngModel)]="f.active" name="active" />
            <span>{{ 'recurring.active' | translate }}</span>
          </label>
          <p class="ds-hint">{{ 'recurring.hints.active' | translate }}</p>

          @if (err()) {
            <div class="rec__error">
              <ds-icon name="error" [size]="16" />
              <span>{{ err() }}</span>
            </div>
          }

          <div class="rec__actions">
            <ds-button type="submit" [loading]="busy()" variant="primary">{{ 'common.save' | translate }}</ds-button>
            <ds-button type="button" variant="ghost" (click)="cancelForm()">{{ 'common.cancel' | translate }}</ds-button>
          </div>
        </form>
      }

      @if (!loaded() && !loadFailed()) {
        <p class="ds-body-sm rec__loading">{{ 'common.loading' | translate }}</p>
      }

      @if (loadFailed() && store.list().length === 0) {
        <!-- Not the intro card: that one says "you have no routines", and
             we don't know that — the list never arrived. -->
        <ds-card padding="lg">
          <div class="rec__empty" role="alert">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'errors.unreachable' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="reload()">
              <ds-icon ds-button-leading name="refresh" [size]="16" />
              {{ 'errors.retry' | translate }}
            </ds-button>
          </div>
        </ds-card>
      }

      @if (showIntro()) {
        <!-- Educational empty-state: answers "what is this?" / "what
             for?" / "how does it differ from tasks?" right here,
             without forcing the user into the wiki. -->
        <ds-card padding="lg" stack="lg" class="rec__intro">
          <header class="rec__intro-head">
            <span class="rec__intro-icon">
              <ds-icon name="autorenew" [size]="32" />
            </span>
            <div>
              <h2 class="ds-h2 rec__intro-headline">{{ 'recurring.intro.headline' | translate }}</h2>
              <p class="ds-body rec__intro-lede">{{ 'recurring.intro.lede' | translate }}</p>
            </div>
          </header>

          <ol class="rec__intro-steps">
            <li>
              <span class="rec__intro-num ds-tabular">1</span>
              <ds-icon name="schedule" [size]="20" />
              <span>{{ 'recurring.intro.step1' | translate }}</span>
            </li>
            <li>
              <span class="rec__intro-num ds-tabular">2</span>
              <ds-icon name="auto_awesome" [size]="20" />
              <span>{{ 'recurring.intro.step2' | translate }}</span>
            </li>
            <li>
              <span class="rec__intro-num ds-tabular">3</span>
              <ds-icon name="view_kanban" [size]="20" />
              <span>{{ 'recurring.intro.step3' | translate }}</span>
            </li>
          </ol>

          <div class="rec__intro-examples">
            <p class="ds-caption rec__intro-examples-label">{{ 'recurring.intro.examplesLabel' | translate }}</p>
            <ul>
              <li>{{ 'recurring.intro.example1' | translate }}</li>
              <li>{{ 'recurring.intro.example2' | translate }}</li>
              <li>{{ 'recurring.intro.example3' | translate }}</li>
            </ul>
          </div>

          <p class="ds-hint rec__intro-diff">
            <ds-icon name="info" [size]="14" />
            <span>{{ 'recurring.intro.diff' | translate }}</span>
          </p>

          <div class="rec__intro-cta">
            <ds-button variant="primary" (click)="showForm.set(true)">
              <ds-icon ds-button-leading name="add" [size]="18" />
              {{ 'recurring.newRoutine' | translate }}
            </ds-button>
            <ds-button variant="ghost" routerLink="/wiki/recurring">
              <ds-icon ds-button-leading name="menu_book" [size]="18" />
              {{ 'recurring.intro.docs' | translate }}
            </ds-button>
          </div>
        </ds-card>
      }

      @if (store.list().length > 0 && visible().length === 0) {
        <ds-card padding="lg">
          <p class="rec__empty">
            <ds-icon name="folder_open" [size]="32" />
            <span>{{ (query().trim() ? 'recurring.search.noMatch' : 'library.emptyMine') | translate }}</span>
            @if (onlyMine() && store.list().length) {
              <ds-button variant="secondary" size="sm" (click)="onlyMine.set(false)">{{ 'library.showAll' | translate }}</ds-button>
            }
          </p>
        </ds-card>
      }

      <ng-template #actions let-r let-mobile="mobile">
        @let action = (r.active ? 'recurring.pause' : 'recurring.resume') | translate;
        <div class="rec__card-actions">
          <ds-button variant="secondary" [size]="mobile ? 'lg' : 'sm'" (click)="toggleActive(r)"
                     [ariaLabel]="action + ' ' + r.title" [loading]="pending().get(r.id) === 'toggle'"
                     [disabled]="isPending(r.id)">
            <ds-icon ds-button-leading [name]="r.active ? 'pause' : 'play_arrow'" [size]="16" />
            {{ action }}
          </ds-button>
          <ds-button variant="ghost" [size]="mobile ? 'lg' : 'sm'" (click)="remove(r)"
                     [ariaLabel]="('common.delete' | translate) + ' ' + r.title" [title]="'common.delete' | translate"
                     [loading]="pending().get(r.id) === 'delete'" [disabled]="isPending(r.id)">
            <ds-icon ds-button-leading name="delete" [size]="16" />
          </ds-button>
        </div>
      </ng-template>

      @if (visible().length > 0) {
        <div class="lib-list">
          <div class="ds-table-wrap ds-table-wrap--fit rec__desktop">
            <table class="ds-table">
              <thead>
                <tr>
                  <th>{{ 'task.fields.status' | translate }}</th>
                  <th>{{ 'recurring.fields.title' | translate }}</th>
                  <th class="ds-table__p2">{{ 'recurring.fields.responsible' | translate }}</th>
                  <th>{{ 'recurring.fields.schedule' | translate }}</th>
                  <th>{{ 'recurring.fields.time' | translate }}</th>
                  <th class="ds-table__p2">{{ 'task.fields.priority' | translate }}</th>
                  <th class="ds-table__p2">{{ 'recurring.lastGenerated' | translate }}</th>
                  <th scope="col" class="lib-actions">{{ 'library.actions' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (r of visible(); track r.id) {
                  <tr>
                    <td>
                      <span class="rec__pill" [class.rec__pill--active]="r.active">
                        <ds-icon [name]="r.active ? 'play_circle' : 'pause_circle'" [size]="14" />
                        {{ (r.active ? 'recurring.active' : 'recurring.paused') | translate }}
                      </span>
                    </td>
                    <td class="rec__name">
                      {{ r.title }}
                      <span class="ds-table__folded">
                        {{ peopleLabel(r) }} · {{ ('task.priority.' + r.priority) | translate }}
                        @if (r.lastCreated) { · {{ 'recurring.lastGenerated' | translate }}: {{ r.lastCreated | date:'d MMM yyyy' }} }
                      </span>
                    </td>
                    <td class="rec__muted ds-table__p2">{{ peopleLabel(r) }}</td>
                    <td class="rec__muted">{{ scheduleLabel(r) }}</td>
                    <td class="ds-tabular">{{ r.time }}</td>
                    <td class="ds-table__p2">
                      <ds-chip variant="priority" [token]="r.priority" size="sm">
                        {{ ('task.priority.' + r.priority) | translate }}
                      </ds-chip>
                    </td>
                    <td class="rec__muted ds-table__p2">{{ (r.lastCreated | date:'d MMM yyyy') || '—' }}</td>
                    <td class="rec__actions-cell">
                      @if (canManage(r.createdBy)) {
                        <ng-container *ngTemplateOutlet="actions; context: { $implicit: r, mobile: false }" />
                      }
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>

          <div class="rec__mobile">
            @for (r of visible(); track r.id) {
              <ds-card padding="md">
                <div class="rec__card-head">
                  <div class="rec__card-name">{{ r.title }}</div>
                  <ds-chip variant="priority" [token]="r.priority" size="sm">
                    {{ ('task.priority.' + r.priority) | translate }}
                  </ds-chip>
                </div>
                <div class="rec__card-meta">
                  <span class="rec__pill" [class.rec__pill--active]="r.active">
                    <ds-icon [name]="r.active ? 'play_circle' : 'pause_circle'" [size]="14" />
                    {{ (r.active ? 'recurring.active' : 'recurring.paused') | translate }}
                  </span>
                  <span class="rec__muted">{{ scheduleLabel(r) }}</span>
                  <span class="ds-tabular ds-mono">{{ r.time }}</span>
                </div>
                @if (r.responsible.length) {
                  <div class="rec__card-last">
                    <span class="ds-caption">{{ 'recurring.fields.responsible' | translate }}</span>
                    <span>{{ peopleLabel(r) }}</span>
                  </div>
                }
                @if (r.lastCreated) {
                  <div class="rec__card-last">
                    <span class="ds-caption">{{ 'recurring.lastGenerated' | translate }}</span>
                    <span>{{ r.lastCreated | date:'d MMM yyyy' }}</span>
                  </div>
                }
                @if (canManage(r.createdBy)) {
                  <ng-container *ngTemplateOutlet="actions; context: { $implicit: r, mobile: true }" />
                }
              </ds-card>
            }
          </div>
        </div>
      }
    </div>
  `,
  styles: [`
    .rec { display: flex; flex-direction: column; gap: 1rem; }
    ds-toolbar { container-type: inline-size; }
    @container (max-width: 25rem) {
      ds-search-box { min-width: 100%; }
    }
    .ds-table thead .lib-actions { text-align: right; }
    .lib-list { container: library-list / inline-size; }

    .rec__scope { --seg-accent: var(--text-primary); display: inline-flex; align-items: center; gap: 0.25rem; }
    .rec__loading { color: var(--text-muted); margin: 0; }
    .rec__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      margin: 0; padding: 1rem; color: var(--text-muted); font-size: 0.875rem;
      text-align: center;
    }

    .rec__form {
      max-width: 60rem;
      scroll-margin-top: calc(var(--page-head, 0px) + 1rem);
      display: flex; flex-direction: column; gap: 0.75rem;
      padding: 1.25rem;
      background: var(--surface-raised);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-card);
    }
    .rec__row { display: grid; gap: 0.625rem; grid-template-columns: 1fr; }
    @media (min-width: 768px) {
      .rec__row--2 { grid-template-columns: repeat(2, 1fr); }
      .rec__row--3 { grid-template-columns: repeat(3, 1fr); }
    }
    .rec__field { display: flex; flex-direction: column; gap: 0.25rem; }
    .rec__input {
      height: 36px; padding: 0 0.625rem;
      background: var(--surface-canvas); color: var(--text-primary);
      border: 1px solid var(--border-strong); border-radius: var(--radius-md);
      font: inherit; font-size: 0.875rem;
    }
    .rec__textarea { height: auto; padding: 0.5rem 0.625rem; }
    .rec__check {
      display: inline-flex; align-items: center; gap: 0.5rem;
      font-size: 0.875rem;
    }
    .rec__error {
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.5rem 0.75rem;
      background: var(--status-blocked-bg);
      color: var(--status-blocked-fg);
      border-radius: var(--radius-md);
      box-shadow: var(--edge-contrast);
      font-size: 0.8125rem;
    }
    .rec__actions { display: flex; gap: 0.5rem; }

    .rec__name  { overflow-wrap: anywhere; min-width: 9rem; color: var(--text-primary); font-weight: 500; }
    .rec__muted { color: var(--text-secondary); font-size: 0.8125rem; }
    .rec__intro-hint { max-width: 60ch; margin-bottom: 0.5rem; }

    /* Educational empty-state — explains what routines are, how they
       work, and how they differ from regular tasks. Replaces the
       1-line "no routines yet" the page used to show. */
    /* Rhythm comes from stack="lg" on the card — a flex/gap written here
       would style the host and never reach the children. */
    .rec__intro-head { display: flex; align-items: flex-start; gap: 1rem; }
    .rec__intro-icon {
      flex-shrink: 0;
      width: 56px; height: 56px;
      display: inline-flex; align-items: center; justify-content: center;
      border-radius: var(--radius-md);
      background: var(--accent-soft);
      color: var(--accent);
    }
    .rec__intro-headline { margin: 0; }
    .rec__intro-lede { margin: 0.375rem 0 0; color: var(--text-secondary); max-width: 64ch; }
    .rec__intro-steps {
      list-style: none; margin: 0; padding: 0;
      display: grid; grid-template-columns: 1fr; gap: 0.625rem;
    }
    @media (min-width: 768px) {
      .rec__intro-steps { grid-template-columns: repeat(3, 1fr); }
    }
    .rec__intro-steps li {
      display: flex; align-items: flex-start; gap: 0.625rem;
      padding: 0.875rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
      box-shadow: var(--edge-contrast);
      font-size: 0.8125rem; line-height: 1.4;
      color: var(--text-secondary);
    }
    .rec__intro-num {
      flex-shrink: 0;
      width: 22px; height: 22px;
      display: inline-flex; align-items: center; justify-content: center;
      background: var(--accent); color: var(--surface-canvas);
      border-radius: 50%;
      font-size: 0.75rem; font-weight: 600;
    }
    .rec__intro-examples-label { color: var(--text-muted); margin: 0 0 0.375rem; }
    .rec__intro-examples ul {
      list-style: none; margin: 0; padding: 0;
      display: grid; grid-template-columns: 1fr; gap: 0.25rem;
      font-size: 0.875rem; color: var(--text-primary);
    }
    @media (min-width: 768px) {
      .rec__intro-examples ul { grid-template-columns: repeat(3, 1fr); }
    }
    .rec__intro-examples li {
      padding: 0.5rem 0.75rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
      box-shadow: var(--edge-contrast);
    }
    .rec__intro-examples li::before {
      content: '"';
      color: var(--text-muted);
      margin-right: 0.125rem;
    }
    .rec__intro-examples li::after {
      content: '"';
      color: var(--text-muted);
      margin-left: 0.125rem;
    }
    .rec__intro-diff {
      display: inline-flex; align-items: center; gap: 0.375rem;
      padding: 0.5rem 0.75rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
      max-width: max-content;
    }
    .rec__intro-cta { display: flex; }
    .rec__actions-cell { text-align: right; }

    .rec__pill {
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.125rem 0.5rem;
      font: inherit; font-size: 0.6875rem; font-weight: 500;
      background: var(--status-archived-bg); color: var(--text-secondary);
      border: none; border-radius: var(--radius-pill);
    }
    .rec__pill--active { background: var(--status-done-bg); color: var(--status-done-fg); }
    /* Leave room for both actions before expanding the secondary columns. */
    @container library-list (max-width: 61.99rem) {
      .rec__desktop .ds-table__p2 { display: none; }
      .rec__desktop .ds-table__folded {
        display: block; color: var(--text-secondary); font-size: 0.75rem; font-weight: 400;
      }
    }
    .rec__desktop { display: none; }
    .rec__mobile { padding-bottom: 4.5rem; overflow-wrap: anywhere; display: flex; flex-direction: column; gap: 0.625rem; }
    @container library-list (min-width: 46rem) {
      .rec__desktop { display: block; }
      .rec__mobile { display: none; }
    }
    .rec__card-head {
      display: flex; align-items: flex-start; justify-content: space-between;
      gap: 0.75rem; margin-bottom: 0.5rem;
    }
    .rec__card-name {
      font-family: var(--font-display);
      font-weight: 600; font-size: 1rem; color: var(--text-primary);
      min-width: 0; overflow-wrap: anywhere;
    }
    .rec__card-meta {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem;
      font-size: 0.8125rem; margin-bottom: 0.5rem;
    }
    .rec__card-last {
      display: flex; flex-direction: column; gap: 0.125rem;
      font-size: 0.8125rem; color: var(--text-secondary); margin-bottom: 0.5rem;
    }
    .rec__card-actions { display: flex; flex-wrap: wrap; gap: 0.375rem; justify-content: flex-end; }
  `]
})
export class RecurringComponent implements OnInit, LibraryViewHost {
  readonly store = inject(RecurringStore);
  private readonly session = inject(SessionStore);
  protected readonly people = inject(PeopleStore);
  private readonly i18n = inject(TranslationService);
  private readonly translate = inject(TranslateService);
  private readonly dialogs = inject(ConfirmService);
  private readonly toasts = inject(ToastService);

  readonly priorities = PRIORITIES;
  readonly weekdays = WEEKDAYS;
  readonly showForm = signal(false);
  /** The educational empty state: no routines yet and no form open. It owns
   *  the page's call to action while it is showing. */
  readonly showIntro = computed(() =>
    this.loaded() && this.store.list().length === 0 && !this.showForm());
  /** The header's button, off while the intro shows its own. */
  readonly headerAction = computed<LibraryAction | null>(() => this.showIntro() ? null : {
    labelKey: this.showForm() ? 'common.close' : 'recurring.newRoutine',
    icon: this.showForm() ? 'close' : 'add',
    run: () => this.toggleForm(),
  });
  private readonly formRef = viewChild<ElementRef<HTMLElement>>('formEl');
  private readonly injector = inject(Injector);

  /** The button is pinned, the form is not: opening it goes to it. */
  private toggleForm(): void {
    this.showForm.update((v) => !v);
    if (!this.showForm()) return;
    afterNextRender(() => {
      const form = this.formRef()?.nativeElement;
      scrollIntoView(form, 'start');
      form?.querySelector('input')?.focus({ preventScroll: true });
    }, { injector: this.injector });
  }
  /** Gate for the intro: until the first answer lands, an empty list means
   *  "still asking", not "you have none". A cached list counts as loaded. */
  readonly loaded = signal(false);
  readonly loadFailed = signal(false);
  /** Routines with a toggle / delete in flight — one click per request. */
  readonly pending = signal<ReadonlyMap<string, 'toggle' | 'delete'>>(new Map());
  readonly busy = signal(false);
  /** "Only mine" — on by default, reset on each visit. The intro above keys
   *  off the unfiltered list: it explains the feature, not the filter. */
  readonly onlyMine = signal(true);
  readonly query = signal('');
  readonly visible = computed(() => {
    const base = this.onlyMine()
      ? ownedBy(this.store.list(), this.session.user()?.email)
      : this.store.list();
    const q = this.query();
    return q.trim() ? base.filter((r) => matchesQuery(q, r.title, ...(r.responsible ?? []).flatMap(p => [p.name, p.email]))) : base;
  });

  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.query(), set: (v) => this.query.set(v) },
      { key: 'scope', get: () => (this.onlyMine() ? 'mine' : 'all'), set: (v) => this.onlyMine.set(v !== 'all') },
    ]);
  }

  protected readonly scopeOptions = computed<DsSegOption<string>[]>(() => {
    this.i18n.lang();
    return [
      { value: 'mine', label: this.translate.instant('library.scope.mine') },
      { value: 'all', label: this.translate.instant('library.scope.all') },
    ];
  });
  readonly err = signal<string | null>(null);

  /** Admins and chiefs pick who a routine's tasks land on; anyone else's
   *  routine is always theirs. Mirrors the server's CanAssignTask gate. */
  readonly canAssign = computed(() => this.session.isSystemAdmin() || this.session.isChief());
  /** Who the spawned tasks are assigned to. Starts as the caller. */
  readonly responsible = signal<Person[]>([]);
  f: {
    title: string; why: string; successCriteria: string;
    priority: Priority; schedule: RecurringSchedule;
    weekday: number; time: string; active: boolean;
  } = this.blankForm();

  ngOnInit(): void {
    this.reload();
    this.resetResponsible();
    // The directory flags who the caller may assign — the same rule the
    // server applies to a routine's responsible (tasks.Assignable).
    if (this.canAssign()) {
      this.people.ensureLoaded().subscribe({ error: () => {/* picker stays empty */} });
    }
  }

  reload(): void {
    this.loaded.set(this.store.list().length > 0);
    this.loadFailed.set(false);
    this.store.load().subscribe({
      next: () => this.loaded.set(true),
      error: () => this.loadFailed.set(true),
    });
  }

  isPending(id: string): boolean { return this.pending().has(id); }

  private setPending(id: string, operation?: 'toggle' | 'delete'): void {
    this.pending.update((cur) => {
      const next = new Map(cur);
      if (operation) next.set(id, operation); else next.delete(id);
      return next;
    });
  }

  scheduleLabel(r: Recurring): string {
    switch (r.schedule) {
      case 'daily':    return this.translate.instant('recurring.schedule.daily');
      case 'weekdays': return this.translate.instant('recurring.schedule.weekdays');
      case 'weekly': {
        const d = WEEKDAYS.find((w) => w.idx === r.weekday);
        const day = d ? this.translate.instant(d.shortKey) : '';
        return day
          ? this.translate.instant('recurring.schedule.weeklyOnDay', { day })
          : this.translate.instant('recurring.schedule.weekly');
      }
      default: return r.schedule;
    }
  }

  peopleLabel(r: Recurring): string {
    return (r.responsible ?? []).map((p) => p.name || p.email).join(', ') || '—';
  }

  private resetResponsible(): void {
    const me = this.session.user();
    this.responsible.set(me ? [{ email: me.email, name: me.name || me.email }] : []);
  }

  canManage(createdBy: string): boolean {
    const me = this.session.user();
    return !!me && (this.session.isSystemAdmin() || me.email === createdBy);
  }

  submit(ev: Event): void {
    ev.preventDefault();
    if (this.responsible().length === 0) {
      this.err.set(this.translate.instant('recurring.errors.noResponsible'));
      return;
    }
    this.busy.set(true);
    this.err.set(null);
    const payload: RecurringUpsert = {
      title: this.f.title,
      why: this.f.why,
      successCriteria: this.f.successCriteria,
      description: '',
      responsible: this.responsible(),
      priority: this.f.priority,
      schedule: this.f.schedule,
      weekday: this.f.weekday,
      time: this.f.time,
      steps: [],
      active: this.f.active
    };
    this.store.create(payload).subscribe({
      next: () => {
        this.busy.set(false);
        this.resetForm();
        this.showForm.set(false);
      },
      error: (e) => {
        this.busy.set(false);
        this.err.set(e?.error?.error ?? this.translate.instant('task.actions.saveError'));
      }
    });
  }

  toggleActive(r: Recurring): void {
    if (this.isPending(r.id)) return;
    this.setPending(r.id, 'toggle');
    this.store.toggleActive(r.id, r).subscribe({
      next: () => this.setPending(r.id),
      error: (e) => {
        this.setPending(r.id);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('recurring.toggleFailed'));
      },
    });
  }

  async remove(r: Recurring): Promise<void> {
    const id = r.id;
    if (this.isPending(id)) return;
    const ok = await this.dialogs.ask({
      message: this.translate.instant('recurring.deleteConfirm', { name: r.title }),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok || this.isPending(id)) return;
    this.setPending(id, 'delete');
    this.store.delete(id).subscribe({
      next: () => this.setPending(id),
      error: (e) => {
        this.setPending(id);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('recurring.deleteFailed'));
      },
    });
  }

  resetForm(): void {
    this.f = this.blankForm();
    this.resetResponsible();
  }

  /** Cancel = discard the draft and close the form, same as the header's
   *  close button. It used to only clear the fields, leaving the form open. */
  cancelForm(): void {
    this.resetForm();
    this.err.set(null);
    this.showForm.set(false);
  }

  private blankForm() {
    return {
      title: '', why: '', successCriteria: '',
      priority: 'medium' as Priority,
      schedule: 'daily' as RecurringSchedule,
      weekday: 1, time: '09:00', active: true
    };
  }
}
