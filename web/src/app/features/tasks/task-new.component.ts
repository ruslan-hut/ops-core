import { ChangeDetectionStrategy, Component, ElementRef, OnInit, computed, inject, signal } from '@angular/core';
import { catchError, forkJoin, map, of } from 'rxjs';
import { CreationDraft, CreationReads, confirmDiscard } from './task-creation';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TasksStore } from '../../state/tasks.store';
import { ApiService } from '../../core/api.service';
import { SessionStore } from '../../state/session.store';
import { TemplatesStore, taskFieldsFromTemplate } from '../../state/templates.store';
import { ResponsibilityStore } from '../../state/responsibility.store';
import { ProjectsStore } from '../../state/projects.store';
import { PeopleStore } from '../../state/people.store';
import { GREY_ZONE_RULES, GreyZoneRule } from '../../shared/grey-zone.rules';
import { PRIORITIES, Priority, isOpsTags, AccessChoice, projectCircle } from '../../shared/models';
import type { DsPerson } from '../../../ui';
import { responsibleUntouched } from './task-new.logic';
import { accessErrorText } from '../../core/access-errors';
import { AccessOption, taskAccessOptions, taskDraftAudience } from '../../shared/access';
import { WhoSeesComponent } from '../../shared/who-sees.component';
import { AccessBlockComponent } from '../../../ui/primitives/access-block.component';
import { FILE_ACCEPT } from '../../../ui/file-view';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { RichTextareaComponent } from '../../../ui/primitives/rich-textarea.component';
import { HelpComponent } from '../../../ui/help/help.component';
import { FieldHelpDirective, HelpTipComponent, PersonPickerComponent, SelectComponent } from '../../../ui';
import type { DsSelectOption } from '../../../ui/primitives/select.component';
import { OrgStore } from '../../state/org.store';
import { PermissionService } from '../../core/permissions.service';
import { WikiLinksFieldComponent } from '../wiki/wiki-links-field.component';
import { namePastedFile } from '../../../ui/stored-file';

