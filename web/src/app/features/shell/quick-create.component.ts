import {
  ChangeDetectionStrategy, Component, ElementRef, viewChild,
  computed, effect, inject, signal,
} from '@angular/core';
import { CdkTrapFocus } from '@angular/cdk/a11y';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { CreationDraft, CreationReads, confirmDiscard } from '../tasks/task-creation';
import { accessErrorText } from '../../core/access-errors';
import { FormsModule } from '@angular/forms';
import { NavigationStart, Router } from '@angular/router';
import { filter } from 'rxjs';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { HelpComponent } from '../../../ui/help/help.component';
import { TooltipDirective, focusQuietly } from '../../../ui/primitives/tooltip.directive';
import { HelpTipComponent } from '../../../ui/primitives/help-tip.component';

import { SessionStore } from '../../state/session.store';
import { PermissionService } from '../../core/permissions.service';
import { ProjectsStore } from '../../state/projects.store';
import { PeopleStore } from '../../state/people.store';
import { TasksStore } from '../../state/tasks.store';
import { TemplateTaskFields, TemplatesStore, taskFieldsFromTemplate } from '../../state/templates.store';
import { parseNaturalDate, ParseResult } from '../../core/parse-natural-date';
import type { DsPerson } from '../../../ui';
import { QuickCreateService } from '../../core/quick-create.service';
import { isDelegating, visibleArea } from './quick-create.logic';
import { PRIORITIES, Priority, Task, TaskStatus, projectCircle } from '../../shared/models';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { dialogOpen } from '../../../ui/overlay';
import { FieldHelpDirective, PersonPickerComponent } from '../../../ui';
import { startOn } from '../work/start-pick.component';
import { PartDraft, splitProblem } from '../../shared/task-parts';
import { catchError, concatMap, from, of, tap, toArray } from 'rxjs';

/**
 * Linear-style quick-create overlay. The everyday "I just thought of a
 * task" path: any non-input screen + 'C' key opens it, three required
 * fields (title / deadline / responsible) get the row into the system,
 * and the unpack flow asks for "why" + "success criteria" later, when
 * the task is actually being worked on.
 *
 * Goal is unweighted speed — the heaviest possible form lives at
 * /tasks/new and the user can switch over via "Full form" if they want
 * project / KPI / process picker etc.
 */
