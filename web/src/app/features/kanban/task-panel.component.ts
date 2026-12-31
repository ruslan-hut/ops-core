import { finalize } from 'rxjs';
import { accessErrorText } from '../../core/access-errors';
import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, HostListener,
  Injector, afterNextRender, computed, effect, inject, input, output, signal, untracked, viewChild
} from '@angular/core';
import { NgTemplateOutlet, formatDate } from '@angular/common';
import { Router, RouterLink } from '@angular/router';
import { FormsModule } from '@angular/forms';
import { mentionAudience as audienceOf } from '../work/task-mentions';
import { CdkTrapFocus } from '@angular/cdk/a11y';
import { CdkDragDrop, DragDropModule, moveItemInArray } from '@angular/cdk/drag-drop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TasksStore } from '../../state/tasks.store';
import { ApiService } from '../../core/api.service';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslationService } from '../../core/i18n/translation.service';
import { TaskMovesService } from '../work/task-moves.service';
import { SessionStore } from '../../state/session.store';
import { UsersStore } from '../../state/users.store';
import { PermissionService } from '../../core/permissions.service';
import { PlaybooksStore } from '../../state/playbooks.store';
import { ProjectsStore } from '../../state/projects.store';
import { StagesStore, StageAction } from '../../state/stages.store';
import { OrgStore } from '../../state/org.store';
import { WikiStore } from '../../state/wiki.store';
import { DocumentsStore } from '../../state/documents.store';
import { PeopleStore } from '../../state/people.store';
import { AiStore } from '../../state/ai.store';
import { AiAssistComponent, DsAiModelOption } from '../../../ui/primitives/ai-assist.component';
import { WikiLinkOption, WikiLinkView, resolveWikiLink, wikiLinkOptions } from '../../shared/wiki-links';
import {
  MAX_TIME_ENTRY_MINUTES, PRIORITIES, SYSTEM_INITIATOR,
  AccessChoice, Person, Task, TaskStatus, TaskSummary, TimeEntry, TimeTimer, Visibility,
  AcceptanceEvent, RETURN_REASONS, ReturnReason, lastReturn, pendingAcceptors,
  roundEdited, acceptedInRound, returnsToPrep, toSummary,
} from '../../shared/models';
import { returnToPrepPrompt } from '../../shared/return-to-prep';
import { AccessOption, projectLimitOf, taskAccessOptions, taskAccessValue, taskAudience } from '../../shared/access';
import { taskColor } from '../../shared/task-color';
import { WhoSeesComponent } from '../../shared/who-sees.component';
import { AccessBlockComponent } from '../../../ui/primitives/access-block.component';
import { formatElapsed, formatMinutes } from '../../shared/duration';
import { entryFlag, flagIcon, justLoggedEntry } from '../../shared/time-entry';
import { TimelineDay, TimelineItem, buildTimeline, groupByDay, partRows, quoteText, timelineCounts } from './task-timeline';
let nextPanelId = 0;
const partRowsCount = (parts: Task[]) => partRows(parts).length;
import { DeadlinePickComponent } from '../work/deadline-pick.component';
import { SnoozePickComponent } from './snooze-pick.component';
import { DeadlineLogComponent } from '../work/deadline-log.component';
import { type ReturnDraft, ReturnDraftsService } from '../work/return-drafts.service';
import { mayOfferReviewer } from './reviewer-suggestion';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { TooltipDirective } from '../../../ui/primitives/tooltip.directive';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { ColorPickerComponent } from '../../../ui/primitives/color-picker.component';
import { markClass } from '../../../ui/colors';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { AppConfigService } from '../../core/app-config.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { TaskPartsComponent } from './task-parts.component';
import { movedMeanwhileTo, openPartsRefused } from '../../shared/task-parts';
import { MENU_STATUSES, RouteBlock } from '../../shared/status-route';
import { FileDropComponent, DsFileMeta } from '../../../ui/primitives/file-drop.component';
import { FileSrcDirective } from '../../../ui/primitives/file-src.directive';
import { DsViewerImage, ImageViewerComponent } from '../../../ui/primitives/image-viewer.component';
import { FileViewerComponent } from '../../../ui/primitives/file-viewer.component';
import { FILE_ACCEPT, fileIcon, opensInViewer } from '../../../ui/file-view';
import { StoredFileService, isPreviewableImage, namePastedFile } from '../../../ui/stored-file';
import { PaneNavComponent } from '../../../ui/primitives/pane-nav.component';
import { SkeletonComponent } from '../../../ui/primitives/skeleton.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { HelpComponent } from '../../../ui/help/help.component';
import { FieldHelpDirective } from '../../../ui/primitives/field-help.directive';
import { HelpTipComponent } from '../../../ui/primitives/help-tip.component';
import { DsPastedFiles, RichTextareaComponent } from '../../../ui/primitives/rich-textarea.component';
import { PersonPickerComponent, DsPerson } from '../../../ui/primitives/person-picker.component';
import { SelectComponent, DsSelectOption } from '../../../ui/primitives/select.component';
import { dialogOpen } from '../../../ui/overlay';
import {
  linkRefsHtml, shortTaskRef, splitLinks, taskRefLinkTarget, taskRefPath,
} from '../../shared/task-ref';
import { fileRefPath, fileRefTarget } from '../../shared/file-ref';
import { taskExportFilename, taskMarkdown } from '../../shared/task-export';
import { copyText } from '../../shared/clipboard';
import { deadlineOnDoer, overdueForDoer } from '../../shared/task-overdue';

type TabKey = 'overview' | 'details' | 'activity' | 'unpack';

/** One row of the header's status menu: a move to `to`, or a stage verb
 *  that opens a tab (unpack, check in). `labelKey` is the stage's verb;
 *  a plain move shows only the target status. */
interface StatusItem {
  key: string;
  to?: TaskStatus;
  /** The statuses passed on the way to `to`, when it is more than one move. */
  via?: TaskStatus[];
  /** Why `to` can't be picked; the row shows, disabled, with this reason. */
  block?: RouteBlock;
  tab?: TabKey;
  composer?: StageAction['composer'];
  labelKey?: string;
  icon?: string;
}
/** Who sees a task, as one choice: closed, or a visibility level. */

/** A form the task is copied in — see copyAs. */
type CopyKind = 'link' | 'ref' | 'refTitle';

/** A Details section with an "Add" action that opens a picker. */
type DetailsSection = 'wiki' | 'project' | 'dep' | 'participants' | 'kudos';