@Component({
  selector: 'op-task-new',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '(window:beforeunload)': 'beforeUnload($event)' },
  imports: [
    AccessBlockComponent,
    WhoSeesComponent,
    FormsModule, TranslateModule,
    CardComponent, ButtonComponent, IconComponent, PageComponent, SectionComponent,
    RichTextareaComponent, HelpComponent, FieldHelpDirective, HelpTipComponent,
    WikiLinksFieldComponent, PersonPickerComponent, SelectComponent,
  ],
  template: `
    <ds-page [heading]="'createTask.title' | translate">
      <ds-help topic="task-create" />

      @if (parentId(); as pid) {
        <div class="tn__parent-banner">
          <ds-icon name="subdirectory_arrow_right" [size]="16" />
          <span>{{ 'createTask.subtaskOf' | translate }}</span>
          <strong>{{ parentTitle() }}</strong>
        </div>
      }

      <form (submit)="submit($event)" class="ds-form" novalidate>
        <div class="ds-form__main" [attr.inert]="busy() || createdId() ? '' : null">
        @if (reads.failed().length) {
          <div class="tn__error" role="alert">
            {{ 'createTask.readFailed' | translate }}
            @for (key of reads.failed(); track key) {
              <span>{{ ('createTask.source.' + key) | translate }}</span>
            }
            <ds-button type="button" size="sm" variant="secondary" (click)="reads.retry()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        }


        <!-- Template picker — first, because picking one fills most of what
             follows. It used to sit behind "Show advanced", where nobody
             found it. Shown only when there is something to pick. -->
        @if (templatesStore.list().length > 0) {
          <ds-card padding="md">
            <div class="tn__field">
              <label class="tn__label tn__label--icon" for="tnTemplate">
                <ds-icon name="list_alt" [size]="16" />
                {{ 'createTask.fromTemplate' | translate }}
              </label>
              <select id="tnTemplate" [ngModel]="templateId()" (ngModelChange)="applyTemplate($event)"
                      name="tpl" class="tn__input">
                <option value="">{{ 'createTask.noTemplate' | translate }}</option>
                @for (t of templatesStore.list(); track t.id) {
                  <option [value]="t.id">{{ t.name }}</option>
                }
              </select>
              @if (templateId() && stepTitles.length > 0) {
                <p class="ds-hint">{{ 'createTask.templateSteps' | translate: { count: stepTitles.length } }}</p>
              } @else {
                <p class="ds-hint">{{ 'createTask.hints.fromTemplate' | translate }}</p>
              }
            </div>
          </ds-card>
        }

        <!-- Assignment: who's responsible for this task. ≥1 required;
             multiple allowed for cross-functional work (e.g. CPO + CFO
             on cross-zone tasks like Pricing). -->
        <ds-section data-part="assignment" [heading]="'createTask.sections.assignment' | translate">
          <ds-card padding="md">
            <div class="tn__field">
              <label class="tn__label">{{ 'task.fields.responsible' | translate }} *</label>
              @if (responsible.length === 0) {
                <p class="ds-hint">{{ 'createTask.hints.responsibleEmpty' | translate }}</p>
              }
              <ds-person-picker [people]="assignablePeople()"
                                [value]="responsible"
                                [ariaLabel]="'task.fields.responsible' | translate"
                                [placeholder]="'createTask.responsiblePlaceholder' | translate"
                                (valueChange)="responsible = $event" />
              <p class="ds-hint">{{ 'createTask.hints.responsible' | translate }}</p>
            </div>
            <div class="tn__field">
              <label class="tn__label">{{ 'taskPanel.labels.participants' | translate }}</label>
              <ds-person-picker [people]="people.options()"
                                [value]="participants"
                                [ariaLabel]="'taskPanel.labels.participants' | translate"
                                [placeholder]="'createTask.participantsPlaceholder' | translate"
                                (valueChange)="participants = $event" />
              <p class="ds-hint">{{ 'createTask.hints.participants' | translate }}</p>
            </div>
            <div class="tn__field">
              <label class="tn__label">{{ 'taskPanel.labels.reviewer' | translate }}</label>
              <ds-person-picker [people]="people.options()" [value]="reviewer" [multiple]="false" [replaceable]="true"
                                [ariaLabel]="'taskPanel.labels.reviewer' | translate"
                                [placeholder]="'quickCreate.reviewerDefault' | translate"
                                (valueChange)="reviewer = $event" />
            </div>
            @if (perms.canChooseUnit()) {
              <!-- Admins and chiefs file the task under a department; left
                   empty, it goes to the unit of the first responsible (the
                   unit a chief runs, when the responsible is a chief). -->
              <div class="tn__field">
                <label class="tn__label">{{ 'createTask.unitLabel' | translate }}</label>
                <ds-select [options]="unitOptions()" [clearable]="true"
                           [placeholder]="'createTask.unitAuto' | translate"
                           [ariaLabel]="'createTask.unitLabel' | translate"
                           [(ngModel)]="unitId" name="unitId" />
                <p class="ds-hint">{{ 'createTask.hints.unit' | translate }}</p>
              </div>
            }
          </ds-card>
        </ds-section>

        @if (fromProject() && projectSiblings().length > 0) {
          <ds-section [heading]="'createTask.sections.dependsOn' | translate">
            <ds-card padding="md">
              <div class="tn__field">
                @if (projectDeps.length > 0) {
                  <ul class="tn__people">
                    @for (depId of projectDeps; track depId) {
                      <li class="tn__person">
                        <span class="tn__person-name">{{ siblingTitle(depId) }}</span>
                        <button type="button" class="tn__person-x"
                                (click)="toggleDep(depId)"
                                [attr.aria-label]="'common.remove' | translate">
                          <ds-icon name="close" [size]="12" />
                        </button>
                      </li>
                    }
                  </ul>
                }
                <select class="tn__input" [attr.aria-label]="'createTask.sections.dependsOn' | translate" [ngModel]="''" name="depPick"
                        (ngModelChange)="$event && toggleDep($event)">
                  <option value="">{{ 'createTask.dependsOnPick' | translate }}</option>
                  @for (s of projectSiblings(); track s.id) {
                    @if (!projectDeps.includes(s.id)) {
                      <option [value]="s.id">{{ s.title }}</option>
                    }
                  }
                </select>
                <p class="ds-hint">{{ 'createTask.hints.dependsOn' | translate }}</p>
              </div>
            </ds-card>
          </ds-section>
        }

        <!-- Details -->
        <ds-section data-part="details" [heading]="'createTask.sections.details' | translate">
          <ds-card padding="md">
            <div class="tn__field">
              <label class="tn__label" for="tn-title">{{ 'task.fields.title' | translate }} *</label>
              <input required [(ngModel)]="title" name="title" id="tn-title" class="tn__input" />
              <p class="ds-hint">{{ 'createTask.hints.title' | translate }}</p>
            </div>
            @if (projectSelectOptions().length > 0) {
              <!-- Which bigger thing this belongs to: high in the form,
                   because the project decides who can be put on the task
                   (its own people are assignable) and how wide it may be
                   read. It used to sit in the collapsed "advanced" block. -->
              <div class="tn__field">
                <label class="tn__label">{{ 'createTask.projectLabel' | translate }}</label>
                <ds-select [options]="projectSelectOptions()" [clearable]="true"
                           [placeholder]="'createTask.projectNone' | translate"
                           [ariaLabel]="'createTask.projectLabel' | translate"
                           [ngModel]="linkedProjectId" (ngModelChange)="pickProject($event)" name="proj" />
                <p class="ds-hint">{{ 'createTask.hints.project' | translate }}</p>
              </div>
            }
            <div class="tn__field" [dsFieldHelp]="'fieldHelp.taskNew.why' | translate">
              <label class="tn__label" for="tn-why">{{ 'task.fields.why' | translate }}<ds-help-tip /></label>
              <textarea [(ngModel)]="why" name="why" id="tn-why" rows="3"
                        class="tn__input tn__textarea"></textarea>
              <p class="ds-hint">{{ 'createTask.hints.why' | translate }}</p>
            </div>
            <div class="tn__field" [dsFieldHelp]="'fieldHelp.taskNew.successCriteria' | translate">
              <label class="tn__label" for="tn-criteria">{{ 'task.fields.successCriteria' | translate }}<ds-help-tip /></label>
              <input [(ngModel)]="successCriteria" name="criteria" id="tn-criteria" class="tn__input" />
              <p class="ds-hint">{{ 'createTask.hints.successCriteria' | translate }}</p>
            </div>

            <div class="tn__field">
              <label class="tn__label">{{ 'task.fields.description' | translate }}</label>
              <ds-rich-textarea [ariaLabel]="'task.fields.description' | translate" [(ngModel)]="description" (ngModelChange)="descriptionEdited = true" name="desc"
                                [placeholder]="'createTask.descriptionPlaceholder' | translate"
                                (filesPasted)="addFiles($event.files)" />
              <p class="ds-hint">{{ 'createTask.hints.description' | translate }}</p>
            </div>

            <div class="tn__field">
              <label class="tn__label">{{ 'task.fields.targetMetric' | translate }}</label>
              <p class="tn__hint">{{ 'task.targetMetric.hint' | translate }}</p>
              @for (m of metrics; track $index) {
                <div class="tn__metric-row">
                  <input [(ngModel)]="m.name" [attr.aria-label]="'task.targetMetric.namePlaceholder' | translate" [name]="'mname' + $index" class="tn__input tn__metric-name"
                    [placeholder]="'task.targetMetric.namePlaceholder' | translate" />
                  <input [(ngModel)]="m.value" [attr.aria-label]="'task.targetMetric.valuePlaceholder' | translate" [name]="'mvalue' + $index" type="number" step="any"
                    class="tn__input tn__metric-value"
                    [placeholder]="'task.targetMetric.valuePlaceholder' | translate" />
                  <input [(ngModel)]="m.unit" [attr.aria-label]="'task.targetMetric.unitPlaceholder' | translate" [name]="'munit' + $index" class="tn__input tn__metric-unit"
                    [placeholder]="'task.targetMetric.unitPlaceholder' | translate" />
                  @if (metrics.length > 1) {
                    <button type="button" class="tn__metric-remove" (click)="removeMetric($index)"
                            [attr.aria-label]="'common.remove' | translate">
                      <ds-icon name="close" [size]="14" />
                    </button>
                  }
                </div>
              }
              <button type="button" class="tn__metric-add" (click)="addMetric()">
                <ds-icon name="add" [size]="14" />
                <span>{{ 'task.targetMetric.add' | translate }}</span>
              </button>
            </div>
          </ds-card>
        </ds-section>

        <!-- Schedule -->
        <ds-section data-part="schedule" [heading]="'createTask.sections.schedule' | translate">
          <ds-card padding="md">
            <div class="tn__row">
              <div class="tn__field">
                <label class="tn__label" for="tn-sd">{{ 'task.fields.startDate' | translate }}</label>
                <input type="datetime-local" [(ngModel)]="startDate" name="sd" id="tn-sd" class="tn__input" [min]="todayLocal" />
                <p class="ds-hint">{{ 'createTask.hints.startDate' | translate }}</p>
              </div>
              <div class="tn__field">
                <label class="tn__label" for="tn-dl">{{ 'task.fields.deadline' | translate }}@if (!opsTask()) { *}</label>
                <input [required]="!opsTask()" type="datetime-local" [(ngModel)]="deadline" name="dl" id="tn-dl" class="tn__input" [min]="todayLocal" />
                <p class="ds-hint">{{ 'createTask.hints.deadline' | translate }}</p>
              </div>
              @if (!fromProject()) {
                <div class="tn__field">
                  <label class="tn__label" for="tn-pr">{{ 'task.fields.priority' | translate }}</label>
                  <select [(ngModel)]="priority" (ngModelChange)="priorityEdited = true" name="pr" id="tn-pr" class="tn__input">
                    @for (p of priorities; track p.key) {
                      <option [value]="p.key">{{ p.labelKey | translate }}</option>
                    }
                  </select>
                  <p class="ds-hint">{{ 'createTask.hints.priority' | translate }}</p>
                </div>
              }
            </div>
          </ds-card>
        </ds-section>

        <!-- Advanced fields — collapsed by default so the everyday
             create stays light (subtraction pass: the form used to LEAD
             with the process cascade). Process placement, templates,
             KPI and tags are power-user territory; the COO himself flagged
             these blocks as attention-heavy. The project link used to be
             here and is now in Details — it decides who may be put on the
             task, which is not a power-user concern.
             Hidden entirely for project tasks (simplified form). -->
        <!-- Who sees the task is its own decision, so it stays out of "advanced". -->
        <ds-access-block data-part="access" [options]="accessOptions()" [value]="access"
                         [noteKey]="linkedProjectId ? 'access.note.limitedByProject' : ''"
                         (valueChange)="access = $any($event)">
          <op-who-sees [source]="audience()" />
        </ds-access-block>

        @if (!fromProject()) {
          <button type="button" class="tn__advanced-toggle" [attr.aria-expanded]="advancedOpen()" (click)="advancedOpen.set(!advancedOpen())">
            <ds-icon [name]="advancedOpen() ? 'expand_less' : 'expand_more'" [size]="16" />
            {{ (advancedOpen() ? 'createTask.hideAdvanced' : 'createTask.showAdvanced') | translate }}
          </button>
        }

        @if (!fromProject() && advancedOpen()) {
        <ds-section [heading]="'createTask.sections.origin' | translate">
          <ds-card padding="md">
            <!-- Cascade: Macro → Process → Subprocess. Each level
                 narrows the next; clearing a parent clears children. -->
            <div class="tn__field" [dsFieldHelp]="'fieldHelp.taskNew.processMacro' | translate">
              <label class="tn__label" for="tn-macro">{{ 'createTask.processMacro' | translate }}<ds-help-tip /></label>
              <select [(ngModel)]="processMacro" name="macro" id="tn-macro" class="tn__input"
                      (ngModelChange)="onMacroChange($event)">
                <option value="">{{ 'createTask.processMacroAny' | translate }}</option>
                @for (m of macroOptions(); track m.name) {
                  <option [value]="m.name">{{ m.name }} ({{ m.owner }})</option>
                }
              </select>
              <p class="ds-hint">{{ 'createTask.hints.processMacro' | translate }}</p>
              @if (suggestedOwner(); as s) {
                @if (!isResponsible(s.email)) {
                  <p class="tn__hint">
                    <ds-icon name="auto_awesome" [size]="14" />
                    {{ 'createTask.suggestedOwner' | translate: { name: s.name, role: s.role } }}
                    <button type="button" class="tn__inline-action" (click)="addResponsible(s.email, s.name)">
                      {{ 'createTask.useSuggestion' | translate }}
                    </button>
                  </p>
                }
              }
            </div>

            @if (processOptions().length > 0) {
              <div class="tn__field">
                <label class="tn__label" for="tn-proc">{{ 'createTask.process' | translate }}</label>
                <select [(ngModel)]="processName" name="proc" id="tn-proc" class="tn__input"
                        (ngModelChange)="onProcessChange($event)">
                  <option value="">{{ 'createTask.processAny' | translate }}</option>
                  @for (p of processOptions(); track p.name) {
                    <option [value]="p.name">{{ p.name }}</option>
                  }
                </select>
                <p class="ds-hint">{{ 'createTask.hints.process' | translate }}</p>
              </div>
            }

            @if (subprocessOptions().length > 0) {
              <div class="tn__field">
                <label class="tn__label" for="tn-subproc">{{ 'createTask.subprocess' | translate }}</label>
                <select [(ngModel)]="subprocess" name="subproc" id="tn-subproc" class="tn__input">
                  <option value="">{{ 'createTask.subprocessAny' | translate }}</option>
                  @for (s of subprocessOptions(); track s) {
                    <option [value]="s">{{ s }}</option>
                  }
                </select>
                <p class="ds-hint">{{ 'createTask.hints.subprocess' | translate }}</p>
              </div>
            }
          </ds-card>
        </ds-section>

        <ds-section [heading]="'createTask.sections.extras' | translate">
          <ds-card padding="md">
            @if (canSetKpi()) {
              <div class="tn__field" [dsFieldHelp]="'fieldHelp.taskNew.kpiBonus' | translate">
                <label class="tn__label" for="tn-kpi">{{ 'createTask.kpiBonus' | translate }}<ds-help-tip /></label>
                <input type="number" min="0" [(ngModel)]="kpiBonus" name="kpi" id="tn-kpi" class="tn__input" />
                <p class="ds-hint">{{ 'createTask.hints.kpiBonus' | translate }}</p>
              </div>
            }
            <div class="tn__field">
              <label class="tn__label" for="tn-tags">{{ 'createTask.tagsLabel' | translate }}</label>
              @if (tags.length > 0) {
                <ul class="tn__people">
                  @for (tag of tags; track tag) {
                    <li class="tn__person">
                      <span class="tn__person-name">{{ tag }}</span>
                      <button type="button" class="tn__person-x"
                              (click)="removeTag(tag)"
                              [attr.aria-label]="'common.remove' | translate">
                        <ds-icon name="close" [size]="12" />
                      </button>
                    </li>
                  }
                </ul>
              }
              <div class="tn__person-combo">
                <input type="text" class="tn__input"
                       [(ngModel)]="tagInput" name="tags" id="tn-tags"
                       (keydown)="onTagKeydown($event)"
                       (focus)="tagPickerOpen.set(true)"
                       (blur)="onTagBlur()"
                       [placeholder]="'createTask.tagsPlaceholder' | translate" />
                @if (tagPickerOpen() && tagSuggestions().length > 0) {
                  <ul class="tn__person-picker" (mousedown)="$event.preventDefault()">
                    @for (s of tagSuggestions(); track s) {
                      <li>
                        <button type="button" class="tn__person-pick" (click)="addTag(s)">
                          <span class="tn__person-pick-name">{{ s }}</span>
                        </button>
                      </li>
                    }
                  </ul>
                }
              </div>
              <p class="ds-hint">{{ 'createTask.hints.tags' | translate }}</p>
            </div>
            <div class="tn__field">
              <label class="tn__label">{{ 'taskPanel.wikiLinks.heading' | translate }}</label>
              <op-wiki-links-field [(links)]="wikiLinks" />
              <p class="ds-hint">{{ 'fieldHelp.taskPanel.wikiLinks' | translate }}</p>
            </div>
          </ds-card>
        </ds-section>
        }

        <!-- Files: attach at creation. Blobs are held locally and
             POSTed to /files (scope=task) once the task exists. -->
        <ds-section data-part="files" [heading]="'createTask.sections.files' | translate">
          <ds-card padding="md">
            <div class="tn__field">
              @if (pendingFiles.length > 0) {
                <ul class="tn__files">
                  @for (pf of pendingFiles; track pf.key) {
                    <li class="tn__file">
                      <ds-icon name="attach_file" [size]="14" />
                      <span class="tn__file-name">{{ pf.file.name }}</span>
                      <button type="button" class="tn__person-x"
                              (click)="removePendingFile(pf.key)"
                              [attr.aria-label]="'common.remove' | translate">
                        <ds-icon name="close" [size]="12" />
                      </button>
                    </li>
                  }
                </ul>
              }
              <label class="tn__attach-btn">
                <ds-icon name="upload_file" [size]="16" />
                <span>{{ 'createTask.attachFiles' | translate }}</span>
                <input type="file" multiple class="tn__attach-input"
                       [accept]="fileAccept"
                       (change)="onPickFiles($event)" />
              </label>
              <p class="ds-hint">{{ 'createTask.hints.files' | translate }}</p>
            </div>
          </ds-card>
        </ds-section>

        </div>

        <div class="ds-form__side">
        <div class="ds-form__bar">
          <nav class="ds-form__nav" [attr.aria-label]="'createTask.parts' | translate">
            @for (part of parts; track part.key) {
              <button type="button" (click)="goTo(part.key)">{{ part.labelKey | translate }}</button>
            }
          </nav>
          @if (triggeredGreyZones().length) {
            <div class="tn__grey">
              <div class="tn__grey-head">
                <ds-icon name="warning" [size]="16" />
                <span>{{ 'createTask.greyZone.heading' | translate }}</span>
              </div>
              <ul>
                @for (g of triggeredGreyZones(); track g.id) {
                  <li>{{ g.messageKey | translate }}</li>
                }
              </ul>
            </div>
          }
          @if (err()) {
            <div class="tn__error" role="alert">
              <ds-icon name="error" [size]="16" />
              <span>{{ err() }}</span>
            </div>
          }
          @if (createdId()) {
            <div class="tn__error" role="status">
              {{ (busy() ? 'createTask.uploading' : 'createTask.filesPending') | translate }}
              <span class="ds-tabular">{{ pendingFiles.length }}</span>
            </div>
          }
          <ds-button type="button" variant="ghost" (click)="back()" [disabled]="busy()">
            {{ (createdId() ? 'ds.pane.leave' : 'common.cancel') | translate }}
          </ds-button>
          <ds-button type="submit" variant="primary" [loading]="busy()">
            <ds-icon ds-button-leading [name]="createdId() ? 'refresh' : 'add'" [size]="18" />
            {{ (createdId() ? 'common.retry' : 'common.create') | translate }}
          </ds-button>
        </div>
        </div>
      </form>
    </ds-page>
  `,
  styles: [`
    [data-part] { scroll-margin-top: calc(var(--page-head, 0px) + 0.5rem); }

    .tn__field { display: flex; flex-direction: column; gap: 0.375rem; }
    .tn__field + .tn__field { margin-top: 1rem; }
    .tn__label { font-size: 0.8125rem; font-weight: 500; color: var(--text-secondary); }
    .tn__label--icon { display: inline-flex; align-items: center; gap: 0.375rem; }
    .tn__input {
      padding: 0.5rem 0.625rem;
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
      color: var(--text-primary);
      font: inherit; font-size: 0.875rem;
      width: 100%; min-width: 0;
    }
    .tn__input:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
    .tn__textarea { min-height: 84px; resize: vertical; }
    .tn__row { display: grid; grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr)); gap: 0.75rem; }

    .tn__hint {
      display: inline-flex; align-items: center; gap: 0.375rem;
      font-size: 0.75rem; color: var(--text-muted); margin: 0;
    }
    /* Responsible / people chip list — pill of name + × remove,
       inline "Add by email" form below. Empty state shows a hint. */
    .tn__people {
      list-style: none; margin: 0.25rem 0; padding: 0;
      display: flex; flex-wrap: wrap; gap: 0.375rem;
    }
    .tn__person {
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.1875rem 0.375rem 0.1875rem 0.5rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-pill);
      font-size: 0.8125rem; color: var(--text-primary);
    }
    .tn__person-name {
      max-width: 22ch;
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }
    .tn__person-x {
      display: inline-flex; align-items: center; justify-content: center;
      width: 18px; height: 18px;
      background: transparent; border: none; cursor: pointer;
      color: var(--text-muted); border-radius: 50%; padding: 0;
    }
    .tn__person-x:hover { background: var(--surface-canvas); color: var(--text-primary); }
    .tn__files {
      list-style: none; margin: 0 0 0.5rem; padding: 0;
      display: flex; flex-direction: column; gap: 0.25rem;
    }
    .tn__file {
      display: flex; align-items: center; gap: 0.375rem;
      padding: 0.375rem 0.5rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
      font-size: 0.8125rem; color: var(--text-primary);
    }
    .tn__file-name {
      flex: 1; min-width: 0;
      overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
    }
    .tn__attach-btn {
      display: inline-flex; align-items: center; gap: 0.375rem;
      padding: 0.375rem 0.75rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-md);
      color: var(--text-secondary); cursor: pointer;
      font-size: 0.8125rem;
      transition: background var(--motion-fast) var(--motion-ease), color var(--motion-fast) var(--motion-ease);
    }
    .tn__attach-btn { position: relative; }
    /* Out of sight but in the tab order. */
    .tn__attach-input { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
    .tn__attach-btn:has(:focus-visible) { outline: 2px solid var(--accent); outline-offset: 2px; }
    .tn__attach-btn:hover { background: var(--accent-soft); color: var(--accent); }
    .tn__person-combo { position: relative; flex: 1; min-width: 0; }
    .tn__person-combo .tn__input { width: 100%; }
    .tn__person-picker {
      position: absolute; left: 0; right: 0; top: calc(100% + 2px);
      max-height: 14rem; overflow-y: auto; z-index: var(--z-dropdown);
      margin: 0; padding: 0.25rem 0; list-style: none;
      background: var(--surface-raised);
      border-radius: var(--radius-sm);
      box-shadow: var(--shadow-2);
    }
    .tn__person-pick {
      width: 100%; display: flex; flex-direction: column; align-items: flex-start;
      gap: 0.125rem; padding: 0.375rem 0.625rem;
      background: transparent; border: none; cursor: pointer;
      text-align: left; font: inherit;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .tn__person-pick:hover { background: var(--surface-sunken); }
    .tn__person-pick-name { color: var(--text-primary); font-size: 0.875rem; }
    .tn__inline-action {
      margin-left: 0.375rem;
      background: transparent; border: none; cursor: pointer;
      color: var(--accent); font: inherit; font-size: 0.75rem;
      text-decoration: underline; padding: 0;
    }
    .tn__advanced-toggle {
      display: inline-flex; align-items: center; gap: 0.25rem;
      align-self: flex-start;
      padding: 0.375rem 0.75rem;
      /* It sits on the page, not in a card, where a sunken fill would be a
         dark smudge in dark mode — so it is a ghost that fills on hover. */
      background: transparent;
      border: none;
      border-radius: var(--radius-pill);
      cursor: pointer;
      color: var(--text-secondary); font-size: 0.8125rem;
      transition: color var(--motion-fast) var(--motion-ease),
                  background var(--motion-fast) var(--motion-ease);
    }
    .tn__advanced-toggle:hover { color: var(--accent); background: var(--accent-soft); }

    /* Subtask-mode banner — shows when /tasks/new was opened with
       ?parent=<id> so the user is reminded what they're creating
       under. Visually distinct through its accent wash. */
    .tn__parent-banner {
      display: inline-flex; align-items: center; gap: 0.375rem;
      padding: 0.5rem 0.75rem;
      background: var(--accent-soft);
      border-radius: var(--radius-md);
      font-size: 0.8125rem; color: var(--text-primary);
      max-width: max-content;
    }
    .tn__parent-banner > strong { font-weight: 600; }
    .tn__metric-row {
      display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1fr) auto;
      gap: 0.5rem; margin-top: 0.25rem; align-items: center;
    }
    @media (max-width: 480px) { .tn__metric-row { grid-template-columns: 1fr; } }
    .tn__metric-remove {
      display: inline-flex; align-items: center; justify-content: center;
      width: 28px; height: 28px; background: transparent; border: none;
      cursor: pointer; color: var(--text-muted); border-radius: 50%; padding: 0;
    }
    .tn__metric-remove:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .tn__metric-add {
      display: inline-flex; align-items: center; gap: 0.25rem;
      margin-top: 0.5rem; padding: 0.25rem 0.625rem;
      background: var(--surface-sunken); border: none;
      border-radius: var(--radius-pill); cursor: pointer;
      color: var(--text-secondary); font-size: 0.75rem;
    }
    .tn__metric-add:hover { color: var(--accent); background: var(--accent-soft); }
    .tn__checkbox {
      display: inline-flex; align-items: center; gap: 0.375rem;
      margin-top: 0.25rem;
      font-size: 0.8125rem; color: var(--text-secondary);
      cursor: pointer;
    }

    .tn__grey {
      display: flex; flex-direction: column; gap: 0.375rem;
      flex-basis: 100%; box-sizing: border-box; max-height: 9rem; overflow-y: auto;
      padding: 0.75rem 0.875rem;
      background: var(--status-review-bg);
      color: var(--status-review-fg);
      border-radius: var(--radius-md);
      font-size: 0.8125rem;
    }
    .tn__grey-head {
      display: inline-flex; align-items: center; gap: 0.375rem;
      font-family: var(--font-display);
      font-weight: 600; font-size: 0.8125rem; letter-spacing: 0.02em;
    }
    .tn__grey ul { list-style: disc; margin: 0; padding-left: 1.125rem; display: flex; flex-direction: column; gap: 0.125rem; }

    .tn__error {
      overflow-wrap: anywhere; flex-wrap: wrap;
      display: flex; align-items: center; gap: 0.5rem; flex-basis: 100%;
      padding: 0.5rem 0.75rem;
      background: var(--status-blocked-bg);
      color: var(--status-blocked-fg);
      border-radius: var(--radius-md);
      font-size: 0.8125rem;
    }
  `]
})
export class TaskNewComponent implements OnInit {
  protected readonly fileAccept = FILE_ACCEPT;
  protected readonly parts = [
    { key: 'assignment', labelKey: 'createTask.sections.assignment' },
    { key: 'details', labelKey: 'createTask.sections.details' },
    { key: 'schedule', labelKey: 'createTask.sections.schedule' },
    { key: 'access', labelKey: 'access.heading' },
    { key: 'files', labelKey: 'createTask.sections.files' },
  ];
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly store = inject(TasksStore);
  private readonly api = inject(ApiService);