@Component({
  selector: 'op-quick-create',
  host: { '(document:keydown)': 'onGlobalKey($event)', '(window:beforeunload)': 'beforeUnload($event)' },
  imports: [CdkTrapFocus, LiveDatePipe, FormsModule, TranslateModule, ButtonComponent, HelpComponent, HelpTipComponent, TooltipDirective, IconComponent, FieldHelpDirective, PersonPickerComponent, SelectComponent],
  template: `
    @if (open()) {
      <div class="qc__scrim" (click)="close()"></div>
      <ds-help topic="task-quick-create" [trigger]="false" [(open)]="helpOpen" />
      <div class="qc" [attr.inert]="busy() ? '' : null" [attr.aria-busy]="busy()" role="dialog" aria-modal="true"
           [style.--qc-kb]="viewport() ? viewport()!.bottomInset + 'px' : null"
           [style.--qc-vvh]="viewport() ? viewport()!.height + 'px' : null"
           [style.--qc-safe-bottom]="viewport()?.bottomInset ? '0px' : null"
           cdkTrapFocus [cdkTrapFocusAutoCapture]="true"
           [attr.aria-label]="'quickCreate.title' | translate"
           (keydown.escape)="onEscape($event)">

        <div class="qc__head">
          <ds-icon name="bolt" [size]="18" class="qc__head-icon" />
          <span class="ds-caption qc__head-label">{{ 'quickCreate.title' | translate }}</span>
          <!-- How to fill this in and who does what. The guide itself renders
               outside .qc (below): its transform would clip a fixed modal. -->
          <button type="button" class="qc__help" (click)="helpOpen.set(true)"
                  [attr.aria-label]="'help.open' | translate"
                  [dsTooltip]="'quickCreate.help' | translate">
            <ds-icon name="help" [size]="16" />
          </button>
          <button type="button" class="qc__help" (click)="close()"
                  [attr.aria-label]="'common.close' | translate"
                  [dsTooltip]="'quickCreate.closeHint' | translate">
            <ds-icon name="close" [size]="16" />
          </button>
        </div>

        @if (reads.failed().length) {
          <div class="qc__error qc__sources" role="alert">
            {{ 'createTask.readFailed' | translate }}
            @for (key of reads.failed(); track key) {
              <span>{{ ('createTask.source.' + key) | translate }}</span>
            }
            <ds-button type="button" size="sm" variant="secondary" (click)="reads.retry()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        }
        <!-- Template — first, because picking one fills the title and the
             priority below. Shown only when there is something to pick. -->
        @if (templates.list().length > 0) {
          <div class="qc__row" [dsFieldHelp]="'createTask.hints.fromTemplate' | translate">
            <ds-icon name="list_alt" [size]="16" class="qc__row-icon" />
            <!-- Searchable: a template is found by any word of its name or
                 description, not by scrolling a native list. -->
            <ds-select class="qc__picker" [options]="templateOptions()"
                       [placeholder]="'quickCreate.noTemplate' | translate"
                       [ariaLabel]="'createTask.fromTemplate' | translate"
                       [clearable]="true"
                       [ngModel]="templateId()" (ngModelChange)="pickTemplate($event || '')" />
          </div>
        }

        <!-- Every field sits in an icon row, so template, title, deadline and
             people all start on the same vertical line. -->
        <div class="qc__row qc__row--title">
          <ds-icon name="edit_note" [size]="16" class="qc__row-icon" />
          <div class="qc__title-field" [dsFieldHelp]="'createTask.hints.title' | translate">
            <!-- A visible name, not only a placeholder: people read the
                 placeholder as a hint and kept looking for the title field. -->
            <label class="qc__title-label" for="qc-title">{{ 'quickCreate.titleLabel' | translate }}<ds-help-tip /></label>
            <input #titleInput id="qc-title" type="text" class="qc__title"
                   [(ngModel)]="title"
                   (ngModelChange)="titleS.set($event)"
                   (keydown.enter)="$event.preventDefault(); submit()"
                   [placeholder]="'quickCreate.titlePlaceholder' | translate"
                   autocomplete="off" spellcheck="false" />
          </div>
        </div>

        <!-- Duplicate guard — the cheapest moment to kill a dupe is
             before it exists. Matches open tasks against the typed
             title; clicking a hit opens that task instead. -->
        @if (similar().length > 0) {
          <div class="qc__similar">
            <div class="qc__similar-label ds-caption">
              <ds-icon name="content_copy" [size]="12" />
              {{ 'quickCreate.similar' | translate }}
            </div>
            @for (s of similar(); track s.id) {
              <button type="button" class="qc__similar-row" (click)="openExisting(s.id)">
                <span class="qc__similar-title">{{ s.title }}</span>
                <span class="qc__similar-status">{{ ('task.status.' + s.status) | translate }}</span>
              </button>
            }
          </div>
        }

        <!-- What the task actually is. The title is a line; this is the
             context that used to force people into the full form. -->
        <div class="qc__row qc__row--top">
          <ds-icon name="notes" [size]="16" class="qc__row-icon qc__row-icon--field" />
          <textarea class="qc__text" rows="2" name="qcDescription"
                    [(ngModel)]="description"
                    [attr.aria-label]="'task.fields.description' | translate"
                    [placeholder]="'createTask.descriptionPlaceholder' | translate"></textarea>
        </div>

        <!-- Deadline presets — first chip is "Today EOD", last is "Custom". -->
        <div class="qc__row" [dsFieldHelp]="'fieldHelp.quickCreate.deadline' | translate">
          <ds-icon name="event" [size]="16" class="qc__row-icon" />
          <div class="qc__chips">
            <span class="qc__chips-label">{{ 'quickCreate.deadline.label' | translate }}</span>
            @for (p of deadlinePresets; track p.key) {
              @if (p.key === 'custom') {
                <!-- "Date...": the press opens the calendar on the chip
                     itself; the row below stays for the time or a typed
                     date, and the chip reads back the day picked. -->
                <span class="qc__datechip">
                  <button type="button" class="qc__chip" [attr.aria-pressed]="deadlineKey() === 'custom'" [class.qc__chip--on]="deadlineKey() === 'custom'"
                          (click)="pickDeadline('custom'); openChipCalendar($event)">
                    <ds-icon name="calendar_month" [size]="14" />
                    @if (deadlineKey() === 'custom' && customParsedDate(); as day) {
                      <span class="ds-tabular">{{ day | date:'EEE dd.MM' }}</span>
                    } @else {
                      {{ 'quickCreate.deadline.custom' | translate }}
                    }
                  </button>
                  <input type="date" class="qc__chip-cal" tabindex="-1" aria-hidden="true"
                         [min]="minDay()" [value]="customDay()" (change)="pickDeadlineDay($event)" />
                </span>
              } @else {
                <button type="button"
                        class="qc__chip"
                        [attr.aria-pressed]="deadlineKey() === p.key" [class.qc__chip--on]="deadlineKey() === p.key"
                        (click)="pickDeadline(p.key)">
                  {{ ('quickCreate.deadline.' + p.key) | translate }}
                </button>
              }
            }
          </div>
        </div>
        @if (deadlineKey() === 'custom') {
          <div class="qc__row qc__row--custom" [dsFieldHelp]="'fieldHelp.quickCreate.customDeadline' | translate">
            <div class="qc__custom-field">
              <input type="text" class="qc__custom-date" [attr.aria-label]="'task.fields.deadline' | translate"
                     [ngModel]="customDeadline()"
                     (ngModelChange)="customDeadline.set($event)"
                     [placeholder]="'quickCreate.deadline.customPlaceholder' | translate"
                     autocomplete="off" spellcheck="false" />
              <!-- The native picker sits transparent over the icon: typing a
                   date stays available, clicking opens the calendar, and the
                   picked value is written back as text the parser re-reads. -->
              <span class="qc__cal" aria-hidden="true">
                <ds-icon name="calendar_month" [size]="18" />
              </span>
              <input type="datetime-local" class="qc__cal-input"
                     [value]="customPickerValue()"
                     [min]="minDeadline()"
                     [attr.aria-label]="'quickCreate.deadline.pick' | translate"
                     [attr.title]="'quickCreate.deadline.pick' | translate"
                     (click)="openDeadlinePicker($event)"
                     (change)="pickCustomDeadline($event)" />
            </div>
            @if (customParsed(); as parsed) {
              @if (parsed.ok) {
                <span class="qc__custom-preview ds-tabular">
                  <ds-icon name="arrow_forward" [size]="12" />
                  {{ parsed.date | date:'EEE, d MMM, HH:mm' }}
                </span>
              } @else if (parsed.reason !== 'empty') {
                <span class="qc__custom-error">
                  {{ ('quickCreate.deadline.error.' + parsed.reason) | translate }}
                </span>
              }
            }
          </div>
        }

        <!-- When to begin — optional. A week-long deadline says when to hand
             it in, not when to start; this answers the second. -->
        <div class="qc__row" [dsFieldHelp]="'fieldHelp.quickCreate.startDate' | translate">
          <ds-icon name="play_circle" [size]="16" class="qc__row-icon" />
          <div class="qc__chips">
            <span class="qc__chips-label">{{ 'quickCreate.start.label' | translate }}</span>
            @for (k of startKeys; track k) {
              <button type="button" class="qc__chip"
                      [attr.aria-pressed]="startKey() === k" [class.qc__chip--on]="startKey() === k"
                      (click)="startKey.set(startKey() === k ? 'none' : k)">
                {{ ('quickCreate.start.' + k) | translate }}
              </button>
            }
            <!-- "Date...": the calendar opens on the chip, the chip reads
                 back the day; clearing it in the calendar means "no start". -->
            <span class="qc__datechip">
              <button type="button" class="qc__chip" [attr.aria-pressed]="startKey() === 'date'" [class.qc__chip--on]="startKey() === 'date'"
                      [attr.aria-label]="'quickCreate.start.date' | translate"
                      (click)="openChipCalendar($event)">
                <ds-icon name="calendar_month" [size]="14" />
                @if (startKey() === 'date' && startDay(); as day) {
                  <span class="ds-tabular">{{ day | date:'EEE dd.MM' }}</span>
                } @else {
                  {{ 'quickCreate.deadline.custom' | translate }}
                }
              </button>
              <input type="date" class="qc__chip-cal" tabindex="-1" aria-hidden="true"
                     [min]="minDay()" [value]="startDateValue()" (change)="pickStartDate($event)" />
            </span>
          </div>
        </div>

        <!-- Responsible — defaults to self, click to expand picker. -->
        <div class="qc__row qc__row--top" [dsFieldHelp]="'fieldHelp.quickCreate.responsible' | translate">
          <ds-icon name="person" [size]="16" class="qc__row-icon qc__row-icon--chip" />
          <ds-person-picker class="qc__people"
                            [people]="assignablePeople()"
                            [value]="responsible"
                            [minItems]="1"
                            [ariaLabel]="'quickCreate.addResponsible' | translate"
                            [placeholder]="'quickCreate.addResponsible' | translate"
                            (valueChange)="setResponsible($event)" />
        </div>

        <!-- Two or more doers: one job together, or a part each. -->
        @if (responsibleCount() >= 2) {
          <div class="qc__row qc__row--split">
            <ds-icon name="call_split" [size]="16" class="qc__row-icon" />
            <div class="qc__chips">
              <span class="qc__chips-label">{{ 'taskParts.mode.label' | translate }}</span>
              <button type="button" class="qc__chip" [attr.aria-pressed]="!split()" [class.qc__chip--on]="!split()" (click)="split.set(false)">
                {{ 'taskParts.mode.together' | translate }}
              </button>
              <button type="button" class="qc__chip" [attr.aria-pressed]="split()" [class.qc__chip--on]="split()" (click)="split.set(true)">
                {{ 'taskParts.mode.split' | translate }}
              </button>
            </div>
          </div>
          @if (split()) {
            <div class="qc__parts">
              <p class="qc__parts-hint">{{ 'taskParts.mode.splitHint' | translate }}</p>
              @for (p of responsibleList(); track p.email) {
                <div class="qc__part">
                  <span class="qc__part-who">{{ p.name || p.email }}</span>
                  <input class="qc__part-what" [ngModel]="partTitle(p.email)" (ngModelChange)="setPartTitle(p.email, $event)"
                         [placeholder]="'taskParts.what' | translate" [attr.aria-label]="'taskParts.what' | translate" autocomplete="off" />
                  <input class="qc__part-due" type="date" [ngModel]="partDue(p.email)" (ngModelChange)="setPartDue(p.email, $event)"
                         [attr.aria-label]="'taskParts.due' | translate" />
                </div>
              }
            </div>
          }
        }

        <!-- The project the work belongs to: it decides who may be put on
             the task and how widely it is read, so it is not a "more" field. -->
        @if (linkableProjects().length > 0) {
          <div class="qc__row" [dsFieldHelp]="'createTask.hints.project' | translate">
            <ds-icon name="workspaces" [size]="16" class="qc__row-icon" />
            <ds-select class="qc__picker" [options]="projectOptions()"
                       [placeholder]="'quickCreate.noProject' | translate"
                       [ariaLabel]="'createTask.hints.project' | translate"
                       [clearable]="true"
                       [(ngModel)]="linkedProjectId" />
          </div>
        }

        <!-- Who signs the work off. Left empty the server decides by its own
             rule (tasks.DefaultReviewer): the author when a doer is on their
             team, else the doer's team lead, else nobody and the doer closes it. -->
        <div class="qc__row qc__row--top" [dsFieldHelp]="'fieldHelp.taskPanel.reviewer' | translate">
          <ds-icon name="fact_check" [size]="16" class="qc__row-icon qc__row-icon--chip" />
          <ds-person-picker class="qc__people"
                            [people]="people.options()"
                            [value]="reviewer"
                            [multiple]="false"
                            [replaceable]="true"
                            [ariaLabel]="'taskPanel.labels.reviewer' | translate"
                            [placeholder]="'quickCreate.reviewerDefault' | translate"
                            (valueChange)="reviewer = $event" />
        </div>

        <!-- Delegation block. Appears the moment the task is for someone
             else, because that is the moment the answers stop being obvious:
             when you write down your own work you already hold the "why" and
             what "done" looks like. Prompted, never required — the server
             accepts both blank and the unpack flow asks again, so demanding
             them here would be a gate the server does not share. -->
        @if (delegating() && !split()) {
          <div class="qc__delegate">
            <div class="qc__delegate-head ds-caption">
              <ds-icon name="forward_to_inbox" [size]="14" />
              <span>{{ 'quickCreate.delegate.heading' | translate }}</span>
              <span class="qc__delegate-optional">{{ 'quickCreate.delegate.optional' | translate }}</span>
            </div>
            <input type="text" class="qc__delegate-input"
                   [dsFieldHelp]="'createTask.hints.why' | translate"
                   [(ngModel)]="why" name="qcWhy" [attr.aria-label]="'task.fields.why' | translate"
                   [placeholder]="'quickCreate.delegate.whyPlaceholder' | translate" />
            <input type="text" class="qc__delegate-input"
                   [dsFieldHelp]="'createTask.hints.successCriteria' | translate"
                   [(ngModel)]="successCriteria" name="qcCriteria" [attr.aria-label]="'task.fields.successCriteria' | translate"
                   [placeholder]="'quickCreate.delegate.criteriaPlaceholder' | translate" />
          </div>
        }

        <!-- Collapsed "More" — watchers + priority. Watchers are here
             because people were naming doers in them: the two pickers sat
             next to each other and the roles read as interchangeable. -->
        @if (moreOpen()) {
          <div class="qc__row qc__row--top" [dsFieldHelp]="'createTask.hints.participants' | translate">
            <ds-icon name="group" [size]="16" class="qc__row-icon qc__row-icon--chip" />
            <ds-person-picker class="qc__people"
                              [people]="people.options()"
                              [value]="participants"
                              [ariaLabel]="'taskPanel.labels.participants' | translate"
                              [placeholder]="'quickCreate.addParticipant' | translate"
                              (valueChange)="participants = $event" />
          </div>
          <div class="qc__row" [dsFieldHelp]="'createTask.hints.priority' | translate">
            <ds-icon name="flag" [size]="16" class="qc__row-icon" />
            <div class="qc__chips">
              @for (p of priorities; track p.key) {
                <button type="button" class="qc__chip"
                        [attr.aria-pressed]="priority === p.key" [class.qc__chip--on]="priority === p.key"
                        (click)="priority = p.key">
                  {{ p.labelKey | translate }}
                </button>
              }
            </div>
          </div>
        }

        @if (error()) {
          <div class="qc__error" role="alert">{{ error() }}</div>
        }

        <div class="qc__footer">
          <button type="button" class="qc__more" [attr.aria-expanded]="moreOpen()" (click)="moreOpen.set(!moreOpen())">
            <ds-icon [name]="moreOpen() ? 'expand_less' : 'expand_more'" [size]="14" />
            {{ (moreOpen() ? 'quickCreate.lessFields' : 'quickCreate.moreFields') | translate }}
          </button>
          <button type="button" class="qc__full" [disabled]="busy()" (click)="openFullForm()">
            {{ 'quickCreate.fullForm' | translate }}
          </button>
          <ds-button variant="secondary" size="sm"
                     [disabled]="!title.trim() || busy()" [disabledReason]="('disabledReason.titleRequired' | translate)"
                     [attr.title]="title.trim() ? ('quickCreate.draftHint' | translate) : null"
                     (click)="submit(false)">
            {{ 'quickCreate.draft' | translate }}
          </ds-button>
          <ds-button variant="primary" size="sm"
                     [loading]="busy()"
                     [disabled]="!title.trim()" [disabledReason]="('disabledReason.titleRequired' | translate)"
                     (click)="submit()">
            {{ 'quickCreate.submit' | translate }}
            <kbd class="qc__submit-kbd" aria-hidden="true"><ds-icon name="keyboard_return" [size]="12" /></kbd>
          </ds-button>
        </div>
      </div>
    }
  `,
  styles: [`
    .qc__scrim {
      position: fixed; inset: 0;
      background: var(--overlay-scrim);
      z-index: calc(var(--z-palette) + 20);
      animation: qc-fade var(--motion-fast) var(--motion-ease);
    }
    .qc {
      position: fixed;
      top: 14vh; left: 50%;
      transform: translateX(-50%);
      width: min(92vw, 520px);
      /* Scrolls inside itself once the optional rows open, so the footer
         stays reachable on a 360x640 phone; dvh so browser chrome doesn't
         eat the bottom of it. The footer is sticky, so the submit button
         never scrolls away. */
      max-height: 76vh;
      max-height: calc(86dvh - 1rem);
      overflow-y: auto;
      overscroll-behavior: contain;
      display: flex; flex-direction: column;
      gap: 0.625rem;
      padding: 0.875rem 1rem 0;
      background: var(--surface-overlay);
      border-radius: var(--radius-lg);
      box-shadow: var(--shadow-2);
      z-index: calc(var(--z-palette) + 21);
      animation: qc-in var(--motion-base) var(--motion-ease);
    }
    /* A flex column that scrolls: without this the rows shrink to fit
       the height and a tall one (the people picker with chips) paints
       over the next row instead of scrolling. */
    .qc > * { flex-shrink: 0; }
    @keyframes qc-fade { from { opacity: 0; } to { opacity: 1; } }
    @keyframes qc-in {
      from { opacity: 0; transform: translate(-50%, -8px); }
      to   { opacity: 1; transform: translate(-50%, 0); }
    }
    .qc__head {
      display: flex; align-items: center; gap: 0.375rem;
      color: var(--text-muted);
    }
    .qc__head-icon { color: var(--accent); }
    .qc__help {
      display: inline-flex; align-items: center; justify-content: center;
      width: 2.5rem; height: 2.5rem; padding: 0; border-radius: var(--radius-pill);
      border: none; background: var(--surface-sunken);
      color: var(--text-muted); cursor: pointer;
    }
    @media (min-width: 768px) { .qc__help { width: 1.75rem; height: 1.75rem; } }
    .qc__help:hover { color: var(--accent); background: var(--accent-soft); }
    .qc__head-label {
      flex: 1;
      text-transform: uppercase; letter-spacing: 0.07em; font-size: 0.6875rem;
    }
    .qc__submit-kbd {
      font-size: 0.6875rem;
      font-family: var(--font-compact);
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
      padding: 0.0625rem 0.375rem;
      color: var(--text-muted);
    }
    .qc__submit-kbd {
      display: inline-flex; align-items: center;
      margin-left: 0.375rem; background: var(--accent-soft); color: var(--accent);
    }
    /* The title is the one field everyone fills — drawn as a real input
       box so it is obvious where the task itself is typed. */
    .qc__title {
      width: 100%;
      min-height: 44px;
      font-family: var(--font-display);
      font-size: 1.0625rem;
      font-weight: 500;
      background: var(--surface-raised);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      outline: none;
      color: var(--text-primary);
      padding: 0.5rem 0.75rem;
      transition: border-color var(--motion-fast) var(--motion-ease), box-shadow var(--motion-fast) var(--motion-ease);
    }
    .qc__title-field { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 0.25rem; }
    .qc__title-label { font-size: 0.8125rem; font-weight: 600; color: var(--text-secondary); }
    /* The icon lines up with the box, not with the label above it. */
    .qc__row.qc__row--title { align-items: flex-end; }
    .qc__row--title .qc__row-icon { margin-bottom: 0.75rem; }
    .qc__title:hover { border-color: var(--text-muted); }
    .qc__title:focus { border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
    .qc__title::placeholder { color: var(--text-muted); font-weight: 400; }
    .qc__picker { flex: 1; min-width: 0; }
    .qc__row {
      display: flex; align-items: center; gap: 0.5rem;
      min-height: 1.875rem;
    }

    /* Similar-tasks guard under the title input. */
    .qc__similar {
      display: flex; flex-direction: column; gap: 0.125rem;
      padding: 0.375rem 0.5rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-md);
    }
    .qc__similar-label {
      display: inline-flex; align-items: center; gap: 0.25rem;
      color: var(--text-muted);
    }
    .qc__similar-row {
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.25rem 0.25rem;
      background: transparent; border: none; cursor: pointer;
      text-align: left;
      border-radius: var(--radius-sm);
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .qc__similar-row:hover { background: var(--surface-canvas); }
    .qc__similar-title {
      flex: 1; min-width: 0;
      font-size: 0.8125rem; color: var(--text-primary);
      white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
    }
    .qc__similar-status { flex-shrink: 0; font-size: 0.6875rem; color: var(--text-muted); }
    .qc__row--custom { padding-left: calc(1.5rem + 4.75rem); }
    .qc__row-icon { color: var(--text-muted); flex-shrink: 0; }
    .qc__row--top { align-items: flex-start; }
    .qc__row--top .qc__row-icon { margin-top: 0.3125rem; }
    /* Top-aligned icons meet the middle of the first line they label: a
       person chip (~32px) or a boxed field (~40px). */
    .qc__row--top .qc__row-icon--chip { margin-top: 0.5rem; }
    .qc__row--top .qc__row-icon--field { margin-top: 0.75rem; }
    .qc__title { flex: 1; min-width: 0; }
    .qc__text {
      flex: 1; min-width: 0; min-height: 2.75rem; resize: vertical;
      padding: 0.5rem 0.75rem; font: inherit; font-size: 0.875rem;
      color: var(--text-primary); background: var(--surface-raised);
      border: 1px solid var(--border-strong); border-radius: var(--radius-md);
    }
    .qc__text:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
    .qc__similar { margin-left: 1.5rem; }
    .qc__chips { display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem; }
    /* The calendar a "Date..." chip opens: a native date input laid under the
       chip, unseen and untouchable, so its popup is anchored to the chip. */
    .qc__datechip { position: relative; display: inline-flex; }
    .qc__datechip .qc__chip { display: inline-flex; align-items: center; gap: 0.25rem; }
    .qc__chip-cal { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; pointer-events: none; border: 0; padding: 0; }
    .qc__chip {
      padding: 0.1875rem 0.5rem;
      font-size: 0.75rem;
      background: var(--surface-sunken);
      border: none;
      border-radius: var(--radius-pill);
      color: var(--text-secondary);
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .qc__chip:hover { background: var(--surface-canvas); }
    /* Same width on every chip row, so the chips start in one column. */
    .qc__parts { display: grid; gap: 0.375rem; padding: 0.625rem; margin-left: 1.5rem;
      border-radius: var(--radius-md); background: var(--surface-sunken); }
    .qc__parts-hint { margin: 0; font-size: 0.75rem; color: var(--text-muted); }
    .qc__part { display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.25rem; }
    @media (min-width: 640px) { .qc__part { grid-template-columns: 8.5rem minmax(0, 1fr) 9rem; align-items: center; gap: 0.5rem; } }
    .qc__part-who { font-size: 0.8125rem; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .qc__part-what, .qc__part-due { height: 36px; padding: 0 0.5rem; border: 1px solid var(--border-default);
      border-radius: var(--radius-md); background: var(--surface-raised); color: var(--text-primary); font: inherit; font-size: 0.8125rem; min-width: 0; }
    .qc__part-what:focus, .qc__part-due:focus { outline: none; border-color: var(--accent); }
    .qc__chips-label { flex: none; width: 4.5rem; font-size: 0.75rem; color: var(--text-muted); }
    .qc__chip--on {
      background: var(--accent-soft);
      color: var(--accent);
    }
    .qc__row--custom { flex-wrap: wrap; padding-left: 1.5rem; }
    .qc__custom-field { position: relative; display: flex; flex: 1; min-width: 0; }
    .qc__custom-field .qc__custom-date { padding-right: 2.25rem; }
    .qc__cal {
      position: absolute; top: 0; right: 0; bottom: 0; width: 2rem;
      display: inline-flex; align-items: center; justify-content: center;
      color: var(--text-muted); pointer-events: none;
    }
    .qc__cal-input {
      position: absolute; top: 0; right: 0; bottom: 0; width: 2rem;
      margin: 0; padding: 0; border: 0; background: none;
      opacity: 0; cursor: pointer; color: transparent;
    }
    .qc__custom-field:has(.qc__cal-input:hover) .qc__cal,
    .qc__custom-field:has(.qc__cal-input:focus-visible) .qc__cal {
      color: var(--accent);
    }
    .qc__custom-field:has(.qc__cal-input:focus-visible) .qc__cal {
      outline: 2px solid var(--accent); outline-offset: -2px; border-radius: var(--radius-sm);
    }
    .qc__custom-date {
      flex: 1; min-width: 0;
      padding: 0.3125rem 0.5rem;
      background: var(--surface-canvas);
      border: 1px solid var(--border-default);
      border-radius: var(--radius-sm);
      color: var(--text-primary);
      font: inherit;
    }
    .qc__custom-preview {
      display: inline-flex; align-items: center; gap: 0.25rem;
      flex-basis: 100%;
      padding-left: 0.25rem;
      font-size: 0.75rem;
      color: var(--status-done-fg);
    }
    .qc__custom-error {
      flex-basis: 100%;
      padding-left: 0.25rem;
      font-size: 0.75rem;
      color: var(--status-blocked-fg);
    }
    .qc__people { flex: 1; min-width: 0; }
    .qc__select {
      padding: 0.25rem 0.5rem;
      background: var(--surface-canvas);
      border: 1px solid var(--border-default);
      border-radius: var(--radius-sm);
      color: var(--text-secondary);
      font: inherit; font-size: 0.8125rem;
    }
    .qc__select { flex: 1; min-width: 0; }
    .qc__select { max-width: 100%; }
    /* Delegation block — set apart from the three fields above it, because
       it is prompted rather than required and should not read as another
       thing standing between the user and the task. */
    .qc__delegate {
      display: flex; flex-direction: column; gap: 0.375rem;
      padding: 0.5rem 0.625rem 0.625rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
    }
    .qc__delegate-head {
      display: flex; align-items: center; gap: 0.375rem;
      color: var(--text-muted);
      text-transform: uppercase; letter-spacing: 0.06em;
    }
    .qc__delegate-optional {
      margin-left: auto;
      text-transform: none; letter-spacing: 0;
      opacity: 0.8;
    }
    .qc__delegate-input {
      background: var(--surface-raised);
      border: 1px solid var(--border-default);
      border-radius: var(--radius-sm);
      padding: 0.3125rem 0.5rem;
      font: inherit; font-size: 0.875rem;
      color: var(--text-primary);
      outline: none;
    }
    .qc__delegate-input::placeholder { color: var(--text-muted); }
    .qc__delegate-check {
      display: flex; align-items: center; gap: 0.375rem;
      font-size: 0.8125rem; color: var(--text-secondary);
      cursor: pointer;
    }
    .qc__delegate-input:focus { border-color: var(--accent); }

    .qc__sources { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }
    .qc__error {
      font-size: 0.75rem;
      color: var(--status-blocked-fg);
      padding: 0.25rem 0.375rem;
      background: var(--status-blocked-bg);
      border-radius: var(--radius-sm);
    }
    .qc__footer {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; row-gap: 0.25rem;
      padding: 0.5rem 0 1rem;
      border-top: 1px solid var(--border-subtle);
      margin-top: 0.25rem;
      position: sticky; bottom: 0; z-index: 1;
      background: var(--surface-overlay);
    }
    .qc__more, .qc__full {
      background: transparent; border: none; cursor: pointer;
      color: var(--text-muted); font-size: 0.75rem;
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.25rem 0;
    }
    .qc__more:hover, .qc__full:hover { color: var(--accent); }
    .qc__full { margin-left: auto; }

    /* Phone: a bottom sheet, like ds-filter-sheet. The floating dialog hung
       from 14vh and ran to the bottom of the layout viewport, so the keyboard
       (open from the first frame — the title is autofocused), Safari's bottom
       bar and the home indicator all covered the sticky footer with Save in it.
       The sheet sits on the bottom of the visible part of the screen
       (--qc-kb, measured from visualViewport) and is never taller than it. */
    @media (max-width: 767.98px) {
      .qc {
        top: auto; left: 0; right: 0;
        bottom: var(--qc-kb, 0px);
        width: auto;
        transform: none;
        max-height: calc(var(--qc-vvh, 100dvh) - env(safe-area-inset-top, 0px) - 0.75rem);
        padding-left: max(1rem, env(safe-area-inset-left, 0px));
        padding-right: max(1rem, env(safe-area-inset-right, 0px));
        border-bottom: none;
        border-radius: var(--radius-lg) var(--radius-lg) 0 0;
        box-shadow: var(--shadow-3);
        animation-name: qc-sheet-in;
      }
      .qc__footer {
        padding-bottom: calc(0.75rem + var(--qc-safe-bottom, env(safe-area-inset-bottom, 0px)));
      }
      .qc__more, .qc__full { min-height: 2.5rem; }
    }
    @keyframes qc-sheet-in {
      from { opacity: 0; transform: translateY(1rem); }
      to   { opacity: 1; transform: none; }
    }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class QuickCreateComponent {
  protected readonly session = inject(SessionStore);
  protected readonly templates = inject(TemplatesStore);
  protected readonly projects = inject(ProjectsStore);
  private readonly perms = inject(PermissionService);
  /** Projects the caller may file a task under (tasks.CanAddToProject). */
  protected readonly linkableProjects = computed(() =>
    this.projects.active().filter((p) => this.perms.canAddToProject(p)));

  /** Picker options: the hint (description / product) is searched too, so a
   *  word from either finds the entry. */
  protected readonly templateOptions = computed<DsSelectOption[]>(() =>
    this.templates.list().map((t) => ({ value: t.id, label: t.name, hint: t.description || undefined })));
  protected readonly projectOptions = computed<DsSelectOption[]>(() => {
    const names = new Map(this.projects.projects().map((p) => [p.id, p.name]));
    return this.linkableProjects().map((p) => ({
      value: p.id, label: p.name,
      hint: (p.parentId ? names.get(p.parentId) : undefined) ?? p.description ?? undefined,
    }));
  });
  /** The responsible picker's list, plus the people of the project the task is
   *  going into — a project is a department for the people in it
   *  (tasks.AssignableInProject). */
  protected assignablePeople(): DsPerson[] {
    const p = this.projects.projects().find((x) => x.id === this.linkedProjectId);
    return this.people.assignableIn(this.perms.assignableCircle(p ? projectCircle(p) : []));
  }
  protected readonly people = inject(PeopleStore);
  private readonly tasks = inject(TasksStore);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly router = inject(Router);
  private readonly requests = inject(QuickCreateService);

  private readonly titleInput = viewChild<ElementRef<HTMLInputElement>>('titleInput');

  /** Opens the overlay whenever anything asks the service for it — which is
   *  how a routed screen reaches it, the shell's template being out of reach
   *  from inside the outlet.
   *
   *  Tracking the last value handled rather than testing for zero is what
   *  makes this correct in both orderings: the effect's own first run is a
   *  no-op when nothing has asked yet, and an ask that lands *before* that
   *  first run is still served, because the count it reads differs from the
   *  count it has acted on. */
  private lastHandledAsk = 0;
  private readonly openOnRequest = effect(() => {
    const asks = this.requests.asks();
    if (asks === this.lastHandledAsk) return;
    this.lastHandledAsk = asks;
    this.show();
  });

  protected readonly open = signal(false);

  /** The visible part of the screen while the overlay is open: on a phone the
   *  sheet sits on its bottom edge, so the keyboard (and Safari's bottom bar)
   *  can't cover the Save button. Read only by the phone styles. */
  protected readonly viewport = signal<{ bottomInset: number; height: number } | null>(null);
  private readonly trackViewport = effect((onCleanup) => {
    if (!this.open()) return;
    const vv = window.visualViewport;
    if (!vv) return;
    const measure = () => this.viewport.set(visibleArea(window.innerHeight, vv));
    measure();
    vv.addEventListener('resize', measure);
    // iOS scrolls the visual viewport to the focused field once the keyboard
    // is up: no resize, but the visible part moves.
    vv.addEventListener('scroll', measure);
    onCleanup(() => {
      vv.removeEventListener('resize', measure);
      vv.removeEventListener('scroll', measure);
      this.viewport.set(null);
    });
  });

  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly moreOpen = signal(false);
  protected readonly priorities = PRIORITIES;

  // ---- Form state ----
  protected title = '';
  /** Signal mirror of `title` (fed by ngModelChange) so the duplicate
   *  guard recomputes per keystroke. */
  protected readonly titleS = signal('');

  /** Up to 3 open tasks whose titles share words with the typed one.
   *  Word-overlap, not substring: "rent payment june" should hit
   *  "Rent payment" without demanding an exact prefix. */
  protected readonly similar = computed<{ id: string; title: string; status: string }[]>(() => {
    const typed = this.titleS().trim().toLowerCase();
    if (typed.length < 4) return [];
    const tokens = typed.split(/\s+/).filter((w) => w.length >= 4);
    if (tokens.length === 0) return [];
    const scored: { id: string; title: string; status: string; score: number }[] = [];
    for (const t of this.tasks.tasks()) {
      if (t.status === 'closed' || t.status === 'archived') continue;
      const hay = t.title.toLowerCase();
      let score = 0;
      for (const w of tokens) if (hay.includes(w)) score++;
      if (score > 0) scored.push({ id: t.id, title: t.title, status: t.status, score });
    }
    return scored
      .sort((a, b) => b.score - a.score)
      .slice(0, 3)
      .map(({ id, title, status }) => ({ id, title, status }));
  });

  protected async openExisting(id: string): Promise<void> {
    if (!await this.close()) return;
    this.router.navigate(['/work', 'board'], { queryParams: { open: id } });
  }

  protected priority: Priority = 'medium';
  protected linkedProjectId = '';
  /** Documentation refs a prefill brought (a review finding); sent on create. */
  private wikiLinks: string[] = [];
  /** What the task is about, beyond its title. */
  protected description = '';
  /** Who signs the work off. Empty leaves it to the server's own rule
   *  (tasks.DefaultReviewer): the author when a doer is on their team,
   *  else the doer's team lead, else nobody — and then whoever does it closes it. */
  protected reviewer: { email: string; name: string }[] = [];

  /** Process placement and steps travel with the editable template fields. */
  protected readonly templateId = signal('');
  private templateFields: TemplateTaskFields | null = null;
  protected readonly reads = new CreationReads();
  private readonly discard = confirmDiscard();
  private initial = '';
  private confirming = false;

  protected pickTemplate(id: string): void {
    const t = id ? this.templates.list().find((x) => x.id === id) : undefined;
    this.templateId.set(t ? id : '');
    const previous = this.templateFields;
    this.templateFields = t ? taskFieldsFromTemplate(t) : null;
    if (!this.description || this.description === previous?.description) {
      this.description = this.templateFields?.description ?? '';
    }
    if (!this.templateFields) return;
    if (!this.title.trim() || this.title === previous?.title) this.title = this.templateFields.title;
    this.titleS.set(this.title);
    if (this.priority === 'medium' || this.priority === previous?.priority) this.priority = this.templateFields.priority;
  }
  protected responsible: { email: string; name: string }[] = [];
  protected participants: { email: string; name: string }[] = [];
  /** Signal mirror of `responsible` so `delegating` recomputes when the
   *  picker changes it. The array itself stays a plain field because the
   *  template mutates it through ngModel-free helpers. */
  private readonly responsibleS = signal<{ email: string; name: string }[]>([]);
  protected readonly responsibleList = this.responsibleS.asReadonly();
  protected readonly responsibleCount = computed(() => this.responsibleS().length);

  // ---- Split: a part each ----
  /** On: the task becomes the whole job, held by me as coordinator, and each
   *  doer gets a part (a subtask) of their own. */
  protected readonly split = signal(false);
  private readonly partTitles = signal<Record<string, string>>({});
  private readonly partDues = signal<Record<string, string>>({});
  protected partTitle(email: string): string { return this.partTitles()[email] ?? ''; }
  protected setPartTitle(email: string, v: string): void { this.partTitles.update((m) => ({ ...m, [email]: v })); }
  protected partDue(email: string): string {
    const v = this.partDues()[email];
    if (v !== undefined) return v;
    const d = this.resolveDeadline();
    return d ? isoDay(new Date(d)) : '';
  }
  protected setPartDue(email: string, v: string): void { this.partDues.update((m) => ({ ...m, [email]: v })); }
  private partDrafts(deadline: string): PartDraft[] {
    const at = new Date(deadline);
    return this.responsibleS().map((p) => {
      const day = this.partDue(p.email);
      let due = deadline;
      if (day) {
        const [y, m, d] = day.split('-').map(Number);
        due = new Date(y, m - 1, d, at.getHours(), at.getMinutes()).toISOString();
      }
      return { email: p.email, name: p.name, title: this.partTitle(p.email), deadline: due };
    });
  }

  /** Commitment fields. Empty on a task you are writing for yourself —
   *  you already hold the answers — and prompted the moment the work is
   *  for someone else. */
  protected why = '';
  protected successCriteria = '';
  /**
   * True when this task is for anyone other than the person creating it.
   *
   * The trigger is the assignee, not the caller's role. A chief jotting down
   * their own task needs no hand-off notes, and an employee handing work to a
   * peer does — which is a thing the server permits, so gating this on
   * "is a chief" would have asked the wrong question.
   */
  protected readonly delegating = computed(() =>
    isDelegating(this.meEmail(), this.responsibleS()));

  /** Deadline preset key. `custom` reveals a free-text input parsed
   *  by parseNaturalDate — accepts UK / RU / EN expressions like
   *  "tomorrow 15:00", "fri", "in 3 days", "15.06". See the parser
   *  spec for the full grammar. */
  protected readonly deadlineKey = signal<'today' | 'tomorrow' | 'eow' | 'custom'>('tomorrow');
  protected readonly customDeadline = signal('');

  /** Live preview / error for the natural-language input. Recomputes
   *  on every keystroke; rendered as a green "→ Fri, 19 Jun, 18:00"
   *  or a red "unrecognized / past" hint under the input. */
  protected readonly customParsed = computed<ParseResult | null>(() => {
    const text = this.customDeadline();
    if (!text.trim()) return null;
    return parseNaturalDate(text, new Date());
  });

  /** `min` of the native deadline picker — refreshed when the custom
   *  row opens, so a long-lived modal doesn't keep yesterday's floor. */
  protected readonly minDeadline = signal(localDateTime(new Date()));

  /** What the native picker opens on: the currently parsed deadline,
   *  empty while the text doesn't resolve to a date. */
  protected readonly customPickerValue = computed(() => {
    const p = this.customParsed();
    return p && p.ok ? localDateTime(p.date) : '';
  });

  /** Opens the calendar of a "Date..." chip: the native date input next to
   *  the pressed button. Where showPicker is missing the row below (deadline)
   *  still takes a typed date. */
  protected openChipCalendar(ev: Event): void {
    const el = (ev.currentTarget as HTMLElement).parentElement?.querySelector('input') as
      (HTMLInputElement & { showPicker?: () => void }) | null;
    try { el?.showPicker?.(); } catch { /* not supported / not allowed */ }
  }

  /** Today, as the floor of the chip calendars. */
  protected minDay(): string { return isoDay(new Date()); }

  /** The custom deadline as a date, once the text resolves to one. */
  protected readonly customParsedDate = computed<Date | null>(() => {
    const p = this.customParsed();
    return p && p.ok ? p.date : null;
  });
  protected readonly customDay = computed(() => { const d = this.customParsedDate(); return d ? isoDay(d) : ''; });

  /** A day picked on the deadline chip: keeps the time already set, else
   *  18:00, and goes into the text field the parser reads. */
  protected pickDeadlineDay(ev: Event): void {
    const v = (ev.target as HTMLInputElement).value;
    if (!v) return;
    const [y, m, d] = v.split('-').map(Number);
    const at = this.customParsedDate();
    const p2 = (n: number) => String(n).padStart(2, '0');
    this.customDeadline.set(`${p2(d)}.${p2(m)}.${y} ${p2(at ? at.getHours() : 18)}:${p2(at ? at.getMinutes() : 0)}`);
  }

  /** Chrome only opens the calendar from the indicator glyph, which is
   *  invisible here — ask for it explicitly. Older engines without
   *  showPicker keep the field typable. */
  protected openDeadlinePicker(ev: Event): void {
    const el = ev.target as HTMLInputElement & { showPicker?: () => void };
    try { el.showPicker?.(); } catch { /* not supported / not allowed */ }
  }

  /** Picked value goes back into the text field in the parser's own
   *  DD.MM.YYYY HH:mm shape, so the input stays the single source of
   *  truth and the preview line is computed the one way. */
  protected pickCustomDeadline(ev: Event): void {
    const v = (ev.target as HTMLInputElement).value;
    if (!v) return;
    const d = new Date(v);
    if (Number.isNaN(d.getTime())) return;
    const p2 = (n: number) => String(n).padStart(2, '0');
    this.customDeadline.set(
      `${p2(d.getDate())}.${p2(d.getMonth() + 1)}.${d.getFullYear()} ${p2(d.getHours())}:${p2(d.getMinutes())}`,
    );
  }

  /** Start-date pick: none (default), a preset day, or a calendar date. */
  protected readonly startKeys = ['today', 'tomorrow', 'monday'] as const;
  protected readonly startKey = signal<'none' | 'today' | 'tomorrow' | 'monday' | 'date'>('none');
  protected readonly startDateValue = signal('');
  protected pickStartDate(ev: Event): void {
    const v = (ev.target as HTMLInputElement).value;
    this.startDateValue.set(v);
    this.startKey.set(v ? 'date' : 'none');
  }
  protected readonly startDay = computed<Date | null>(() => {
    const [y, m, d] = this.startDateValue().split('-').map(Number);
    return y ? new Date(y, m - 1, d) : null;
  });
  /** 09:00 of the picked day, or undefined. */
  private resolveStart(): string | undefined {
    const k = this.startKey();
    if (k === 'none') return undefined;
    if (k === 'date') {
      const [y, m, d] = this.startDateValue().split('-').map(Number);
      return y ? new Date(y, m - 1, d, 9, 0, 0, 0).toISOString() : undefined; // "Date..." with no day picked = none
    }
    return startOn(k, new Date()).toISOString();
  }

  protected readonly deadlinePresets = [
    { key: 'today' as const },
    { key: 'tomorrow' as const },
    { key: 'eow' as const },
    { key: 'custom' as const },
  ];

  protected readonly meEmail = computed(() => this.session.user()?.email ?? '');

  // ---- Global open shortcut: 'C' when nothing is focused ----
  onGlobalKey(e: KeyboardEvent): void {
    if (e.key !== 'c' && e.key !== 'C') return;
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    if (this.open()) return;
    // A dialog that is up owns the keyboard — 'C' must not open a second
    // one underneath (or on top of) it.
    if (dialogOpen()) return;
    if (isTypingTarget(e.target)) return;
    e.preventDefault();
    this.show();
  }

  protected readonly helpOpen = signal(false);

  /** Leaving the page closes the overlay — e.g. the guide's "full guide"
   *  link, which would otherwise open the wiki underneath it. */
  private readonly closeOnNav = this.router.events
    .pipe(filter((e) => e instanceof NavigationStart), takeUntilDestroyed())
    .subscribe((event) => {
      if (!this.open()) return;
      if (event.url.split('?')[0] === '/login') this.open.set(false);
      else void this.close();
    });

  /** Esc closes the overlay — unless the help opened from it is on top;
   *  that modal takes the key and closes itself. */
  protected onEscape(e: Event): void {
    if ((e.target as Element | null)?.closest?.('.ds-modal__scrim')) return;
    this.close();
    e.stopPropagation();
  }

  /** Public entry — called by global shortcut, the command palette's
   *  "New task" action, and any floating "+" trigger. */
  show(): void {
    if (this.busy() || this.open()) return;
    this.resetForm();
    const prefill = this.requests.takePrefill();
    if (prefill) {
      this.title = prefill.title ?? '';
      this.titleS.set(this.title);
      this.linkedProjectId = prefill.linkedProjectId ?? '';
      this.wikiLinks = prefill.wikiLinks?.slice() ?? [];
    }
    this.initial = this.snapshot();
    this.open.set(true);
    if (!this.tasks.tasks().length && !this.tasks.loading()) this.reads.load('tasks', () => this.tasks.load());
    this.reads.load('people', () => this.people.ensureLoaded());
    if (!this.templates.list().length) this.reads.load('templates', () => this.templates.load());
    if (!this.projects.projects().length) this.reads.load('projects', () => this.projects.load());
    setTimeout(() => {
      const field = this.titleInput()?.nativeElement;
      if (field) focusQuietly(field);
    });
  }

  private snapshot(): string {
    return JSON.stringify([this.title, this.description, this.priority, this.templateId(), this.linkedProjectId,
      this.why, this.successCriteria, this.responsible, this.participants, this.reviewer, this.deadlineKey(),
      this.customDeadline(), this.startKey(), this.startDateValue(), this.split(), this.partTitles(), this.partDues()]);
  }

  protected beforeUnload(event: BeforeUnloadEvent): void {
    if (this.open() && (this.busy() || this.snapshot() !== this.initial)) event.preventDefault();
  }

  protected async close(): Promise<boolean> {
    if (this.busy() || this.confirming) return false;
    if (this.snapshot() !== this.initial) {
      this.confirming = true;
      const leave = await this.discard();
      this.confirming = false;
      if (!leave) return false;
    }
    this.open.set(false);
    this.error.set(null);
    return true;
  }

  private resetForm(): void {
    const me = this.session.user();
    this.title = '';
    this.titleS.set('');
    this.priority = 'medium';
    this.linkedProjectId = '';
    this.wikiLinks = [];
    this.description = '';
    this.reviewer = [];
    this.participants = [];
    this.templateId.set('');
    this.templateFields = null;
    this.setResponsible(me ? [{ email: me.email, name: me.name || me.email }] : []);
    this.why = '';
    this.successCriteria = '';
    this.deadlineKey.set('tomorrow');
    this.customDeadline.set('');
    this.startKey.set('none');
    this.startDateValue.set('');
    this.split.set(false);
    this.partTitles.set({});
    this.partDues.set({});
    this.moreOpen.set(false);
    this.error.set(null);
  }

  protected pickDeadline(k: 'today' | 'tomorrow' | 'eow' | 'custom'): void {
    this.deadlineKey.set(k);
    if (k !== 'custom') this.customDeadline.set('');
    else this.minDeadline.set(localDateTime(new Date()));
  }

  /** Computes the deadline ISO string from the current preset. Returns
   *  null when `custom` is selected without a successful parse —
   *  validation surfaces the specific reason on submit. */
  private resolveDeadline(): string | null {
    const k = this.deadlineKey();
    if (k === 'custom') {
      const r = this.customParsed();
      return r && r.ok ? r.date.toISOString() : null;
    }
    const d = new Date();
    d.setSeconds(0, 0);
    if (k === 'today') {
      d.setHours(18, 0, 0, 0); // 18:00 — "end of working day"
    } else if (k === 'tomorrow') {
      d.setDate(d.getDate() + 1);
      d.setHours(18, 0, 0, 0);
    } else {
      // End of week — Friday 18:00; if it's already past Friday EOW,
      // roll to next Friday.
      const day = d.getDay(); // 0=Sun … 5=Fri 6=Sat
      const delta = day <= 5 ? 5 - day : 5 + (7 - day);
      d.setDate(d.getDate() + delta);
      d.setHours(18, 0, 0, 0);
    }
    return d.toISOString();
  }

  // ---- Responsible picker ----
  /** Single write path for the assignee list, so the signal mirror that
   *  drives `delegating` can never drift from the array the template reads. */
  protected setResponsible(list: { email: string; name: string }[]): void {
    this.responsible = list;
    this.responsibleS.set(list);
  }

  // ---- Actions ----
  protected async openFullForm(): Promise<void> {
    if (this.busy()) return;
    if (this.router.url.split(/[?#]/)[0] === '/tasks/new') {
      this.error.set(this.translate.instant('createTask.alreadyOpen'));
      return;
    }
    if (this.split() && this.responsible.length >= 2) {
      this.error.set(this.translate.instant('createTask.splitHere'));
      return;
    }
    const deadline = this.resolveDeadline();
    if (!deadline && this.customDeadline().trim()) {
      this.error.set(this.translate.instant('quickCreate.errors.noDeadline'));
      return;
    }
    const start = this.resolveStart();
    const taskDraft: CreationDraft = {
      title: this.title, why: this.why, successCriteria: this.successCriteria, description: this.description,
      priority: this.priority, linkedProjectId: this.linkedProjectId, wikiLinks: [...this.wikiLinks],
      responsible: [...this.responsible], participants: [...this.participants], reviewer: [...this.reviewer],
      deadline: deadline ? localDateTime(new Date(deadline)) : '', startDate: start ? localDateTime(new Date(start)) : '',
      templateId: this.templateId(), processName: this.templateFields?.processName ?? '',
      processMacro: this.templateFields?.processMacro ?? '', steps: this.templateFields?.steps.slice() ?? [],
    };
    this.open.set(false);
    const opened = await this.router.navigate(['/tasks/new'], { info: { taskDraft } }).catch(() => false);
    if (!opened) {
      this.open.set(true);
      this.error.set(this.translate.instant('createTask.transferFailed'));
    }
  }

  /** The template fields this overlay has no input for. Empty when no
   *  template is picked, so a plain quick-create sends what it always did. */
  private templateExtras() {
    const f = this.templateFields;
    if (!f) return {};
    return {
      processName: f.processName || undefined,
      processMacro: f.processMacro || undefined,
      steps: f.steps.length > 0 ? f.steps : undefined,
    };
  }

  /** Create sends the task to the people named on it at once: to acceptance
   *  when someone else does it, else straight to awaiting_start (the server
   *  refuses acceptance with nobody to accept). Draft leaves it the author's. */
  protected submit(release = true): void {
    const title = this.title.trim();
    if (!title || this.busy()) return;
    if (this.responsible.length === 0) {
      this.error.set(this.translate.instant('quickCreate.errors.noResponsible'));
      return;
    }
    const deadline = this.resolveDeadline();
    if (!deadline) {
      this.error.set(this.translate.instant('quickCreate.errors.noDeadline'));
      return;
    }
    const startDate = this.resolveStart();
    if (startDate && Date.parse(startDate) >= Date.parse(deadline)) {
      this.error.set(this.translate.instant('startPick.afterDeadline'));
      return;
    }
    if (this.split() && this.responsibleS().length >= 2) {
      this.submitSplit(title, deadline, startDate, release);
      return;
    }
    this.busy.set(true);
    this.error.set(null);
    this.tasks.create({
      title,
      startDate,
      // Empty unless the delegation block was shown and filled. The relaxed
      // server invariant accepts blanks, and the unpack flow demands them
      // before the task is marked actionable — so this is a head start on
      // that conversation, not a second gate.
      why: this.why.trim(),
      successCriteria: this.successCriteria.trim(),
      description: this.description.trim() || undefined,
      deadline,
      responsible: this.responsible.slice(),
      participants: this.participants.length > 0 ? this.participants.slice() : undefined,
      // Sent only when a reviewer was named. Left empty the server applies
      // tasks.DefaultReviewer, which is the same answer the old "I review it"
      // box gave a chief and the same it gave everyone else.
      ...(this.reviewer.length > 0 ? { reviewer: this.reviewer[0] } : {}),
      priority: this.priority,
      linkedProjectId: this.linkedProjectId || undefined,
      ...(this.wikiLinks.length > 0 ? { wikiLinks: this.wikiLinks.slice() } : {}),
      ...this.templateExtras(),
    }).pipe(
      tap((created) => this.requests.markCreated(created)),
      concatMap((created) => release ? this.release(created) : of(created)),
    ).subscribe({
      next: (result) => {
        this.busy.set(false);
        this.open.set(false);
        if (!release || result.status !== 'draft') {
          this.toasts.success(this.translate.instant(release ? 'quickCreate.created' : 'quickCreate.createdDraft'));
        }
      },
      error: (e) => {
        this.busy.set(false);
        this.error.set(e?.error?.code === 'assign_forbidden'
          ? this.translate.instant('errors.assignTaskForbidden')
          : accessErrorText(this.translate, e) ?? this.translate.instant('quickCreate.errors.createFailed'));
      },
    });
  }

  /** Moves a just-created draft out to its people. A refused release leaves
   *  the task a draft — it exists, so the dialog still closes, with a warning. */
  private release(t: Task) {
    const to: TaskStatus = this.perms.needsAcceptance(t) ? 'awaiting_acceptance' : 'awaiting_start';
    return this.tasks.move(t.id, to, undefined, undefined, { ownFailure: true }).pipe(catchError(() => {
      this.toasts.warning(this.translate.instant('quickCreate.releaseFailed', { title: t.title }));
      return of(t);
    }));
  }

  /** The whole job held by me as coordinator, then one part per doer. Parts
   *  are created one by one after the job; a part that fails says whose. */
  private submitSplit(title: string, deadline: string, startDate: string | undefined, release: boolean): void {
    const drafts = this.partDrafts(deadline);
    const priority = this.priority;
    const problem = splitProblem(drafts, deadline);
    if (problem) {
      this.error.set(this.translate.instant('taskParts.problem.' + problem));
      return;
    }
    const me = this.session.user();
    if (!me) return;
    this.busy.set(true);
    this.error.set(null);
    this.tasks.create({
      title, startDate, why: this.why.trim(), successCriteria: this.successCriteria.trim(),
      description: this.description.trim() || undefined, deadline,
      responsible: [{ email: me.email, name: me.name || me.email }],
      reviewer: this.reviewer[0],
      // Whoever does a part follows the whole job: they see it, and its
      // comments, even from another department.
      participants: watchersWith(this.participants, drafts.filter((d) => d.email.toLowerCase() !== me.email.toLowerCase())),
      priority: this.priority,
      linkedProjectId: this.linkedProjectId || undefined,
      ...(this.wikiLinks.length > 0 ? { wikiLinks: this.wikiLinks.slice() } : {}),
      ...this.templateExtras(),
    }).pipe(
      tap((parent) => this.requests.markCreated(parent)),
      concatMap((parent) => release ? this.release(parent) : of(parent)),
      concatMap((parent) => from(drafts).pipe(
        concatMap((d) => this.tasks.create({
          title: d.title.trim(), why: '', successCriteria: '', deadline: d.deadline, parentId: parent.id,
          responsible: [{ email: d.email, name: d.name }], priority,
        }).pipe(concatMap((part) => release && parent.status !== 'draft' ? this.release(part) : of(part)), catchError(() => {
          this.toasts.danger(this.translate.instant('taskParts.partFailed', { name: d.name || d.email }));
          return of(null);
        }))),
        toArray(),
      )),
    ).subscribe({
      next: (made) => {
        this.busy.set(false);
        this.open.set(false);
        const created = made.filter((part) => part !== null);
        const sent = created.filter((part) => part.status !== 'draft').length;
        if (created.length !== drafts.length || (release && sent !== drafts.length)) {
          this.toasts.warning(this.translate.instant('createTask.partial', {
            total: drafts.length, created: created.length, sent,
          }));
        } else {
          this.toasts.success(this.translate.instant(release ? 'taskParts.created' : 'createTask.partsDraft', { count: created.length }));
        }
      },
      error: (e) => {
        this.busy.set(false);
        this.error.set(accessErrorText(this.translate, e) ?? this.translate.instant('quickCreate.errors.createFailed'));
      },
    });
  }
}

/** True when the keydown originated in a typing surface — text input,
 *  textarea, select, or anything contentEditable. Lets us safely
 *  hijack `C` globally without stealing it from the comment box. */
function isTypingTarget(t: EventTarget | null): boolean {
  if (!(t instanceof HTMLElement)) return false;
  const tag = t.tagName;
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true;
  return t.isContentEditable;
}

function isoDay(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

/** Local "YYYY-MM-DDTHH:mm" — what a datetime-local input reads and writes. */
function localDateTime(d: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${isoDay(d)}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

/** The watchers picked, plus each part's doer not already among them. */
function watchersWith(picked: { email: string; name: string }[], doers: { email: string; name: string }[]) {
  const out = picked.slice();
  for (const d of doers) {
    if (!out.some((p) => p.email.toLowerCase() === d.email.toLowerCase())) out.push({ email: d.email, name: d.name || d.email });
  }
  return out.length > 0 ? out : undefined;
}