@Component({
  selector: 'op-task-panel',
  standalone: true,
  imports: [CdkTrapFocus, TaskPartsComponent,
    AccessBlockComponent,
    DeadlinePickComponent,
    SnoozePickComponent,
    DeadlineLogComponent,
    WhoSeesComponent,
    LiveDatePipe, NgTemplateOutlet, RouterLink, FormsModule, DragDropModule, TranslateModule,
    ButtonComponent, TooltipDirective, ChipComponent, IconComponent, FileDropComponent, SkeletonComponent,
    SegComponent, HelpComponent, FieldHelpDirective, HelpTipComponent, AiAssistComponent, RichTextareaComponent,
    PaneNavComponent, PersonPickerComponent, SelectComponent, FileSrcDirective, ImageViewerComponent, FileViewerComponent,
    ColorPickerComponent
  ],
  template: `
    <!-- The properties card (deadline, owner, assignees, reviewer) and the
         Details content. Each renders in one place at a time: in Overview and
         the Details tab on a narrow panel, in the side column of the wide one. -->
    <ng-template #propsTpl let-t>
                <!-- Who and when, one line each: icon and label, then the value;
                     a sunken card so it reads as the task's properties. -->
                <div class="tp__props">
                  <div class="tp__editable" [class.tp__prop--empty]="!t.deadline" [dsFieldHelp]="'fieldHelp.taskPanel.deadline' | translate">
                    <div class="ds-caption tp__caption-row">
                      <ds-icon name="event" [size]="14" />{{ 'task.fields.deadlineCurrent' | translate }}<ds-help-tip />
                    </div>
                    <div class="tp__prop-value">
                      <!-- The one way to move the deadline here: two clicks
                           for whoever may set it, the same picker as a
                           request for an assignee who may only ask. -->
                      <op-deadline-pick [task]="t" format="d MMM yyyy, HH:mm" />
                    </div>
                  </div>
                  <!-- The first commitment beside the one in force, always:
                       unchanged, or how many times it moved. -->
                  <op-deadline-log [task]="t" />
                  <div class="tp__editable" [class.tp__prop--empty]="!t.startDate" [dsFieldHelp]="'fieldHelp.taskPanel.startDate' | translate">
                    <div class="ds-caption tp__caption-row">
                      <ds-icon name="event_upcoming" [size]="14" />{{ 'task.fields.startDate' | translate }}<ds-help-tip />
                      @if (canEdit(t)) {
                        <button type="button" class="tp__caption-btn"
                                [class.tp__caption-btn--active]="editingStartDate()"
                                (click)="editingStartDate() ? cancelStartDate() : startEditStartDate(t)"
                                [attr.aria-pressed]="editingStartDate()"
                                [attr.aria-label]="(editingStartDate() ? 'common.close' : 'common.edit') | translate"
                                [dsTooltip]="(editingStartDate() ? 'common.close' : 'common.edit') | translate">
                          <ds-icon [name]="editingStartDate() ? 'close' : 'edit'" [size]="14" />
                        </button>
                      }
                    </div>
                    @if (editingStartDate()) {
                      <div class="tp__dl-edit">
                        <input type="datetime-local" class="tp__input"
                               [(ngModel)]="startDateDraft"
                               (keyup.enter)="commitStartDate(t)"
                               (keydown.escape)="cancelStartDate(); $event.stopPropagation()"
                               autofocus />
                        <ds-button variant="primary" size="sm" [disabled]="busy()" (click)="commitStartDate(t)">
                          {{ 'common.save' | translate }}
                        </ds-button>
                        @if (t.startDate && canClearStartDate(t)) {
                          <ds-button variant="ghost" size="sm" [disabled]="busy()" (click)="clearStartDate(t)">
                            {{ 'common.clear' | translate }}
                          </ds-button>
                        }
                        <ds-button variant="ghost" size="sm" (click)="cancelStartDate()">
                          {{ 'common.cancel' | translate }}
                        </ds-button>
                      </div>
                    } @else {
                      <div class="tp__prop-value">
                        <span class="tp__field-value"
                              [class.tp__field-value--editable]="canEdit(t)"
                              (click)="canEdit(t) && startEditStartDate(t)">
                          @if (t.startDate) { {{ t.startDate | date:'d MMM yyyy, HH:mm' }} } @else { — }
                        </span>
                      </div>
                    }
                  </div>
                  <!-- Deferred until a date, with what to come back and do.
                       Deliberately not marked tp__prop--empty: deferring is a
                       move the task is opened for, like the clock bar or
                       ticking a step, so it stays reachable in view mode
                       rather than hiding until somebody presses Edit. The
                       control itself renders nothing for a reader who may not
                       defer and a task that isn't deferred. -->
                  <div class="tp__editable"
                       [dsFieldHelp]="'fieldHelp.taskPanel.snooze' | translate">
                    <div class="ds-caption tp__caption-row">
                      <ds-icon name="snooze" [size]="14" />{{ 'snooze.field' | translate }}<ds-help-tip />
                    </div>
                    <div class="tp__prop-value">
                      <op-snooze-pick [task]="t" />
                    </div>
                    @if (t.snoozeReason) {
                      <!-- Somebody's own words, so plain prose: the caption
                           style upper-cases, which is for labels. -->
                      <p class="tp__dim tp__snooze-note">{{ t.snoozeReason }}</p>
                    }
                  </div>
                  <div class="tp__editable" [class.tp__prop--empty]="!t.unitId" [dsFieldHelp]="'fieldHelp.taskPanel.owner' | translate">
                    <div class="ds-caption tp__caption-row">
                      <ds-icon name="apartment" [size]="14" />{{ 'taskPanel.labels.owner' | translate }}<ds-help-tip />
                      @if (canChangeUnit(t)) {
                        <button type="button" class="tp__caption-btn"
                                [class.tp__caption-btn--active]="editingUnit(t)"
                                (click)="toggleUnitEdit(t)"
                                [attr.aria-pressed]="editingUnit(t)"
                                [attr.aria-label]="(editingUnit(t) ? 'common.close' : 'common.edit') | translate"
                                [dsTooltip]="(editingUnit(t) ? 'common.close' : 'common.edit') | translate">
                          <ds-icon [name]="editingUnit(t) ? 'close' : 'edit'" [size]="14" />
                        </button>
                      }
                    </div>
                    @if (editingUnit(t)) {
                      <!-- A chief files the task under any department; that
                           unit's chief then runs it (tasks.CanRouteTo). -->
                      <ds-select [options]="unitOptions()"
                                 [ngModel]="t.unitId ?? ''"
                                 [disabled]="unitBusy()"
                                 [ariaLabel]="'taskPanel.labels.owner' | translate"
                                 [placeholder]="'taskPanel.unit.placeholder' | translate"
                                 (ngModelChange)="saveUnit(t, $event)" />
                    } @else {
                      <div class="tp__field-value">
                        {{ unitName(t.unitId) }}
                        @if (t.ownerEmail) { <span class="tp__dim"> · {{ t.ownerEmail }}</span> }
                      </div>
                    }
                  </div>

                <div class="tp__editable" [class.tp__prop--empty]="!t.responsible.length" [dsFieldHelp]="'fieldHelp.taskPanel.responsible' | translate">
                  <div class="ds-caption tp__caption-row">
                    <ds-icon name="person" [size]="14" />{{ 'taskPanel.labels.responsible' | translate }}<ds-help-tip />
                    @if (canReassign(t)) {
                      <button type="button" class="tp__caption-btn"
                              [class.tp__caption-btn--active]="editingResponsible(t)"
                              (click)="toggleResponsibleEdit(t)"
                              [attr.aria-pressed]="editingResponsible(t)"
                              [attr.aria-label]="(editingResponsible(t) ? 'common.close' : 'common.edit') | translate"
                              [dsTooltip]="(editingResponsible(t) ? 'common.close' : 'common.edit') | translate">
                        <ds-icon [name]="editingResponsible(t) ? 'close' : 'edit'" [size]="14" />
                      </button>
                    } @else if (responsibleLocked(t)) {
                      <span class="tp__caption-btn" [dsTooltip]="'taskPanel.acceptance.responsibleLocked' | translate"
                            [attr.aria-label]="'taskPanel.acceptance.responsibleLocked' | translate">
                        <ds-icon name="lock" [size]="14" />
                      </span>
                    }
                  </div>
                  @if (editingResponsible(t)) {
                    <!-- Reassign: full replacement through PATCH. The last
                         person can't be removed — the server rejects an
                         empty list, same rule as create. -->
                    <ds-person-picker [people]="assignablePeople(t)"
                                      [value]="t.responsible"
                                      [minItems]="1"
                                      [disabled]="responsibleBusy()"
                                      [ariaLabel]="'taskPanel.responsible.add' | translate"
                                      [placeholder]="'taskPanel.responsible.addPlaceholder' | translate"
                                      (valueChange)="saveResponsible(t, $event)" />
                  } @else {
                    <div class="tp__chips">
                      @for (p of t.responsible; track p.email) {
                        <span class="tp__person">{{ p.name || p.email }}</span>
                      } @empty { <span class="tp__dim">—</span> }
                    </div>
                  }
                </div>

                <!-- Reviewer — who signs the finished work off. The author's
                     call (canManageTask). None: the doer closes it directly. -->
                <div class="tp__editable" [class.tp__prop--empty]="!t.reviewer" [dsFieldHelp]="'fieldHelp.taskPanel.reviewer' | translate">
                  <div class="ds-caption tp__caption-row">
                    <ds-icon name="verified" [size]="14" />{{ 'taskPanel.labels.reviewer' | translate }}<ds-help-tip />
                    @if (canChangeReviewer(t)) {
                      <button type="button" class="tp__caption-btn"
                              [class.tp__caption-btn--active]="editingReviewer(t)"
                              (click)="toggleReviewerEdit(t)"
                              [attr.aria-pressed]="editingReviewer(t)"
                              [attr.aria-label]="(editingReviewer(t) ? 'common.close' : 'common.edit') | translate"
                              [dsTooltip]="(editingReviewer(t) ? 'common.close' : 'common.edit') | translate">
                        <ds-icon [name]="editingReviewer(t) ? 'close' : 'edit'" [size]="14" />
                      </button>
                    }
                  </div>
                  @if (editingReviewer(t)) {
                    <!-- One person; picking another replaces them, removing the
                         chip clears the reviewer (the doer then closes it). -->
                    <ds-person-picker [people]="reviewerOptions(t)"
                                      [value]="t.reviewer ? [t.reviewer] : []"
                                      [multiple]="false"
                                      [replaceable]="true"
                                      [disabled]="reviewerBusy()"
                                      [ariaLabel]="'taskPanel.labels.reviewer' | translate"
                                      [placeholder]="'taskPanel.reviewer.placeholder' | translate"
                                      (valueChange)="saveReviewer(t, $event.length > 0 ? $event[0] : null)" />
                  } @else {
                    <div class="tp__chips">
                      @if (t.reviewer; as r) {
                        <span class="tp__person">{{ r.name || r.email }}</span>
                      } @else {
                        <span class="tp__dim">{{ 'taskPanel.reviewer.none' | translate }}</span>
                      }
                    </div>
                  }
                  @if (canManage(t) && suggestedReviewer(t); as chief) {
                    <!-- The assignee's chief from the 1C tree, one press away:
                         a team lead signs off their manager's work. -->
                    <div class="tp__suggest">
                      <ds-icon name="supervisor_account" [size]="14" />
                      <span>{{ 'taskPanel.reviewer.suggest' | translate: { name: chief.name } }}</span>
                      <ds-button class="tp__suggest-apply" variant="link" size="sm" [disabled]="reviewerBusy()"
                                 (click)="saveReviewer(t, { email: chief.email, name: chief.name })">
                        {{ 'taskPanel.reviewer.suggestApply' | translate }}
                      </ds-button>
                    </div>
                  }
                </div>

                <!-- Who sees the task, in words: read at a glance on any width,
                     and the place the author changes it. -->
                <div class="tp__editable" [dsFieldHelp]="(accessOption(t)?.hintKey ?? '') | translate">
                  <div class="ds-caption tp__caption-row">
                    <ds-icon name="visibility" [size]="14" />{{ 'access.rowLabel' | translate }}<ds-help-tip />
                    @if (canSetRestricted(t)) {
                      <button type="button" class="tp__caption-btn"
                              [class.tp__caption-btn--active]="accessEditing()"
                              (click)="accessEditing.set(!accessEditing())"
                              [attr.aria-pressed]="accessEditing()"
                              [attr.aria-label]="(accessEditing() ? 'common.close' : 'common.edit') | translate"
                              [dsTooltip]="(accessEditing() ? 'common.close' : 'common.edit') | translate">
                        <ds-icon [name]="accessEditing() ? 'close' : 'edit'" [size]="14" />
                      </button>
                    }
                  </div>
                  @if (accessEditing() && canSetRestricted(t)) {
                    <ds-access-block [options]="accessOptions(t)" [value]="accessValue(t)" [disabled]="busy()" [showHeading]="false"
                                     [noteKey]="t.linkedProjectId ? 'access.note.limitedByProject' : ''"
                                     (valueChange)="setAccess(t, $any($event))">
                      <op-who-sees [source]="audienceOf(t)" />
                    </ds-access-block>
                  } @else {
                    <div class="tp__prop-value">
                      <span class="tp__field-value">{{ (accessOption(t)?.labelKey ?? '') | translate }}</span>
                      <button type="button" class="tp__caption-btn tp__who-btn"
                              [class.tp__caption-btn--active]="accessPeopleOpen()"
                              (click)="accessPeopleOpen.set(!accessPeopleOpen())"
                              [attr.aria-pressed]="accessPeopleOpen()"
                              [attr.aria-label]="'access.helper.heading' | translate"
                              [dsTooltip]="'access.helper.heading' | translate">
                        <ds-icon name="group" [size]="16" />
                      </button>
                    </div>
                    @if (accessPeopleOpen()) {
                      <op-who-sees class="tp__who" [source]="audienceOf(t)" />
                    }
                  }
                </div>

                </div>

    </ng-template>

    <ng-template #detailsTpl let-t>
                <!-- The time log: who logged how much, when. The clock itself is
                     on Overview. -->
                @if (timeLog(t).length > 0) {
                  <div class="tp__dsec">
                    <div class="tp__dsec-head">
                      <ds-icon name="timer" [size]="14" />
                      <span class="ds-caption">{{ 'taskPanel.time.heading' | translate }}</span>
                      <ds-help-tip [text]="'fieldHelp.taskPanel.time' | translate" />
                      @if (t.timeSpentMinutes) {
                        <span class="tp__time-total ds-tabular">{{ fmtMinutes(t.timeSpentMinutes) }}</span>
                      }
                    </div>
                    @if (timeLog(t).length > 0) {
                      <ul class="tp__time-log">
                        @for (e of timeLog(t); track e.id) {
                          <li class="tp__time-row">
                            <span class="tp__time-row-amount ds-tabular">{{ fmtMinutes(e.minutes) }}</span>
                            <div class="tp__time-row-main">
                              <span class="tp__time-row-who">
                                {{ e.name }}
                                @if (entryFlag(e); as flag) {
                                  <span class="tp__time-flag" [dsTooltip]="entryFlagText(e, flag)"
                                        role="img" tabindex="0" [attr.aria-label]="entryFlagText(e, flag)">
                                    <ds-icon [name]="flagIcon(flag)" [size]="12" />
                                  </span>
                                }
                              </span>
                              @if (editingEntry() === e.id) {
                                <form class="tp__time-row-edit" (submit)="submitEntryComment(t, e, $event)">
                                  <input class="tp__time-note"
                                         [(ngModel)]="entryComment" name="entryComment"
                                         [placeholder]="'taskPanel.time.commentPlaceholder' | translate"
                                         [attr.aria-label]="'taskPanel.time.commentPlaceholder' | translate"
                                         [disabled]="busy()"
                                         (keydown.escape)="cancelEntryEdit(); $event.stopPropagation()"
                                         autofocus />
                                  <button type="submit" class="tp__time-row-act" [disabled]="busy()"
                                          [attr.aria-label]="'common.save' | translate"
                                          [title]="'common.save' | translate">
                                    <ds-icon name="check" [size]="14" />
                                  </button>
                                  <button type="button" class="tp__time-row-act" [disabled]="busy()"
                                          (click)="cancelEntryEdit()"
                                          [attr.aria-label]="'common.cancel' | translate"
                                          [title]="'common.cancel' | translate">
                                    <ds-icon name="close" [size]="14" />
                                  </button>
                                </form>
                              } @else if (e.comment) {
                                <span class="tp__time-row-note">{{ e.comment }}</span>
                              }
                            </div>
                            @if (editingEntry() !== e.id) {
                              <span class="tp__time-row-at ds-caption">{{ e.at | date:'d MMM HH:mm' }}</span>
                              @if (canAmendEntry(t, e)) {
                                <button type="button" class="tp__time-row-act"
                                        [disabled]="busy()"
                                        (click)="startEntryEdit(e)"
                                        [attr.aria-label]="'taskPanel.time.editNote' | translate"
                                        [title]="'taskPanel.time.editNote' | translate">
                                  <ds-icon name="edit_note" [size]="16" />
                                </button>
                                <button type="button" class="tp__time-row-del"
                                        [disabled]="busy()"
                                        (click)="removeTimeEntry(t, e)"
                                        [attr.aria-label]="'taskPanel.time.delete' | translate">
                                  <ds-icon name="close" [size]="14" />
                                </button>
                              }
                            }
                          </li>
                        }
                      </ul>
                    }
                  </div>
                }

                  @if (t.notionUrl) {
                    <a [href]="t.notionUrl" target="_blank" rel="noopener" class="tp__link">
                      <ds-icon name="open_in_new" [size]="14" />
                      {{ 'task.notionLink' | translate }}
                    </a>
                  }

                  <!-- Every section reads the same: a caption row with the
                       section's action on the right, then its items. A picker
                       opens only when that action is pressed (startAdd), so the
                       tab is a list of what the task has, not a wall of empty
                       inputs. -->

                  <!-- Documentation from /wiki the work leans on. Refs only;
                       titles resolve here so a renamed document or a language
                       switch never leaves a stale label on the task. -->
                  @let wc = wikiCandidates(t);
                  @let canAddWiki = canEdit(t) && (wc.articles.length > 0 || wc.docs.length > 0);
                  @if ((t.wikiLinks?.length ?? 0) > 0 || canAddWiki) {
                    <div class="tp__dsec">
                      <div class="tp__dsec-head">
                        <ds-icon name="menu_book" [size]="14" />
                        <span class="ds-caption">{{ 'taskPanel.wikiLinks.heading' | translate }}</span>
                        <ds-help-tip [text]="'fieldHelp.taskPanel.wikiLinks' | translate" />
                        @if (canAddWiki && !isAdding(t, 'wiki')) {
                          <button type="button" class="tp__dsec-add" (click)="startAdd(t, 'wiki')"
                                    [attr.aria-label]="'taskPanel.details.add' | translate" [dsTooltip]="'taskPanel.details.add' | translate">
                            <ds-icon name="add" [size]="18" />
                          </button>
                        }
                      </div>
                      @if ((t.wikiLinks?.length ?? 0) > 0) {
                        <ul class="tp__deps-list">
                          @for (ref of t.wikiLinks ?? []; track ref) {
                            @let link = wikiLink(ref);
                            <li class="tp__wiki-link">
                              <ds-icon [name]="link.icon" [size]="14" />
                              @if (link.route) {
                                <a [routerLink]="link.route" [fragment]="link.fragment" class="tp__link tp__wiki-title">{{ link.title }}</a>
                              } @else {
                                <span class="tp__wiki-title tp__wiki-title--missing">{{ 'taskPanel.wikiLinks.missing' | translate }}</span>
                              }
                              @if (canEdit(t)) {
                                <button type="button" class="tp__dep-del"
                                        (click)="removeWikiLink(t, ref)"
                                        [attr.aria-label]="'taskPanel.wikiLinks.remove' | translate">
                                  <ds-icon name="close" [size]="12" />
                                </button>
                              }
                            </li>
                          }
                        </ul>
                      }
                      @if (isAdding(t, 'wiki')) {
                        <div class="tp__dsec-edit">
                          <select #wikiSel class="tp__project-picker" data-add-picker
                                  (change)="addWikiLink(t, takeValue(wikiSel)); endAdd()"
                                  (keydown.escape)="endAdd(); $event.stopPropagation()">
                            <option value="">{{ 'taskPanel.wikiLinks.addPlaceholder' | translate }}</option>
                            @if (wc.articles.length > 0) {
                              <optgroup [label]="'wiki.docs.handbookGroup' | translate">
                                @for (c of wc.articles; track c.ref) {
                                  <option [value]="c.ref">{{ c.title }}</option>
                                }
                              </optgroup>
                            }
                            @if (wc.docs.length > 0) {
                              <optgroup [label]="'wiki.docs.documentsGroup' | translate">
                                @for (c of wc.docs; track c.ref) {
                                  <option [value]="c.ref">{{ c.title }}</option>
                                }
                              </optgroup>
                            }
                          </select>
                          <button type="button" class="tp__dsec-cancel" (click)="endAdd()"
                                  [attr.aria-label]="'common.cancel' | translate">
                            <ds-icon name="close" [size]="16" />
                          </button>
                        </div>
                      }
                    </div>
                  }

                  <!-- The project the task belongs to: a row like any linked
                       item, with the project icon the header chip uses. -->
                  @let canLinkProject = canEdit(t) && linkableProjects().length > 0;
                  @if (t.linkedProjectId || canLinkProject) {
                    <div class="tp__dsec">
                      <div class="tp__dsec-head">
                        <ds-icon name="folder" [size]="14" />
                        <span class="ds-caption">{{ 'taskPanel.labels.partOfProject' | translate }}</span>
                        <ds-help-tip [text]="'fieldHelp.taskPanel.project' | translate" />
                        @if (!t.linkedProjectId && canLinkProject && !isAdding(t, 'project')) {
                          <button type="button" class="tp__dsec-add" (click)="startAdd(t, 'project')"
                                    [attr.aria-label]="'taskPanel.details.add' | translate" [dsTooltip]="'taskPanel.details.add' | translate">
                            <ds-icon name="add" [size]="18" />
                          </button>
                        }
                      </div>
                      @if (t.linkedProjectId) {
                        <div class="tp__dsec-item">
                          <ds-icon name="workspaces" [size]="14" />
                          <a [routerLink]="['/projects', t.linkedProjectId]" class="tp__link tp__wiki-title">
                            {{ projectName(t.linkedProjectId) }}
                          </a>
                          @if (canEdit(t)) {
                            <button type="button" class="tp__dep-del"
                                    (click)="clearProject(t)"
                                    [attr.aria-label]="'taskPanel.project.unlink' | translate">
                              <ds-icon name="close" [size]="12" />
                            </button>
                          }
                        </div>
                      } @else if (isAdding(t, 'project')) {
                        <div class="tp__dsec-edit">
                          <select #projSel class="tp__project-picker" data-add-picker
                                  (change)="linkProject(t, takeValue(projSel)); endAdd()"
                                  (keydown.escape)="endAdd(); $event.stopPropagation()">
                            <option value="">{{ 'taskPanel.project.linkPlaceholder' | translate }}</option>
                            @for (p of linkableProjects(); track p.id) {
                              <option [value]="p.id">{{ p.name }}</option>
                            }
                          </select>
                          <button type="button" class="tp__dsec-cancel" (click)="endAdd()"
                                  [attr.aria-label]="'common.cancel' | translate">
                            <ds-icon name="close" [size]="16" />
                          </button>
                        </div>
                      }
                    </div>
                  }

                  <!-- Colour. Only for a task in no project: in one it wears
                       the project's colour, and the mark means "one body of
                       work", so a task opting out would say the opposite. -->
                  @if (!t.linkedProjectId && (t.color || canEdit(t))) {
                    <div class="tp__dsec">
                      <div class="tp__dsec-head">
                        <ds-icon name="palette" [size]="14" />
                        <span class="ds-caption">{{ 'taskPanel.labels.color' | translate }}</span>
                        <ds-help-tip [text]="'fieldHelp.taskPanel.color' | translate" />
                      </div>
                      @if (canEdit(t)) {
                        <ds-color-picker [value]="t.color ?? ''" (valueChange)="setColor(t, $event)" />
                      } @else {
                        <div class="tp__dsec-item" [class]="markClass(t.color)">
                          <span class="tp__mark-dot" aria-hidden="true"></span>
                          {{ ('color.' + t.color) | translate }}
                        </div>
                      }
                    </div>
                  }

                  @if (t.linkedRunId) {
                    <div class="tp__dsec">
                      <div class="tp__dsec-head">
                        <ds-icon name="rocket_launch" [size]="14" />
                        <span class="ds-caption">{{ 'taskPanel.labels.partOfRun' | translate }}</span>
                        <ds-help-tip [text]="'fieldHelp.taskPanel.run' | translate" />
                      </div>
                      <div class="tp__dsec-item">
                        <a [routerLink]="['/runs', t.linkedRunId]" class="tp__link tp__wiki-title">
                          {{ runName(t.linkedRunId) }}
                        </a>
                      </div>
                      @if (runDepSteps(t).length > 0) {
                        <div class="tp__callout tp__callout--deps"
                          [class.tp__callout--deps-open]="hasOpenDeps(t)">
                          <div class="ds-caption tp__callout-title">
                            {{ 'taskPanel.labels.dependsOn' | translate }}
                          </div>
                          <ul class="tp__dep-list">
                            @for (dep of runDepSteps(t); track dep.stepId) {
                              <li class="tp__dep-item">
                                <ds-icon
                                  [name]="(dep.taskStatus === 'closed' || dep.taskStatus === 'archived') ? 'check_circle' : 'radio_button_unchecked'"
                                  [size]="14"
                                  [class.tp__dep-icon--done]="dep.taskStatus === 'closed' || dep.taskStatus === 'archived'"
                                />
                                <span [class.tp__dep-text--done]="dep.taskStatus === 'closed' || dep.taskStatus === 'archived'">
                                  {{ dep.stepTitle }}
                                </span>
                              </li>
                            }
                          </ul>
                        </div>
                      }
                    </div>
                  }

                  <!-- Finish-to-Start dependencies. The task can't move
                       to in_progress until every listed dep is in done /
                       archived. Missing deps (deleted tasks) count as
                       satisfied — server-side rule, mirrored in the
                       "all green" check below for UI clarity. -->
                  @let canAddDep = canEdit(t) && depCandidates(t).length > 0;
                  @if ((t.dependsOn?.length ?? 0) > 0 || canAddDep) {
                    <div class="tp__dsec">
                      <div class="tp__dsec-head">
                        <ds-icon name="link" [size]="14" />
                        <span class="ds-caption">{{ 'taskPanel.deps.heading' | translate }}</span>
                        <ds-help-tip [text]="'fieldHelp.taskPanel.dependsOn' | translate" />
                        @if ((t.dependsOn?.length ?? 0) > 0) {
                          <span class="tp__subtasks-count ds-tabular">{{ depDoneCount(t) }}/{{ t.dependsOn?.length }}</span>
                        }
                        @if (canAddDep && !isAdding(t, 'dep')) {
                          <button type="button" class="tp__dsec-add" (click)="startAdd(t, 'dep')"
                                    [attr.aria-label]="'taskPanel.details.add' | translate" [dsTooltip]="'taskPanel.details.add' | translate">
                            <ds-icon name="add" [size]="18" />
                          </button>
                        }
                      </div>
                      @if ((t.dependsOn?.length ?? 0) > 0) {
                        <ul class="tp__deps-list">
                          @for (depId of t.dependsOn ?? []; track depId) {
                            <li class="tp__dep" (click)="openDep(depId)">
                              <ds-icon
                                [name]="isDepDone(depId) ? 'check_circle' : 'radio_button_unchecked'"
                                [size]="14"
                                [class.tp__dep-icon--on]="isDepDone(depId)"
                              />
                              <span class="tp__dep-title"
                                    [class.tp__dep-title--done]="isDepDone(depId)">
                                {{ depTitle(depId) }}
                              </span>
                              @if (canEdit(t)) {
                                <button type="button" class="tp__dep-del"
                                        (click)="removeDep(t, depId, $event)"
                                        [attr.aria-label]="'taskPanel.deps.remove' | translate">
                                  <ds-icon name="close" [size]="12" />
                                </button>
                              }
                            </li>
                          }
                        </ul>
                      }
                      @if (isAdding(t, 'dep')) {
                        <div class="tp__dsec-edit">
                          <select #depSel class="tp__project-picker" data-add-picker
                                  (change)="addDep(t, takeValue(depSel)); endAdd()"
                                  (keydown.escape)="endAdd(); $event.stopPropagation()">
                            <option value="">{{ 'taskPanel.deps.addPlaceholder' | translate }}</option>
                            @for (cand of depCandidates(t); track cand.id) {
                              <option [value]="cand.id">{{ cand.title }}</option>
                            }
                          </select>
                          <button type="button" class="tp__dsec-cancel" (click)="endAdd()"
                                  [attr.aria-label]="'common.cancel' | translate">
                            <ds-icon name="close" [size]="16" />
                          </button>
                        </div>
                      }
                    </div>
                  }

                  <!-- Participants — additional viewers / @mention targets.
                       They see the task and get added/removed pings, but
                       don't get every field-change notification. The picker
                       (chips you can remove + search) opens on the action. -->
                  @if ((t.participants?.length ?? 0) > 0 || canEditParticipants(t)) {
                    <div class="tp__dsec">
                      <div class="tp__dsec-head">
                        <ds-icon name="group" [size]="14" />
                        <span class="ds-caption">{{ 'taskPanel.labels.participants' | translate }}</span>
                        <ds-help-tip [text]="'fieldHelp.task.participants' | translate" />
                        @if ((t.participants?.length ?? 0) > 0) {
                          <span class="tp__subtasks-count ds-tabular">{{ t.participants!.length }}</span>
                        }
                        @if (canEditParticipants(t)) {
                          @if (isAdding(t, 'participants')) {
                            <button type="button" class="tp__dsec-add" (click)="endAdd()">
                              <ds-icon name="check" [size]="14" />{{ 'taskPanel.details.done' | translate }}
                            </button>
                          } @else {
                            <button type="button" class="tp__dsec-add" (click)="startAdd(t, 'participants')"
                                    [attr.aria-label]="((t.participants?.length ?? 0) > 0 ? 'taskPanel.details.change' : 'taskPanel.details.add') | translate"
                                    [dsTooltip]="((t.participants?.length ?? 0) > 0 ? 'taskPanel.details.change' : 'taskPanel.details.add') | translate">
                              <ds-icon [name]="(t.participants?.length ?? 0) > 0 ? 'edit' : 'add'" [size]="18" />
                            </button>
                          }
                        }
                      </div>
                      @if (isAdding(t, 'participants')) {
                        <ds-person-picker data-add-picker [people]="people.options()"
                                          [value]="t.participants ?? []"
                                          [disabled]="participantBusy()"
                                          [ariaLabel]="'taskPanel.participants.add' | translate"
                                          [placeholder]="'taskPanel.participants.addPlaceholder' | translate"
                                          (valueChange)="saveParticipants(t, $event)" />
                      } @else if ((t.participants?.length ?? 0) > 0) {
                        <ul class="tp__participants">
                          @for (p of t.participants ?? []; track p.email) {
                            <li class="tp__participant">
                              <span class="tp__participant-name">{{ p.name || p.email }}</span>
                            </li>
                          }
                        </ul>
                      }
                    </div>
                  }

                  <!-- Hierarchy: parent breadcrumb + subtasks list + add-subtask CTA -->
                  @if (parentTask(t); as parent) {
                    <div class="tp__dsec">
                      <div class="tp__dsec-head">
                        <ds-icon name="subdirectory_arrow_left" [size]="14" />
                        <span class="ds-caption">{{ 'taskPanel.labels.parentTask' | translate }}</span>
                      </div>
                      <button type="button" class="tp__parent" (click)="openParent(parent.id)">
                        <span>{{ parent.title }}</span>
                      </button>
                    </div>
                  }
                  @if ((t.kudos?.length ?? 0) > 0 || mayVoice(t)) {
                    <div class="tp__dsec">
                      <div class="tp__dsec-head">
                        <ds-icon name="favorite" [size]="14" />
                        <span class="ds-caption">{{ 'taskPanel.kudos.title' | translate }}</span>
                        <ds-help-tip [text]="'fieldHelp.taskPanel.kudos' | translate" />
                        @if ((t.kudos?.length ?? 0) > 0) {
                          <span class="tp__subtasks-count ds-tabular">{{ t.kudos!.length }}</span>
                        }
                        @if (mayVoice(t) && !isAdding(t, 'kudos')) {
                          <button type="button" class="tp__dsec-add" (click)="startAdd(t, 'kudos')"
                                    [attr.aria-label]="'taskPanel.details.add' | translate" [dsTooltip]="'taskPanel.details.add' | translate">
                            <ds-icon name="add" [size]="18" />
                          </button>
                        }
                      </div>
                      @if ((t.kudos?.length ?? 0) > 0) {
                        <ul class="tp__kudos-list">
                          @for (k of t.kudos!; track k.id) {
                            <li class="tp__kudos-item">
                              <div class="tp__kudos-meta ds-caption">
                                <strong>{{ k.name || k.author }}</strong>
                                <span>· {{ k.at | date:'d MMM yyyy, HH:mm' }}</span>
                              </div>
                              <p class="tp__kudos-text">{{ k.text }}</p>
                            </li>
                          }
                        </ul>
                      }
                      @if (isAdding(t, 'kudos')) {
                        <form (submit)="submitKudos(t, $event)" class="tp__kudos-form">
                          <input [(ngModel)]="kudosText" name="kudosText" data-add-picker
                            [placeholder]="'taskPanel.kudos.placeholder' | translate"
                            (keydown.escape)="endAdd(); $event.stopPropagation()"
                            class="tp__input" />
                          <ds-button type="submit" variant="ghost" size="sm" [loading]="busy()" [disabled]="!kudosText.trim()" [disabledReason]="('disabledReason.textRequired' | translate)">
                            <ds-icon ds-button-leading name="send" [size]="16" />
                            {{ 'taskPanel.kudos.send' | translate }}
                          </ds-button>
                          <button type="button" class="tp__dsec-cancel" (click)="endAdd()"
                                  [attr.aria-label]="'common.cancel' | translate">
                            <ds-icon name="close" [size]="16" />
                          </button>
                        </form>
                      }
                    </div>
                  }

    </ng-template>

    <!-- Files queued for the comment being written (picked or pasted) —
         shared by the Overview box and the Activity composer, which edit
         the same draft. -->
    <ng-template #cmtPending>
      @if (cmt.pendingFiles.length > 0) {
        <ul class="tp__pending-files">
          @for (pf of cmt.pendingFiles; track pf.key) {
            <li>
              <ds-icon [name]="iconForMime(pf.file.type, pf.file.name)" [size]="14" />
              <span class="tp__pending-name">{{ pf.file.name }}</span>
              <button type="button" class="tp__pending-x"
                      (click)="removePendingFile(pf.key)"
                      [attr.aria-label]="'common.remove' | translate">
                <ds-icon name="close" [size]="12" />
              </button>
            </li>
          }
        </ul>
      }
    </ng-template>

    <!-- A comment's attachments — pictures as thumbnails that open the
         viewer, other files as download rows. Shared by the Overview list
         and the Activity feed. -->
    <ng-template #cmtFiles let-id>
      @if (filesForComment(id || ''); as cf) {
        @if (cf.length > 0) {
          <ul class="tp__comment-files">
            @for (f of cf; track f.id) {
              @if (isImage(f.mimeType)) {
                <li class="tp__comment-file tp__comment-file--img">
                  <button type="button" (click)="viewImages(cf, f.id)"
                          [attr.aria-label]="('ds.imageViewer.open' | translate) + ' ' + f.name">
                    <img [dsFileSrc]="f.id" [alt]="f.name" loading="lazy" />
                  </button>
                </li>
              } @else {
                <li class="tp__comment-file">
                  <ds-icon [name]="iconForMime(f.mimeType, f.name)" [size]="14" />
                  <button type="button" class="tp__comment-file-name" (click)="openFile(f)">{{ f.name }}</button>
                  <span class="ds-caption">{{ formatSize(f.sizeBytes) }}</span>
                </li>
              }
            }
          </ul>
        }
      }
    </ng-template>

    <!-- Edit / delete on a comment, for its author only — shared by the
         Overview list and the Activity feed. -->
    <ng-template #cmtActions let-t let-id="id" let-author="author" let-text="text">
      @if (editMode() && isMyComment(author) && editingCommentId() !== id) {
        <span class="tp__cmt-actions">
          <button type="button" class="tp__cmt-btn"
                  [attr.aria-label]="'common.edit' | translate" [title]="'common.edit' | translate"
                  (click)="startEditComment(id, text)">
            <ds-icon name="edit" [size]="14" />
          </button>
          <button type="button" class="tp__cmt-btn tp__cmt-btn--danger"
                  [attr.aria-label]="'common.delete' | translate" [title]="'common.delete' | translate"
                  [disabled]="busy()"
                  (click)="deleteComment(t, id)">
            <ds-icon name="delete" [size]="14" />
          </button>
        </span>
      }
    </ng-template>
    <ng-template #cmtEdit let-t>
      <form class="tp__cmt-edit" (submit)="commitComment(t, $event)">
        <textarea [(ngModel)]="commentDraft" name="commentEdit" rows="3" #cmtInput
                  [attr.aria-label]="'taskPanel.comments.editLabel' | translate"
                  (keydown.escape)="cancelComment(); $event.stopPropagation()"
                  class="tp__input tp__textarea"></textarea>
        <div class="tp__dr-actions">
          <ds-button type="submit" variant="primary" size="sm" [loading]="busy()"
                     [disabled]="!commentDraft.trim()" [disabledReason]="('disabledReason.textRequired' | translate)">
            {{ 'common.save' | translate }}
          </ds-button>
          <ds-button type="button" variant="ghost" size="sm" (click)="cancelComment()">
            {{ 'common.cancel' | translate }}
          </ds-button>
        </div>
      </form>
    </ng-template>
    @if (!inline()) {
      <div class="tp__scrim" [class.ds-page-raise]="docked()" (click)="dismiss()" role="presentation"></div>
    }

    <aside class="tp" [class.tp--docked]="inline()" [class.tp--full]="fullscreen()" [class.tp--view]="!editMode()"
           [attr.data-field-help]="editMode() ? null : 'off'"
           [attr.role]="inline() ? null : 'dialog'" [attr.aria-modal]="inline() ? null : 'true'"
           #dialog tabindex="-1" [cdkTrapFocus]="!inline()" [attr.aria-labelledby]="titleId">
      @if (task(); as t) {
        <header class="tp__head">
          <div class="tp__head-main">
            <div class="tp__head-chips">
              <!-- Status is where the task moves: its menu holds the stage's
                   verbs and every other move the caller may make. -->
              @if (canOpenStatus(t)) {
                <button type="button" class="tp__chip-btn"
                        (click)="toggleMenu('status')"
                        aria-haspopup="menu"
                        [attr.aria-expanded]="statusMenu()"
                        [attr.aria-label]="'taskPanel.status.change' | translate">
                  <ds-chip variant="status" [token]="t.status" size="sm">
                    {{ ('task.status.' + t.status) | translate }}
                  </ds-chip>
                  <ds-icon [name]="statusMenu() ? 'expand_less' : 'expand_more'" [size]="14" />
                </button>
              } @else {
                <ds-chip variant="status" [token]="t.status" size="sm">
                  {{ ('task.status.' + t.status) | translate }}
                </ds-chip>
              }
              @if (canEdit(t)) {
                <button type="button" class="tp__chip-btn"
                        (click)="toggleMenu('priority')"
                        [attr.aria-expanded]="priorityMenu()"
                        [attr.aria-label]="'task.fields.priority' | translate">
                  <ds-chip variant="priority" [token]="t.priority" size="sm">
                    {{ ('task.priority.' + t.priority) | translate }}
                  </ds-chip>
                  <ds-icon [name]="priorityMenu() ? 'expand_less' : 'expand_more'" [size]="14" />
                </button>
              } @else {
                <ds-chip variant="priority" [token]="t.priority" size="sm">
                  {{ ('task.priority.' + t.priority) | translate }}
                </ds-chip>
              }
              @if (t.kpiBonus) {
                <ds-chip variant="status" token="done" size="sm">\${{ t.kpiBonus }}</ds-chip>
              }
              <!-- The time-sensitive nudge of the stage (overdue, deadline
                   soon, not unpacked, no check-in), one chip. -->
              @if (stageHint(t); as h) {
                <ds-chip [variant]="h.severity === 'info' ? 'neutral' : 'status'"
                         [token]="h.severity === 'danger' ? 'blocked' : (h.severity === 'warn' ? 'review' : undefined)"
                         size="sm">
                  <ds-icon [name]="h.icon" [size]="12" />
                  {{ h.key | translate: h.params }}
                </ds-chip>
              }
              @if (t.isUnpacked) {
                <ds-chip variant="status" token="review" size="sm">
                  {{ 'taskPanel.tabs.unpack' | translate }}
                </ds-chip>
              }
              <!-- At a glance only; who sees the task is a row of the properties card. -->
              @if (t.restricted || t.projectRestricted) {
                <ds-chip variant="access" token="restricted" size="sm"
                         [attr.title]="(accessOption(t)?.hintKey ?? '') | translate"
                         [attr.aria-label]="(accessOption(t)?.labelKey ?? '') | translate">
                  <ds-icon name="lock" [size]="12" />
                </ds-chip>
              }
              <!-- The project is part of what the task is, so it sits with the
                   status rather than behind the details disclosure (where it
                   is still linked and unlinked). -->
              @if (t.linkedProjectId) {
                <a [routerLink]="['/projects', t.linkedProjectId]" class="tp__chip-btn tp__head-project"
                   [class]="markClass(markOf(t))"
                   [attr.title]="'taskPanel.labels.partOfProject' | translate">
                  <ds-chip variant="neutral" size="sm">
                    @if (markOf(t)) {
                      <span class="tp__mark-dot" aria-hidden="true"></span>
                    } @else {
                      <ds-icon name="folder" [size]="12" />
                    }
                    {{ projectName(t.linkedProjectId) }}
                  </ds-chip>
                </a>
              }
              <!-- The short id is how the task is named outside the app —
                   repos, chat, the MCP tools — so it is on show and one
                   click copies it. The other forms are in the more menu. -->
              <button type="button" class="tp__chip-btn tp__ref" (click)="copyAs(t, 'ref')"
                      [dsTooltip]="'taskPanel.copy.ref' | translate"
                      [attr.aria-label]="'taskPanel.copy.ref' | translate">
                <ds-chip variant="neutral" size="sm">{{ shortRef(t) }}</ds-chip>
              </button>
            </div>
            @if (statusMenu() && canOpenStatus(t)) {
              <div class="tp__menu" role="menu" [attr.aria-label]="'taskPanel.status.change' | translate">
                @if (stageGuide(t); as g) {
                  <p class="tp__menu-line">{{ g.lineKey | translate }}</p>
                }
                <!-- Every status, always: one pick reaches any of them, the
                     steps between taken in order; what can't be picked
                     stays in the list, disabled, saying why. -->
                @for (it of statusItems(t); track it.key) {
                  <button type="button" class="tp__menu-item" role="menuitem"
                          [class.tp__menu-item--blocked]="it.block && it.block !== 'current'"
                          [attr.aria-current]="it.block === 'current' ? 'true' : null"
                          [disabled]="busy() || !!it.block" (click)="runStatusItem(t, it)">
                    @if (it.to) {
                      <ds-chip variant="status" [token]="it.to" size="sm">
                        {{ ('task.status.' + it.to) | translate }}
                      </ds-chip>
                    } @else {
                      <ds-icon [name]="it.icon ?? 'arrow_forward'" [size]="16" />
                    }
                    @if (it.labelKey) { <span>{{ it.labelKey | translate }}</span> }
                    @if (it.via?.length) {
                      <span class="tp__menu-hint">{{ 'statusRoute.via' | translate:{ steps: stepsText(it.via!) } }}</span>
                    }
                    @if (it.block) {
                      <span class="tp__menu-hint" [class.tp__menu-hint--why]="it.block !== 'current'">
                        {{ ('statusRoute.block.' + it.block) | translate:{ name: t.reviewer?.name || t.reviewer?.email || '' } }}
                      </span>
                    }
                  </button>
                }
              </div>
            }
            @if (moreMenu()) {
              <div class="tp__menu" role="menu" [attr.aria-label]="'taskPanel.more' | translate">
                @for (c of copyKinds; track c.kind) {
                  <button type="button" class="tp__menu-item" role="menuitem" (click)="moreMenu.set(false); copyAs(t, c.kind)">
                    <ds-icon [name]="c.icon" [size]="16" /><span>{{ ('taskPanel.copy.' + c.kind) | translate }}</span>
                  </button>
                }
                <button type="button" class="tp__menu-item" role="menuitem" (click)="moreMenu.set(false); exportMarkdown(t)">
                  <ds-icon name="download" [size]="16" /><span>{{ 'taskExport.action' | translate }}</span>
                </button>
                @if (canDelete(t)) {
                  <button type="button" class="tp__menu-item tp__menu-item--danger" role="menuitem" (click)="moreMenu.set(false); deleteTask(t)">
                    <ds-icon name="delete" [size]="16" /><span>{{ 'taskPanel.labels.deleteTask' | translate }}</span>
                  </button>
                }
                @if (editMode() && session.isSystemAdmin()) {
                  <button type="button" class="tp__menu-item tp__menu-item--danger" role="menuitem" (click)="moreMenu.set(false); purgeTask(t)">
                    <ds-icon name="delete_forever" [size]="16" /><span>{{ 'taskPanel.labels.purgeTask' | translate }}</span>
                  </button>
                }
              </div>
            }
            @if (priorityMenu() && canEdit(t)) {
              <div class="tp__prio-menu" role="menu">
                @for (p of priorities; track p.key) {
                  <button type="button" class="tp__chip-btn" role="menuitem"
                          [disabled]="busy()"
                          (click)="setPriority(t, p.key)">
                    <ds-chip variant="priority" [token]="p.key" size="sm">
                      {{ p.labelKey | translate }}
                    </ds-chip>
                  </button>
                }
              </div>
            }
            @if (editingTitle()) {
              <input class="tp__title-edit" [id]="titleId"
                     [(ngModel)]="titleDraft"
                     (keyup.enter)="commitTitle(t)"
                     (keydown.escape)="cancelTitle(); $event.stopPropagation()"
                     (blur)="commitTitle(t)"
                     [attr.aria-label]="'task.fields.title' | translate"
                     autofocus />
            } @else {
              <h2 class="ds-h2 tp__title" [id]="titleId"
                  [class.tp__title--editable]="canEdit(t)"
                  (click)="canEdit(t) && startEditTitle(t)">{{ t.title }}</h2>
            }
            @if (t.processName) {
              <p class="tp__subtitle">
                {{ t.processName }}
                @if (t.processMacro) { <span class="tp__subtitle-dim"> · {{ t.processMacro }}</span> }
              </p>
            }
          </div>
          @if (mayEdit(t)) {
            <!-- View / edit. Labelled from 768px; an icon on a phone. -->
            <button type="button" class="tp__mode" [class.tp__mode--on]="editMode()"
                    (click)="toggleEditMode()" [attr.aria-pressed]="editMode()"
                    [attr.aria-label]="'taskPanel.mode.edit' | translate"
                    [dsTooltip]="modeHint()">
              <ds-icon name="edit" [size]="16" />
              <span class="tp__mode-label">{{ 'taskPanel.mode.edit' | translate }}</span>
            </button>
          }
          @if (inline()) {
            <ds-pane-nav [ids]="siblings()" [current]="taskId()" (pick)="switchTo.emit($event)" />
          }
          <ds-help topic="task-flow" [size]="16" />
          <button class="tp__expand tp__resize" (click)="fullscreen.set(!fullscreen())"
                  [attr.aria-label]="(fullscreen() ? 'taskPanel.collapse' : 'taskPanel.expand') | translate">
            <ds-icon [name]="fullscreen() ? 'close_fullscreen' : 'open_in_full'" [size]="18" />
          </button>
          <button class="tp__expand" (click)="toggleMenu('more')"
                  aria-haspopup="menu" [attr.aria-expanded]="moreMenu()"
                  [attr.aria-label]="'taskPanel.more' | translate"
                  [dsTooltip]="'taskPanel.more' | translate">
            <ds-icon name="more_horiz" [size]="18" />
          </button>
          <button class="tp__close" (click)="close.emit()" [attr.aria-label]="'common.close' | translate">
            <ds-icon name="close" [size]="20" />
          </button>
        </header>

        <!-- Review verbs — when the viewer IS the reviewer, the decision
             is the whole point of opening this task. A first-class block
             replaces the generic guide strip: approve & close, or send
             back with a comment (comment required — a wordless return
             teaches nothing). -->
        @if (t.status === 'awaiting_review' && canFinalClose(t)) {
          <div class="tp__review">
            <div class="tp__review-text">
              <ds-icon name="rate_review" [size]="18" />
              <span>{{ 'taskPanel.review.prompt' | translate }}</span>
            </div>
            <div class="tp__review-actions">
              <ds-button variant="primary" size="sm" [disabled]="busy()" (click)="approveAndClose(t)">
                <ds-icon ds-button-leading name="check_circle" [size]="16" />
                {{ 'taskPanel.review.approve' | translate }}
              </ds-button>
              <ds-button variant="secondary" size="sm" [disabled]="busy()" (click)="sendBack(t)">
                <ds-icon ds-button-leading name="undo" [size]="16" />
                {{ 'taskPanel.review.sendBack' | translate }}
              </ds-button>
            </div>
          </div>
        }

        <!-- Acceptance verbs — the task was sent to the viewer and waits for
             them: take it, or send it back to its author with a reason and
             a comment. Nothing moves on until everyone named has decided. -->
        @if (canAccept(t)) {
          <div class="tp__review tp__accept">
            <div class="tp__review-text">
              <ds-icon name="how_to_reg" [size]="18" />
              <span>{{ 'taskPanel.acceptance.prompt' | translate }}</span>
            </div>
            @if (editedOf(t); as fields) {
              <p class="tp__callout-text tp__accept-edited">
                <ds-icon name="edit_note" [size]="14" />
                {{ 'taskPanel.acceptance.editedBanner' | translate:{ fields: fields } }}
              </p>
            }
            @if (!returnForm()) {
              <div class="tp__review-actions">
                <ds-button variant="primary" size="sm" [disabled]="busy()" (click)="acceptTask(t)">
                  <ds-icon ds-button-leading name="check_circle" [size]="16" />
                  {{ 'stages.awaiting_acceptance.cta.accept' | translate }}
                </ds-button>
                <ds-button data-return variant="secondary" size="sm" [disabled]="busy()" (click)="openReturn()">
                  <ds-icon ds-button-leading name="undo" [size]="16" />
                  {{ 'stages.awaiting_acceptance.cta.return' | translate }}
                </ds-button>
              </div>
            } @else {
              <form class="tp__return" (ngSubmit)="submitReturn(t)">
                <fieldset class="tp__return-reasons">
                  <legend class="ds-caption">{{ 'taskPanel.acceptance.reasonLabel' | translate }}</legend>
                  @for (r of returnReasons; track r) {
                    <label class="tp__return-reason" [class.tp__return-reason--on]="returnReason() === r">
                      <input type="radio" name="returnReason" [value]="r"
                             [checked]="returnReason() === r" (change)="keepReturn({ reason: r })" />
                      {{ ('acceptance.reason.' + r) | translate }}
                    </label>
                  }
                </fieldset>
                <textarea [ngModel]="returnNote" (ngModelChange)="keepReturn({ note: $event })" name="returnNote" rows="3" maxlength="2000"
                          [placeholder]="'taskPanel.acceptance.notePlaceholder' | translate"
                          [attr.aria-label]="'taskPanel.acceptance.noteLabel' | translate"
                          class="tp__input tp__textarea"></textarea>
                <div class="tp__dr-actions">
                  <ds-button type="submit" variant="primary" size="sm"
                             [disabled]="busy() || !returnReason() || !returnNote.trim()">
                    {{ 'stages.awaiting_acceptance.cta.return' | translate }}
                  </ds-button>
                  <ds-button variant="ghost" size="sm" [disabled]="busy()" (click)="cancelReturn()">
                    {{ 'common.cancel' | translate }}
                  </ds-button>
                </div>
              </form>
            }
          </div>
        }

        <nav class="tp__tabs" role="tablist">
          @for (tab of visibleTabs(); track tab.key) {
            <button (click)="selectedTab.set(tab.key)"
                    role="tab"
                    [attr.aria-selected]="selectedTab() === tab.key"
                    class="tp__tab"
                    [class.tp__tab--active]="selectedTab() === tab.key"
                    [attr.title]="guideTab(t) === tab.key ? (stageGuide(t)?.lineKey ?? '' | translate) : null">
              {{ tab.label }}
              @if (guideTab(t) === tab.key) {
                <ds-icon class="tp__tab-flag" name="error" [size]="16" aria-hidden="true" />
                <span class="tp__sr">{{ stageGuide(t)?.lineKey ?? '' | translate }}</span>
              }
              @if (tab.count !== undefined && tab.count > 0) {
                <span class="tp__tab-count ds-tabular">{{ tab.count }}</span>
              }
            </button>
          }
        </nav>

        <div class="tp__body" [class.tp__body--split]="wide()">
          <div class="tp__main">
          @switch (selectedTab()) {
            @case ('overview') {
              <section class="tp__sec">
                <!-- What the task says — the description, why it exists, what done
                     looks like, the brief from unpack. This is what a reader
                     opened the panel for, so it leads Overview rather than
                     hiding in Details; past 18rem (12rem on a phone) it clamps behind "show all"
                     so a long brief can't push the actions off the screen. -->
                @if (editingContent()) {
                  <form class="tp__form tp__content-form" (submit)="commitContent(t, $event)">
                    <div class="tp__field" [dsFieldHelp]="'createTask.hints.description' | translate">
                      <span class="ds-caption">{{ 'task.fields.description' | translate }}<ds-help-tip /></span>
                      <ds-rich-textarea [(ngModel)]="contentDraft.description" name="cDescription"
                                        [placeholder]="'createTask.descriptionPlaceholder' | translate"
                                        (filesPasted)="attachPasted(t, $event)" />
                    </div>
                    <label class="tp__field" [dsFieldHelp]="'fieldHelp.taskPanel.why' | translate">
                      <span class="ds-caption">{{ 'task.fields.why' | translate }}<ds-help-tip /></span>
                      <textarea [(ngModel)]="contentDraft.why" name="cWhy" rows="2"
                                [required]="t.isUnpacked"
                                class="tp__input tp__textarea"></textarea>
                    </label>
                    <label class="tp__field" [dsFieldHelp]="'fieldHelp.taskPanel.successCriteria' | translate">
                      <span class="ds-caption">{{ 'task.fields.successCriteria' | translate }}<ds-help-tip /></span>
                      <textarea [(ngModel)]="contentDraft.successCriteria" name="cSuccess" rows="2"
                                [required]="t.isUnpacked"
                                class="tp__input tp__textarea"></textarea>
                    </label>
                    <div class="tp__dr-actions">
                      <ds-button type="submit" variant="primary" size="sm" [loading]="busy()">
                        {{ 'common.save' | translate }}
                      </ds-button>
                      <ds-button type="button" variant="ghost" size="sm" (click)="cancelContent()">
                        {{ 'common.cancel' | translate }}
                      </ds-button>
                    </div>
                  </form>
                } @else if (hasContent(t)) {
                  <div class="tp__content"
                       [class.tp__content--clamped]="contentOverflows() && !contentExpanded()">
                    <div class="tp__content-inner" #contentInner>
                    @if (t.description) {
                      <div>
                        <div class="ds-caption">{{ 'task.fields.description' | translate }}</div>
                        <!-- [innerHTML] runs through Angular's built-in DOM
                             sanitiser so any <script>/on*-handler injection
                             from a malicious payload is stripped at render. -->
                        <div class="tp__rich ds-rich" [innerHTML]="describedHtml(t.description)"
                             (click)="onRichClick($event)"></div>
                      </div>
                    }

                    <!-- Purpose and definition-of-done. Required at unpack, not
                         at create, so a fresh task legitimately has neither and
                         this renders nothing rather than two empty callouts. -->
                    @if (t.why || t.successCriteria) {
                      <div class="tp__why-body">
                        @if (t.why) {
                          <div class="tp__callout tp__callout--why">
                            <div class="ds-caption tp__callout-title">{{ 'task.fields.why' | translate }}<ds-help-tip [text]="'fieldHelp.taskPanel.why' | translate" /></div>
                            <p class="tp__callout-text">{{ t.why }}</p>
                          </div>
                        }
                        @if (t.successCriteria) {
                          <div class="tp__callout tp__callout--success">
                            <div class="ds-caption tp__callout-title">{{ 'task.fields.successCriteria' | translate }}<ds-help-tip [text]="'fieldHelp.taskPanel.successCriteria' | translate" /></div>
                            <p class="tp__callout-text">{{ t.successCriteria }}</p>
                          </div>
                        }
                      </div>
                    }

                    @if ((t.targetMetrics?.length ?? 0) > 0) {
                      <div class="tp__metric">
                        <ds-icon name="flag" [size]="16" class="tp__metric-icon" />
                        <span class="ds-caption">{{ 'task.fields.targetMetric' | translate }}<ds-help-tip [text]="'fieldHelp.task.targetMetric' | translate" />:</span>
                        <span class="tp__metric-value ds-tabular">
                          @for (m of t.targetMetrics!; track $index; let last = $last) {
                            <strong>{{ m.name }}</strong>@if (m.value) {
                              — {{ m.value }}@if (m.unit) { {{ m.unit }} }
                            }@if (!last) {; }
                          }
                        </span>
                      </div>
                    }

                    @if (t.learningNote) {
                      <div class="tp__callout tp__callout--learning">
                        <div class="ds-caption tp__callout-title">
                          <ds-icon name="school" [size]="14" />
                          {{ 'taskPanel.learning.label' | translate }}<ds-help-tip [text]="'fieldHelp.task.learning' | translate" />
                        </div>
                        <p class="tp__callout-text">{{ t.learningNote }}</p>
                      </div>
                    }

                    <!-- The unpack payload, read-only, for whoever has to act on
                         it. These four fields are written BY a chief FOR the
                         assignee, and they used to live only inside the
                         chief-gated Unpack tab — so the person doing the work
                         could never read their own instructions. -->
                    @if (t.isUnpacked) {
                      <div class="tp__brief">
                        <div class="ds-caption tp__brief-head">
                          <ds-icon name="menu_book" [size]="14" />
                          {{ 'taskPanel.unpack.briefTitle' | translate }}
                        </div>
                        @if (t.howTo) {
                          <div class="tp__brief-row" [dsFieldHelp]="'fieldHelp.task.howTo' | translate">
                            <div class="ds-caption">{{ 'taskPanel.unpack.labelHowTo' | translate }}<ds-help-tip /></div>
                            <p class="tp__text">{{ t.howTo }}</p>
                          </div>
                        }
                        @if (t.resources) {
                          <div class="tp__brief-row" [dsFieldHelp]="'fieldHelp.task.resources' | translate">
                            <div class="ds-caption">{{ 'taskPanel.unpack.labelResources' | translate }}<ds-help-tip /></div>
                            <p class="tp__text">{{ t.resources }}</p>
                          </div>
                        }
                        @if (t.reportTo) {
                          <div class="tp__brief-row" [dsFieldHelp]="'fieldHelp.task.reportTo' | translate">
                            <div class="ds-caption">{{ 'taskPanel.unpack.labelReportTo' | translate }}<ds-help-tip /></div>
                            <p class="tp__text">{{ t.reportTo }}</p>
                          </div>
                        }
                      </div>
                    }
                    </div>
                  </div>
                  @if (contentOverflows() || canEdit(t)) {
                    <div class="tp__content-actions">
                      @if (contentOverflows()) {
                        <button type="button" class="tp__content-more"
                                [attr.aria-expanded]="contentExpanded()"
                                (click)="contentExpanded.set(!contentExpanded())">
                          <ds-icon [name]="contentExpanded() ? 'expand_less' : 'expand_more'" [size]="16" />
                          {{ (contentExpanded() ? 'taskPanel.content.less' : 'taskPanel.content.more') | translate }}
                        </button>
                      }
                      @if (canEdit(t)) {
                        <button type="button" class="tp__content-more" (click)="startEditContent(t)">
                          <ds-icon name="edit" [size]="16" />
                          {{ 'common.edit' | translate }}
                        </button>
                      }
                    </div>
                  }
                } @else if (canEdit(t)) {
                  <button type="button" class="tp__content-more" (click)="startEditContent(t)">
                    <ds-icon name="add" [size]="16" />
                    {{ 'taskPanel.content.add' | translate }}
                  </button>
                }

                @if (!wide()) {
                  <ng-container *ngTemplateOutlet="propsTpl; context: { $implicit: t }" />
                }

                <!-- A job split between people: who does which part. -->
                <op-task-parts [task]="t" [canAdd]="canAddParts(t)" [canFinish]="canFinishParts(t)"
                               (open)="openParent($event)" (finish)="finishFromParts(t)" />

                <!-- Deadline change requests. Since authority to move a
                     deadline left the assignee, this is the only route they
                     have; both halves existed on the server and in the store
                     but had no UI at all, so the ask was unreachable and the
                     decision invisible. -->
                <!-- Acceptance: who it still waits for; why it came back. -->
                @if (t.status === 'awaiting_acceptance') {
                  <div class="tp__callout tp__callout--accept">
                    <div class="ds-caption tp__callout-title">
                      <ds-icon name="how_to_reg" [size]="14" />
                      {{ 'taskPanel.acceptance.waitingTitle' | translate:{ round: acceptanceRoundOf(t) } }}
                    </div>
                    <p class="tp__callout-text">
                      {{ 'taskPanel.acceptance.waitingFor' | translate:{ who: pendingNames(t) } }}
                    </p>
                  </div>
                }
                @if (returnOf(t); as rt) {
                  <div class="tp__callout tp__callout--blocked">
                    <div class="ds-caption tp__callout-title">
                      <ds-icon name="undo" [size]="14" />
                      {{ 'taskPanel.acceptance.returnedTitle' | translate:{ who: rt.byName || rt.by } }}
                      · {{ ('acceptance.reason.' + rt.reason) | translate }}
                    </div>
                    <p class="tp__callout-text">{{ rt.note }}</p>
                  </div>
                }
                @if (editResetsAcceptance(t)) {
                  <div class="tp__callout tp__callout--info">
                    <p class="tp__callout-text">
                      <ds-icon name="info" [size]="14" />
                      {{ 'taskPanel.acceptance.editWarning' | translate }}
                    </p>
                  </div>
                }
                @if ((t.acceptance ?? []).length > 0) {
                  <details class="tp__acc-log">
                    <summary class="ds-caption">
                      {{ 'taskPanel.acceptance.logTitle' | translate:{ rounds: acceptanceRoundOf(t), returns: t.acceptanceReturns ?? 0 } }}
                    </summary>
                    <ol class="tp__acc-list">
                      @for (e of t.acceptance; track $index) {
                        <li class="tp__acc-row">
                          <span class="tp__acc-round">#{{ e.round }}</span>
                          <ds-icon [name]="acceptanceIcon(e)" [size]="14" />
                          @if (e.kind === 'sent' && e.edited?.length) {
                            <span>{{ 'taskPanel.acceptance.event.sentEdited' | translate:{ fields: fieldNames(e.edited) } }}</span>
                          } @else {
                            <span>{{ ('taskPanel.acceptance.event.' + e.kind) | translate:{ who: e.byName || e.by } }}</span>
                          }
                          @if (e.reason) { <span class="tp__acc-reason">· {{ ('acceptance.reason.' + e.reason) | translate }}</span> }
                          <span class="tp__acc-at">{{ e.at | date:'d MMM, HH:mm' }}</span>
                          @if (e.note) { <p class="tp__acc-note">{{ e.note }}</p> }
                        </li>
                      }
                    </ol>
                  </details>
                }

                @if (pendingDeadline(t); as dr) {
                  <div class="tp__callout tp__callout--info">
                    <div class="ds-caption tp__callout-title">
                      <ds-icon name="schedule" [size]="14" />
                      {{ 'taskPanel.deadlineRequest.pendingTitle' | translate }}
                    </div>
                    <p class="tp__callout-text">
                      {{ 'taskPanel.deadlineRequest.pendingBody' | translate:{
                           who: dr.requesterName || dr.requestedBy,
                           date: (dr.proposedDeadline | date:'d MMM yyyy, HH:mm') || ''
                         } }}
                    </p>
                    <p class="tp__text">{{ dr.reason }}</p>
                    @if (canDecideDeadline(t)) {
                      <div class="tp__dr-actions">
                        <ds-button variant="primary" size="sm" [disabled]="busy()"
                                   (click)="decideDeadline(t, dr.id, true)">
                          <ds-icon ds-button-leading name="check" [size]="16" />
                          {{ 'taskPanel.deadlineRequest.approve' | translate }}
                        </ds-button>
                        <ds-button variant="secondary" size="sm" [disabled]="busy()"
                                   (click)="decideDeadline(t, dr.id, false)">
                          {{ 'taskPanel.deadlineRequest.reject' | translate }}
                        </ds-button>
                      </div>
                    }
                  </div>
                }

                @if (t.status === 'blocked' && t.blockedReason) {
                  <div class="tp__callout tp__callout--blocked" [dsFieldHelp]="'fieldHelp.task.blockedReason' | translate">
                    <div class="ds-caption tp__callout-title">{{ 'taskPanel.labels.blockedReason' | translate }}<ds-help-tip /></div>
                    <p class="tp__callout-text">{{ t.blockedReason }}</p>
                    @if (canProgress(t)) {
                      <button type="button" class="tp__content-more" [disabled]="busy()" (click)="editBlockedReason(t)">
                        <ds-icon name="edit" [size]="16" />
                        {{ 'common.edit' | translate }}
                      </button>
                    }
                  </div>
                }

                <!-- Checklist: interactive when the caller has manage
                     rights, read-only otherwise. Always rendered when
                     either steps exist OR the user can add one. -->
                @if (t.steps.length > 0 || canManage(t)) {
                  <div class="tp__steps-wrap">
                    <div class="ds-caption tp__steps-head">
                      <ds-icon name="checklist" [size]="14" />
                      <span>{{ 'taskPanel.checklist.heading' | translate }}</span>
                      <ds-help-tip [text]="'fieldHelp.task.checklist' | translate" />
                      @if (t.steps.length > 0) {
                        <span class="tp__steps-count ds-tabular">
                          {{ 'taskPanel.labels.stepsCount' | translate:{ done: doneCount(t), total: t.steps.length } }}
                        </span>
                      }
                    </div>

                    @if (t.steps.length === 0) {
                      <p class="tp__steps-empty ds-hint">
                        {{ 'taskPanel.checklist.empty' | translate }}
                      </p>
                    } @else {
                      <ul class="tp__steps"
                          cdkDropList
                          [cdkDropListDisabled]="!canManage(t)"
                          (cdkDropListDropped)="onStepDrop(t, $event)">
                        @for (s of t.steps; track s.id) {
                          <li class="tp__step" cdkDrag [cdkDragDisabled]="!canManage(t)">
                            @if (canManage(t)) {
                              <span class="tp__step-grip" cdkDragHandle
                                    [attr.aria-label]="'taskPanel.checklist.dragLabel' | translate">
                                <ds-icon name="drag_indicator" [size]="14" />
                              </span>
                            }
                            <button type="button"
                                    class="tp__step-check"
                                    [class.tp__step-check--on]="s.done"
                                    [disabled]="!mayTickSteps(t) || stepBusy() === s.id"
                                    [dsTooltip]="!mayTickSteps(t) ? ('disabledReason.notTaskManager' | translate) : null"
                                    (click)="toggleStepDone(t, s)"
                                    [attr.aria-label]="(s.done ? 'taskPanel.checklist.uncheck' : 'taskPanel.checklist.check') | translate">
                              <ds-icon
                                [name]="s.done ? 'check_circle' : 'radio_button_unchecked'"
                                [size]="16"
                              />
                            </button>

                            @if (editingStepId() === s.id) {
                              <input class="tp__step-edit"
                                     [(ngModel)]="editingStepTitle"
                                     (keyup.enter)="commitEditStep(t, s)"
                                     (keydown.escape)="cancelEditStep(); $event.stopPropagation()"
                                     (blur)="commitEditStep(t, s)"
                                     #stepEditInput
                                     autofocus />
                            } @else {
                              <span class="tp__step-text"
                                    [class.tp__step-text--done]="s.done"
                                    [class.tp__step-text--editable]="canManage(t)"
                                    (click)="canManage(t) && startEditStep(s)">
                                {{ s.title }}
                              </span>
                            }

                            @if (canManage(t) && editingStepId() !== s.id) {
                              <button type="button"
                                      class="tp__step-del"
                                      [disabled]="stepBusy() === s.id"
                                      (click)="removeStep(t, s)"
                                      [attr.aria-label]="'taskPanel.checklist.delete' | translate">
                                <ds-icon name="close" [size]="14" />
                              </button>
                            }
                          </li>
                        }
                      </ul>
                    }

                    @if (canManage(t)) {
                      <form class="tp__step-add" (submit)="addStep(t); $event.preventDefault()">
                        <ds-icon name="add" [size]="14" />
                        <input class="tp__step-add-input"
                               [(ngModel)]="newStepTitle"
                               name="newStep"
                               [placeholder]="'taskPanel.checklist.addPlaceholder' | translate"
                               [disabled]="newStepBusy()" />
                      </form>
                    }
                  </div>
                }

                <!-- Checkpoints: the intermediate dates set at unpack. Visible,
                     not behind Task details — reaching one is something the
                     assignee does, and it used to sit collapsed and
                     read-only, so nobody could tell how to mark one. -->
                @if ((t.checkpoints?.length ?? 0) > 0) {
                  <div class="tp__steps-wrap">
                    <div class="ds-caption tp__steps-head">
                      <ds-icon name="flag" [size]="14" />
                      <span>{{ 'taskPanel.unpack.checkpointsLabel' | translate }}</span>
                      <ds-help-tip [text]="'fieldHelp.task.checkpoints' | translate" />
                      <span class="tp__steps-count ds-tabular">{{ cpDoneCount(t) }}/{{ t.checkpoints!.length }}</span>
                    </div>
                    @if (canProgress(t)) {
                      <p class="tp__steps-empty ds-hint">{{ 'taskPanel.checkpoints.hint' | translate }}</p>
                    }
                    <ul class="tp__steps">
                      @for (cp of t.checkpoints!; track cp.id) {
                        <li class="tp__step">
                          <button type="button"
                                  class="tp__step-check"
                                  [class.tp__step-check--on]="!!cp.doneAt"
                                  [disabled]="!mayProgress(t) || cpBusy() === cp.id"
                                  [dsTooltip]="!mayProgress(t) ? ('disabledReason.notWorkingOnTask' | translate) : null"
                                  (click)="toggleCheckpoint(t, cp)"
                                  [attr.aria-label]="(cp.doneAt ? 'taskPanel.checklist.uncheck' : 'taskPanel.checklist.check') | translate">
                            <ds-icon [name]="cp.doneAt ? 'check_circle' : 'radio_button_unchecked'" [size]="16" />
                          </button>
                          <span class="tp__cp-date ds-tabular" [class.tp__cp-date--overdue]="cpOverdue(cp)">
                            {{ cp.date | date:'d MMM' }}
                          </span>
                          <span class="tp__step-text" [class.tp__step-text--done]="!!cp.doneAt">{{ cp.what }}</span>
                          @if (cp.doneAt) {
                            <span class="tp__cp-done-at ds-caption"
                                  [title]="'taskPanel.checkpoints.doneAt' | translate: { date: (cp.doneAt | date:'d MMM, HH:mm') }">
                              {{ cp.doneAt | date:'d MMM' }}
                            </span>
                          }
                        </li>
                      }
                    </ul>
                  </div>
                }

                <!-- The clock: starting it is the most frequent action on a task in
                     flight, so it is a bar of its own on Overview — start (or the
                     running time and stop), the total, and a pencil to log time by
                     hand. The log itself is on Details. -->
                @if (mayProgress(t) || t.timeSpentMinutes) {
                  <div class="tp__timebar" [class.tp__timebar--live]="!!myTimer(t)"
                       [class.tp__timebar--plain]="!mayProgress(t)">
                    <div class="tp__timebar-row">
                      @if (mayProgress(t)) {
                        @if (myTimer(t); as tm) {
                          <span class="tp__time-dot" aria-hidden="true"></span>
                          <span class="tp__time-elapsed ds-tabular">{{ elapsedOf(tm.startedAt) }}</span>
                          @if (!stopOpen()) {
                            <ds-button variant="primary" size="sm" [disabled]="busy()"
                                       (click)="stopOpen.set(true)">
                              <ds-icon ds-button-leading name="stop_circle" [size]="16" />
                              {{ 'taskPanel.time.stop' | translate }}
                            </ds-button>
                          }
                        } @else {
                          <ds-button variant="secondary" size="sm" [disabled]="busy()"
                                     (click)="beginTimer(t)">
                            <ds-icon ds-button-leading name="play_circle" [size]="16" />
                            {{ 'taskPanel.time.startWork' | translate }}
                          </ds-button>
                        }
                      }
                      @if (!mayProgress(t)) {
                        <span class="tp__timebar-label">{{ 'taskPanel.time.total' | translate }}</span>
                      }
                      <span class="tp__timebar-total ds-tabular"
                            [attr.title]="'taskPanel.time.total' | translate">
                        <ds-icon name="timer" [size]="14" />
                        {{ t.timeSpentMinutes ? fmtMinutes(t.timeSpentMinutes) : '0' }}
                      </span>
                      @if (canProgress(t) && !myTimer(t)) {
                        <button type="button" class="tp__timebar-btn"
                                [class.tp__timebar-btn--on]="manualOpen()"
                                (click)="manualOpen.set(!manualOpen())"
                                [attr.aria-pressed]="manualOpen()"
                                [attr.aria-label]="'taskPanel.time.addManually' | translate"
                                [dsTooltip]="'taskPanel.time.addManually' | translate">
                          <ds-icon name="edit" [size]="16" />
                        </button>
                      }
                    </div>
                    @if (mayProgress(t) && myTimer(t) && stopOpen()) {
                      <form class="tp__time-form" (submit)="submitStop(t, $event)">
                        <input class="tp__time-note"
                               [(ngModel)]="stopComment" name="stopComment"
                               [placeholder]="'taskPanel.time.commentPlaceholder' | translate"
                               autofocus />
                        <ds-button type="submit" variant="primary" size="sm" [disabled]="busy()">
                          {{ 'taskPanel.time.stopAndSave' | translate }}
                        </ds-button>
                        <button type="button" class="tp__time-link" [disabled]="busy()"
                                (click)="discardTimer(t)">
                          {{ 'taskPanel.time.discard' | translate }}
                        </button>
                      </form>
                    }
                    @if (canProgress(t) && !myTimer(t) && manualOpen()) {
                      <!-- Common amounts first: most entries are one of
                           these, and a tap beats typing anything at all. -->
                      <div class="tp__time-quick">
                        @for (q of quickAmounts; track q) {
                          <button type="button" class="tp__time-chip"
                                  [class.tp__time-chip--on]="manualMinutes() === q"
                                  (click)="setManualAmount(q)">
                            {{ fmtMinutes(q) }}
                          </button>
                        }
                      </div>
                      <form class="tp__time-form" (submit)="submitManual(t, $event)">
                        <span class="tp__time-spin">
                          <input class="tp__time-num" type="number" inputmode="numeric"
                                 [(ngModel)]="manual.hours" name="timeHours"
                                 min="0" max="24" step="1"
                                 [attr.aria-label]="'taskPanel.time.hours' | translate" />
                          <span class="tp__time-unit">{{ 'taskPanel.time.unitHours' | translate }}</span>
                          <input class="tp__time-num" type="number" inputmode="numeric"
                                 [(ngModel)]="manual.minutes" name="timeMinutes"
                                 min="0" max="59" step="5"
                                 [attr.aria-label]="'taskPanel.time.minutes' | translate" />
                          <span class="tp__time-unit">{{ 'taskPanel.time.unitMinutes' | translate }}</span>
                        </span>
                        <input class="tp__time-note"
                               [(ngModel)]="manual.comment" name="timeComment"
                               [placeholder]="'taskPanel.time.commentPlaceholder' | translate" />
                        <ds-button type="submit" variant="primary" size="sm"
                                   [disabled]="busy() || manualMinutes() === 0"
                                   [disabledReason]="manualMinutes() === 0 ? ('disabledReason.durationRequired' | translate) : null">
                          {{ 'taskPanel.time.save' | translate }}
                        </ds-button>
                      </form>
                    }
                  </div>
                }

                <!-- Attached files — screenshots and documents are part of what the
                     task says, so they sit in Overview: pictures as a grid that
                     opens the viewer, the rest as rows. Whoever progresses the task
                     attaches (files/parent.go). -->
                @if (taskFiles().length > 0 || canProgress(t)) {
                  <div class="tp__divider">
                    <div class="ds-caption tp__caption-row">
                      <ds-icon name="attach_file" [size]="14" />
                      {{ 'taskPanel.labels.attachments' | translate }}
                      @if (taskFiles().length > 0) {
                        <span class="tp__subtasks-count ds-tabular">{{ taskFiles().length }}</span>
                      }
                      @if (taskFiles().length > 1) {
                        <button type="button" class="tp__files-all" (click)="downloadAllFiles(t)"
                                [disabled]="downloadingAll()"
                                [attr.aria-label]="'taskPanel.files.downloadAll' | translate">
                          <ds-icon [name]="downloadingAll() ? 'progress_activity' : 'download'" [size]="16" />
                          <span>{{ 'taskPanel.files.downloadAll' | translate }}</span>
                        </button>
                      }
                    </div>
                    <ds-file-drop
                      scope="task"
                      [scopeRef]="t.id"
                      [compact]="true"
                      [files]="taskFiles()"
                      [currentUserEmail]="session.user()?.email || ''"
                      [disabled]="!canProgress(t)"
                      (uploaded)="onFileUploaded($event)"
                      (deleted)="onFileDeleted($event)" />
                  </div>
                }

              </section>
            }

            @case ('details') {
              <!-- Reference rather than action or content: links, run, project,
                   dependencies, participants, hierarchy, time log, kudos. -->
              <section class="tp__sec tp__details">
                <ng-container *ngTemplateOutlet="detailsTpl; context: { $implicit: t }" />
              </section>
            }

            @case ('activity') {
              <section class="tp__sec">
                <!-- Composer. A comment, a check-in and an escalation are three
                     things you can add to a task, and they used to be three tabs —
                     so seeing what happened meant knowing which of them an event
                     had been filed under. One selector, one feed below it. Only the
                     kinds the caller may actually post are offered: a check-in is a
                     progress report (CanProgressTask), the other two follow
                     readability, matching the server. -->
                <!-- Reading through a visibility level adds no voice, except that a
                     chief who sees a task may comment (auth.CanCommentTask). -->
                @if (canComment(t) && composerOptions(t).length > 1) {
                  <div class="tp__composer-row">
                    <ds-seg class="tp__composer-pick"
                            [inline]="true"
                            [options]="composerOptions(t)"
                            [value]="composer()"
                            [ariaLabel]="'taskPanel.activity.composerLabel' | translate"
                            (change)="composer.set($any($event))" />
                    <ds-help-tip [text]="'fieldHelp.taskPanel.composer' | translate" />
                  </div>
                }

                @if (canComment(t)) {
                @switch (composer()) {
                  @case ('checkin') {
                    <form (submit)="submitCheckin(t, $event)" class="tp__form">
                      <label class="tp__field" [dsFieldHelp]="'fieldHelp.task.checkin.progress' | translate">
                        <span class="ds-caption">{{ 'taskPanel.checkin.progress' | translate }} *<ds-help-tip /></span>
                        <textarea required [(ngModel)]="ck.progress" name="progress" rows="2"
                                  [placeholder]="'taskPanel.checkin.progressPlaceholder' | translate"
                                  class="tp__input tp__textarea"></textarea>
                      </label>
                      <label class="tp__field" [dsFieldHelp]="'fieldHelp.task.checkin.nextStep' | translate">
                        <span class="ds-caption">{{ 'taskPanel.checkin.nextStep' | translate }} *<ds-help-tip /></span>
                        <input required [(ngModel)]="ck.nextStep" name="nextStep"
                               [placeholder]="'taskPanel.checkin.nextStepPlaceholder' | translate"
                               class="tp__input" />
                      </label>
                      <div class="tp__grid-2">
                        <label class="tp__field" [dsFieldHelp]="'fieldHelp.task.checkin.metric' | translate">
                          <span class="ds-caption">{{ 'taskPanel.checkin.metric' | translate }}<ds-help-tip /></span>
                          <input [(ngModel)]="ck.metric" name="metric" class="tp__input" />
                        </label>
                        <label class="tp__field" [dsFieldHelp]="'fieldHelp.task.checkin.blockers' | translate">
                          <span class="ds-caption">{{ 'taskPanel.checkin.blockers' | translate }}<ds-help-tip /></span>
                          <input [(ngModel)]="ck.blockers" name="blockers" class="tp__input" />
                        </label>
                      </div>
                      <ds-button type="submit" [block]="true" [loading]="busy()" variant="primary" size="sm">
                        {{ 'taskPanel.checkin.add' | translate }}
                      </ds-button>
                    </form>
                  }
                  @case ('escalation') {
                    <form (submit)="submitEscalation(t, $event)" class="tp__form">
                      <div class="tp__levels" [dsFieldHelp]="'fieldHelp.task.escalation.level' | translate">
                        @for (l of levels; track l) {
                          <button type="button" (click)="setEscLevel(l)"
                                  class="tp__level"
                                  [class.tp__level--on]="esc.level === l">
                            L{{ l }}
                          </button>
                        }
                        <ds-help-tip />
                      </div>
                      <label class="tp__field" [dsFieldHelp]="'fieldHelp.task.escalation.reason' | translate">
                        <span class="ds-caption">{{ 'taskPanel.escalation.reason' | translate }} *<ds-help-tip /></span>
                        <textarea required [(ngModel)]="esc.reason" name="reason" rows="2"
                                  [placeholder]="'taskPanel.escalation.reasonPlaceholder' | translate"
                                  class="tp__input tp__textarea"></textarea>
                      </label>
                      <ds-button type="submit" [block]="true" [loading]="busy()" variant="danger" size="sm">
                        {{ 'taskPanel.escalation.submit' | translate:{ level: esc.level } }}
                      </ds-button>
                    </form>
                  }
                  @default {
                    <form (submit)="submitComment(t, $event)" class="tp__form">
                      <div class="tp__mention-wrap">
                        <textarea [(ngModel)]="cmt.text" name="text" rows="2"
                                  (input)="onCommentInput($event)"
                                  (paste)="mayProgress(t) && onCommentPaste($event)"
                                  (blur)="closeMentionPicker()"
                                  (keydown.escape)="onCommentEscape($event)"
                                  [placeholder]="'taskPanel.activity.commentPlaceholder' | translate"
                                  class="tp__input tp__textarea"></textarea>
                        @if (mentionPicker(); as picker) {
                          @if (mentionMatches(t).length > 0) {
                            <ul class="tp__mention-picker" (mousedown)="$event.preventDefault()">
                              @for (p of mentionMatches(t); track p.email) {
                                <li>
                                  <button type="button" class="tp__mention-row"
                                          (click)="pickMention(p, t)">
                                    <span class="tp__mention-name">{{ p.name }}</span>
                                    <span class="tp__mention-email">{{ p.email }}</span>
                                  </button>
                                </li>
                              }
                            </ul>
                          }
                        }
                      </div>
                      <!-- Pending file blobs that will be uploaded with
                           the comment. Local state only; backend doesn't
                           know about them until comment is created and
                           we POST each to /files with scope=comment. -->
                      <ng-container *ngTemplateOutlet="cmtPending" />
                      <div class="tp__form-actions">
                        <!-- Attaching is progress on the task (files/parent.go):
                             a reader who may comment does not get the button. -->
                        @if (mayProgress(t)) {
                          <label class="tp__attach-btn"
                                 [attr.title]="'taskPanel.activity.attachHint' | translate">
                            <ds-icon name="attach_file" [size]="16" />
                            <span>{{ 'taskPanel.activity.attach' | translate }}</span>
                            <input type="file" multiple
                                   [accept]="fileAccept"
                                   (change)="onPickCommentFiles($event)" />
                          </label>
                        }
                        <ds-button type="submit" [loading]="busy()" variant="primary" size="sm"
                                   [disabled]="!cmt.text.trim() && cmt.pendingFiles.length === 0"
                                   [disabledReason]="('disabledReason.commentRequired' | translate)">
                          {{ 'taskPanel.activity.addComment' | translate }}
                        </ds-button>
                      </div>
                    </form>
                  }
                }
                }


                @if (partsFor(t).length > 0) {
                  <ds-seg class="tp__activity-filter" [inline]="true"
                          [options]="activityFilterOptions(t)" [value]="activityFilter()"
                          [ariaLabel]="'taskParts.activity.filter' | translate"
                          (change)="activityFilter.set($any($event))" />
                }
                <!-- A day header, then one row per event: the time alone in a
                     narrow column, then who and what they did in plain text,
                     the task's status at the time as a small tag. -->
                <div class="tp__act">
                  @for (day of timelineDays(t); track day.day) {
                    <h4 class="tp__act-day">{{ dayDate(day.day) | date:'EEEE, d MMMM yyyy' }}</h4>
                    <ol class="tp__act-list">
                      @for (item of day.items; track $index) {
                        <li class="tp__act-row"
                            [class.tp__act-row--esc]="item.kind === 'escalation'"
                            [class.tp__act-row--esc-l3]="item.escalation?.level === 3"
                            [class.tp__act-row--esc-l2]="item.escalation?.level === 2"
                            [class.tp__act-row--esc-l1]="item.escalation?.level === 1">
                          <time class="tp__act-time ds-tabular" [attr.datetime]="item.at">{{ item.at | date:'HH:mm' }}</time>
                          <div class="tp__act-body">
                            @switch (item.kind) {
                              @case ('comment') {
                                <div class="tp__act-line">
                                  <span class="tp__act-who">{{ item.name || item.author }}</span>
                                  <span>— {{ 'taskPanel.activity.did.comment' | translate }}</span>
                                  @if (item.edited) {
                                    <span class="tp__entry-edited">{{ 'taskPanel.comments.edited' | translate }}</span>
                                  }
                                  <ng-container *ngTemplateOutlet="cmtActions; context: { $implicit: t, id: item.id, author: item.author, text: item.text }" />
                                </div>
                                @if (editingCommentId() === item.id) {
                                  <ng-container *ngTemplateOutlet="cmtEdit; context: { $implicit: t }" />
                                } @else if (item.text) {
                                  <p class="tp__entry-body">@for (part of renderCommentParts(item.text); track $index) {
                                    @if (part.kind === 'mention') {
                                      <span class="tp__mention">{{ part.value }}</span>
                                    } @else if (part.kind === 'task') {
                                      <a class="tp__taskref" [routerLink]="taskRefPath(part.value)">{{ part.value }}</a>
                                    } @else if (part.kind === 'url') {
                                      <a class="tp__taskref tp__url" [href]="part.value" target="_blank" rel="noopener noreferrer">{{ part.value }}</a>
                                    } @else {
                                      <span>{{ part.value }}</span>
                                    }
                                  }</p>
                                }
                                <ng-container *ngTemplateOutlet="cmtFiles; context: { $implicit: item.id }" />
                              }
                              @case ('checkin') {
                                <div class="tp__act-line">
                                  <span class="tp__act-who">{{ item.checkin!.name || item.checkin!.author }}</span>
                                  <span>— {{ 'taskPanel.activity.did.checkin' | translate }}</span>
                                </div>
                                <p class="tp__entry-body">{{ item.checkin!.progress }}</p>
                                <p class="tp__entry-meta">
                                  <ds-icon name="arrow_forward" [size]="12" />
                                  {{ item.checkin!.nextStep }}
                                </p>
                                @if (item.checkin!.metric) {
                                  <p class="tp__entry-aside">
                                    {{ 'taskPanel.checkin.fmtMetric' | translate:{ value: item.checkin!.metric } }}
                                  </p>
                                }
                                @if (item.checkin!.blockers) {
                                  <p class="tp__entry-aside tp__entry-aside--bad">
                                    {{ 'taskPanel.checkin.fmtBlockers' | translate:{ value: item.checkin!.blockers } }}
                                  </p>
                                }
                              }
                              @case ('escalation') {
                                <div class="tp__act-line">
                                  <span class="tp__entry-level">L{{ item.escalation!.level }}</span>
                                  <span class="tp__act-who">{{ item.escalation!.initiatorName || item.escalation!.initiator }}</span>
                                  <span>— {{ 'taskPanel.activity.did.escalation' | translate }}</span>
                                  @if (item.escalation!.initiator === systemInitiator) {
                                    <ds-chip variant="neutral" size="sm">
                                      {{ 'taskPanel.escalation.auto' | translate }}
                                    </ds-chip>
                                  }
                                </div>
                                <p class="tp__entry-body">{{ item.escalation!.reason }}</p>
                                @if (item.escalation!.resolvedAt) {
                                  <p class="tp__entry-resolved">
                                    <ds-icon name="check_circle" [size]="12" />
                                    {{ 'taskPanel.escalation.closed' | translate:{ at: (item.escalation!.resolvedAt | date:'d MMM, HH:mm') } }}
                                    @if (item.resolvedBySystem) {
                                      — {{ 'taskPanel.escalation.bySystem' | translate }}
                                    } @else if (item.resolvedBy) {
                                      — <span class="tp__act-who">{{ item.resolvedBy }}</span>
                                    }
                                  </p>
                                  @if (item.escalation!.resolution) {
                                    <p class="tp__entry-body">{{ item.escalation!.resolution }}</p>
                                  }
                                  @if (item.deadlineMove) {
                                    <p class="tp__entry-aside">
                                      {{ 'taskPanel.escalation.deadlineMove' | translate:{
                                           from: item.deadlineMove.from ? (item.deadlineMove.from | date:'dd.MM') : '—',
                                           to: item.deadlineMove.to | date:'dd.MM' } }}
                                    </p>
                                  }
                                } @else if (canResolve(t)) {
                                  <form (submit)="submitResolve(t, item.escalation!.id, item.escalation!.level, $event)" class="tp__resolve">
                                    <label class="tp__field" [dsFieldHelp]="'fieldHelp.task.escalation.resolution' | translate">
                                      <span class="ds-caption">{{ 'taskPanel.escalation.resolutionLabel' | translate }} *<ds-help-tip /></span>
                                      <textarea required rows="2"
                                                [(ngModel)]="resolveDraft(item.escalation!.id).resolution"
                                                [name]="'resolution-' + item.escalation!.id"
                                                [placeholder]="('taskPanel.escalation.resolutionPlaceholder.' + (item.escalation!.level <= 2 ? 'reschedule' : 'final')) | translate"
                                                class="tp__input tp__textarea"></textarea>
                                    </label>
                                    @if (item.escalation!.level <= 2) {
                                      <label class="tp__field" [dsFieldHelp]="'fieldHelp.task.escalation.newDeadline' | translate">
                                        <span class="ds-caption">{{ 'taskPanel.escalation.newDeadlineLabel' | translate }} *<ds-help-tip /></span>
                                        <input type="datetime-local" required
                                               [(ngModel)]="resolveDraft(item.escalation!.id).newDeadline"
                                               [name]="'newDeadline-' + item.escalation!.id"
                                               class="tp__input" />
                                      </label>
                                    }
                                    <ds-button type="submit" [block]="true" [loading]="busy()" variant="secondary" size="sm">
                                      {{ 'taskPanel.escalation.resolveSubmit' | translate }}
                                    </ds-button>
                                  </form>
                                }
                              }
                              @case ('part') {
                                <div class="tp__act-line">
                                  <span class="tp__act-who">{{ item.name || item.author }}</span>
                                  <span>—
                                    <button type="button" class="tp__part-link" (click)="openParent(item.part!.id)">{{ item.part!.title }}</button>:
                                    @switch (item.action) {
                                      @case ('created') { {{ 'taskParts.activity.created' | translate }} }
                                      @case ('moved') {
                                        {{ 'taskParts.activity.moved' | translate:{ to: (('task.status.' + item.to) | translate) } }}
                                      }
                                      @case ('deadline') {
                                        {{ 'taskParts.activity.deadline' | translate:{
                                             from: item.from ? (item.from | date:'dd.MM') : '—', to: item.to | date:'dd.MM' } }}
                                      }
                                      @case ('step') { {{ 'taskParts.activity.step' | translate:{ step: item.step } }} }
                                    }
                                  </span>
                                </div>
                                @if (item.reason && item.action !== 'created') { <p class="tp__act-note">{{ item.reason }}</p> }
                              }
                              @default {
                                <div class="tp__act-line">
                                  @if (item.author || item.name) {
                                    <span class="tp__act-who" [attr.title]="item.role ? (('taskPanel.activity.role.' + item.role) | translate) : null">{{ item.name || item.author }}</span>
                                    <span>—</span>
                                  }
                                  <span>{{ activityText(t, item) }}</span>
                                  @if (item.status) {
                                    <span class="tp__act-status">{{ ('task.status.' + item.status) | translate }}</span>
                                  }
                                </div>
                                @if (item.reason) { <p class="tp__act-note">{{ item.reason }}</p> }
                                @if (item.kind === 'field' && longField(item) && item.change?.to) {
                                  <p class="tp__act-note tp__act-quote">{{ quote(item.change!.to!) }}</p>
                                }
                              }
                            }
                          </div>
                        </li>
                      }
                    </ol>
                  } @empty {
                    <p class="tp__empty">{{ 'taskPanel.activity.empty' | translate }}</p>
                  }
                </div>
              </section>
            }

            @case ('unpack') {
              <section class="tp__sec">
                @if (canUnpack()) {
                  <div class="tp__callout tp__callout--info">
                    <p class="tp__callout-text">{{ 'taskPanel.unpack.intro' | translate }}</p>
                  </div>
                  <!-- AI draft: fills the form below from the task's own
                       content; nothing is saved until the submit button. -->
                  <!-- A closed task's text isn't sent to the model. -->
                  @if (aiReady() && !t.restricted && !t.projectRestricted) {
                    <div class="tp__ai">
                      <ds-ai-assist [models]="aiModels()" [(value)]="aiModel"
                                    [loading]="aiBusy()" [disabled]="busy()"
                                    label="taskPanel.unpack.ai.run"
                                    [hint]="aiUndo()?.taskId === t.id ? aiNote() : ('taskPanel.unpack.ai.hint' | translate)"
                                    (run)="suggestUnpack(t, $event)" />
                      @if (aiUndo()?.taskId === t.id) {
                        <ds-button variant="link" size="sm" (click)="undoSuggestion()">
                          <ds-icon ds-button-leading name="undo" [size]="14" />
                          {{ 'taskPanel.unpack.ai.undo' | translate }}
                        </ds-button>
                      }
                    </div>
                  }
                  <form (submit)="submitUnpack(t, $event)" class="tp__form">
                    <!-- Purpose and definition of done. Optional at create,
                         required here — so they must be fillable here, or a
                         task created without them could never be unpacked. -->
                    <label class="tp__field" [dsFieldHelp]="'fieldHelp.taskPanel.why' | translate">
                      <span class="ds-caption">{{ 'task.fields.why' | translate }} *<ds-help-tip /></span>
                      <textarea required [(ngModel)]="up.why" name="why" rows="2"
                                [placeholder]="'taskPanel.unpack.whyPlaceholder' | translate"
                                class="tp__input tp__textarea"></textarea>
                    </label>
                    <label class="tp__field" [dsFieldHelp]="'fieldHelp.taskPanel.successCriteria' | translate">
                      <span class="ds-caption">{{ 'task.fields.successCriteria' | translate }} *<ds-help-tip /></span>
                      <input required [(ngModel)]="up.successCriteria" name="successCriteria"
                             [placeholder]="'taskPanel.unpack.successCriteriaPlaceholder' | translate"
                             class="tp__input" />
                    </label>
                    <label class="tp__field" [dsFieldHelp]="'fieldHelp.task.howTo' | translate">
                      <span class="ds-caption">{{ 'taskPanel.unpack.labelHowTo' | translate }} *<ds-help-tip /></span>
                      <textarea required [(ngModel)]="up.howTo" name="howTo" rows="3"
                                [placeholder]="'taskPanel.unpack.howToPlaceholder' | translate"
                                class="tp__input tp__textarea"></textarea>
                    </label>
                    <label class="tp__field" [dsFieldHelp]="'fieldHelp.task.resources' | translate">
                      <span class="ds-caption">{{ 'taskPanel.unpack.labelResources' | translate }} *<ds-help-tip /></span>
                      <textarea required [(ngModel)]="up.resources" name="resources" rows="2"
                                [placeholder]="'taskPanel.unpack.resourcesPlaceholder' | translate"
                                class="tp__input tp__textarea"></textarea>
                    </label>
                    <label class="tp__field" [dsFieldHelp]="'fieldHelp.task.reportTo' | translate">
                      <span class="ds-caption">{{ 'taskPanel.unpack.labelReportTo' | translate }} *<ds-help-tip /></span>
                      <input required [(ngModel)]="up.reportTo" name="reportTo"
                             [placeholder]="'taskPanel.unpack.reportToPlaceholder' | translate"
                             class="tp__input" />
                    </label>

                    <div class="tp__field" [dsFieldHelp]="'fieldHelp.task.checkpoints' | translate">
                      <div class="tp__cp-head">
                        <span class="ds-caption">
                          {{ 'taskPanel.unpack.checkpointsLabel' | translate }}
                          @if (longTask(t)) { <span class="tp__cp-required">*</span> }
                          <ds-help-tip />
                        </span>
                        <button type="button" class="tp__cp-add" (click)="addCheckpoint()">
                          <ds-icon name="add" [size]="14" /> {{ 'taskPanel.unpack.checkpointsAdd' | translate }}
                        </button>
                      </div>
                      @if (longTask(t)) {
                        <p class="ds-hint tp__cp-hint">{{ 'taskPanel.unpack.checkpointsHint' | translate }}</p>
                      }
                      @for (cp of cpDrafts; let i = $index; track i) {
                        <div class="tp__cp-row">
                          <input type="date" required [(ngModel)]="cp.date" [name]="'cp-date-' + i" class="tp__input tp__cp-date" />
                          <input type="text" required [(ngModel)]="cp.what" [name]="'cp-what-' + i"
                                 [placeholder]="'taskPanel.unpack.checkpointWhatPlaceholder' | translate"
                                 class="tp__input tp__cp-what" />
                          <button type="button" class="tp__cp-remove" (click)="removeCheckpoint(i)" [attr.aria-label]="'common.delete' | translate">
                            <ds-icon name="close" [size]="14" />
                          </button>
                        </div>
                      }
                    </div>

                    <ds-button type="submit" [block]="true" [loading]="busy()" variant="primary" size="sm">
                      {{ (t.isUnpacked ? 'taskPanel.unpack.submitUpdate' : 'taskPanel.unpack.submit') | translate }}
                    </ds-button>
                  </form>

                  @if (t.isUnpacked) {
                    <div class="tp__divider tp__form">
                      <div>
                        <div class="ds-caption">{{ 'taskPanel.unpack.labelHowTo' | translate }}</div>
                        <p class="tp__text">{{ t.howTo }}</p>
                      </div>
                      <div>
                        <div class="ds-caption">{{ 'taskPanel.unpack.labelResources' | translate }}</div>
                        <p class="tp__text">{{ t.resources }}</p>
                      </div>
                      <div>
                        <div class="ds-caption">{{ 'taskPanel.unpack.labelReportTo' | translate }}</div>
                        <p class="tp__text">{{ t.reportTo }}</p>
                      </div>
                    </div>
                  }
                }
              </section>
            }
          }
          </div>
          <!-- Wide panel (expanded, from 1024px): properties and details in a
               column of their own, next to whatever tab is open. -->
          @if (wide()) {
            <aside class="tp__side" [attr.aria-label]="'taskPanel.tabs.details' | translate">
              <section class="tp__sec tp__details">
                <ng-container *ngTemplateOutlet="propsTpl; context: { $implicit: t }" />
                <ng-container *ngTemplateOutlet="detailsTpl; context: { $implicit: t }" />
              </section>
            </aside>
          }
        </div>
      } @else if (notFound()) {
        <div class="tp__missing" role="status">
          <ds-icon name="search_off" [size]="32" />
          <p class="ds-h3">{{ 'taskPanel.notFound.title' | translate }}</p>
          <p class="tp__missing-body">{{ 'taskPanel.notFound.body' | translate }}</p>
          <ds-button variant="secondary" size="sm" (click)="close.emit()">
            {{ 'common.close' | translate }}
          </ds-button>
        </div>
      } @else {
        <div class="tp__loading" role="status"
             [attr.aria-label]="'common.loading' | translate">
          <ds-skeleton width="62%" height="1.5rem" />
          <ds-skeleton width="40%" height="1rem" />
          <ds-skeleton width="100%" height="4.5rem" />
          <ds-skeleton width="100%" height="4.5rem" />
          <ds-skeleton width="78%" height="1rem" />
        </div>
      }
    </aside>
    @if (viewing(); as v) {
      <ds-image-viewer [images]="v.images" [index]="v.index" [open]="true" (closed)="viewing.set(null)" />
    }
    @if (reading(); as r) {
      <ds-file-viewer [file]="r" (closed)="reading.set(null)" />
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(document:keydown.escape)': 'onEscape($event)', '[class.tp-host--docked]': 'inline()' },
  // Split by area only to keep each stylesheet under the component-style
  // budget; order matters — the files cascade in this order.
  styleUrls: [
    './task-panel.layout.css',
    './task-panel.props.css',
    './task-panel.sections.css',
    './task-panel.activity.css',
  ],
})
export class TaskPanelComponent {
  constructor() {
    const opener = document.activeElement as HTMLElement | null;
    inject(DestroyRef).onDestroy(() => {
      // Docked, the page around it looks after the focus (ds-page).
      if (this.inline()) return;
      if (opener?.isConnected && opener !== document.body) opener.focus({ preventScroll: true });
    });
  }

  readonly taskId = input.required<string>();
  readonly close = output<void>();
  /** Emitted when the user clicks the parent breadcrumb or a subtask
   *  row — host swaps the panel to that task. Hosts that don't set
   *  [embedded]="true" get the navigate-and-close fallback instead. */
  readonly switchTo = output<string>();
  /** Set true by hosts that handle (switchTo) in-place (e.g. kanban).
   *  Default false → openParent navigates to /kanban and closes. */
  readonly embedded = input(false);
  /** Beside the list in `<ds-page>`'s record column instead of a drawer over
   *  the page: no scrim, no focus trap, and the list stays usable. Expanded
   *  to full screen it is a dialog again. */
  readonly docked = input(false);
  /** The host's rows in the order shown, for previous / next while docked. */
  readonly siblings = input<readonly string[]>([]);
  readonly inline = computed(() => this.docked() && !this.fullscreen());

  /** Opens on the send-back form — for a host whose own button already asked
   *  for it. */
  readonly startReturn = input(false);

  protected readonly titleId = `tp-title-${nextPanelId++}`;
  private readonly dialog = viewChild<ElementRef<HTMLElement>>('dialog');
  private readonly injector = inject(Injector);

  /** The drawer is modal: focus goes into it when it opens or swaps to
   *  another task, and back to where it was when it closes. */
  private readonly holdFocus = effect(() => {
    this.taskId();
    if (this.inline()) return;
    afterNextRender(() => {
      const el = this.dialog()?.nativeElement;
      if (el && !el.contains(document.activeElement)) el.focus({ preventScroll: true });
    }, { injector: this.injector });
  });

  private readonly moves     = inject(TaskMovesService);
  private readonly tasks     = inject(TasksStore);
  readonly session   = inject(SessionStore);
  private readonly perms     = inject(PermissionService);
  private readonly users     = inject(UsersStore);
  /** A chief or team lead edits the tasks of the people they manage
   *  (PermissionService.chiefOver reads them from /team/my): load it once. */
  private teamRequested = false;
  private readonly loadTeam = effect(() => {
    if (!this.session.leadsPeople() || this.teamRequested) return;
    this.teamRequested = true;
    untracked(() => {
      if (this.users.myTeam().length > 0) return;
      this.users.loadMyTeam().subscribe({ error: () => {/* the unit rule still applies */} });
    });
  });
  private readonly translate = inject(TranslateService);
  private readonly i18n      = inject(TranslationService);
  private readonly toasts    = inject(ToastService);
  private readonly appConfig = inject(AppConfigService);
  private readonly host      = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly storedFiles = inject(StoredFileService);
  private readonly dialogs   = inject(ConfirmService);
  private readonly pbStore   = inject(PlaybooksStore);
  protected readonly projects = inject(ProjectsStore);
  /** Projects the caller may file this task under (tasks.CanAddToProject). */
  protected readonly linkableProjects = computed(() =>
    this.projects.active().filter((p) => this.perms.canAddToProject(p)));
  private readonly router    = inject(Router);
  private readonly api       = inject(ApiService);
  protected readonly stages  = inject(StagesStore);
  private readonly org       = inject(OrgStore);
  private readonly wiki      = inject(WikiStore);
  private readonly documents = inject(DocumentsStore);
  protected readonly people  = inject(PeopleStore);
  private readonly ai        = inject(AiStore);

  protected readonly priorities = PRIORITIES;

  // ── Details tab ─────────────────────────────────────────────────────
  //
  // Overview used to render twenty-one blocks in a row. Everything that is
  // reference rather than action or content — links, run, project,
  // dependencies, participants, hierarchy, time log, kudos — is its own tab,
  // so opening a task in flight answers "what now".

  /** How many detail sections actually have content — the Details tab's
   *  count, so the tab is not a mystery box. Zero renders no badge. */
  /** Whether the content block at the top of Overview has anything to show.
   *  Mirrors the @if of every block inside it. */
  protected hasContent(t: Task): boolean {
    return !!t.description || !!t.why || !!t.successCriteria
      || (t.targetMetrics?.length ?? 0) > 0 || !!t.learningNote
      || (t.isUnpacked && !!(t.howTo || t.resources || t.reportTo));
  }

  protected readonly contentExpanded = signal(false);
  protected readonly contentOverflows = signal(false);
  private readonly contentInner = viewChild<ElementRef<HTMLElement>>('contentInner');
  /** The deadline picker, so the `d` shortcut opens it. */
  private readonly deadlinePick = viewChild(DeadlinePickComponent);

  /** The clamp (`.tp__content--clamped`, `--tp-content-max`) only engages when the text
   *  is actually taller, so a short description gets no fade and no button.
   *  Measured on the inner wrapper: the outer one is the box being capped,
   *  so its own size stops changing once the clamp applies. */
  private readonly watchContent = effect((onCleanup) => {
    const el = this.contentInner()?.nativeElement;
    if (!el || typeof ResizeObserver === 'undefined') {
      this.contentOverflows.set(false);
      return;
    }
    const limit = () => {
      const rem = parseFloat(getComputedStyle(el.parentElement ?? el).getPropertyValue('--tp-content-max'));
      return rem * parseFloat(getComputedStyle(document.documentElement).fontSize);
    };
    const ro = new ResizeObserver(() => this.contentOverflows.set(el.offsetHeight > limit() + 1));
    ro.observe(el);
    onCleanup(() => ro.disconnect());
  });

  /** Another task opens collapsed, and not in edit mode. */
  private readonly resetContent = effect(() => {
    this.taskId();
    untracked(() => {
      this.contentExpanded.set(false);
      this.editingContent.set(false);
      this.editingCommentId.set(null);
      this.returnForm.set(false);
    });
  });

  protected detailsCount(t: Task): number {
    return [
      !!t.notionUrl,
      (t.wikiLinks?.length ?? 0) > 0,
      !!t.linkedRunId,
      !!t.linkedProjectId,
      (t.dependsOn?.length ?? 0) > 0,
      (t.participants?.length ?? 0) > 0,
      this.timeLog(t).length > 0,
      !!t.parentId || this.subtasksOf(t.id).length > 0,
      (t.kudos?.length ?? 0) > 0,
    ].filter(Boolean).length;
  }

  readonly selectedTab = signal<TabKey>('overview');

  /** Keeps the selection inside the visible set. Tabs are now conditional, so
   *  a caller sitting on one that disappears (their last check-in deleted, a
   *  reassignment costing them unpack rights) would otherwise be left looking
   *  at a body with no lit tab. */
  private readonly keepTabVisible = effect(() => {
    const tabs = this.visibleTabs();
    if (!tabs.some((t) => t.key === this.selectedTab())) {
      this.selectedTab.set('overview');
    }
  });
  /** Fullscreen toggle — expands the drawer from its 580px column to
   *  (nearly) the whole viewport. Per the COO spec: ability to expand
   *  a task to full screen. Resets per panel instance. */
  readonly fullscreen = signal(false);

  /** View or edit mode. The panel opens to read: only what the task has,
   *  no pickers, pencils or field help. Edit mode is the full panel. Every
   *  template-facing permission below (canManage, canProgress, …) answers
   *  false in view mode, so a block shown "when it has data or you may edit
   *  it" shows only with data; the moves people open a task for — status,
   *  the reviewer's decision, a deadline decision, resolving an escalation,
   *  commenting — read the real permission. The mode is a display default,
   *  never a gate: the server's rules are unchanged. */
  protected readonly editMode = signal(false);
  private readonly openedTaskId = computed(() => this.task()?.id ?? null);
  /** A new task opens in view mode — except a draft its manager opens: a
   *  draft is opened to be written. Keyed by id, so a realtime update of the
   *  same task does not drop the reader out of edit mode. */
  private readonly resetMode = effect(() => {
    const id = this.openedTaskId();
    untracked(() => {
      const t = this.task();
      this.editMode.set(!!id && !!t && t.status === 'draft' && this.perms.canManageTask(t));
    });
  });

  /** Whether the caller may change anything on the task at all — the edit
   *  button shows only then. */
  protected mayEdit(t: Task): boolean {
    return this.perms.canEditTask(t) || this.perms.canProgressTask(t);
  }

  /** The mode button's tooltip; the E shortcut is named only where there is
   *  a keyboard to press it on. */
  private readonly finePointer = typeof matchMedia === 'function' && matchMedia('(pointer: fine)').matches;
  protected modeHint(): string {
    const text = this.translate.instant(this.editMode() ? 'taskPanel.mode.doneHint' : 'taskPanel.mode.editHint');
    return this.finePointer ? `${text} (E)` : text;
  }

  protected toggleEditMode(): void {
    this.editMode.update((v) => !v);
  }

  /** Speaking up without changing the task — an escalation, kudos. Edit mode
   *  offers it; view mode offers it to whoever has no edit mode at all (a
   *  watcher, a colleague in the unit), who would otherwise never reach it.
   *  The server gate is CanViewTask either way. */
  protected mayVoice(t: Task): boolean {
    return this.perms.canDiscussTask(t) && (this.editMode() || !this.mayEdit(t));
  }

  /** A stage action that opens a tab (Unpack, the check-in composer) is an
   *  editing move: it switches the panel to edit mode first, or the tab it
   *  names is not there and the click does nothing. */
  private openGuideTab(t: Task, tab: TabKey, composer?: StageAction['composer']): void {
    if (!this.editMode() && this.mayEdit(t)) this.editMode.set(true);
    this.selectedTab.set(tab);
    if (composer) this.composer.set(composer);
  }

  /** Expanded on a wide screen: Overview / Activity / Unpack on the left,
   *  properties and details in a column of their own (Details is then not a
   *  tab). Below 1024px the expanded panel keeps one column. */
  private readonly wideViewport = (() => {
    const mq = typeof matchMedia === 'function' ? matchMedia('(min-width: 1024px)') : null;
    const sig = signal(!!mq?.matches);
    if (mq) {
      const on = (e: MediaQueryListEvent) => sig.set(e.matches);
      mq.addEventListener('change', on);
      inject(DestroyRef).onDestroy(() => mq.removeEventListener('change', on));
    }
    return sig.asReadonly();
  })();
  readonly wide = computed(() => this.fullscreen() && this.wideViewport());

  readonly busy = signal(false);

  /** Inline edit-state for the header fields. Title mirrors the steps'
   *  click-to-edit idiom (Enter/blur commits, Esc cancels); priority is
   *  a chip menu; deadline swaps the read value for a datetime-local
   *  with explicit save/cancel (a half-picked date shouldn't commit on
   *  blur). All three go through PATCH /tasks/:id → CanManageTask. */
  protected readonly editingTitle = signal(false);
  protected titleDraft = '';
  protected readonly priorityMenu = signal(false);
  protected readonly statusMenu = signal(false);
  protected readonly moreMenu = signal(false);

  /** The header's inline menus open one at a time. */
  protected toggleMenu(m: 'status' | 'more' | 'priority'): void {
    const menus = { status: this.statusMenu, more: this.moreMenu, priority: this.priorityMenu };
    const open = !menus[m]();
    for (const sig of Object.values(menus)) sig.set(false);
    menus[m].set(open);
  }
  protected readonly editingStartDate = signal(false);
  protected startDateDraft = '';
  /** Description, why and success criteria edit together in one form at the
   *  top of Overview — the same block that shows them. */
  protected readonly editingContent = signal(false);
  protected contentDraft = { description: '', why: '', successCriteria: '' };

  /** Checklist (steps) edit-state. editingStepId holds the id of the
   *  step currently in inline-edit mode (null = nobody). stepBusy holds
   *  the id of the step waiting on an in-flight network call so the
   *  checkbox / delete buttons can disable themselves. */
  protected readonly editingStepId = signal<string | null>(null);
  protected editingStepTitle = '';
  protected newStepTitle = '';
  protected readonly newStepBusy = signal(false);
  protected readonly stepBusy = signal<string | null>(null);

  ck = { progress: '', nextStep: '', metric: '', blockers: '' };
  esc: { level: 1 | 2 | 3; reason: string } = { level: 1, reason: '' };
  cmt: {
    text: string;
    mentions: string[];
    /** Browser File blobs queued for upload. Local-only — they're
     *  POSTed to /files after the comment is created so each ends
     *  up with the new commentID as scopeRef. */
    pendingFiles: { key: string; file: File }[];
  } = { text: '', mentions: [], pendingFiles: [] };

  protected onPickCommentFiles(ev: Event): void {
    const input = ev.target as HTMLInputElement;
    if (!input.files) return;
    for (const f of Array.from(input.files)) {
      this.cmt.pendingFiles.push({
        key: 'p' + Math.random().toString(36).slice(2),
        file: f,
      });
    }
    input.value = '';
  }

  /** A screenshot pasted into the comment box (Ctrl+V / Cmd+V) joins the
   *  pending attachments; pasted text keeps the browser default. */
  protected onCommentPaste(ev: ClipboardEvent): void {
    const files = Array.from(ev.clipboardData?.files ?? []).filter((f) => f.type.startsWith('image/'));
    if (files.length === 0) return;
    ev.preventDefault();
    files.forEach((f, i) => this.cmt.pendingFiles.push({
      key: 'p' + Math.random().toString(36).slice(2),
      file: namePastedFile(f, i, files.length),
    }));
  }

  protected removePendingFile(key: string): void {
    this.cmt.pendingFiles = this.cmt.pendingFiles.filter((p) => p.key !== key);
  }

  /** Mention typeahead state — null when picker is closed.
   *  `at` is the position of the `@` in the textarea; `fragment` is
   *  the typed text right after it (used to filter the dropdown). */
  protected readonly mentionPicker = signal<{ at: number; fragment: string } | null>(null);

  /** Audience available for @mention on a given task — every email
   *  that's directly involved (creator / owner_email / responsible /
   *  participants / watchers), de-duped. The server validates the
   *  same set, so a mention outside this list will be silently
   *  dropped at write time. */
  mentionAudience(t: Task): { email: string; name: string }[] {
    return audienceOf(t);
  }

  /** Filtered audience matching the current typeahead fragment. */
  mentionMatches(t: Task): { email: string; name: string }[] {
    const state = this.mentionPicker();
    if (!state) return [];
    const q = state.fragment.toLowerCase();
    const audience = this.mentionAudience(t);
    // Sentinel "all" row — selected, it fans out the mention to every
    // person in the audience (responsible + participants + watchers +
    // creator/owner, deduped). Email "*all" is a sentinel the picker
    // recognises in pickMention and never sent to the server.
    const allRow = { email: this.MENTION_ALL_SENTINEL, name: this.translate.instant('taskPanel.mention.all') };
    if (!q) return [allRow, ...audience.slice(0, 8)];
    // Show the "all" row when the user's typing prefixes the English
    // keyword (typeahead niche — UK/RU users get the row pinned to the
    // top of the empty-filter list above anyway, so they don't need a
    // localised prefix). Match `@a`, `@al`, `@all`; longer fragments
    // fall through to plain name/email typeahead.
    const out = audience.filter((p) =>
      p.name.toLowerCase().includes(q) || p.email.toLowerCase().includes(q)
    ).slice(0, 8);
    if ('all'.startsWith(q)) {
      return [allRow, ...out];
    }
    return out;
  }

  /** Sentinel email used inside pickMention to mean "fan out to the
   *  whole audience". Never leaves the component — pickMention expands
   *  it into the real audience list before touching this.cmt.mentions. */
  protected readonly MENTION_ALL_SENTINEL = '*all';

  /** Detect a fresh `@`-fragment at the cursor and open / update the
   *  picker. Closes when the cursor moves past whitespace, the
   *  fragment is too long, or the cursor is no longer right after a
   *  `@`. */
  onCommentInput(ev: Event): void {
    const ta = ev.target as HTMLTextAreaElement;
    const pos = ta.selectionStart ?? 0;
    const before = (ta.value || '').slice(0, pos);
    const at = before.lastIndexOf('@');
    if (at === -1) { this.mentionPicker.set(null); return; }
    const fragment = before.slice(at + 1);
    if (fragment.length > 30 || /\s/.test(fragment)) {
      this.mentionPicker.set(null);
      return;
    }
    this.mentionPicker.set({ at, fragment });
  }

  /** Pick a person from the typeahead — replaces the @fragment in the
   *  textarea with `@DisplayName ` and adds the email to the mentions
   *  list (de-duped). Keeps the cursor right after the inserted token. */
  pickMention(person: { email: string; name: string }, t?: Task): void {
    const state = this.mentionPicker();
    if (!state) return;
    const text = this.cmt.text;
    const before = text.slice(0, state.at);
    const after = text.slice(state.at + 1 + state.fragment.length);

    // @all sentinel: expand to every audience member, render the token
    // as "@all" (kept short — the server uses the mentions[] array, not
    // the text). De-dupe against whatever was already picked.
    if (person.email === this.MENTION_ALL_SENTINEL) {
      this.cmt.text = `${before}@all ${after}`;
      const audience = t ? this.mentionAudience(t) : [];
      const me = (this.session.user()?.email || '').toLowerCase();
      const merged = new Set(this.cmt.mentions);
      for (const a of audience) {
        if (a.email && a.email !== me) merged.add(a.email);
      }
      this.cmt.mentions = Array.from(merged);
      this.mentionPicker.set(null);
      return;
    }

    const display = (person.name || person.email).split(/\s+/)[0]; // first token, no spaces
    this.cmt.text = `${before}@${display} ${after}`;
    if (!this.cmt.mentions.includes(person.email)) {
      this.cmt.mentions = [...this.cmt.mentions, person.email];
    }
    this.mentionPicker.set(null);
  }

  closeMentionPicker(): void { this.mentionPicker.set(null); }

  /** Esc with the picker open dismisses the picker, not the drawer. */
  protected onCommentEscape(e: Event): void {
    if (!this.mentionPicker()) return;
    this.closeMentionPicker();
    e.stopPropagation();
  }

  /** Split a comment's text into plain, mention, task-reference and web
   *  address segments for render-time highlighting. Matches any
   *  `@<non-space>+` token outside addresses; the visual cue stays on the
   *  client even when mentions[] is empty (legacy comments). Task ids
   *  ("Tc32d41b2") and web addresses become links. */
  renderCommentParts(text: string): { kind: 'text' | 'mention' | 'task' | 'url'; value: string }[] {
    const out: { kind: 'text' | 'mention' | 'task' | 'url'; value: string }[] = [];
    for (const seg of splitLinks(text)) {
      if (seg.kind !== 'text') {
        out.push(seg);
        continue;
      }
      const re = /@\S+/g;
      let last = 0;
      let m: RegExpExecArray | null;
      while ((m = re.exec(seg.value)) !== null) {
        if (m.index > last) out.push({ kind: 'text', value: seg.value.slice(last, m.index) });
        out.push({ kind: 'mention', value: m[0] });
        last = m.index + m[0].length;
      }
      if (last < seg.value.length) out.push({ kind: 'text', value: seg.value.slice(last) });
    }
    return out;
  }

  protected readonly taskRefPath = taskRefPath;

  /** The description with its task ids and web addresses turned into links. Memoised on
   *  the input string: the DOM pass must not run on every change detection. */
  private describedCache: { src: string; html: string } | null = null;
  describedHtml(src: string): string {
    if (this.describedCache?.src !== src) {
      this.describedCache = { src, html: linkRefsHtml(src) };
    }
    return this.describedCache.html;
  }

  /** A task link inside the rendered description navigates in-app instead of
   *  reloading the page. */
  onRichClick(e: MouseEvent): void {
    if (e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0) return;
    // A "File #N" link in the description: the task's own attachment.
    const fileId = fileRefTarget(e);
    if (fileId !== null) {
      e.preventDefault();
      const f = this.taskFiles().find((x) => x.id === fileId);
      if (!f) {
        this.toasts.warning(this.translate.instant('taskPanel.files.linkMissing'));
      } else if (this.isImage(f.mimeType)) {
        this.viewImages(this.taskFiles(), f.id);
      } else {
        this.openFile(f);
      }
      return;
    }
    const path = taskRefLinkTarget(e);
    if (!path) return;
    e.preventDefault();
    void this.router.navigateByUrl(path);
  }
  up = { why: '', successCriteria: '', howTo: '', resources: '', reportTo: '' };

  /** Editable checkpoints in YYYY-MM-DD form for the <input type="date"> binding.
   *  Seeded from the task on selection so re-opens carry existing state. */
  cpDrafts: { id?: string; date: string; what: string; doneAt?: string }[] = [];

  /** Seeds cpDrafts from the task on first paint and after server updates,
   *  unless the user has unsaved local edits (we don't want to clobber typing
   *  while a realtime event lands). The "no edits" check is just length parity
   *  + matching ids — good enough for a panel that's open one task at a time. */
  /** Lazy-load the projects list the first time the panel renders
   *  so the "Part of project" picker is populated. The .set() lives
   *  inside the load() subscriber, not synchronously in the effect,
   *  so no allowSignalWrites needed. Silent on error — a missing
   *  dropdown is a tolerable degrade. */
  /** The panel shows the whole task, read from the server every time it
   *  opens: the list holds rows without the logs, and its copy may lag behind
   *  a missed realtime event — that is how a card once offered the review
   *  decision on a task MCP had already closed. A body read before shows at
   *  once and is replaced when the answer lands. */
  private readonly loadTask = effect(() => {
    const id = this.taskId();
    if (!id) return;
    untracked(() => {
      this.notFound.set(false);
      this.tasks.fetchOne(id).subscribe({
        error: () => { if (this.taskId() === id && !this.task()) this.notFound.set(true); },
      });
      // Subtasks, dependencies and the parent come from the list: a cold page
      // (dashboard, /me, a deep link) has none yet.
      if (this.tasks.tasks().length === 0 && !this.tasks.loading() && !this.tasks.loadFailed()) {
        this.tasks.load().subscribe({ error: () => undefined });
      }
    });
  });

  /** The open id could not be read — deleted, or outside the caller's
   *  scope (the server answers 404 for both). Replaces the skeleton. */
  protected readonly notFound = signal(false);

  // Once per panel, untracked: reading projects() here made an empty list
  // re-trigger the effect on every (equally empty) answer — a request loop
  // that froze the page for anyone with no projects.
  private readonly loadProjects = effect(() => untracked(() => {
    if (this.projects.projects().length === 0) {
      this.projects.load().subscribe({ error: () => {/* silent */} });
    }
  }));

  private readonly loadStages = effect(() => {
    // One static-asset fetch per session; the guidance strip stays
    // hidden until the spec arrives (enhancement, not blocker).
    this.stages.load();
  });

  private readonly loadPeople = effect(() => {
    // The staff directory behind the responsible / reviewer / participant
    // pickers, cached for the session. A failure leaves the pickers empty.
    this.people.ensureLoaded().subscribe({ error: () => {} });
  });

  private readonly loadUnits = effect(() => {
    // Unit labels, cached for the session. Without them the owner field
    // renders a raw 1C GUID; a failure here just leaves that fallback in
    // place, so it must not surface as an error.
    this.org.ensureLoaded().subscribe({ error: () => {} });
  });

  /** Pre-fill the unpack form's purpose fields from the task — once per task
   *  opened, not on every realtime echo, so a manager's typing survives an
   *  update landing mid-edit. */
  private purposeSeededFor = '';
  private purposeSeed = { why: '', successCriteria: '' };
  private readonly seedPurposeFromTask = effect(() => {
    const t = this.task();
    if (!t || t.id === this.purposeSeededFor) return;
    this.purposeSeededFor = t.id;
    this.purposeSeed = { why: t.why ?? '', successCriteria: t.successCriteria ?? '' };
    this.up = { ...this.up, ...this.purposeSeed };
  });

  private readonly seedCpFromTask = effect(() => {
    const t = this.task();
    if (!t) return;
    const incoming = (t.checkpoints ?? []).map((c) => ({
      id: c.id, date: c.date.slice(0, 10), what: c.what, doneAt: c.doneAt
    }));
    if (this.cpDrafts.length === 0 ||
        this.cpDrafts.every((d) => d.id) /* no in-flight new rows */) {
      this.cpDrafts = incoming;
    }
  });

  addCheckpoint(): void {
    this.cpDrafts.push({ date: '', what: '' });
  }
  removeCheckpoint(i: number): void {
    this.cpDrafts.splice(i, 1);
  }

  /** Long-task gate matches the server: deadline - createdAt > 7 days AND ≥1 responsible. */
  longTask(t: Task): boolean {
    if (!t.deadline || (t.responsible ?? []).length === 0) return false;
    const span = new Date(t.deadline).getTime() - new Date(t.createdAt).getTime();
    return span > 7 * 24 * 60 * 60 * 1000;
  }

  readonly levels: (1 | 2 | 3)[] = [1, 2, 3];
  setEscLevel(l: 1 | 2 | 3): void { this.esc.level = l; }

  readonly systemInitiator = SYSTEM_INITIATOR;

  /**
   * Per-escalation resolve form state — keyed by escalation id so multiple
   * unresolved entries on the same task each keep their own draft.
   */
  private readonly resolveDrafts = new Map<string, { resolution: string; newDeadline: string }>();
  resolveDraft(escId: string): { resolution: string; newDeadline: string } {
    let d = this.resolveDrafts.get(escId);
    if (!d) {
      d = { resolution: '', newDeadline: '' };
      this.resolveDrafts.set(escId, d);
    }
    return d;
  }

  canResolve(t: Task): boolean { return this.perms.canManageTask(t); }
  canSetRestricted(t: Task): boolean { return this.editMode() && this.perms.canSetRestricted(t); }
  canComment(t: Task): boolean { return this.perms.canCommentTask(t); }

  // ── Run helpers ───────────────────────────────────────────────────────────

  runName(runId: string): string {
    const run = this.pbStore.runs().find((r) => r.id === runId);
    return run?.name ?? runId;
  }

  // ── Dependency helpers (Finish-to-Start) ────────────────────────────────

  /** Resolve a dep id to its task title — falls back to the bare id
   *  when the dep isn't loaded (filtered list / cross-board ref). */
  depTitle(id: string): string {
    return this.tasks.byId(id)?.title ?? id;
  }

  /** True when the dep is in done|archived OR missing — matches the
   *  server's "missing = satisfied" rule from DependsOn doc. */
  isDepDone(id: string): boolean {
    const dep = this.tasks.byId(id);
    if (!dep) return true; // missing → satisfied
    return dep.status === 'closed' || dep.status === 'archived';
  }

  depDoneCount(t: Task): number {
    return (t.dependsOn ?? []).filter((id) => this.isDepDone(id)).length;
  }

  /** Tasks the picker can add as deps: any loaded task other than
   *  self / already-deps / subtasks-of-self (a child can't gate its
   *  parent). The server still validates cycles — this just prunes
   *  the dropdown so the user doesn't see obvious wrong-answers.
   *  Sorted alphabetically. */
  depCandidates(t: Task): TaskSummary[] {
    const cur = new Set(t.dependsOn ?? []);
    const subtaskIds = new Set(
      this.tasks.subtasksByParent().get(t.id)?.map((s) => s.id) ?? []
    );
    return this.tasks.tasks()
      .filter((x) =>
        x.id !== t.id && !cur.has(x.id) && !subtaskIds.has(x.id))
      .slice()
      .sort((a, b) => (a.title || '').localeCompare(b.title || ''));
  }

  /** Switch the panel to the dep task. Same pattern as openParent —
   *  uses (switchTo) when the host listens; falls back to deep-link
   *  navigation otherwise. */
  openDep(id: string): void {
    this.openParent(id);
  }

  addDep(t: Task, depId: string): void {
    if (!depId) return;
    const next = [...(t.dependsOn ?? []), depId];
    this.tasks.patch(t.id, { dependsOn: next }).subscribe({
      error: (e) => this.toasts.danger(
        e?.error?.error ?? this.translate.instant('taskPanel.deps.saveFailed')),
    });
  }

  removeDep(t: Task, depId: string, ev: Event): void {
    ev.stopPropagation();
    const next = (t.dependsOn ?? []).filter((id) => id !== depId);
    this.tasks.patch(t.id, { dependsOn: next }).subscribe({
      error: (e) => this.toasts.danger(
        e?.error?.error ?? this.translate.instant('taskPanel.deps.saveFailed')),
    });
  }

  // ── Wiki links ───────────────────────────────────────────────────────────

  /** The portal list is loaded on first use and cached by the store; a
   *  handbook article needs nothing — WikiStore loads itself per language. */
  private readonly loadDocuments = effect(() => {
    if (this.selectedTab() === 'details' || this.wide()) this.documents.load().subscribe({ error: () => {} });
  });

  protected wikiLink(ref: string): WikiLinkView {
    return resolveWikiLink(ref, this.wiki.index(), this.documents.list());
  }

  /** What the picker can still offer — everything not already linked. */
  protected wikiCandidates(t: Task): { articles: WikiLinkOption[]; docs: WikiLinkOption[] } {
    return wikiLinkOptions(t.wikiLinks ?? [], this.wiki.index(), this.documents.list());
  }

  addWikiLink(t: Task, ref: string): void {
    if (!ref) return;
    this.saveWikiLinks(t, [...(t.wikiLinks ?? []), ref]);
  }

  removeWikiLink(t: Task, ref: string): void {
    this.saveWikiLinks(t, (t.wikiLinks ?? []).filter((r) => r !== ref));
  }

  private saveWikiLinks(t: Task, next: string[]): void {
    this.tasks.patch(t.id, { wikiLinks: next }).subscribe({
      error: (e) => this.toasts.danger(
        e?.error?.error ?? this.translate.instant('taskPanel.wikiLinks.saveFailed')),
    });
  }

  // ── Project helpers ──────────────────────────────────────────────────────

  /** Resolve linkedProjectId → display name via the local store.
   *  Falls back to the id when the store hasn't loaded yet (silent
   *  fail so the link still works, just looks like an opaque id). */
  projectName(projectId: string): string {
    const p = this.projects.byId(projectId);
    return p?.name ?? projectId;
  }

  /** Link the open task to the selected project. The empty option
   *  short-circuits — the picker only fires for non-empty values. */
  linkProject(t: Task, projectId: string): void {
    if (!projectId) return;
    this.tasks.patch(t.id, { linkedProjectId: projectId }).subscribe({
      error: (e) => this.toasts.danger(
        accessErrorText(this.translate, e) ?? e?.error?.error ?? this.translate.instant('common.error')),
    });
  }

  /** The colour mark the task wears: the project's, or its own when it
   *  belongs to none (shared/task-color.ts). */
  markOf(t: Task): string {
    return taskColor(t, this.projects.byId(t.linkedProjectId ?? ''));
  }

  protected readonly markClass = markClass;

  /** Set or clear the task's own colour. Offered only for a task in no
   *  project — see taskColor(). */
  setColor(t: Task, color: string): void {
    this.tasks.patch(t.id, { color }).subscribe({
      error: (e) => this.toasts.danger(
        accessErrorText(this.translate, e) ?? e?.error?.error ?? this.translate.instant('common.error')),
    });
  }

  /** Unlink the task from its current project — server treats an
   *  empty string as "clear". */
  clearProject(t: Task): void {
    this.tasks.patch(t.id, { linkedProjectId: '' }).subscribe({
      error: (e) => this.toasts.danger(
        accessErrorText(this.translate, e) ?? e?.error?.error ?? this.translate.instant('common.error')),
    });
  }

  runDepSteps(t: Task): { stepId: string; stepTitle: string; taskStatus?: string }[] {
    if (!t.linkedRunId || !t.stepId) return [];
    const detail = this.pbStore.runDetail();
    if (!detail || detail.run.id !== t.linkedRunId) return [];
    const myStep = detail.steps.find((s) => s.stepId === t.stepId);
    if (!myStep || myStep.dependsOn.length === 0) return [];
    return myStep.dependsOn.map((dep) => {
      const depStep = detail.steps.find((s) => s.stepId === dep.stepId);
      return {
        stepId: dep.stepId,
        stepTitle: depStep?.stepTitle ?? dep.stepId,
        taskStatus: dep.taskStatus
      };
    });
  }

  hasOpenDeps(t: Task): boolean {
    return this.runDepSteps(t).some(
      (d) => d.taskStatus && d.taskStatus !== 'closed' && d.taskStatus !== 'archived'
    );
  }

  /** The whole task, read from the server when the panel opens — never the
   *  list's row, which leaves out what the panel shows and may lag. */
  readonly task = computed<Task | undefined>(() => {
    const task = this.tasks.body(this.taskId());
    // Drafts without an assignee can arrive with a null list.
    return task && task.responsible == null ? { ...task, responsible: [] } : task;
  });

  /** Unpack authority over THIS task — scoped to its unit, matching the
   *  server. False when no task is loaded yet. */
  readonly canUnpack = computed(() => {
    const t = this.task();
    return t ? this.editMode() && this.perms.canUnpackTask(t) : false;
  });

  /** Direct subtasks of the given task. Pulls from the store's
   *  parentId index — O(1) lookup, recomputed only on the underlying
   *  list change. */
  subtasksOf(id: string): TaskSummary[] {
    return this.tasks.subtasksOf(id);
  }

  /** Parent of the given task, or undefined if it's top-level or
   *  the parent isn't loaded. */
  parentTask(t: Task): TaskSummary | undefined {
    if (!t.parentId) return undefined;
    return this.tasks.byId(t.parentId);
  }

  /** Switch the panel to a different task — used by the parent
   *  breadcrumb and by clicking a subtask. Prefers the (switchTo)
   *  output (host swaps in-place); falls back to URL navigation when
   *  the host doesn't bind it (e.g. embedded panel without a host
   *  listener). */
  openParent(id: string): void {
    if (this.embedded()) {
      this.switchTo.emit(id);
      return;
    }
    this.router.navigate(['/work', 'board'], { queryParams: { open: id } });
    this.close.emit();
  }

  /** Files attached to the current task. Loaded by an effect on
   *  taskId change so switching tasks repopulates without manual
   *  wiring. Updated locally on (uploaded) / (deleted) — no full
   *  re-fetch round trip after each mutation. */
  private readonly _taskFiles = signal<DsFileMeta[]>([]);
  taskFiles = this._taskFiles.asReadonly();

  /** Per-comment files index — key = comment id, value = files
   *  attached to that comment. Populated by the batch fetch below;
   *  mutated on per-comment upload to keep render in sync without a
   *  full re-fetch. */
  private readonly _commentFiles = signal<Map<string, DsFileMeta[]>>(new Map());

  filesForComment(commentID: string): DsFileMeta[] {
    return this._commentFiles().get(commentID) ?? [];
  }

  /** Batch fetch: every file (task-scope + comment-scope) for the
   *  current task. One round-trip instead of one per comment. Re-runs
   *  whenever the panel swaps to a different task. */
  private readonly loadTaskFiles = effect(() => {
    const id = this.taskId();
    if (!id) {
      this._taskFiles.set([]);
      this._commentFiles.set(new Map());
      return;
    }
    this.api.get<DsFileMeta[]>(`/files?inTask=${encodeURIComponent(id)}`).subscribe({
      next: (rows) => {
        const taskScoped: DsFileMeta[] = [];
        const byComment = new Map<string, DsFileMeta[]>();
        for (const f of (rows || [])) {
          if (f.scope === 'task') {
            taskScoped.push(f);
          } else if (f.scope === 'comment') {
            const arr = byComment.get(f.scopeRef) ?? [];
            arr.push(f);
            byComment.set(f.scopeRef, arr);
          }
        }
        this._taskFiles.set(taskScoped);
        this._commentFiles.set(byComment);
      },
      error: () => {
        this._taskFiles.set([]);
        this._commentFiles.set(new Map());
      },
    });
  });

  /** Pictures or files pasted into the description become task
   *  attachments (the Files grid), never inline images in the text; where
   *  the caret was, the text gets a "File #N" link that opens it. */
  attachPasted(t: Task, pasted: DsPastedFiles): void {
    const files = pasted.files;
    if (!this.canProgress(t)) {
      this.toasts.warning(this.translate.instant('taskPanel.files.pasteDenied'));
      return;
    }
    files.forEach((f, i) => {
      const file = namePastedFile(f, i, files.length);
      const fd = new FormData();
      fd.append('scope', 'task');
      fd.append('scopeRef', t.id);
      fd.append('file', file, file.name);
      this.api.post<DsFileMeta>('/files', fd).subscribe({
        next: (meta) => {
          this.onFileUploaded(meta);
          const n = this.taskFiles().findIndex((f) => f.id === meta.id) + 1;
          pasted.insertLink(fileRefPath(meta.id), this.translate.instant('taskPanel.files.linkLabel', { n }));
          this.toasts.success(this.translate.instant('taskPanel.files.pastedAttached', { name: meta.name }));
        },
        error: (e) => this.toasts.danger(e?.error?.error ?? this.translate.instant('ds.fileDrop.uploadFailed')),
      });
    });
  }

  onFileUploaded(meta: DsFileMeta): void {
    this._taskFiles.update((cur) => [...cur, meta]);
  }
  onFileDeleted(id: string): void {
    this._taskFiles.update((cur) => cur.filter((f) => f.id !== id));
    // Also clean per-comment index in case the deleted file was
    // comment-scoped (the <ds-file-drop> only emits deletes for
    // task-scope, but a defensive sweep is cheap).
    this._commentFiles.update((cur) => {
      const next = new Map<string, DsFileMeta[]>();
      for (const [k, v] of cur) {
        next.set(k, v.filter((f) => f.id !== id));
      }
      return next;
    });
  }

  iconForMime(mime: string, name = ''): string { return fileIcon(mime, name); }
  isImage(mime: string): boolean { return isPreviewableImage(mime); }

  /** Pictures open in the viewer; previous / next run over the set the
   *  picture was opened from (one comment's attachments). */
  protected readonly viewing = signal<{ images: DsViewerImage[]; index: number } | null>(null);

  viewImages(files: DsFileMeta[], id: string): void {
    const images = files.filter((f) => this.isImage(f.mimeType)).map((f) => ({ id: f.id, name: f.name }));
    this.viewing.set({ images, index: Math.max(0, images.findIndex((f) => f.id === id)) });
  }

  protected readonly fileAccept = FILE_ACCEPT;

  /** The file being read in `ds-file-viewer`. */
  protected readonly reading = signal<DsFileMeta | null>(null);

  /** A file that isn't a picture: read it here when it can be, otherwise save it. */
  openFile(f: DsFileMeta): void {
    if (opensInViewer(f)) this.reading.set(f);
    else this.downloadFile(f);
  }

  /** GET /files/{id} needs the Authorization header, which a plain link
   *  cannot send — the download goes through StoredFileService. */
  downloadFile(f: DsFileMeta): void {
    this.storedFiles.download(f.id, f.name).subscribe({
      error: () => this.toasts.danger(this.translate.instant('ds.imageViewer.downloadFailed')),
    });
  }
  protected readonly downloadingAll = signal(false);

  /** The task's own files (not its comments') as one zip, named after the task. */
  downloadAllFiles(t: Task): void {
    if (this.downloadingAll()) return;
    this.downloadingAll.set(true);
    const name = (t.title.replace(/[\\/:*?"<>|\u0000-\u001f]+/g, '_').trim().slice(0, 100) || t.id) + '.zip';
    this.storedFiles.downloadAll('task', t.id, name)
      .pipe(finalize(() => this.downloadingAll.set(false)))
      .subscribe({
        error: () => this.toasts.danger(this.translate.instant('ds.imageViewer.downloadFailed')),
      });
  }

  formatSize(bytes: number): string {
    if (bytes < 1024) return bytes + ' B';
    if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(0) + ' KB';
    return (bytes / 1024 / 1024).toFixed(1) + ' MB';
  }

  /** The Details section whose picker is open, as "<task id>:<section>" —
   *  keyed by task so switching tasks in the panel closes it. */
  private readonly detailsAdding = signal<string | null>(null);

  protected isAdding(t: Task, section: DetailsSection): boolean {
    return this.detailsAdding() === `${t.id}:${section}`;
  }

  /** Opens a Details section's picker and puts the caret (or the native
   *  select's list, where the browser allows it) straight into it — the
   *  press on "Add" already said what comes next. */
  protected startAdd(t: Task, section: DetailsSection): void {
    this.detailsAdding.set(`${t.id}:${section}`);
    setTimeout(() => {
      const box = this.host.nativeElement.querySelector<HTMLElement>('[data-add-picker]');
      // A component (the person picker) is not focusable itself: its input is.
      const el = box?.matches('input, select, textarea') ? box
        : box?.querySelector<HTMLElement>('input, select, textarea');
      el?.focus();
      if (el instanceof HTMLSelectElement) {
        try { el.showPicker(); } catch { /* not supported or not allowed: focus is enough */ }
      }
    });
  }

  protected endAdd(): void {
    this.detailsAdding.set(null);
  }

  /** Names for a people-log row, the address where a name is missing. */
  peopleNames(ps: readonly Person[] | undefined): string {
    return (ps ?? []).map((p) => p.name || p.email).join(', ');
  }

  /** Whoever manages the task edits participants until it is closed;
   *  false in view mode (editMode). */
  canEditParticipants(t: Task): boolean {
    return this.editMode() && this.perms.canChangeParticipants(t);
  }

  /** Reads a pick-to-act select and puts it back on its placeholder, so
   *  the next pick of the same option fires again. */
  protected takeValue(sel: HTMLSelectElement): string {
    const v = sel.value;
    sel.value = '';
    return v;
  }

  protected readonly participantBusy = signal(false);

  /** Full replacement through PATCH, like the responsible list. */
  saveParticipants(t: Task, next: { email: string; name: string }[]): void {
    if (this.participantBusy()) return;
    this.participantBusy.set(true);
    this.tasks.patch(t.id, { participants: next }).subscribe({
      next: () => this.participantBusy.set(false),
      error: () => {
        this.participantBusy.set(false);
        this.toasts.danger(this.translate.instant('taskPanel.participants.saveError'));
      }
    });
  }

  /** The ways a task is passed on, in the more menu's order. */
  protected readonly copyKinds: { kind: CopyKind; icon: string }[] = [
    { kind: 'link', icon: 'link' },
    { kind: 'ref', icon: 'tag' },
    { kind: 'refTitle', icon: 'short_text' },
  ];

  protected shortRef(t: Task): string {
    return shortTaskRef(t.id);
  }

  /** Copies the task as a link, its short id or "id title". There is no
   *  Markdown link: Telegram clients do not parse `[text](url)` typed or
   *  pasted (only the Bot API does) and drop pasted HTML formatting. */
  copyAs(t: Task, kind: CopyKind): void {
    const ref = shortTaskRef(t.id);
    const text = { link: this.taskLink(t.id), ref, refTitle: `${ref} ${t.title.trim()}` }[kind];
    const isLink = kind === 'link';
    copyText(text).then((ok) => ok
      ? this.toasts.success(this.translate.instant(isLink ? 'taskPanel.linkCopied' : 'taskPanel.copied'))
      : this.toasts.danger(this.translate.instant(isLink ? 'taskPanel.copyLinkError' : 'taskPanel.copyError')));
  }

  /** Saves the task as a Markdown file: what it says, who it is on, its parts
   *  and files, and the links back — the task itself and the tasks around it.
   *  Not the conversation; see task-export.ts. */
  exportMarkdown(t: Task): void {
    const summary = this.tasks.partsById()[t.id];
    const md = taskMarkdown({
      task: t,
      ref: shortTaskRef(t.id),
      link: this.taskLink(t.id),
      parts: summary?.parts ?? [],
      hiddenParts: summary?.hidden ?? 0,
      files: this.taskFiles().map((f) => ({ name: f.name, sizeBytes: f.sizeBytes })),
      parent: this.parentTask(t),
      deps: (t.dependsOn ?? []).map((id) => ({ id, title: this.tasks.byId(id)?.title })),
      project: t.linkedProjectId ? this.projectRef(t.linkedProjectId) : undefined,
      unit: t.unitId ? this.unitName(t.unitId) : undefined,
      linkFor: (id) => this.taskLink(id),
      t: (key, params) => this.translate.instant(key, params),
    });
    const blob = new Blob([md], { type: 'text/markdown;charset=utf-8' });
    this.storedFiles.saveBlob(blob, taskExportFilename(shortTaskRef(t.id), t.title));
  }

  private taskLink(id: string): string {
    return this.appConfig.link(`/t/${shortTaskRef(id)}`);
  }

  /** Name + link of a project: the short link when it has a slug (the form
   *  the project screen copies), else its in-app route. */
  private projectRef(id: string): { name: string; link: string } {
    const p = this.projects.byId(id);
    return {
      name: p?.name ?? id,
      link: this.appConfig.link(p?.slug ? `/p/${p.slug}` : `/projects/${id}`),
    };
  }

  // ── Responsible (reassign) ──────────────────────────────────────

  protected readonly responsibleBusy = signal(false);
  /** Id of the task whose responsible list is in edit mode. Keyed by id so
   *  switching to another task in the panel drops back to read mode. */
  private readonly responsibleEditId = signal<string | null>(null);

  editingResponsible(t: Task): boolean {
    return this.responsibleEditId() === t.id && this.canReassign(t);
  }

  toggleResponsibleEdit(t: Task): void {
    this.responsibleEditId.set(this.responsibleEditId() !== t.id ? t.id : null);
  }

  /** Who the reassign picker offers: the people the caller may put work on,
   *  plus the people of the task's project — a project is a department for the
   *  people in it (tasks.AssignableInProject). The server checks the same on
   *  the PATCH. */
  assignablePeople(t: Task): DsPerson[] {
    return this.people.assignableIn(this.perms.assignableCircle(t.projectPeople));
  }

  /** Whoever may edit the task; the picker then offers only people the caller
   *  may put work on (`assignable`), the server's check on the same PATCH. */
  canReassign(t: Task): boolean {
    return this.editMode() && this.perms.canChangeResponsible(t);
  }

  /** Editing the task, but its people are settled: a closed task changes
   *  hands through an admin only. Shown so the missing pencil is explained. */
  responsibleLocked(t: Task): boolean {
    return this.editMode() && this.perms.canEditTask(t) && !this.perms.canChangeResponsible(t);
  }

  // ── Department ──────────────────────────────────────────────────

  protected readonly unitBusy = signal(false);
  /** Every department, labelled by name with the path as the hint. */
  protected readonly unitOptions = computed<DsSelectOption[]>(() =>
    this.org.departments()
      .filter((u) => u.active)
      .map((u) => ({ value: u.id, label: u.name, hint: u.path }))
      .sort((a, b) => (a.hint ?? '').localeCompare(b.hint ?? '')));

  /** The department is picked by whoever may reshape the task, if they are
   *  an admin or a chief. */
  canChangeUnit(t: Task): boolean {
    return this.editMode() && this.perms.canEditTask(t) && this.perms.canChooseUnit();
  }

  /** Id of the task whose department is in edit mode — same keying as the
   *  responsible editor. */
  private readonly unitEditId = signal<string | null>(null);
  editingUnit(t: Task): boolean { return this.unitEditId() === t.id; }
  toggleUnitEdit(t: Task): void { this.unitEditId.set(this.editingUnit(t) ? null : t.id); }

  saveUnit(t: Task, unitId: string): void {
    if (this.unitBusy() || !unitId || unitId === t.unitId) return;
    this.unitBusy.set(true);
    this.tasks.reassign(t.id, undefined, unitId).subscribe({
      next: () => { this.unitBusy.set(false); this.unitEditId.set(null); },
      error: () => {
        this.unitBusy.set(false);
        this.toasts.danger(this.translate.instant('taskPanel.unit.saveError'));
      }
    });
  }

  async saveResponsible(t: Task, next: { email: string; name: string }[]): Promise<void> {
    if (this.responsibleBusy() || next.length === 0) return;
    const rev = (t.reviewer?.email || '').toLowerCase();
    const reviewerJoins = !!rev && next.some((p) => (p.email || '').toLowerCase() === rev);
    if (reviewerJoins) {
      if (!this.perms.canChangeReviewer(t)) {
        this.toasts.danger(this.translate.instant('taskPanel.reviewer.isResponsible'));
        return;
      }
      const ok = await this.dialogs.ask({
        message: this.translate.instant('taskPanel.responsible.reviewerJoins', { name: t.reviewer?.name || t.reviewer?.email }),
        confirmLabel: this.translate.instant('taskPanel.responsible.reviewerJoinsConfirm'),
      });
      if (!ok) return;
    }
    this.responsibleBusy.set(true);
    this.tasks.reassign(t.id, next, undefined, reviewerJoins ? null : undefined).subscribe({
      next: () => this.responsibleBusy.set(false),
      error: (e) => {
        this.responsibleBusy.set(false);
        this.toasts.danger(this.translate.instant(e?.error?.code === 'assign_forbidden'
          ? 'errors.assignTaskForbidden' : 'taskPanel.responsible.saveError'));
      }
    });
  }

  // ── Reviewer ────────────────────────────────────────────────────

  protected readonly reviewerBusy = signal(false);
  /** Id of the task whose reviewer is in edit mode — same keying as the
   *  responsible editor. */
  private readonly reviewerEditId = signal<string | null>(null);

  editingReviewer(t: Task): boolean {
    return this.reviewerEditId() === t.id && this.canChangeReviewer(t);
  }

  canChangeReviewer(t: Task): boolean { return this.editMode() && this.perms.canChangeReviewer(t); }

  toggleReviewerEdit(t: Task): void {
    this.reviewerEditId.set(this.reviewerEditId() !== t.id ? t.id : null);
  }

  /** Anyone but the people doing the work — nobody signs off their own.
   *  The assignees' chiefs come first, marked as such. */
  reviewerOptions(t: Task): DsPerson[] {
    const doing = new Set((t.responsible ?? []).map((p) => (p.email || '').toLowerCase()));
    const label = this.translate.instant('taskPanel.reviewer.chiefHint');
    const chiefs = this.people.chiefsOf([...doing])
      .map((p) => ({ ...p, hint: p.hint ? `${label} · ${p.hint}` : label }));
    const first = new Set(chiefs.map((p) => p.email.toLowerCase()));
    return [...chiefs, ...this.people.options()
      .filter((p) => !doing.has(p.email.toLowerCase()) && !first.has(p.email.toLowerCase()))];
  }

  /** The assignee's chief as a one-press choice, where the task still has
   *  the default reviewer (mayOfferReviewer). Null when the tree names nobody. */
  suggestedReviewer(t: Task): DsPerson | null {
    if (!this.editMode() || !mayOfferReviewer(t)) return null;
    const chief = this.people.chiefsOf((t.responsible ?? []).map((p) => p.email || ''))[0];
    if (!chief) return null;
    return (t.reviewer?.email || '').toLowerCase() === chief.email.toLowerCase() ? null : chief;
  }

  saveReviewer(t: Task, reviewer: { email: string; name: string } | null): void {
    if (this.reviewerBusy()) return;
    if (reviewer && (t.responsible ?? []).some((p) => (p.email || '').toLowerCase() === reviewer.email.toLowerCase())) {
      this.toasts.danger(this.translate.instant('taskPanel.reviewer.isResponsible'));
      return;
    }
    this.reviewerBusy.set(true);
    this.tasks.patch(t.id, { reviewer }).subscribe({
      next: () => {
        this.reviewerBusy.set(false);
        this.reviewerEditId.set(null);
      },
      error: () => {
        this.reviewerBusy.set(false);
        this.toasts.danger(this.translate.instant('taskPanel.reviewer.saveError'));
      },
    });
  }

  /**
   * Tabs are shown when they hold something or when the caller can act on
   * them, never just because they exist.
   *
   * A plain employee opening a fresh task used to meet five tabs, three of
   * them empty and one of them (Unpack) a permission-denied message. Now they
   * get Overview and Activity, and Check-ins / Escalations appear the moment
   * there is either an entry to read or a form they are allowed to use. The
   * tab a caller is currently on always stays in the list, so a tab cannot
   * vanish under them after they delete its last entry.
   */
  readonly visibleTabs = computed(() => {
    this.i18n.lang(); // re-translate the labels on a language switch
    const t = this.task();
    const T = (k: string) => this.translate.instant(k);
    const current = this.selectedTab();

    const tabs = [
      { key: 'overview' as TabKey, label: T('taskPanel.tabs.overview'), count: undefined as number | undefined },
    ];
    // On the wide panel the details have their own column, not a tab.
    if (!this.wide() && (this.editMode() || (t && (this.detailsCount(t) > 0 || this.mayVoice(t))))) {
      tabs.push({ key: 'details' as TabKey, label: T('taskPanel.tabs.details'), count: t ? this.detailsCount(t) : 0 });
    }
    // Activity absorbed the check-ins and escalations tabs, so its count is
    // now every event on the task rather than comments plus history.
    tabs.push({
      key: 'activity' as TabKey,
      label: T('taskPanel.tabs.activity'),
      count: t ? buildTimeline(t, 'all', this.partsFor(t)).length : 0,
    });
    // Unpack is an editing surface. The *content* it produces now lives
    // read-only in Overview, so there is no reason to show a denied tab to
    // someone who cannot edit.
    if (this.canUnpack()) {
      tabs.push({ key: 'unpack' as TabKey, label: T('taskPanel.tabs.unpack'), count: undefined });
    }
    return tabs;
  });

  /** The scrim: a docked panel that was expanded goes back to its column. */
  protected dismiss(): void {
    if (this.docked()) this.fullscreen.set(false); else this.close.emit();
  }

  /** Whether something typed here would be lost if another task took the
   *  panel. The send-back form is not asked about: its draft is kept. */
  hasUnsaved(): boolean {
    const typed = (...texts: (string | undefined)[]) => texts.some((s) => !!s?.trim());
    const t = this.task();
    const same = (a: string, b: string | undefined) => a.trim() === (b ?? '').trim();
    if (typed(this.cmt.text, ...Object.values(this.ck), this.esc.reason, this.newStepTitle, this.kudosText,
      this.stopComment, this.manual.comment, this.up.howTo, this.up.resources, this.up.reportTo)) return true;
    if (this.manual.hours || this.manual.minutes || this.editingEntry()) return true;
    if (this.cmt.pendingFiles.length > 0 || this.editingStepId() || this.editingCommentId()) return true;
    if (this.cpDrafts.some((c) => !c.id && typed(c.date, c.what))) return true;
    if ([...this.resolveDrafts.values()].some((d) => typed(d.resolution))) return true;
    if (!t) return false;
    if (this.editingContent()) {
      const d = this.contentDraft;
      if (!same(d.description, t.description) || !same(d.why, t.why) || !same(d.successCriteria, t.successCriteria)) return true;
    }
    // Untouched, or saved since (by the content form, or by an unpack): neither is typing.
    const kept = (key: 'why' | 'successCriteria') => same(this.up[key], this.purposeSeed[key]) || same(this.up[key], t[key]);
    return !kept('why') || !kept('successCriteria');
  }

  onEscape(e: Event): void {
    // A dialog over the drawer (confirm, prompt, quick-create) owns Esc.
    if (dialogOpen()) return;
    const at = e.target instanceof HTMLElement ? e.target : null;
    // Beside a list Esc in a field only leaves the field: it may be the
    // list's search, and here a slip would lose what was being typed.
    if (this.inline() && at?.matches('input, textarea, select, [contenteditable="true"]')) {
      if (this.host.nativeElement.contains(at)) at.blur();
      return;
    }
    if (this.docked() && this.fullscreen()) { this.fullscreen.set(false); return; }
    // The send-back form is a step of its own: Esc leaves it, not the task.
    if (this.returnForm()) { this.hideReturn(); return; }
    this.close.emit();
  }

  /** Human name for an org unit. Falls back to the raw id, which is what the
   *  panel used to print unconditionally — an opaque GUID in the "owner"
   *  field. */
  unitName(unitId?: string): string {
    if (!unitId) return '—';
    return this.org.pathOf(unitId);
  }

  // ---- deadline change requests ----

  /** The open request on a task, if any. */
  pendingDeadline(t: Task) { return this.perms.pendingDeadlineRequest(t); }

  /** Deciding needs the same authority that could move the date directly. */
  canDecideDeadline(t: Task): boolean { return this.perms.canDecideDeadlineChange(t); }

  decideDeadline(t: Task, reqId: string, approve: boolean): void {
    this.busy.set(true);
    this.tasks.decideDeadlineChange(t.id, reqId, approve).subscribe({
      next: () => {
        this.busy.set(false);
        this.toasts.success(this.translate.instant(
          approve ? 'taskPanel.deadlineRequest.approved' : 'taskPanel.deadlineRequest.rejected'));
      },
      error: () => {
        this.busy.set(false);
        this.toasts.danger(this.translate.instant('errors.deadlineDecisionFailed'));
      },
    });
  }

  /** The status menu: every status (MENU_STATUSES), each reached in one
   *  pick through the moves between (PermissionService.statusRoute) or shown
   *  disabled with the reason. A one-move status keeps the stage's verb from
   *  stages.json ("release", "send for review"); the stage's "open tab"
   *  actions (unpack, check-in) follow. */
  statusItems(t: Task): StatusItem[] {
    const verbs = new Map<string, string>();
    const tabs: StatusItem[] = [];
    for (const a of this.stageGuide(t)?.actions ?? []) {
      if (a.kind === 'move' && a.to && a.labelKey) verbs.set(a.to, a.labelKey);
      else if (a.kind === 'tab' && a.tab) {
        tabs.push({
          key: 't:' + a.tab + ':' + (a.composer ?? ''), tab: a.tab as TabKey, composer: a.composer,
          labelKey: a.labelKey, icon: a.tab === 'unpack' ? 'inventory_2' : 'edit_note',
        });
      }
    }
    const out: StatusItem[] = MENU_STATUSES.map((to) => {
      const r = this.perms.statusRoute(t, to);
      if (!('path' in r)) return { key: 'm:' + to, to, block: r.block };
      return r.path.length === 1
        ? { key: 'm:' + to, to, labelKey: verbs.get(to) }
        : { key: 'm:' + to, to, via: r.path.slice(0, -1) };
    });
    // Archiving is not a status to route to: one move, from a closed task.
    if (this.perms.canMoveTask(t, 'archived')) out.push({ key: 'm:archived', to: 'archived' });
    return [...out, ...tabs];
  }

  /** The status chip opens a menu only when something in it can be picked. */
  canOpenStatus(t: Task): boolean {
    return this.statusItems(t).some((it) => !it.block);
  }

  protected stepsText(steps: TaskStatus[]): string {
    return steps.map((s) => this.translate.instant('task.status.' + s)).join(' → ');
  }

  runStatusItem(t: Task, it: StatusItem): void {
    this.statusMenu.set(false);
    if (it.to) {
      void this.moveTo(t, it.to);
      return;
    }
    if (it.tab) this.openGuideTab(t, it.tab, it.composer);
  }

  isOverdue(t: Task): boolean {
    return overdueForDoer(t);
  }

  doneCount(t: Task): number { return t.steps.filter((s) => s.done).length; }

  /** Permission alias for the editing UI (fields, checklist, …). Mirrors
   *  auth.CanManageTask; false in view mode (editMode). */
  canManage(t: Task): boolean { return this.editMode() && this.perms.canManageTask(t); }
  /** What the task says — title, content, priority, dates, links, project,
   *  colour, dependencies: auth.CanEditTask, which adds its author and its
   *  reviewer to whoever manages it. False in view mode. */
  canEdit(t: Task): boolean { return this.editMode() && this.perms.canEditTask(t); }
  canFinalClose(t: Task): boolean { return this.perms.canFinalCloseTask(t); }
  /** Logging time is a progress report, like a check-in — so it follows
   *  CanProgressTask, not CanManageTask. Mirrors the server gate; false in
   *  view mode (editMode). */
  canProgress(t: Task): boolean { return this.editMode() && this.perms.canProgressTask(t); }
  /** CanProgressTask in either mode, for the moves a task is opened for
   *  rather than edited: the clock, ticking a checkpoint, attaching files to
   *  a comment. */
  protected mayProgress(t: Task): boolean { return this.perms.canProgressTask(t); }
  /** CanManageTask in either mode — ticking a checklist step is doing the
   *  work, not reshaping the task. Adding, renaming and reordering steps
   *  stay behind canManage (edit mode). */
  protected mayTickSteps(t: Task): boolean { return this.perms.canManageTask(t); }

  // ── Checkpoints ──────────────────────────────────────────────────────
  /** Id of the checkpoint whose tick is in flight — one at a time. */
  protected readonly cpBusy = signal<string | null>(null);

  cpDoneCount(t: Task): number {
    return (t.checkpoints ?? []).filter((c) => !!c.doneAt).length;
  }

  /** Past its date and not reached. Compared by day: a checkpoint due today
   *  is not overdue until tomorrow. */
  cpOverdue(cp: { date: string; doneAt?: string }): boolean {
    if (cp.doneAt) return false;
    return cp.date.slice(0, 10) < new Date().toISOString().slice(0, 10);
  }

  toggleCheckpoint(t: Task, cp: { id: string; doneAt?: string }): void {
    if (this.cpBusy()) return;
    this.cpBusy.set(cp.id);
    this.tasks.setCheckpointDone(t.id, cp.id, !cp.doneAt).subscribe({
      next: () => this.cpBusy.set(null),
      error: () => {
        this.cpBusy.set(null);
        this.toasts.danger(this.translate.instant('taskPanel.checkpoints.saveFailed'));
      },
    });
  }

  // ── Time tracking ──────────────────────────────────────────────────
  //
  // The server owns every number here: elapsed minutes are computed at stop,
  // and the total is maintained with $inc. This component only renders and
  // sends intent, which is why there is no optimistic arithmetic below.

  /** Ticks once a second, but only while this panel shows a running
   *  stopwatch — a clock with no seconds looks frozen, and an interval
   *  that runs on every open panel is a battery drain for nothing. */
  private readonly now = signal(Date.now());
  private readonly driveTick = effect((onCleanup) => {
    const t = this.task();
    if (!t || !this.myTimer(t)) return;
    const id = setInterval(() => this.now.set(Date.now()), 1000);
    // Runs both when the timer stops and when the panel is destroyed, so
    // closing the drawer mid-span cannot leave an interval behind. Setting
    // `now` does not re-enter this effect — it never reads it.
    onCleanup(() => clearInterval(id));
  });

  protected readonly stopOpen = signal(false);
  protected stopComment = '';
  protected readonly manualOpen = signal(false);
  protected manual = { hours: 0, minutes: 0, comment: '' };

  /** The amounts a manual entry almost always is. Offered as one tap each so
   *  the common case needs no typing at all; the two spinners underneath are
   *  for everything else. */
  protected readonly quickAmounts = [15, 30, 45, 60, 90, 120, 240];

  /** Id of the log row whose note is being rewritten, or '' for none. */
  protected readonly editingEntry = signal('');
  protected entryComment = '';

  /** Hosts that swap the panel between tasks in place (the kanban board)
   *  reuse this instance, so a half-typed entry would otherwise follow the
   *  user onto the next task and get logged against the wrong one. */
  private readonly resetTimeFormsOnSwitch = effect(() => {
    this.taskId();
    this.stopOpen.set(false);
    this.manualOpen.set(false);
    this.stopComment = '';
    this.manual = { hours: 0, minutes: 0, comment: '' };
    // Same reason for the log editor: the row id belongs to the task we are
    // leaving, so an open editor on the next task would point at nothing.
    this.editingEntry.set('');
    this.entryComment = '';
  });

  protected fmtMinutes(m: number | undefined): string { return formatMinutes(m); }

  protected readonly entryFlag = entryFlag;
  protected readonly flagIcon = flagIcon;

  /** What a flagged time entry's mark says on hover. */
  protected entryFlagText(e: TimeEntry, flag: 'truncated' | 'autoStopped' | 'long'): string {
    const at = e.endedAt ? formatDate(e.endedAt, 'HH:mm', this.translate.currentLang || 'en') : '';
    switch (flag) {
      case 'truncated':
        return this.translate.instant('timeEntry.flag.truncated', { measured: formatMinutes(e.measuredMinutes) })
          + (e.autoStopped ? ' ' + this.translate.instant('timeEntry.flag.autoStopped', { time: at }) : '');
      case 'autoStopped':
        return this.translate.instant('timeEntry.flag.autoStopped', { time: at });
      default:
        return this.translate.instant('timeEntry.flag.long');
    }
  }
  protected elapsedOf(startedAt: string): string { return formatElapsed(startedAt, this.now()); }

  /** The caller's own stopwatch on this task, if any. Others' timers are
   *  deliberately not surfaced: a colleague's running clock is not something
   *  this panel can act on, and showing it invites stopping it. */
  protected myTimer(t: Task): TimeTimer | undefined {
    const me = this.session.user()?.email?.trim().toLowerCase() ?? '';
    if (!me) return undefined;
    return (t.timeTimers ?? []).find((x) => x.author.trim().toLowerCase() === me);
  }

  /** The log, newest first. */
  protected timeLog(t: Task): TimeEntry[] {
    return [...(t.timeEntries ?? [])].sort((a, b) => b.at.localeCompare(a.at));
  }

  /** Your own entry, or a task you manage. Mirrors the server's
   *  canAmendTimeEntry — being merely responsible is not enough to edit a
   *  colleague's hours. Gates both the note edit and the delete. */
  protected canAmendEntry(t: Task, e: TimeEntry): boolean {
    const me = this.session.user()?.email?.trim().toLowerCase() ?? '';
    if (!this.editMode()) return false;
    if (me && e.author.trim().toLowerCase() === me) return true;
    return this.canManage(t);
  }

  protected beginTimer(t: Task): void {
    this.busy.set(true);
    this.tasks.startTimer(t.id).subscribe({
      next: () => { this.busy.set(false); this.manualOpen.set(false); },
      error: (e) => {
        this.busy.set(false);
        // 409 carries the task that already holds the caller's clock. Naming
        // it is the difference between "no" and "stop the other one first".
        if (e?.error?.code === 'timer_running') {
          const title = e.error.details?.title;
          this.toasts.warning(title
            ? this.translate.instant('taskPanel.time.alreadyRunningOn', { title })
            : this.translate.instant('taskPanel.time.alreadyRunning'));
          return;
        }
        this.toasts.danger(e?.error?.error ?? this.translate.instant('errors.saveTimeFailed'));
      },
    });
  }

  protected submitStop(t: Task, ev: Event): void {
    ev.preventDefault();
    this.busy.set(true);
    this.tasks.stopTimer(t.id, this.stopComment.trim()).subscribe({
      next: (saved) => {
        this.busy.set(false);
        this.stopComment = '';
        this.stopOpen.set(false);
        const e = justLoggedEntry(saved, this.session.user()?.email ?? '');
        if (e?.truncated) {
          this.toasts.warning(this.translate.instant('timerPill.truncated', {
            amount: formatMinutes(e.minutes), measured: formatMinutes(e.measuredMinutes),
          }));
        }
      },
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('errors.saveTimeFailed'));
      },
    });
  }

  protected discardTimer(t: Task): void {
    this.busy.set(true);
    this.tasks.stopTimer(t.id, '', true).subscribe({
      next: () => {
        this.busy.set(false);
        this.stopComment = '';
        this.stopOpen.set(false);
      },
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('errors.saveTimeFailed'));
      },
    });
  }

  /** What the two spinners currently add up to. Negatives and junk land on 0,
   *  which is what disables Save — there is no invalid state to report,
   *  because there is no longer any text to misread. */
  protected manualMinutes(): number {
    const whole = (v: unknown) => {
      const n = Math.floor(Number(v));
      return Number.isFinite(n) && n > 0 ? n : 0;
    };
    return whole(this.manual.hours) * 60 + whole(this.manual.minutes);
  }

  /** A quick chip sets the spinners rather than submitting, so it can be
   *  adjusted or paired with a note before it is saved. */
  protected setManualAmount(minutes: number): void {
    this.manual.hours = Math.floor(minutes / 60);
    this.manual.minutes = minutes % 60;
  }

  protected submitManual(t: Task, ev: Event): void {
    ev.preventDefault();
    const minutes = this.manualMinutes();
    if (minutes === 0) return;
    if (minutes > MAX_TIME_ENTRY_MINUTES) {
      this.toasts.warning(this.translate.instant('taskPanel.time.amountTooLarge'));
      return;
    }
    this.busy.set(true);
    this.tasks.addTimeEntry(t.id, minutes, this.manual.comment.trim()).subscribe({
      next: () => {
        this.busy.set(false);
        this.manual = { hours: 0, minutes: 0, comment: '' };
        this.manualOpen.set(false);
      },
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('errors.saveTimeFailed'));
      },
    });
  }

  /** Opens the note of one log row for rewriting. Only one row at a time:
   *  two open editors would need two drafts, and there is no reason to fix
   *  two notes at once. */
  protected startEntryEdit(e: TimeEntry): void {
    this.entryComment = e.comment ?? '';
    this.editingEntry.set(e.id);
  }

  protected cancelEntryEdit(): void {
    if (this.busy()) return;
    this.editingEntry.set('');
    this.entryComment = '';
  }

  /** Saves the rewritten note. An empty value is a real edit — a note that
   *  says the wrong thing is worse than no note — so it is sent, not skipped.
   *  A failed save leaves the editor open with the text still in it. */
  protected submitEntryComment(t: Task, e: TimeEntry, ev: Event): void {
    ev.preventDefault();
    if (this.busy()) return;
    const next = this.entryComment.trim();
    if (next === (e.comment ?? '')) {
      this.cancelEntryEdit();
      return;
    }
    this.busy.set(true);
    this.tasks.updateTimeEntryComment(t.id, e.id, next).subscribe({
      next: () => {
        this.busy.set(false);
        this.editingEntry.set('');
        this.entryComment = '';
      },
      error: (err) => {
        this.busy.set(false);
        this.toasts.danger(err?.error?.error ?? this.translate.instant('errors.saveTimeFailed'));
      },
    });
  }

  protected removeTimeEntry(t: Task, e: TimeEntry): void {
    this.busy.set(true);
    this.tasks.deleteTimeEntry(t.id, e.id).subscribe({
      next: () => this.busy.set(false),
      error: (err) => {
        this.busy.set(false);
        this.toasts.danger(err?.error?.error ?? this.translate.instant('errors.saveTimeFailed'));
      },
    });
  }

  // ── Acceptance (awaiting_acceptance + viewer is one it waits for) ──

  protected readonly returnReasons = RETURN_REASONS;
  protected readonly returnForm = signal(false);
  private returnOpenedFor = '';
  private readonly openReturnFor = effect(() => {
    const t = this.task();
    if (!this.startReturn() || !t || t.id === this.returnOpenedFor || !this.perms.canAcceptTask(t)) return;
    this.returnOpenedFor = t.id;
    untracked(() => this.openReturn());
  });
  protected readonly returnReason = signal<ReturnReason | ''>('');
  protected returnNote = '';
  private readonly returnDrafts = inject(ReturnDraftsService);

  canAccept(t: Task): boolean { return this.perms.canAcceptTask(t); }

  protected acceptanceRoundOf(t: Task): number {
    return (t.acceptance ?? []).reduce((n, e) => (e.kind === 'sent' && e.round > n ? e.round : n), 0);
  }

  /** The names of the people the task still waits for. */
  protected pendingNames(t: Task): string {
    return pendingAcceptors(t)
      .map((e) => t.responsible.find((p) => p.email.toLowerCase() === e)?.name || e)
      .join(', ');
  }

  protected returnOf(t: Task): AcceptanceEvent | undefined { return lastReturn(t); }

  /** The fields whose change reopened the round, named in the reader's
   *  language — "" when the round was not reopened by an edit. */
  protected editedOf(t: Task): string { return this.fieldNames(roundEdited(t)); }

  protected fieldNames(fields: string[] | undefined): string {
    return (fields ?? [])
      .map((f) => this.translate.instant('notifications.field.' + f))
      .join(this.translate.instant('common.listSeparator'));
  }

  /** The author editing a task someone already accepted: say that a change
   *  in substance starts the acceptance over. */
  protected editResetsAcceptance(t: Task): boolean {
    return this.editMode() && acceptedInRound(t) && this.perms.canEditTask(t);
  }

  protected acceptanceIcon(e: AcceptanceEvent): string {
    switch (e.kind) {
      case 'sent':     return 'send';
      case 'accepted': return 'check_circle';
      case 'returned': return 'undo';
      default:         return 'reply';
    }
  }

  protected acceptTask(t: Task): void {
    this.respond(t, { decision: 'accept' }, 'taskPanel.acceptance.accepted');
  }

  protected openReturn(): void {
    const draft = this.returnDrafts.get(this.taskId());
    this.returnReason.set(draft?.reason ?? '');
    this.returnNote = draft?.note ?? '';
    this.returnForm.set(true);
    // The chosen reason, or the first: a radio group has one tab stop.
    afterNextRender(() => {
      const form = this.host.nativeElement.querySelector<HTMLElement>('.tp__return-reason')?.closest('form');
      (form?.querySelector<HTMLElement>('input[type="radio"]:checked') ?? form?.querySelector<HTMLElement>('input[type="radio"]'))?.focus();
    }, { injector: this.injector });
  }

  /** Cancel throws the form away; Esc and closing the panel keep it. */
  protected cancelReturn(): void {
    this.returnDrafts.clear(this.taskId());
    this.hideReturn();
  }

  protected keepReturn(change: Partial<ReturnDraft>): void {
    if (change.reason !== undefined) this.returnReason.set(change.reason);
    if (change.note !== undefined) this.returnNote = change.note;
    this.returnDrafts.set(this.taskId(), { reason: this.returnReason(), note: this.returnNote });
  }

  private hideReturn(): void {
    this.returnForm.set(false);
    setTimeout(() => this.host.nativeElement.querySelector<HTMLElement>('[data-return] button')?.focus());
  }

  protected submitReturn(t: Task): void {
    const reason = this.returnReason();
    const note = this.returnNote.trim();
    if (!reason || !note) return;
    this.respond(t, { decision: 'return', reason, note }, 'taskPanel.acceptance.returned');
  }

  private respond(t: Task, body: { decision: 'accept' | 'return'; reason?: ReturnReason; note?: string }, okKey: string): void {
    this.busy.set(true);
    this.tasks.respondAcceptance(t.id, body, { ownFailure: true }).subscribe({
      next: () => {
        this.busy.set(false);
        if (this.taskId() === t.id) this.returnForm.set(false);
        this.returnDrafts.clear(t.id);
        this.toasts.success(this.translate.instant(okKey));
      },
      error: (e) => {
        this.busy.set(false);
        this.moves.failed(t, e, this.moves.editErrorText(e), (now) => {
          if (!this.perms.canAcceptTask(now)) this.moves.answeredMeanwhile(t, now, body.decision);
          // The form is still open: send what it says now.
          else if (body.decision === 'return' && this.taskId() === t.id && this.returnForm()) this.submitReturn(now);
          else this.respond(now, body, okKey);
        });
      },
    });
  }

  // ── Review verbs (awaiting_review + viewer is the reviewer) ────────

  protected approveAndClose(t: Task): void {
    // moveTo handles the optional learning-note capture on close.
    this.moveTo(t, 'closed');
  }

  /** Send back to work — comment is mandatory so the responsible knows
   *  what to fix; it lands in the activity thread, then the task moves
   *  back to awaiting_start, where it waits for the doer to start it. */
  protected async sendBack(t: Task): Promise<void> {
    this.busy.set(true);
    await this.moves.move(toSummary(t), 'awaiting_start');
    this.busy.set(false);
  }

  // ── Keyboard verbs — mutation without the mouse (Linear's actual
  //    meaning of "keyboard-first"). Active while the panel is open
  //    and typing focus is elsewhere; taught in the "?" cheatsheet. ──

  @HostListener('document:keydown', ['$event'])
  onPanelKey(e: KeyboardEvent): void {
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    const el = e.target as HTMLElement | null;
    if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT' || el.isContentEditable)) return;
    // Beside a list the letters belong to whichever of the two has the focus.
    if (this.inline() && !el?.closest('.ds-page__pane')) return;
    const t = this.task();
    if (!t) return;
    switch (e.key.toLowerCase()) {
      case 'e':
        if (this.mayEdit(t)) { e.preventDefault(); this.toggleEditMode(); }
        break;
      case 'p':
        if (this.canEdit(t)) { e.preventDefault(); this.toggleMenu('priority'); }
        break;
      case 'd':
        // Straight into the picker, which is the only way the date moves.
        if (this.deadlinePick()) { e.preventDefault(); this.deadlinePick()!.focusControl(); }
        break;
      case 's': {
        // The stage's primary verb: approve when I'm the reviewer,
        // otherwise the guide strip's first action — exactly what the
        // most prominent button on screen would do.
        e.preventDefault();
        if (t.status === 'awaiting_review' && this.canFinalClose(t)) {
          this.approveAndClose(t);
          break;
        }
        const a = this.stageGuide(t)?.actions[0];
        if (a) this.runGuideAction(t, a);
        break;
      }
    }
  }

  // ── Inline edit: title / priority / deadline ───────────────────────

  protected startEditTitle(t: Task): void {
    this.titleDraft = t.title;
    this.editingTitle.set(true);
  }

  protected cancelTitle(): void { this.editingTitle.set(false); }

  protected commitTitle(t: Task): void {
    // Esc fires keydown.escape before blur — the guard makes the
    // follow-up blur-commit a no-op instead of re-saving.
    if (!this.editingTitle()) return;
    this.editingTitle.set(false);
    const title = this.titleDraft.trim();
    if (!title || title === t.title) return;
    this.inlinePatch(t.id, { title });
  }

  protected readonly accessEditing = signal(false);

  protected accessOptions(t: Task): AccessOption[] { return taskAccessOptions(projectLimitOf(t)); }
  protected accessValue(t: Task): AccessChoice { return taskAccessValue(t); }
  protected accessOption(t: Task): AccessOption | undefined {
    const value = taskAccessValue(t);
    return this.accessOptions(t).find((o) => o.value === value);
  }

  protected readonly accessPeopleOpen = signal(false);
  protected audienceOf(t: Task): string { return taskAudience(t.id, t.updatedAt); }

  /** The block stays open: the helper inside it shows who the choice admits. */
  protected setAccess(t: Task, key: AccessChoice): void {
    if (key === taskAccessValue(t)) return;
    this.inlinePatch(t.id, key === 'restricted'
      ? { restricted: true, visibility: '' }
      : { restricted: false, visibility: key });
  }

  protected setPriority(t: Task, priority: Task['priority']): void {
    this.priorityMenu.set(false);
    if (priority === t.priority) return;
    this.inlinePatch(t.id, { priority });
  }

  protected startEditStartDate(t: Task): void {
    this.startDateDraft = t.startDate ? this.toLocalInput(t.startDate) : '';
    this.editingStartDate.set(true);
  }

  protected cancelStartDate(): void { this.editingStartDate.set(false); }

  protected canClearStartDate(t: Task): boolean {
    return this.editMode() && this.perms.canEditTask(t);
  }

  protected commitStartDate(t: Task): void {
    if (!this.editingStartDate()) return;
    if (!this.startDateDraft) {
      if (!t.startDate) {
        this.editingStartDate.set(false);
      } else if (this.canClearStartDate(t)) {
        this.clearStartDate(t);
      } else {
        this.toasts.danger(this.translate.instant('taskPanel.inline.startDateClearDenied'));
      }
      return;
    }
    const ms = Date.parse(this.startDateDraft);
    if (Number.isNaN(ms)) {
      this.toasts.danger(this.translate.instant('errors.startDateFormat'));
      return;
    }
    if (t.deadline && ms >= Date.parse(t.deadline)) {
      this.toasts.danger(this.translate.instant('errors.startAfterDeadline'));
      return;
    }
    this.editingStartDate.set(false);
    if (t.startDate && Date.parse(t.startDate) === ms) return;
    this.inlinePatch(t.id, { startDate: new Date(ms).toISOString() });
  }

  protected clearStartDate(t: Task): void {
    this.editingStartDate.set(false);
    this.inlinePatch(t.id, { startDate: null });
  }

  protected startEditContent(t: Task): void {
    this.contentDraft = {
      description: t.description ?? '',
      why: t.why ?? '',
      successCriteria: t.successCriteria ?? '',
    };
    this.editingContent.set(true);
  }

  protected cancelContent(): void { this.editingContent.set(false); }

  /** Sends only what changed. Unpack requires why + success criteria, so the
   *  server refuses to clear them on an unpacked task (`missing_purpose`);
   *  the form stays open with the draft so nothing typed is lost. */
  protected commitContent(t: Task, ev: Event): void {
    ev.preventDefault();
    const d = this.contentDraft;
    const patch: { description?: string; why?: string; successCriteria?: string } = {};
    const description = d.description.trim();
    if (description !== (t.description ?? '')) patch.description = description;
    const why = d.why.trim();
    if (why !== (t.why ?? '')) patch.why = why;
    const successCriteria = d.successCriteria.trim();
    if (successCriteria !== (t.successCriteria ?? '')) patch.successCriteria = successCriteria;
    if (Object.keys(patch).length === 0) {
      this.editingContent.set(false);
      return;
    }
    this.busy.set(true);
    this.tasks.patch(t.id, patch).subscribe({
      next: () => {
        this.busy.set(false);
        this.editingContent.set(false);
      },
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(accessErrorText(this.translate, e) ?? e?.error?.error ?? this.translate.instant('taskPanel.inline.saveFailed'));
      },
    });
  }

  /** ISO → datetime-local value ("YYYY-MM-DDTHH:mm") in the user's TZ. */
  private toLocalInput(iso?: string): string {
    const d = iso ? new Date(iso) : new Date();
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }

  private inlinePatch(id: string, patch: { title?: string; priority?: Task['priority']; deadline?: string; startDate?: string | null; restricted?: boolean; visibility?: Visibility }): void {
    this.busy.set(true);
    this.tasks.patch(id, patch).subscribe({
      next: () => this.busy.set(false),
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(accessErrorText(this.translate, e) ?? e?.error?.error ?? this.translate.instant('taskPanel.inline.saveFailed'));
      },
    });
  }

  // ── Checklist (steps) actions ─────────────────────────────────────

  protected toggleStepDone(t: Task, s: { id: string; done: boolean }): void {
    if (!this.mayTickSteps(t) || this.stepBusy() === s.id) return;
    this.stepBusy.set(s.id);
    this.tasks.patchStep(t.id, s.id, { done: !s.done }).subscribe({
      next: () => this.stepBusy.set(null),
      error: (e) => {
        this.stepBusy.set(null);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('taskPanel.checklist.saveFailed'));
      },
    });
  }

  protected startEditStep(s: { id: string; title: string }): void {
    this.editingStepTitle = s.title;
    this.editingStepId.set(s.id);
  }

  protected cancelEditStep(): void {
    this.editingStepId.set(null);
    this.editingStepTitle = '';
  }

  protected commitEditStep(t: Task, s: { id: string; title: string }): void {
    if (this.editingStepId() !== s.id) return; // already committed
    const next = (this.editingStepTitle || '').trim();
    if (!next) {
      // Empty input cancels rather than deleting — explicit delete via
      // the × button.
      this.cancelEditStep();
      return;
    }
    if (next === s.title) {
      this.cancelEditStep();
      return;
    }
    this.editingStepId.set(null);
    this.stepBusy.set(s.id);
    this.tasks.patchStep(t.id, s.id, { title: next }).subscribe({
      next: () => { this.stepBusy.set(null); this.editingStepTitle = ''; },
      error: (e) => {
        this.stepBusy.set(null);
        this.editingStepTitle = '';
        this.toasts.danger(e?.error?.error ?? this.translate.instant('taskPanel.checklist.saveFailed'));
      },
    });
  }

  protected addStep(t: Task): void {
    if (this.newStepBusy()) return;
    const title = (this.newStepTitle || '').trim();
    if (!title) return;
    this.newStepBusy.set(true);
    this.tasks.addStep(t.id, title).subscribe({
      next: () => { this.newStepBusy.set(false); this.newStepTitle = ''; },
      error: (e) => {
        this.newStepBusy.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('taskPanel.checklist.saveFailed'));
      },
    });
  }

  protected removeStep(t: Task, s: { id: string }): void {
    if (this.stepBusy() === s.id) return;
    this.stepBusy.set(s.id);
    this.tasks.deleteStep(t.id, s.id).subscribe({
      next: () => this.stepBusy.set(null),
      error: (e) => {
        this.stepBusy.set(null);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('taskPanel.checklist.saveFailed'));
      },
    });
  }

  /** Drop-handler — locally permutes the array for instant UX, then
   *  ships the new ordering to the server. The realtime broadcast +
   *  store.replace() will reconcile if anything diverges. */
  protected onStepDrop(t: Task, ev: CdkDragDrop<unknown>): void {
    if (!this.canManage(t)) return;
    if (ev.previousIndex === ev.currentIndex) return;
    const ids = t.steps.map((s) => s.id);
    moveItemInArray(ids, ev.previousIndex, ev.currentIndex);
    this.tasks.reorderSteps(t.id, ids).subscribe({
      error: (e) => this.toasts.danger(
        e?.error?.error ?? this.translate.instant('taskPanel.checklist.saveFailed')),
    });
  }

  canDelete(t: Task): boolean { return this.editMode() && this.perms.canDeleteTask(t); }

  /** Inline edit of one comment in the Activity feed. */
  protected readonly editingCommentId = signal<string | null>(null);
  protected commentDraft = '';
  private readonly cmtInput = viewChild<ElementRef<HTMLTextAreaElement>>('cmtInput');
  /** Focus the edit box as it opens — a click on the pencil means "type now". */
  private readonly focusCmtInput = effect(() => this.cmtInput()?.nativeElement.focus());

  /** Only the author edits or deletes a comment; the server enforces it. */
  protected isMyComment(author?: string): boolean {
    const me = this.session.user()?.email;
    return !!me && !!author && author.toLowerCase() === me.toLowerCase();
  }

  protected startEditComment(id: string, text: string): void {
    this.commentDraft = text ?? '';
    this.editingCommentId.set(id);
  }

  protected cancelComment(): void { this.editingCommentId.set(null); }

  protected commitComment(t: Task, ev: Event): void {
    ev.preventDefault();
    const id = this.editingCommentId();
    const text = this.commentDraft.trim();
    if (!id || !text) return;
    if (text === t.comments.find((c) => c.id === id)?.text) {
      this.editingCommentId.set(null);
      return;
    }
    this.busy.set(true);
    this.tasks.editComment(t.id, id, text).subscribe({
      next: () => { this.busy.set(false); this.editingCommentId.set(null); },
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(accessErrorText(this.translate, e) ?? e?.error?.error ?? this.translate.instant('taskPanel.inline.saveFailed'));
      },
    });
  }

  protected async deleteComment(t: Task, id: string): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('taskPanel.comments.deleteConfirm'),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok) return;
    this.busy.set(true);
    this.tasks.deleteComment(t.id, id).subscribe({
      next: () => this.busy.set(false),
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('common.error'));
      },
    });
  }

  timeline(t: Task): TimelineItem[] {
    return buildTimeline(t, this.activityFilter(), this.partsFor(t));
  }

  /** The feed split into the reader's local days, newest first. */
  timelineDays(t: Task): TimelineDay[] { return groupByDay(this.timeline(t)); }

  /** A YYYY-MM-DD day as a local Date, so the date pipe doesn't read it as UTC. */
  protected dayDate(day: string): Date {
    const [y, m, d] = day.split('-').map(Number);
    return new Date(y, (m || 1) - 1, d || 1);
  }

  /** A long field's new wording as plain text (it may be stored as HTML). */
  protected readonly quote = quoteText;

  /** The long texts show their new wording under the row. */
  protected longField(item: TimelineItem): boolean {
    const f = item.change?.field;
    return f === 'description' || f === 'why' || f === 'successCriteria';
  }

  /** What a change row says was done, in words: "changed the deadline
   *  05.12 → 09.12", "added an assignee …", "moved to In progress". */
  protected activityText(t: Task, item: TimelineItem): string {
    const tr = (key: string, args?: Record<string, unknown>) => this.translate.instant('taskPanel.activity.did.' + key, args);
    const lang = this.translate.currentLang || 'uk';
    const date = (iso?: string) => iso ? formatDate(iso, 'dd.MM.yyyy, HH:mm', lang) : '—';
    switch (item.kind) {
      case 'history':
        if (!item.from) return tr('created');
        if (item.from === item.to) return tr('blockedReason');
        return tr('moved', { to: this.translate.instant('task.status.' + item.to) });
      case 'deadline': {
        const via = item.via && item.via !== 'edit' ? ' · ' + this.translate.instant('deadlineLog.via.' + item.via) : '';
        return tr('deadline', { from: date(item.from), to: date(item.to) }) + via;
      }
      case 'people': {
        const p = item.people!;
        const parts: string[] = [];
        if (p.added?.length) parts.push(tr('peopleAdded.' + p.field, { names: this.peopleNames(p.added) }));
        if (p.removed?.length) parts.push(tr('peopleRemoved.' + p.field, { names: this.peopleNames(p.removed) }));
        return parts.join('; ');
      }
      case 'field': {
        const c = item.change!;
        if (this.longField(item)) return tr('field.' + c.field);
        return tr('field.' + c.field, { from: this.fieldValue(c.field, c.from), to: this.fieldValue(c.field, c.to) });
      }
      case 'snooze':
        if (item.via === 'due') return this.translate.instant('snooze.log.due');
        if (item.via === 'cancel') return this.translate.instant('snooze.log.cancel');
        return this.translate.instant('snooze.log.set', { day: date(item.to) });
    }
    return '';
  }

  /** A logged field's value as a reader knows it: a priority's label, a date,
   *  a project's or unit's name. */
  private fieldValue(field: string, v?: string): string {
    if (!v) return this.translate.instant('taskPanel.activity.did.none');
    switch (field) {
      case 'priority': return this.translate.instant('task.priority.' + v);
      case 'startDate': return formatDate(v, 'dd.MM.yyyy, HH:mm', this.translate.currentLang || 'uk');
      case 'project': return this.projectName(v);
      case 'unitId': return this.unitName(v);
    }
    return v;
  }

  /** The parts of a job feed its Activity, and can be read on their own. */
  protected readonly activityFilter = signal<'all' | 'parts'>('all');
  /** The parts of this job the reader may open — the feed can only show what
   *  it may read, while the Overview block states the counts in full. */
  protected partsFor(t: Task): Task[] { return this.tasks.partsById()[t.id]?.parts ?? []; }

  /** The job's parts, loaded on taskId change like the files above: the panel
   *  owns the open task, and the Activity feed needs them on a tab where the
   *  Overview block that shows them isn't rendered. */
  private readonly loadParts = effect(() => {
    const id = this.taskId();
    if (!id) return;
    this.tasks.loadParts(id).subscribe({ error: () => { /* the panel stands without them */ } });
  });
  protected activityFilterOptions(t: Task): DsSegOption[] {
    const n = partRowsCount(this.partsFor(t));
    return [
      { value: 'all', label: this.translate.instant('taskParts.activity.all'), icon: 'list' },
      { value: 'parts', label: `${this.translate.instant('taskParts.title')} (${n})`, icon: 'call_split' },
    ];
  }

  // ── Activity composer ───────────────────────────────────────────────
  //
  // A comment, a check-in and an escalation were three tabs, so reading what
  // happened to a task meant knowing which of them an event had been filed
  // under. One selector picks what you are adding; the feed below shows all
  // three, newest first.

  protected readonly composer = signal<'comment' | 'checkin' | 'escalation'>('comment');
  /** View mode offers only the comment box. */
  private readonly composerFollowsMode = effect(() => {
    if (!this.editMode()) untracked(() => this.composer.set('comment'));
  });

  /** The kinds this caller may post, mirroring the server: a check-in is a
   *  progress report (CanProgressTask), a comment and an escalation follow
   *  readability. Rendered as a selector only when there is a choice. */
  protected composerOptions(t: Task): DsSegOption[] {
    const T = (k: string) => this.translate.instant(k);
    const counts = timelineCounts(t);
    const out: DsSegOption[] = [
      { value: 'comment', label: T('taskPanel.activity.addComment'), icon: 'chat' },
    ];
    if (this.canProgress(t)) {
      out.push({
        value: 'checkin',
        label: counts.checkin > 0
          ? `${T('taskPanel.tabs.checkins')} (${counts.checkin})`
          : T('taskPanel.tabs.checkins'),
        icon: 'fact_check',
      });
    }
    if (this.mayVoice(t)) {
      out.push({
        value: 'escalation',
        label: counts.escalation > 0
          ? `${T('taskPanel.tabs.escalations')} (${counts.escalation})`
          : T('taskPanel.tabs.escalations'),
        icon: 'priority_high',
      });
    }
    return out;
  }

  // ── Stage guidance ("your next move") ─────────────────────────────────

  /** Builds the strip's render model for the current task + caller:
   *  the role-specific copy line, up to two gate-passing actions
   *  (first = primary), and at most one time-aware hint. Returns null
   *  until the spec asset has loaded. */
  stageGuide(t: Task): {
    lineKey: string;
    actions: StageAction[];
    hint: { key: string; params: Record<string, number>; severity: string; icon: string } | null;
  } | null {
    const spec = this.stages.spec();
    if (!spec) return null;
    const stage = spec.stages[t.status];
    if (!stage) return null;
    const role = this.perms.taskRole(t);
    const lineKey = stage.lines[role] ?? stage.lines['bystander'];
    const actions = stage.actions
      .filter((a) => this.guideWhenPasses(t, a) && this.guideGatePasses(t, a))
      .slice(0, 2);
    return { lineKey, actions, hint: this.guideHint(t) };
  }

  /** The tab a guide folds into, or null when it keeps its strip. A guide
   *  whose every action is "open tab X", with no time-sensitive hint and no
   *  blocked reason to show, says nothing the tab can't: the strip becomes a
   *  warning mark on that tab (its line moves to the tooltip and to
   *  screen-reader text). A guide that offers a real move keeps the strip —
   *  that button is the panel's primary action. */
  guideTab(t: Task): TabKey | null {
    const g = this.stageGuide(t);
    if (!g || g.hint || g.actions.length === 0) return null;
    if (t.status === 'blocked' && t.blockedReason) return null;
    const tab = g.actions[0].tab;
    if (!tab || !g.actions.every((a) => a.kind === 'tab' && a.tab === tab)) return null;
    return this.visibleTabs().some((v) => v.key === tab) ? tab as TabKey : null;
  }

  private guideWhenPasses(t: Task, a: StageAction): boolean {
    switch (a.when) {
      case 'unpacked':    return !!t.isUnpacked;
      case 'notUnpacked': return !t.isUnpacked;
      case 'hasReviewer': return !!t.reviewer;
      case 'noReviewer':  return !t.reviewer;
      case 'needsAcceptance': return this.perms.needsAcceptance(t);
      case 'noAcceptance':    return !this.perms.needsAcceptance(t);
      default:            return true;
    }
  }

  /** Maps the spec's gate names onto the PermissionService mirrors of
   *  the server's auth.Can* helpers — the strip offers only moves the
   *  server would authorise. */
  private guideGatePasses(t: Task, a: StageAction): boolean {
    switch (a.gate) {
      case 'any':        return true;
      case 'progress':   return this.perms.canProgressTask(t);
      case 'manage':     return this.perms.canManageTask(t);
      case 'start':      return this.perms.canStartTask(t);
      case 'finalClose': return this.perms.canFinalCloseTask(t);
      case 'unpack':     return this.perms.canUnpackTask(t);
      case 'accept':     return this.perms.canAcceptTask(t);
      case 'returnToPrep': return this.perms.canReturnToPrep(t);
      case 'recall':     return this.perms.canRecallReview(t);
      default:           return false;
    }
  }

  /** Time-aware coaching, most urgent wins: overdue > deadline-soon >
   *  stale-checkin. Mirrors the TG bot's trigger
   *  conditions (tg/jobs.go) read-only — the panel never writes the
   *  bot's dedupe stamps, it just re-surfaces the same signals when
   *  the user is actually looking at the task. */
  protected stageHint(t: Task): { key: string; params: Record<string, number>; severity: string; icon: string } | null {
    return this.guideHint(t);
  }

  private guideHint(t: Task): { key: string; params: Record<string, number>; severity: string; icon: string } | null {
    const now = Date.now();
    // Handed in for review, the deadline is no longer the doer's to chase.
    if (deadlineOnDoer(t) && t.deadline) {
      const dl = new Date(t.deadline).getTime();
      if (dl < now) {
        return {
          key: 'stages.hint.overdue',
          params: { days: Math.max(1, Math.floor((now - dl) / 86_400_000)) },
          severity: 'danger', icon: 'event_busy',
        };
      }
      if (dl - now < 86_400_000) {
        return {
          key: 'stages.hint.deadlineSoon',
          params: { hours: Math.max(1, Math.round((dl - now) / 3_600_000)) },
          severity: 'warn', icon: 'schedule',
        };
      }
    }
    if (t.status === 'in_progress') {
      const last = t.checkins.length > 0
        ? Math.max(...t.checkins.map((c) => new Date(c.at).getTime()))
        : new Date(t.updatedAt).getTime();
      if (now - last > 7 * 86_400_000) {
        return { key: 'stages.hint.noCheckin', params: {}, severity: 'info', icon: 'history_toggle_off' };
      }
    }
    return null;
  }

  runGuideAction(t: Task, a: StageAction): void {
    if (a.kind === 'tab' && a.tab) {
      this.openGuideTab(t, a.tab as TabKey, a.composer);
      return;
    }
    if (a.kind === 'move' && a.to) {
      this.moveTo(t, a.to);
      return;
    }
    if (a.kind === 'accept') this.acceptTask(t);
    else if (a.kind === 'return') this.openReturn();
  }

  protected async editBlockedReason(t: Task): Promise<void> {
    const reason = (await this.dialogs.prompt({
      label: this.translate.instant('kanban.blockedReasonPrompt'),
      value: t.blockedReason,
      multiline: true,
      confirmLabel: this.translate.instant('common.save'),
    }) ?? '').trim();
    if (!reason || reason === t.blockedReason) return;
    this.busy.set(true);
    this.tasks.setBlockedReason(t.id, reason).subscribe({
      next: () => this.busy.set(false),
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(accessErrorText(this.translate, e) ?? e?.error?.error ?? this.translate.instant('taskPanel.inline.saveFailed'));
      },
    });
  }

  /** Adding a part is a move the task is opened for, like the status menu:
   *  it reads the real permission in view mode too. A part isn't split
   *  further: one level keeps "who does what" readable on the job. */
  /** Splitting reshapes the task: edit mode and the right to edit it. In view
   *  mode the parts already there stay as a list, without the controls. */
  canAddParts(t: Task): boolean {
    return this.editMode() && !t.parentId && t.status !== 'closed' && t.status !== 'archived' && this.perms.canManageTask(t);
  }
  canFinishParts(t: Task): boolean {
    return this.perms.canMoveTask(t, t.reviewer ? 'awaiting_review' : 'closed');
  }
  finishFromParts(t: Task): void {
    void this.moveTo(t, t.reviewer ? 'awaiting_review' : 'closed');
  }

  /** Moves the task to `target`, however far away it is: the server makes
   *  the moves between in order. The questions belong to the target, so they
   *  are asked once, before the request. */
  async moveTo(t: Task, target: TaskStatus): Promise<void> {
    let reason = '';
    let learningNote = '';
    if (target === 'blocked') {
      reason = await this.dialogs.prompt({
        label: this.translate.instant('kanban.blockedReasonPrompt'),
        multiline: true,
        confirmLabel: this.translate.instant('task.status.blocked'),
      }) ?? '';
      if (!reason) return;
    }
    if (returnsToPrep(t.status, target)) {
      reason = (await this.dialogs.prompt(returnToPrepPrompt(this.translate, target)) ?? '').trim();
      if (!reason) return;
    }
    if (target === 'closed') {
      // Optional capture per Phase L3 — empty string just means "no lesson",
      // and the close still proceeds normally. Dismissing the dialog is
      // therefore not a cancel, exactly as the old prompt() behaved.
      learningNote = (await this.dialogs.prompt({
        label: this.translate.instant('taskPanel.learningPrompt'),
        multiline: true,
        required: false,
        confirmLabel: this.translate.instant('common.save'),
      }) ?? '').trim();
    }
    this.sendMove(t, target, reason, learningNote, false);
  }

  /** The move itself, kept apart from the questions it needs asked so the
   *  one retry below doesn't ask them twice. */
  private sendMove(t: Task, target: TaskStatus, reason: string, learningNote: string, withOpenParts: boolean): void {
    this.busy.set(true);
    this.tasks.move(t.id, target, reason, learningNote, { withOpenParts }).subscribe({
      next: () => this.busy.set(false),
      error: async (e) => {
        this.busy.set(false);
        // Finishing a job while somebody's part is still open: the server
        // refuses once, and only a person can decide to leave that work
        // behind. The count is the server's, so it holds whether or not this
        // reader can see into the department a part sits in.
        const open = openPartsRefused(e);
        if (open !== null) {
          this.tasks.loadParts(t.id).subscribe({ error: () => { /* counts stay as they were */ } });
          if (await this.dialogs.ask({
            message: this.translate.instant('taskParts.openWarn', { count: open }),
            confirmLabel: this.translate.instant('taskParts.finishAnyway'),
          })) this.sendMove(t, target, reason, learningNote, true);
          return;
        }
        const now = movedMeanwhileTo(e);
        if (now !== null) {
          this.toasts.warning(this.translate.instant('statusRoute.movedMeanwhile', {
            status: this.translate.instant('task.status.' + now),
          }));
          return;
        }
        this.toasts.danger(e?.error?.error ?? this.translate.instant('kanban.moveError'));
      }
    });
  }

  // ── Kudos (Phase L3) ──────────────────────────────────────────────────────

  kudosText = '';

  submitKudos(t: Task, ev: Event): void {
    ev.preventDefault();
    const text = this.kudosText.trim();
    if (!text) return;
    this.busy.set(true);
    this.tasks.addKudos(t.id, text).subscribe({
      next: () => {
        this.busy.set(false);
        this.kudosText = '';
        this.endAdd();
        this.toasts.success(this.translate.instant('taskPanel.kudos.sent'));
      },
      error: (e) => { this.busy.set(false); this.toasts.danger(e?.error?.error ?? this.translate.instant('common.error')); }
    });
  }

  submitCheckin(t: Task, ev: Event): void {
    ev.preventDefault();
    this.busy.set(true);
    this.tasks.addCheckin(t.id, this.ck.progress, this.ck.nextStep, this.ck.metric, this.ck.blockers).subscribe({
      next: () => {
        this.busy.set(false);
        this.ck = { progress: '', nextStep: '', metric: '', blockers: '' };
      },
      error: (e) => { this.busy.set(false); this.toasts.danger(e?.error?.error ?? this.translate.instant('errors.saveCheckinFailed')); }
    });
  }

  submitEscalation(t: Task, ev: Event): void {
    ev.preventDefault();
    this.busy.set(true);
    this.tasks.addEscalation(t.id, this.esc.level, this.esc.reason).subscribe({
      next: () => { this.busy.set(false); this.esc = { level: 1, reason: '' }; },
      error: (e) => { this.busy.set(false); this.toasts.danger(e?.error?.error ?? this.translate.instant('common.error')); }
    });
  }

  submitResolve(t: Task, escId: string, level: 1 | 2 | 3, ev: Event): void {
    ev.preventDefault();
    const draft = this.resolveDraft(escId);
    if (!draft.resolution.trim()) return;
    let newDeadlineISO: string | undefined;
    if (level <= 2) {
      if (!draft.newDeadline) {
        this.toasts.danger(this.translate.instant('taskPanel.escalation.errors.deadlineRequired'));
        return;
      }
      const d = new Date(draft.newDeadline);
      if (Number.isNaN(d.getTime()) || d.getTime() <= Date.now()) {
        this.toasts.danger(this.translate.instant('taskPanel.escalation.errors.deadlineFuture'));
        return;
      }
      newDeadlineISO = d.toISOString();
    }
    this.busy.set(true);
    this.tasks.resolveEscalation(t.id, escId, draft.resolution.trim(), newDeadlineISO).subscribe({
      next: () => {
        this.busy.set(false);
        this.resolveDrafts.delete(escId);
        this.toasts.success(this.translate.instant('taskPanel.escalation.resolveDone'));
      },
      error: (e) => {
        this.busy.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('common.error'));
      }
    });
  }

  submitComment(t: Task, ev: Event): void {
    ev.preventDefault();
    const text = (this.cmt.text || '').trim();
    const pending = this.cmt.pendingFiles.slice();
    if (!text && pending.length === 0) return;

    this.busy.set(true);
    this.tasks.addComment(t.id, text || '(file)', this.cmt.mentions).subscribe({
      next: (updated) => {
        // Find the just-created comment to attach pending files —
        // it's the most-recent one authored by the caller. timeline()
        // sorts by descending `at`, but the canonical task has
        // comments in original order; we pick the last whose author
        // matches the session email.
        const me = (this.session.user()?.email || '').toLowerCase();
        const newCmt = [...(updated.comments ?? [])]
          .reverse()
          .find((c) => (c.author || '').toLowerCase() === me);
        if (pending.length > 0 && newCmt) {
          this.uploadCommentFiles(t.id, newCmt.id, pending);
        }
        this.busy.set(false);
        this.cmt = { text: '', mentions: [], pendingFiles: [] };
        this.mentionPicker.set(null);
      },
      error: (e) => { this.busy.set(false); this.toasts.danger(e?.error?.error ?? this.translate.instant('errors.addCommentFailed')); }
    });
  }

  /** POST each pending blob to /files with scope=comment, scopeRef=
   *  newCommentID. Updates the per-comment files index on success
   *  so the new attachment renders immediately. Errors toast but
   *  don't roll back the comment — half-uploaded is better than
   *  losing the text. */
  private uploadCommentFiles(taskID: string, commentID: string, pending: { key: string; file: File }[]): void {
    for (const pf of pending) {
      const fd = new FormData();
      fd.append('scope', 'comment');
      fd.append('scopeRef', commentID);
      fd.append('file', pf.file, pf.file.name);
      this.api.post<DsFileMeta>('/files', fd).subscribe({
        next: (meta) => {
          // Append to the per-comment index so the render updates.
          this._commentFiles.update((cur) => {
            const next = new Map(cur);
            const arr = next.get(commentID) ?? [];
            next.set(commentID, [...arr, meta]);
            return next;
          });
        },
        error: () => this.toasts.danger(this.translate.instant('ds.fileDrop.uploadFailed')),
      });
    }
  }

  submitUnpack(t: Task, ev: Event): void {
    ev.preventDefault();
    const howTo = this.up.howTo || t.howTo || '';
    const resources = this.up.resources || t.resources || '';
    const reportTo = this.up.reportTo || t.reportTo || '';
    const why = this.up.why.trim();
    const successCriteria = this.up.successCriteria.trim();

    // Same order the server checks in, so the message names the first gap.
    if (!howTo.trim() || !resources.trim() || !reportTo.trim()) {
      this.toasts.danger(this.translate.instant('taskPanel.unpack.errors.missing_fields'));
      return;
    }
    if (!why || !successCriteria) {
      this.toasts.danger(this.translate.instant('taskPanel.unpack.errors.missing_purpose'));
      return;
    }

    // Drop incomplete rows; convert YYYY-MM-DD → ISO at noon UTC so all clients
    // render the same day regardless of their local TZ.
    const checkpoints = this.cpDrafts
      .filter((d) => d.date && d.what.trim().length > 0)
      .map((d) => ({
        id: d.id,
        date: new Date(d.date + 'T12:00:00Z').toISOString(),
        what: d.what.trim(),
        doneAt: d.doneAt
      }));

    if (this.longTask(t) && checkpoints.length === 0) {
      this.toasts.danger(this.translate.instant('taskPanel.unpack.checkpointsRequired'));
      return;
    }

    this.busy.set(true);
    this.tasks.unpack(t.id, { why, successCriteria, howTo, resources, reportTo }, checkpoints).subscribe({
      next: (u) => {
        this.busy.set(false);
        this.aiUndo.set(null);
        this.up = { why: u.why ?? why, successCriteria: u.successCriteria ?? successCriteria,
                    howTo: '', resources: '', reportTo: '' };
      },
      error: (e) => { this.busy.set(false); this.toasts.danger(this.unpackErrorMessage(e)); }
    });
  }

  // ── AI draft for the unpack form ─────────────────────────────────

  protected readonly aiModel = signal('');
  protected readonly aiBusy = signal(false);
  protected readonly aiNote = signal('');
  /** The form as it was before the last AI draft, so it can be put back. */
  protected readonly aiUndo = signal<{
    taskId: string;
    up: { why: string; successCriteria: string; howTo: string; resources: string; reportTo: string };
    cp: { id?: string; date: string; what: string; doneAt?: string }[];
  } | null>(null);

  aiReady(): boolean { return !!this.ai.status()?.enabled; }

  aiModels(): DsAiModelOption[] {
    return (this.ai.status()?.models ?? []).map((m) => ({ id: m.id, label: m.label }));
  }

  /** Status is asked for only by someone who could use it, once a session. */
  private readonly loadAiStatus = effect(() => {
    if (this.canUnpack()) untracked(() => this.ai.ensureStatus());
  });

  /** Pre-select the admin's default model once the status arrives. */
  private readonly seedAiModel = effect(() => {
    const st = this.ai.status();
    if (st && !untracked(() => this.aiModel())) this.aiModel.set(st.defaultModel);
  });

  suggestUnpack(t: Task, model: string): void {
    if (this.aiBusy()) return;
    this.aiBusy.set(true);
    this.ai.suggestUnpack(t.id, model).subscribe({
      next: (r) => {
        this.aiBusy.set(false);
        this.aiUndo.set({ taskId: t.id, up: { ...this.up }, cp: this.cpDrafts.map((c) => ({ ...c })) });
        const s = r.suggestion;
        this.up = {
          why: s.why || this.up.why,
          successCriteria: s.successCriteria || this.up.successCriteria,
          howTo: s.howTo || this.up.howTo,
          resources: s.resources || this.up.resources,
          reportTo: s.reportTo || this.up.reportTo,
        };
        if (s.checkpoints.length > 0) {
          // Ticked-off checkpoints are history and stay; the rest is
          // replaced by the draft, which was written seeing them.
          const done = this.cpDrafts.filter((c) => c.doneAt);
          const fresh = s.checkpoints
            .filter((n) => !done.some((d) => d.date === n.date && d.what === n.what))
            .map((n) => ({ date: n.date, what: n.what }));
          this.cpDrafts = [...done, ...fresh];
        }
        const label = this.ai.status()?.models.find((m) => m.id === r.model)?.label ?? r.model;
        this.aiNote.set(this.translate.instant('taskPanel.unpack.ai.applied', {
          model: label, cost: r.costUsd.toFixed(3),
        }));
      },
      error: (e) => {
        this.aiBusy.set(false);
        const code = (e as { error?: { code?: string } })?.error?.code ?? '';
        const key = 'taskPanel.unpack.ai.errors.' + code;
        const msg = code ? this.translate.instant(key) : key;
        this.toasts.danger(msg !== key ? msg : this.translate.instant('taskPanel.unpack.ai.errors.generic'));
      },
    });
  }

  undoSuggestion(): void {
    const prev = this.aiUndo();
    if (!prev) return;
    this.up = { ...prev.up };
    this.cpDrafts = prev.cp.map((c) => ({ ...c }));
    this.aiUndo.set(null);
  }

  /** The server's unpack refusals, in the reader's language. Its `error`
   *  string is English developer text ("…beforehand via patch"), so it is
   *  never shown; an unknown code falls back to the generic message. */
  private unpackErrorMessage(e: unknown): string {
    const code = (e as { error?: { code?: string } })?.error?.code ?? '';
    const key = 'taskPanel.unpack.errors.' + code;
    const msg = code ? this.translate.instant(key) : key;
    return msg !== key ? msg : this.translate.instant('common.error');
  }

  async deleteTask(t: Task): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('taskPanel.labels.deleteConfirm', { title: t.title }),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok) return;
    this.tasks.delete(t.id).subscribe({
      next: () => this.close.emit(),
      error: (e) => this.toasts.danger(e?.error?.error ?? this.translate.instant('common.error'))
    });
  }

  /** Admin-only hard delete: unlike deleteTask (a soft archive) nothing is
   *  left behind — no archived row, inbox entries, files or bonus records.
   *  For clearing test tasks before real users arrive. */
  async purgeTask(t: Task): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('taskPanel.labels.purgeConfirm', { title: t.title }),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok) return;
    this.tasks.purge(t.id).subscribe({
      next: () => this.close.emit(),
      error: (e) => this.toasts.danger(e?.error?.error ?? this.translate.instant('common.error'))
    });
  }
}