  /** Files chosen on the create form. Held as blobs until the task
   *  exists, then POSTed to /files (scope=task). The COO wanted file
   *  attach available at creation, not only in the open task. */
  pendingFiles: { key: string; file: File }[] = [];
  private readonly session = inject(SessionStore);

  /** KPI-bonus is a managerial lever — only managers and system
   *  admins see/set it (per the COO spec: only heads add a KPI
   *  bonus). Employees never see the field; the server ignores a
   *  value they can't send. */
  readonly canSetKpi = computed(() =>
    this.session.isChief() || this.session.isSystemAdmin());

  /** Other tasks already in this project — candidates for the
   *  "depends on" picker. Empty until a project is chosen. */
  readonly projectSiblings = computed<{ id: string; title: string }[]>(() => {
    const pid = this.projectId();
    if (!pid) return [];
    return this.store.tasks()
      .filter((t) => t.linkedProjectId === pid)
      .map((t) => ({ id: t.id, title: t.title }));
  });
  private readonly translate = inject(TranslateService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly toast = inject(ToastService);
  readonly templatesStore = inject(TemplatesStore);
  readonly responsibilityStore = inject(ResponsibilityStore);
  readonly projects = inject(ProjectsStore);
  readonly people = inject(PeopleStore);
  readonly perms = inject(PermissionService);
  private readonly org = inject(OrgStore);

  /** Department chosen in the form; empty — taken from the project, else
   *  from the responsible. */
  unitId = '';

  /** Projects the caller may file tasks under (tasks.CanAddToProject): all
   *  of them for admins and chiefs, else those the caller is responsible for. */
  readonly projectOptions = computed(() =>
    this.projects.active().filter((p) => this.perms.canAddToProject(p)));

  /** The project picker's rows: the product it sits in, else its description,
   *  as the hint — `<ds-select>` searches that too, so a word from either
   *  finds the entry. Same shape as the quick-create overlay's. */
  readonly projectSelectOptions = computed<DsSelectOption[]>(() => {
    const names = new Map(this.projects.projects().map((p) => [p.id, p.name] as const));
    return this.projectOptions().map((p) => ({
      value: p.id,
      label: p.name,
      hint: (p.parentId ? names.get(p.parentId) : undefined) ?? p.description ?? undefined,
    }));
  });

  /** Picking a project takes its responsible people as the task's — but only
   *  while nobody has been named yet (`responsibleUntouched`), since the
   *  picker sits below the assignment block and would replace that choice
   *  off-screen. The department follows the project on the server unless one
   *  is chosen. A chief reassigns afterwards like any task. */
  pickProject(id: string): void {
    if (this.linkedProjectId !== id) this.projectDeps = [];
    this.projectId.set(id);
    const p = this.projects.projects().find((x) => x.id === id);
    if (p?.responsible?.length && responsibleUntouched(this.responsible, this.session.user()?.email)) {
      this.responsible = p.responsible.map((r) => ({ email: r.email, name: r.name || r.email }));
    }
    // A closed project already protects the task: closing it too would hide it
    // from the project's people, so that must be chosen after picking the project.
    if (p?.restricted || !this.accessOptions().some((o) => o.value === this.access)) this.access = '';
  }

  /** Who the form as it stands would admit. */
  audience(): string {
    return taskDraftAudience({
      access: this.access, responsible: this.responsible, participants: this.participants, reviewer: this.reviewer[0],
      unitId: this.unitId, linkedProjectId: this.linkedProjectId,
    });
  }

  /** Who the responsible picker offers: the directory the caller may assign,
   *  plus the people of the project the task is being filed under — a project
   *  is a department for the people in it (tasks.AssignableInProject). */
  assignablePeople(): DsPerson[] {
    const p = this.projects.projects().find((x) => x.id === this.linkedProjectId);
    return this.people.assignableIn(this.perms.assignableCircle(p ? projectCircle(p) : []));
  }

  /** What the task may choose, given its project. */
  accessOptions(): AccessOption[] {
    const p = this.projects.projects().find((x) => x.id === this.linkedProjectId);
    return taskAccessOptions(p ? { restricted: p.restricted, visibility: p.visibility } : null);
  }
  readonly unitOptions = computed<DsSelectOption[]>(() =>
    this.org.departments()
      .filter((u) => u.active)
      .map((u) => ({ value: u.id, label: u.name, hint: u.path }))
      .sort((a, b) => (a.hint ?? '').localeCompare(b.hint ?? '')));

  readonly priorities = PRIORITIES;
  readonly macroOptions = computed(() => this.responsibilityStore.macros());

  // A method, not a computed: it reads plain ngModel fields, which a
  // computed would never see change.
  suggestedOwner(): { role: string; name: string; email: string } | null {
    const macro = this.processMacro;
    if (!macro) return null;
    const map = this.responsibilityStore.data();
    if (!map) return null;
    const m = map.macros[macro];
    if (!m) return null;
    const glossary = map.glossary as Record<string, { name?: string; email?: string }> | undefined;
    // COO remark: suggest the owner of the chosen PROCESS, not the
    // macro-process owner — the process owner is the person who will
    // actually run the work. Fall back to the macro owner when no
    // process is picked yet or its owner has no glossary entry.
    const procName = this.processName;
    if (procName) {
      const proc = m.processes.find((p) => p.name === procName);
      const procPerson = proc?.owner ? glossary?.[proc.owner] : undefined;
      if (procPerson?.email) {
        return { role: proc!.owner, name: procPerson.name || procPerson.email, email: procPerson.email };
      }
    }
    const person = glossary?.[m.owner];
    if (!person?.email) return null;
    return { role: m.owner, name: person.name || person.email, email: person.email };
  }

  title = '';
  why = '';
  successCriteria = '';
  description = '';
  deadline = '';
  startDate = '';
  /** `min` for the datetime-local inputs — today at 00:00 in local
   *  time, formatted as YYYY-MM-DDTHH:mm so the browser blocks past
   *  dates in the picker. Server/submit re-checks against start-of-day. */
  readonly todayLocal = (() => {
    const d = new Date();
    d.setHours(0, 0, 0, 0);
    const pad = (n: number) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
  })();
  /** True when the form was opened from a project (?project=<id>).
   *  Project tasks get a simplified form — the COO spec drops the
   *  process cascade, priority and the extras (KPI/tags) block, since
   *  those are set at the project level. */
  readonly fromProject = signal(false);
  /** Power-user fields (process cascade, template picker, KPI, tags,
   *  project link) live behind this toggle — collapsed by default so
   *  the everyday create reads: what → goal → who → when → files. */
  readonly advancedOpen = signal(false);
  /** Project sibling task IDs this task depends on (Finish-to-Start).
   *  COO spec: a project task can link to already-created tasks in the
   *  same project; the link sequences them on the Gantt. */
  projectDeps: string[] = [];
  priority: Priority = 'medium';
  kpiBonus = 0;
  processName = '';
  processMacro = '';
  subprocess = '';
  stepTitles: string[] = [];
  /** Chosen tags as chips (replaces the old single comma-split
   *  string — the COO reported the old field read everything as one
   *  tag). tagInput is the live typing buffer. */
  tags: string[] = [];
  tagInput = '';
  readonly tagPickerOpen = signal(false);
  private readonly projectId = signal('');
  get linkedProjectId(): string { return this.projectId(); }
  reviewer: { email: string; name: string }[] = [];
  wikiLinks: string[] = [];
  /** Who sees the task: closed, or a visibility level ('' — the department). */
  access: AccessChoice = '';
  /** Chip-list of who's accountable. Pre-populated to [self] in
   *  ngOnInit; edited through the person picker. ≥1 is required at submit. */
  responsible: { email: string; name: string }[] = [];
  participants: { email: string; name: string }[] = [];
  /** Multi-KPI: a list of metric rows. Always at least one row so the
   *  initial form renders the inputs; rows with blank name are dropped
   *  on submit (and server-side again as belt-and-suspenders). */
  metrics: { name: string; value: number | null; unit: string }[] = [
    { name: '', value: null, unit: '' },
  ];
  /** When the form was opened with ?parent=<id>, we're creating a
   *  subtask. Captured into a signal so the banner above the form can
   *  show "Subtask of: <parent title>". */
  protected readonly parentId = signal<string | null>(null);
  protected readonly parentTitle = signal<string | null>(null);

  readonly busy = signal(false);
  readonly err = signal<string | null>(null);

  protected readonly reads = new CreationReads();
  protected readonly createdId = signal('');
  private readonly discard = confirmDiscard();
  private readonly draft = (this.router.getCurrentNavigation()?.extras.info as { taskDraft?: CreationDraft } | undefined)?.taskDraft;
  private initial = '';
  private saved = false;

  private snapshot(): string {
    return JSON.stringify([this.title, this.why, this.successCriteria, this.description, this.deadline, this.startDate,
      this.priority, this.kpiBonus, this.processMacro, this.processName, this.subprocess, this.stepTitles, this.tags,
      this.tagInput, this.linkedProjectId, this.projectDeps, this.wikiLinks, this.access, this.unitId, this.responsible,
      this.participants, this.reviewer, this.metrics, this.pendingFiles.map((p) => p.key)]);
  }

  private dirty(): boolean {
    return !this.saved && (!!this.draft || !!this.createdId() || this.snapshot() !== this.initial);
  }

  canLeave(): boolean | Promise<boolean> {
    if (this.busy()) return false;
    return !this.dirty() || this.discard(!!this.createdId());
  }

  protected beforeUnload(event: BeforeUnloadEvent): void {
    if (this.busy() || this.dirty()) event.preventDefault();
  }

  ngOnInit(): void {
    const params = this.route.snapshot.queryParamMap;
    const d = this.draft;
    const user = this.session.user();
    this.title = d?.title ?? params.get('title') ?? '';
    this.why = d?.why ?? params.get('why') ?? '';
    this.successCriteria = d?.successCriteria ?? params.get('successCriteria') ?? '';
    this.wikiLinks = d?.wikiLinks ?? params.getAll('wiki').map((r) => r.trim()).filter(Boolean);
    this.responsible = d?.responsible ?? (user ? [{ email: user.email, name: user.name || user.email }] : []);
    if (d) {
      this.description = d.description;
      this.priority = d.priority;
      this.startDate = d.startDate;
      this.deadline = d.deadline;
      this.reviewer = d.reviewer;
      this.participants = d.participants;
      this.processName = d.processName;
      this.processMacro = d.processMacro;
      this.stepTitles = d.steps;
      this.templateId.set(d.templateId);
    }
    const project = d?.linkedProjectId ?? params.get('project') ?? '';
    this.projectId.set(project);
    this.fromProject.set(!!project && !d);
    this.initial = this.snapshot();

    const applyProject = () => {
      if (!project || d || this.linkedProjectId !== project || this.busy() || this.createdId()) return;
      const clean = !this.dirty();
      if (clean) {
        this.pickProject(project);
        this.initial = this.snapshot();
      }
    };
    const tpl = d ? null : params.get('template');
    const applyRequested = () => {
      if (!tpl || this.templateId() || this.busy() || this.createdId()) return;
      const clean = !this.dirty();
      this.applyTemplate(tpl, true);
      if (clean) this.initial = this.snapshot();
    };
    if (this.templatesStore.list().length) applyRequested();
    else this.reads.load('templates', () => this.templatesStore.load(), applyRequested);
    if (this.projects.projects().length) applyProject();
    else this.reads.load('projects', () => this.projects.load(), applyProject);
    this.reads.load('processes', () => this.responsibilityStore.load());
    this.reads.load('people', () => this.people.ensureLoaded());
    if (this.perms.canChooseUnit()) this.reads.load('units', () => this.org.ensureLoaded());
    if (project && !this.store.tasks().length && !this.store.loading()) this.reads.load('tasks', () => this.store.load());

    // ?parent=<id> — opens the form pre-bound to a parent task.
    // We store the id and try to resolve a title from the loaded
    // tasks store. If the parent isn't loaded (e.g. user came in
    // cold), the banner just shows the id — minor UX cost, no bug.
    const p = this.route.snapshot.queryParamMap.get('parent');
    if (p) {
      this.parentId.set(p);
      const t = this.store.byId(p);
      this.parentTitle.set(t?.title ?? p);
    }
  }

  protected goTo(part: string): void {
    const el = this.host.querySelector<HTMLElement>(`[data-part="${part}"]`);
    el?.scrollIntoView({ block: 'start' });
    el?.querySelector<HTMLElement>('input, select, textarea, button')?.focus({ preventScroll: true });
  }

  back(): void { history.length > 1 ? history.back() : this.router.navigate(['/my-tasks']); }

  triggeredGreyZones(): GreyZoneRule[] {
    const hay = ((this.title || '') + ' ' + (this.processMacro || '')).toLowerCase();
    if (hay.trim().length < 3) return [];
    return GREY_ZONE_RULES.filter((r) => r.keywords.some((k) => hay.includes(k)));
  }

  onMacroChange(name: string): void {
    this.processMacro = name;
    // Cascade reset: when the macro changes, its previously-picked
    // process / subprocess no longer make sense — clear them so the
    // user re-picks from the new branch.
    this.processName = '';
    this.subprocess = '';
  }

  onProcessChange(name: string): void {
    this.processName = name;
    // Same cascade rule one level down.
    this.subprocess = '';
  }

  /** Processes inside the currently-picked macro. Plain method (not
   *  a computed signal) so the cascade dropdown re-evaluates on
   *  every ngModelChange-driven CD cycle, even though processMacro
   *  isn't a signal. List is small (<20 entries per macro) — the
   *  recompute cost is negligible. */
  processOptions() {
    const map = this.responsibilityStore.data();
    if (!map || !this.processMacro) return [];
    return map.macros[this.processMacro]?.processes ?? [];
  }

  /** Subprocesses inside the currently-picked process. Same
   *  per-CD-cycle evaluation strategy as processOptions(). Returns
   *  [] when no process is picked OR the process has no defined
   *  subprocesses — the dropdown hides via @if in either case. */
  subprocessOptions(): string[] {
    if (!this.processName) return [];
    const proc = this.processOptions().find((p) => p.name === this.processName);
    return proc?.subprocesses ?? [];
  }

  /** The template the form was last filled from ('' = none). Picking
   *  "don't use" clears only the marker and the template's steps — whatever
   *  the user typed over the pre-fill stays theirs. */
  readonly templateId = signal('');
  protected descriptionEdited = false;
  protected priorityEdited = false;
  private previousDescription = '';

  /** `keepTitle` — a title carried in from quick-create wins over the
   *  template's name; a pick made on this form overwrites as before. */
  applyTemplate(id: string, keepTitle = false): void {
    this.templateId.set(id);
    if (!id) { this.stepTitles = []; return; }
    const t = this.templatesStore.list().find((x) => x.id === id);
    if (!t) { this.templateId.set(''); return; }
    const f = taskFieldsFromTemplate(t);
    if (!keepTitle || !this.title.trim()) this.title = f.title;
    if (!this.descriptionEdited && (!this.description || this.description === this.previousDescription)) this.description = f.description;
    this.previousDescription = f.description;
    if (!this.priorityEdited && (!keepTitle || this.priority === 'medium')) this.priority = f.priority;
    if (!keepTitle || (!this.processName && !this.processMacro)) {
      this.processName = f.processName;
      this.processMacro = f.processMacro;
    }
    this.stepTitles = f.steps;
  }

  /** Is the given email already in responsible[]? Used by the
   *  "Use suggestion" prompt under processMacro to hide itself once
   *  the suggested owner has been added. */
  isResponsible(email: string): boolean {
    const e = (email || '').toLowerCase();
    return this.responsible.some((p) => (p.email || '').toLowerCase() === e);
  }

  /** Append a person to responsible[] if their email isn't already
   *  there. Used by both the suggestion button and the inline form. */
  addResponsible(email: string, name?: string): void {
    const e = (email || '').trim();
    if (!e || !e.includes('@')) return;
    if (this.isResponsible(e)) return;
    this.responsible = [...this.responsible, { email: e, name: (name || '').trim() || e }];
  }

  addMetric(): void {
    this.metrics.push({ name: '', value: null, unit: '' });
  }

  removeMetric(i: number): void {
    if (this.metrics.length <= 1) return;
    this.metrics = this.metrics.filter((_, idx) => idx !== i);
  }

  // ── Tags ──────────────────────────────────────────────────────────

  /** Distinct tags already used across loaded tasks, minus the ones
   *  already chosen, filtered by the live input. Drives the
   *  autocomplete dropdown — the tag "directory" the COO asked for. */
  // A method, not a computed: it reads plain ngModel fields, which a
  // computed would never see change.
  tagSuggestions(): string[] {
    const chosen = new Set(this.tags.map((t) => t.toLowerCase()));
    const q = this.tagInput.trim().toLowerCase();
    const seen = new Set<string>();
    const out: string[] = [];
    for (const t of this.store.tasks()) {
      for (const tag of t.tags ?? []) {
        const key = tag.toLowerCase();
        if (seen.has(key) || chosen.has(key)) continue;
        if (q && !key.includes(q)) continue;
        seen.add(key);
        out.push(tag);
      }
    }
    return out.sort((a, b) => a.localeCompare(b)).slice(0, 8);
  }

  /** Add one or more tags. Splits on comma / slash / semicolon so a
   *  pasted "a, b/c" lands as three chips. De-dupes case-insensitively. */
  addTag(raw: string): void {
    for (const part of raw.split(/[,/;]+/)) {
      const tag = part.trim();
      if (!tag) continue;
      if (this.tags.some((t) => t.toLowerCase() === tag.toLowerCase())) continue;
      this.tags = [...this.tags, tag];
    }
    this.tagInput = '';
  }

  removeTag(tag: string): void {
    this.tags = this.tags.filter((t) => t !== tag);
  }

  /** Enter / comma / slash commit the current buffer as a chip. */
  onTagKeydown(ev: KeyboardEvent): void {
    if (ev.key === 'Enter' || ev.key === ',' || ev.key === '/' || ev.key === ';') {
      ev.preventDefault();
      if (this.tagInput.trim()) this.addTag(this.tagInput);
    } else if (ev.key === 'Backspace' && !this.tagInput && this.tags.length) {
      this.tags = this.tags.slice(0, -1);
    }
  }

  onTagBlur(): void {
    setTimeout(() => this.tagPickerOpen.set(false), 100);
  }

  /** Ops tasks may be created without a deadline. */
  opsTask(): boolean { return isOpsTags(this.tags) || isOpsTags([this.tagInput]); }

  /** Flush whatever is still in the input into tags[] (e.g. user typed
   *  a tag but hit Submit without pressing Enter), then return the
   *  final list for the payload. */
  private commitPendingTag(): string[] {
    if (this.tagInput.trim()) this.addTag(this.tagInput);
    return this.tags.slice();
  }

  // ── Files ─────────────────────────────────────────────────────────

  toggleDep(id: string): void {
    if (this.projectDeps.includes(id)) {
      this.projectDeps = this.projectDeps.filter((d) => d !== id);
    } else {
      this.projectDeps = [...this.projectDeps, id];
    }
  }

  siblingTitle(id: string): string {
    return this.projectSiblings().find((s) => s.id === id)?.title ?? id;
  }

  onPickFiles(ev: Event): void {
    const input = ev.target as HTMLInputElement;
    this.addFiles(Array.from(input.files ?? []));
    input.value = '';
  }

  /** Picked, or pasted / dropped into the description: attached once the
   *  task exists, never inlined into the text. */
  addFiles(files: File[]): void {
    files.forEach((f, i) => {
      const file = namePastedFile(f, i, files.length);
      this.pendingFiles = [...this.pendingFiles, { key: `${file.name}-${file.size}-${crypto.randomUUID()}`, file }];
    });
  }

  removePendingFile(key: string): void {
    this.pendingFiles = this.pendingFiles.filter((pf) => pf.key !== key);
  }

  private finish(): void {
    this.saved = true;
    this.busy.set(false);
    this.toast.success(this.translate.instant('createTask.created'));
    this.back();
  }

  private uploadPendingFiles(): void {
    this.busy.set(true);
    forkJoin(this.pendingFiles.map((pf) => {
      const fd = new FormData();
      fd.append('scope', 'task');
      fd.append('scopeRef', this.createdId());
      fd.append('file', pf.file, pf.file.name);
      return this.api.post('/files', fd).pipe(map(() => null), catchError(() => of(pf)));
    })).subscribe((results) => {
      this.pendingFiles = results.filter((pf) => pf !== null);
      if (!this.pendingFiles.length) this.finish();
      else this.busy.set(false);
    });
  }

  private invalid(key: string, selector: string): void {
    this.err.set(this.translate.instant(key));
    this.host.querySelector<HTMLElement>(selector)?.focus();
  }

  submit(ev: Event): void {
    ev.preventDefault();
    if (this.busy() || this.saved) return;
    if (this.createdId()) {
      this.uploadPendingFiles();
      return;
    }
    if (!this.title.trim()) {
      this.invalid('disabledReason.titleRequired', '#tn-title');
      return;
    }
    const user = this.session.user();
    if (!user) {
      this.err.set(this.translate.instant('auth.session.notFound'));
      return;
    }
    const tags = this.commitPendingTag();
    // Ops tasks may be undated (tasks.OpsTag on the server).
    if (!this.deadline && !isOpsTags(tags)) {
      this.invalid('createTask.deadlineRequired', '#tn-dl');
      return;
    }
    if (this.responsible.length === 0) {
      this.invalid('createTask.responsibleRequired', 'ds-person-picker input');
      return;
    }
    // Deadline can't be in the past — comparing against the start of
    // today so "earlier today" is still allowed (the user might be
    // logging something due end-of-day).
    const startOfToday = new Date(); startOfToday.setHours(0, 0, 0, 0);
    let deadlineMs = Number.POSITIVE_INFINITY;
    let deadlineIso: string | undefined;
    if (this.deadline) {
      deadlineMs = new Date(this.deadline).getTime();
      if (Number.isNaN(deadlineMs)) {
        this.invalid('errors.deadlineFormat', '#tn-dl');
        return;
      }
      if (deadlineMs < startOfToday.getTime()) {
        this.invalid('errors.deadlinePast', '#tn-dl');
        return;
      }
      deadlineIso = new Date(deadlineMs).toISOString();
    }

    // Optional start date: must parse cleanly, can't be in the past,
    // and must precede the deadline. If the user typed garbage,
    // surface a clear error instead of silently dropping the field.
    let startDateIso: string | undefined;
    if (this.startDate) {
      const startMs = new Date(this.startDate).getTime();
      if (Number.isNaN(startMs)) {
        this.invalid('errors.startDateFormat', '#tn-sd');
        return;
      }
      if (startMs < startOfToday.getTime()) {
        this.invalid('errors.startDatePast', '#tn-sd');
        return;
      }
      if (startMs >= deadlineMs) {
        this.invalid('errors.startAfterDeadline', '#tn-sd');
        return;
      }
      startDateIso = new Date(startMs).toISOString();
    }

    this.busy.set(true);
    this.err.set(null);
    const targetMetrics = this.metrics
      .map((m) => ({
        name: (m.name ?? '').trim(),
        value: Number(m.value) || 0,
        unit: (m.unit ?? '').trim(),
      }))
      .filter((m) => m.name.length > 0);
    const payload = {
      title: this.title.trim(),
      why: this.why.trim(),
      successCriteria: this.successCriteria.trim(),
      description: this.description.trim(),
      deadline: deadlineIso,
      startDate: startDateIso,
      priority: this.priority,
      kpiBonus: Number(this.kpiBonus) || 0,
      processName: this.processName || undefined,
      processMacro: this.processMacro || undefined,
      subprocess: this.subprocess || undefined,
      steps: this.stepTitles.filter((s) => s.trim().length > 0),
      tags,
      targetMetrics: targetMetrics.length > 0 ? targetMetrics : undefined,
      responsible: this.responsible.slice(),
      reviewer: this.reviewer[0],
      participants: this.participants.length > 0 ? this.participants.slice() : undefined,
      parentId: this.parentId() ?? undefined,
      linkedProjectId: this.linkedProjectId || undefined,
      dependsOn: this.projectDeps.length > 0 ? this.projectDeps.slice() : undefined,
      wikiLinks: this.wikiLinks.length > 0 ? this.wikiLinks.slice() : undefined,
      restricted: this.access === 'restricted' || undefined,
      visibility: this.access === 'chiefs' || this.access === 'all' ? this.access : undefined,
      unitId: this.unitId || undefined,
    };

    this.store.create(payload).subscribe({
      next: (created) => {
        if (this.pendingFiles.length) {
          this.createdId.set(created.id);
          this.uploadPendingFiles();
        } else this.finish();
      },
      error: (e) => {
        this.busy.set(false);
        const body = e?.error;
        if (body?.code === 'assign_forbidden') {
          this.err.set(this.translate.instant('errors.assignTaskForbidden'));
          return;
        }
        const denied = accessErrorText(this.translate, e);
        if (denied) {
          this.err.set(denied);
          return;
        }
        this.err.set(this.translate.instant('quickCreate.errors.createFailed'));
      }
    });
  }
}
