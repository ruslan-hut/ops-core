import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { Subscription } from 'rxjs';
import { CreationReads } from '../tasks/task-creation';
import { ProjectReadsComponent } from './project-reads';
import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, computed, inject, signal, viewChild } from '@angular/core';
import { ProjectPlanFields, planFields, planPayload } from './project-plan-fields';
import { ProjectPlan } from './project-plan';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ProjectsStore, PatchProjectPayload } from '../../state/projects.store';
import { SessionStore } from '../../state/session.store';
import { PeopleStore } from '../../state/people.store';
import { ResponsibilityStore } from '../../state/responsibility.store';
import { ApiService } from '../../core/api.service';
import { AppConfigService } from '../../core/app-config.service';
import { taskPanelUrlState } from '../../core/task-panel-url';
import { accessErrorText } from '../../core/access-errors';
import { projectAccessOptions, projectAccessValue, projectAudience } from '../../shared/access';
import { WhoSeesComponent } from '../../shared/who-sees.component';
import { AccessBlockComponent } from '../../../ui/primitives/access-block.component';
import { ProjectAccessChipComponent } from './project-access-chip.component';
import { ProjectMaterialsComponent } from './project-materials.component';
import { AccessChoice, Project, ProjectDetail, ProjectKind, ProjectStatus, Task, PRIORITIES, isClosedStatus } from '../../shared/models';
import { TranslationService } from '../../core/i18n/translation.service';
import { KIND_ICON, LinkRow, cleanLinkRows, hasInitiativeOnlyData, projectErrorKey } from './project-kind';
import { TaskPanelComponent } from '../kanban/task-panel.component';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { markClass } from '../../../ui/colors';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ColorPickerComponent } from '../../../ui/primitives/color-picker.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ToggleChipComponent } from '../../../ui/primitives/toggle-chip.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { DsMenuAction, MoreMenuComponent } from '../../../ui/primitives/more-menu.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { FileDropComponent, DsFileMeta } from '../../../ui/primitives/file-drop.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { FieldHelpDirective, HelpTipComponent, PersonPickerComponent, SelectComponent } from '../../../ui';
import type { DsSelectOption } from '../../../ui/primitives/select.component';
import { OrgStore } from '../../state/org.store';
import { PermissionService } from '../../core/permissions.service';
import { overdueForDoer } from '../../shared/task-overdue';
import { PagedTasks } from '../../shared/paged-tasks';
import { copyText } from '../../shared/clipboard';

/**
 * Project detail — header (name + summary chips) + linked-tasks list.
 * A product additionally lists its initiatives and drops what only an
 * initiative has (dates, completion %, KPI, success criteria); an
 * initiative links up to its product. Both show their links.
 * Clicking a task row opens the same op-task-panel the kanban uses.
 *
 * The header carries Edit / Delete affordances gated to creator-or-admin
 * (same gate the server uses). Edit slides open an inline form; Delete
 * confirms then unlinks tasks + removes the project doc.
 */
@Component({
  selector: 'op-project-detail',
  host: { '(window:beforeunload)': 'beforeUnload($event)' },
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ProjectReadsComponent, ProjectPlanFields, ProjectPlan,
    AccessBlockComponent,
    WhoSeesComponent,
    ProjectAccessChipComponent,
    LiveDatePipe, FormsModule, RouterLink, TranslateModule,
    TaskPanelComponent,
    ButtonComponent, CardComponent, ChipComponent, IconComponent, ModalComponent, SegComponent, ToggleChipComponent,
    FileDropComponent, FieldHelpDirective, HelpTipComponent, PersonPickerComponent, SelectComponent,
    ColorPickerComponent, ProjectMaterialsComponent, PageComponent, MoreMenuComponent,
  ],
  template: `
    <ds-page [heading]="detail()?.name ?? ''" [back]="{ label: (fromMaterials ? 'materials.title' : 'projects.title') | translate, link: backLink, query: listQuery }">
      @if (detail(); as d) {
        <span ngProjectAs="[ds-page-meta]" class="pd__meta" [class]="markClass(d.color)">
          @if (d.color) { <span class="pd__dot" aria-hidden="true"></span> }
          <ds-chip variant="status" [token]="chipToken(d.status)" size="sm">
            {{ ('projects.status.' + d.status) | translate }}
          </ds-chip>
          @if (d.mode) {
            <ds-chip variant="neutral" size="sm">{{ ('projects.plan.modes.' + d.mode) | translate }}</ds-chip>
          }
        </span>
      }
      @if (detail(); as d) {
        <div ngProjectAs="[ds-page-actions]" class="pd__head-actions">
          @if (canEdit(d)) {
            <ds-button variant="secondary" size="toolbar" (click)="openEdit(d)" [ariaLabel]="'common.edit' | translate">
              <ds-icon ds-button-leading name="edit" [size]="18" />
              <span class="ds-label-wide">{{ 'common.edit' | translate }}</span>
            </ds-button>
          }
          <ds-more-menu [actions]="moreActions()" (pick)="runMore($event)" />
        </div>
      }

      <op-project-reads [reads]="reads" />
      @if (loadFailed()) {
        <p role="alert">{{ 'projects.errors.detailFailed' | translate }}
          <ds-button size="sm" variant="secondary" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
        </p>
      }
      @if (notFound()) {
        <ds-card padding="lg">
          <p class="pd__empty">
            <ds-icon name="folder_off" [size]="32" />
            <span>{{ 'projects.detail.notFound' | translate }}</span>
          </p>
        </ds-card>
      } @else if (detail()) {
        @let d = detail()!;
        <div class="ds-record">
        <div class="ds-record__main">
        @if (d.description || d.why || (d.kind === 'initiative' && d.successCriteria)) {
          <div class="pd__info">
            @if (d.description) {
              <p class="pd__desc">{{ d.description }}</p>
            }
            @if (d.why) {
              <div class="pd__info-block pd__info-block--why">
                <div class="ds-caption pd__info-label">{{ 'projects.create.why' | translate }}</div>
                <p class="pd__info-text">{{ d.why }}</p>
              </div>
            }
            @if (d.kind === 'initiative' && d.successCriteria) {
              <div class="pd__info-block pd__info-block--success">
                <div class="ds-caption pd__info-label">{{ 'projects.create.successCriteria' | translate }}</div>
                <p class="pd__info-text">{{ d.successCriteria }}</p>
              </div>
            }
          </div>
        }

        <!-- Summary tiles -->
        <div class="pd__tiles">
          <div class="pd__tile">
            <div class="ds-caption">{{ 'projects.detail.total' | translate }}</div>
            <div class="ds-metric ds-tabular">{{ d.summary.total }}</div>
          </div>
          <div class="pd__tile">
            <div class="ds-caption">{{ 'projects.detail.done' | translate }}</div>
            <div class="ds-metric ds-tabular">{{ d.summary.done }}</div>
          </div>
          @if (d.kind === 'initiative') {
            <div class="pd__tile">
              <div class="ds-caption">{{ 'projects.detail.completion' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ pct(d.summary.completionPct) }}%</div>
            </div>
          }
          <div class="pd__tile" [class.pd__tile--warn]="d.summary.overdue > 0">
            <div class="ds-caption">{{ 'projects.detail.overdue' | translate }}</div>
            <div class="ds-metric ds-tabular">{{ d.summary.overdue }}</div>
          </div>
          <div class="pd__tile" [class.pd__tile--warn]="d.summary.blocked > 0">
            <div class="ds-caption">{{ 'projects.detail.blocked' | translate }}</div>
            <div class="ds-metric ds-tabular">{{ d.summary.blocked }}</div>
          </div>
          @if (d.summary.nearestDeadline) {
            <div class="pd__tile">
              <div class="ds-caption">{{ 'projects.detail.nearestDeadline' | translate }}</div>
              <div class="pd__tile-date ds-tabular">{{ d.summary.nearestDeadline | date:'d MMM' }}</div>
            </div>
          }
        </div>

        @if (d.kind === 'product') {
          <!-- A product's initiatives — the work happening inside it. -->
          <ds-card padding="none">
            <header class="pd__tasks-head">
              <span class="ds-caption">{{ 'projects.detail.initiatives' | translate }}</span>
              <span class="ds-caption ds-tabular">{{ d.initiatives?.length ?? 0 }}</span>
            </header>
            @if (!d.initiatives?.length) {
              <p class="pd__tasks-empty ds-hint">{{ 'projects.detail.initiativesEmpty' | translate }}</p>
            } @else {
              <ul class="pd__tasks">
                @for (i of d.initiatives; track i.id) {
                  <li>
                    <a class="pd__task pd__initiative" [routerLink]="['/projects', i.id]" [queryParams]="cardQuery">
                      <ds-chip variant="status" [token]="chipToken(i.status)" size="sm">
                        {{ ('projects.status.' + i.status) | translate }}
                      </ds-chip>
                      <span class="pd__task-title">{{ i.name }}</span>
                      @if (i.startDate || i.endDate) {
                        <span class="pd__task-date ds-caption ds-tabular">{{ rangeLabel(i) }}</span>
                      }
                    </a>
                  </li>
                }
              </ul>
            }
          </ds-card>
        }

        <op-project-plan [project]="d" [editable]="canEdit(d)" />
        <op-project-materials [projectId]="d.id" [canEdit]="canEdit(d)" />

        <!-- Tasks list -->
        <ds-card padding="none">
          <header class="pd__tasks-head">
            <span class="ds-caption">{{ 'projects.detail.tasks' | translate }}</span>
            <span class="ds-caption ds-tabular">{{ shownTotal() }}</span>
            <!-- Closed and archived work is history: hidden until asked for. -->
            @if (closedCount() > 0) {
              <ds-toggle-chip class="pd__tasks-toggle"
                              [pressed]="showClosed()" [count]="closedCount()"
                              (pressedChange)="setShowClosed($event)">
                {{ 'projects.detail.showClosed' | translate }}
              </ds-toggle-chip>
            }
            @if (canAddTask(d)) {
              <a class="pd__tasks-add"
                 [routerLink]="['/tasks/new']"
                 [queryParams]="{ project: d.id }">
                <ds-icon name="add" [size]="14" />
                {{ 'projects.detail.addTask' | translate }}
              </a>
            }
          </header>
          @if (d.summary.total === 0) {
            <p class="pd__tasks-empty ds-hint">
              {{ 'projects.detail.tasksEmpty' | translate }}
            </p>
          } @else if (!active.loaded()) {
            @if (active.failed()) {
              <p class="pd__tasks-empty ds-hint">
                {{ 'common.error' | translate }}
                <ds-button variant="link" size="sm" (click)="active.retry()">{{ 'common.retry' | translate }}</ds-button>
              </p>
            } @else {
              <p class="pd__tasks-empty ds-hint">{{ 'common.loading' | translate }}</p>
            }
          } @else if (visibleTasks().length === 0 && !closed.loading() && !(showClosed() && closed.failed())) {
            <p class="pd__tasks-empty ds-hint">
              {{ 'projects.detail.activeTasksEmpty' | translate }}
            </p>
          } @else {
            <ul class="pd__tasks">
              @for (t of visibleTasks(); track t.id) {
                @if (t.id === firstClosedId()) {
                  <li class="pd__tasks-sep ds-caption" role="presentation">{{ 'common.closedGroup' | translate }}</li>
                }
                <li class="pd__task" [class.pd__task--closed]="isClosed(t)" role="button" tabindex="0"
                    (click)="panel.open(t.id)"
                    (keydown.enter)="panel.open(t.id)"
                    (keydown.space)="$event.preventDefault(); panel.open(t.id)">
                  <ds-chip variant="status" [token]="t.status" size="sm">
                    {{ ('task.status.' + t.status) | translate }}
                  </ds-chip>
                  <span class="pd__task-title">{{ t.title }}</span>
                  @if (t.deadline) {
                    <span class="pd__task-date ds-caption ds-tabular"
                          [class.pd__task-date--bad]="isOverdue(t)">
                      {{ t.deadline | date:'d MMM' }}
                    </span>
                  }
                </li>
                @if (t.id === activeMoreAfter()) {
                  <li class="pd__tasks-more">
                    <ds-button variant="ghost" size="sm" [disabled]="active.loading()" (click)="active.failed() ? active.retry() : active.more()">
                      {{ (active.failed() ? 'common.retry' : 'common.showMore') | translate }}
                    </ds-button>
                  </li>
                }
              }
              @if (showClosed() && (closed.hasMore() || closed.failed() || closed.loading())) {
                <li class="pd__tasks-more">
                  @if (closed.loading()) {
                    <span class="ds-hint">{{ 'common.loading' | translate }}</span>
                  } @else {
                    @if (closed.failed()) { <span role="alert">{{ 'common.error' | translate }}</span> }
                    <ds-button variant="ghost" size="sm" (click)="closed.failed() ? closed.retry() : closed.more()">
                      {{ (closed.failed() ? 'common.retry' : 'common.showMore') | translate }}
                    </ds-button>
                  }
                </li>
              }
            </ul>
          }
        </ds-card>

        <!-- Project attachments (same primitive + rules as task files). -->
        <ds-card padding="md">
          <div class="pd__files-head ds-caption">
            {{ 'taskPanel.labels.attachments' | translate }}
            @if (projectFiles().length > 0) {
              <span class="ds-tabular">{{ projectFiles().length }}</span>
            }
          </div>
          @if (filesState() === 'failed') {
            <p role="alert">{{ 'projects.errors.filesFailed' | translate }}
              <ds-button size="sm" variant="secondary" (click)="loadFiles(d.id)">{{ 'common.retry' | translate }}</ds-button>
            </p>
          } @else if (filesState() === 'loading') {
            <p class="ds-hint">{{ 'common.loading' | translate }}</p>
          } @else {
            <ds-file-drop
              scope="project"
              [scopeRef]="d.id"
              [files]="projectFiles()"
              [currentUserEmail]="session.user()?.email || ''"
              [disabled]="!canAttachFiles(d)"
              (uploaded)="onFileUploaded($event)"
              (deleted)="onFileDeleted($event)" />
          }
        </ds-card>
        </div>

        <aside class="ds-record__side">
          <ds-card padding="md">
            <dl class="ds-props">
              <dt>{{ 'projects.create.kind' | translate }}</dt>
              <dd><span class="pd__kind"><ds-icon [name]="kindIcon[d.kind]" [size]="16" />{{ ('projects.kind.' + d.kind) | translate }}</span></dd>
              @if (d.kind === 'initiative' && d.parentId) {
                <dt>{{ 'projects.create.parent' | translate }}</dt>
                <dd><a class="pd__link" [routerLink]="['/projects', d.parentId]" [queryParams]="cardQuery">{{ store.byId(d.parentId)?.name || ('projects.kind.product' | translate) }}</a></dd>
              }
              @let direction = d.direction || (d.parentId && store.byId(d.parentId)?.direction);
              @if (direction) {
                <dt>{{ 'projects.plan.direction' | translate }}</dt>
                <dd>{{ direction }}</dd>
              }
              @if (d.mode === 'retiring' && d.retireOn) {
                <dt>{{ 'projects.plan.retireOn' | translate }}</dt>
                <dd class="ds-tabular">{{ d.retireOn.slice(0, 10) }}</dd>
              }
              @if (d.kind === 'initiative' && (d.startDate || d.endDate)) {
                <dt>{{ 'projects.detail.dates' | translate }}</dt>
                <dd class="ds-tabular">{{ rangeLabel(d) }}</dd>
              }
              @if (d.responsible?.length) {
                <dt>{{ 'projects.create.responsible' | translate }}</dt>
                <dd class="pd__people">
                  @for (p of d.responsible; track p.email) { <span>{{ p.name || p.email }}</span> }
                </dd>
              }
              @if (d.participants?.length) {
                <dt>{{ 'projects.create.participants' | translate }}</dt>
                <dd class="pd__people">
                  @for (p of d.participants; track p.email) { <span>{{ p.name || p.email }}</span> }
                </dd>
              }
              @if (d.priority) {
                <dt>{{ 'projects.create.priority' | translate }}</dt>
                <dd><ds-chip variant="priority" [token]="d.priority" size="sm">{{ ('task.priority.' + d.priority) | translate }}</ds-chip></dd>
              }
              @if (d.ownerUnitId || d.department) {
                <dt>{{ 'projects.create.department' | translate }}</dt>
                <dd>{{ d.ownerUnitId ? unitName(d.ownerUnitId) : d.department }}</dd>
              }
              @if (d.processName || d.processMacro) {
                <dt>{{ 'projects.create.processName' | translate }}</dt>
                <dd>{{ d.processName || d.processMacro }}</dd>
              }
              @if (d.kind === 'initiative' && d.kpiBonus) {
                <dt>{{ 'projects.create.kpiBonus' | translate }}</dt>
                <dd class="ds-tabular">{{ d.kpiBonus }}</dd>
              }
              @if (d.kind === 'initiative') {
                @for (m of d.targetMetrics ?? []; track $index) {
                  <dt>{{ m.name }}</dt>
                  <dd class="ds-tabular">{{ m.value }}{{ m.unit ? ' ' + m.unit : '' }}</dd>
                }
              }
              @if (d.links?.length) {
                <dt>{{ 'projects.links.label' | translate }}</dt>
                <dd class="pd__people">
                  @for (l of d.links; track $index) {
                    <a class="pd__link" [href]="l.url" target="_blank" rel="noopener noreferrer" [title]="l.url">
                      {{ l.label || l.url }}
                      <ds-icon name="open_in_new" [size]="12" />
                    </a>
                  }
                </dd>
              }
              @if (d.tags?.length) {
                <dt>{{ 'projects.create.tags' | translate }}</dt>
                <dd class="pd__info-tags">
                  @for (tag of d.tags; track tag) { <span class="pd__tag">#{{ tag }}</span> }
                </dd>
              }
              @if (d.slug) {
                <dt>{{ 'projects.create.slug' | translate }}</dt>
                <dd>
                  <button type="button" class="pd__slug" [attr.title]="'projects.slugCopyHint' | translate"
                          (click)="copyShortLink(d.slug!)">{{ d.slug }}</button>
                </dd>
              }
              <dt>{{ 'projects.detail.author' | translate }}</dt>
              <dd>{{ d.createdBy }}</dd>
              <dt>{{ 'access.rowLabel' | translate }}</dt>
              <dd class="pd__access">
                <op-project-access-chip [project]="d" />
                <button type="button" class="pd__who-btn" [attr.aria-expanded]="whoOpen()" (click)="whoOpen.set(!whoOpen())">
                  {{ (whoOpen() ? 'projects.detail.hidePeople' : 'projects.detail.showPeople') | translate }}
                </button>
              </dd>
            </dl>
            @if (whoOpen()) {
              <op-who-sees class="pd__who" [source]="audience(d)" />
            }
          </ds-card>
        </aside>
        </div>
      } @else if (!loadFailed()) {
        <p class="ds-hint">{{ 'common.loading' | translate }}</p>
      }

      <!-- Edit modal -->
      @if (detail(); as d) {
        <ds-modal #formModal [open]="editOpen()" size="md" [confirmClose]="editOpen() && dirty() && !busy()" (closed)="!busy() && editOpen.set(false)"
                  [ariaLabel]="'projects.edit.title' | translate">
          <div class="pd__modal">
            <h2 class="ds-h2 pd__modal-title">{{ 'projects.edit.title' | translate }}</h2>
            <op-project-reads [reads]="reads" />
            <form [attr.inert]="busy() ? '' : null" (submit)="submitEdit(d); $event.preventDefault()" class="pd__form">
              <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.name' | translate">
                <span class="ds-caption">{{ 'projects.create.name' | translate }} *<ds-help-tip /></span>
                <input type="text" class="pd__form-input" required maxlength="200"
                       [(ngModel)]="edit.name" name="edName" />
              </label>
              <div class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.kind' | translate">
                <span class="ds-caption">{{ 'projects.create.kind' | translate }}<ds-help-tip /></span>
                <ds-seg [manual]="true" [options]="kindOptions()" [value]="edit.kind"
                        [ariaLabel]="'projects.create.kind' | translate"
                        (change)="setEditKind($any($event))" />
              </div>
              @if (edit.kind === 'initiative' && parentOptions(d).length > 0) {
                <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.parent' | translate">
                  <span class="ds-caption">{{ 'projects.create.parent' | translate }}<ds-help-tip /></span>
                  <select class="pd__form-input" [(ngModel)]="edit.parentId" name="edParent">
                    <option value="">{{ 'projects.create.parentNone' | translate }}</option>
                    @for (p of parentOptions(d); track p.id) {
                      <option [value]="p.id">{{ p.name }}</option>
                    }
                  </select>
                </label>
              }
              <op-project-plan-fields [fields]="edit.plan" />
              <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.description' | translate">
                <span class="ds-caption">{{ 'projects.create.description' | translate }}<ds-help-tip /></span>
                <textarea class="pd__form-input pd__form-textarea" rows="3"
                          [(ngModel)]="edit.description" name="edDesc"></textarea>
              </label>
              <div class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.links' | translate">
                <span class="ds-caption">{{ 'projects.links.label' | translate }}<ds-help-tip /></span>
                @for (l of edit.links; track $index) {
                  <div class="pd__form-link">
                    <input type="text" class="pd__form-input" maxlength="80"
                           [(ngModel)]="l.label" [name]="'edLinkLabel' + $index"
                           [placeholder]="'projects.links.labelPlaceholder' | translate" />
                    <input type="url" class="pd__form-input"
                           [(ngModel)]="l.url" [name]="'edLinkUrl' + $index"
                           [placeholder]="'projects.links.urlPlaceholder' | translate" />
                    <button type="button" class="pd__metric-remove" (click)="removeLink($index)"
                            [attr.aria-label]="'common.remove' | translate">
                      <ds-icon name="close" [size]="14" />
                    </button>
                  </div>
                }
                @if (edit.links.length < maxLinks) {
                  <button type="button" class="pd__metric-add" (click)="addLink()">
                    <ds-icon name="add" [size]="14" />
                    <span>{{ 'projects.links.add' | translate }}</span>
                  </button>
                }
              </div>
              @if (edit.kind === 'initiative') {
                <div class="pd__form-grid">
                  <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.startDate' | translate">
                    <span class="ds-caption">{{ 'projects.create.startDate' | translate }}<ds-help-tip /></span>
                    <input type="date" class="pd__form-input"
                           [(ngModel)]="edit.startDate" name="edStart" />
                  </label>
                  <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.endDate' | translate">
                    <span class="ds-caption">{{ 'projects.create.endDate' | translate }}<ds-help-tip /></span>
                    <input type="date" class="pd__form-input"
                           [(ngModel)]="edit.endDate" name="edEnd" />
                  </label>
                </div>
              }
              @if (perms.canChooseUnit()) {
                <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.department' | translate">
                  <span class="ds-caption">{{ 'projects.create.department' | translate }}<ds-help-tip /></span>
                  <ds-select [options]="unitOptions()"
                             [placeholder]="'projects.create.departmentAuto' | translate"
                             [ariaLabel]="'projects.create.department' | translate"
                             [(ngModel)]="edit.ownerUnitId" name="edUnit" />
                </label>
              }
              <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.priority' | translate">
                <span class="ds-caption">{{ 'projects.create.priority' | translate }}<ds-help-tip /></span>
                <select class="pd__form-input" [(ngModel)]="edit.priority" name="edPriority">
                  @for (p of priorities; track p.key) {
                    <option [value]="p.key">{{ p.labelKey | translate }}</option>
                  }
                </select>
              </label>
              <div class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.color' | translate">
                <span class="ds-caption">{{ 'projects.create.color' | translate }}<ds-help-tip /></span>
                <ds-color-picker [value]="edit.color" (valueChange)="edit.color = $event" />
              </div>
              @if (macroOptions().length > 0) {
                <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.processMacro' | translate">
                  <span class="ds-caption">{{ 'projects.create.processMacro' | translate }}<ds-help-tip /></span>
                  <select class="pd__form-input" [(ngModel)]="edit.processMacro" name="edMacro"
                          (ngModelChange)="edit.processName = ''">
                    <option value="">{{ 'projects.create.processAny' | translate }}</option>
                    @for (m of macroOptions(); track m.name) {
                      <option [value]="m.name">{{ m.name }}</option>
                    }
                  </select>
                </label>
                @if (processOptions().length > 0) {
                  <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.processName' | translate">
                    <span class="ds-caption">{{ 'projects.create.processName' | translate }}<ds-help-tip /></span>
                    <select class="pd__form-input" [(ngModel)]="edit.processName" name="edProc">
                      <option value="">{{ 'projects.create.processAny' | translate }}</option>
                      @for (p of processOptions(); track p.name) {
                        <option [value]="p.name">{{ p.name }}</option>
                      }
                    </select>
                  </label>
                }
              }
              @if (edit.kind === 'initiative' && canSetKpi()) {
                <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.kpiBonus' | translate">
                  <span class="ds-caption">{{ 'projects.create.kpiBonus' | translate }}<ds-help-tip /></span>
                  <input type="number" min="0" step="any" class="pd__form-input"
                         [(ngModel)]="edit.kpiBonus" name="edKpi"
                         [placeholder]="'projects.create.kpiBonusPlaceholder' | translate" />
                </label>
              }
              @if (edit.kind === 'initiative') {
                <div class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.targetMetric' | translate">
                  <span class="ds-caption">{{ 'projects.create.targetMetric.label' | translate }}<ds-help-tip /></span>
                  @for (m of edit.metrics; track $index) {
                    <div class="pd__form-metric">
                      <input type="text" class="pd__form-input" maxlength="80"
                             [(ngModel)]="m.name" [name]="'edMetName' + $index"
                             [placeholder]="'projects.create.targetMetric.namePlaceholder' | translate" />
                      <input type="number" step="any" class="pd__form-input"
                             [(ngModel)]="m.value" [name]="'edMetValue' + $index"
                             [placeholder]="'projects.create.targetMetric.valuePlaceholder' | translate" />
                      <input type="text" class="pd__form-input" maxlength="16"
                             [(ngModel)]="m.unit" [name]="'edMetUnit' + $index"
                             [placeholder]="'projects.create.targetMetric.unitPlaceholder' | translate" />
                      @if (edit.metrics.length > 1) {
                        <button type="button" class="pd__metric-remove" (click)="removeMetric($index)"
                                [attr.aria-label]="'common.remove' | translate">
                          <ds-icon name="close" [size]="14" />
                        </button>
                      }
                    </div>
                  }
                  <button type="button" class="pd__metric-add" (click)="addMetric()">
                    <ds-icon name="add" [size]="14" />
                    <span>{{ 'task.targetMetric.add' | translate }}</span>
                  </button>
                </div>
              }
              <!-- Divs, not labels: a label forwards a click on its caption to
                   its first control — here a chip's remove button. -->
              @if (canDelete(d)) {
              <div class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.responsible' | translate">
                <span class="ds-caption">{{ 'projects.create.responsible' | translate }}<ds-help-tip /></span>
                <ds-person-picker [people]="people.assignableOptions()" [value]="edit.responsible"
                                  [ariaLabel]="'projects.create.responsible' | translate"
                                  [placeholder]="'projects.create.responsiblePick' | translate"
                                  (valueChange)="edit.responsible = $event" />
              </div>
              <div class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.participants' | translate">
                <span class="ds-caption">{{ 'projects.create.participants' | translate }}<ds-help-tip /></span>
                <ds-person-picker [people]="people.options()" [value]="edit.participants"
                                  [ariaLabel]="'projects.create.participants' | translate"
                                  [placeholder]="'projects.create.participantsPick' | translate"
                                  (valueChange)="edit.participants = $event" />
              </div>
              }
              <label class="pd__form-row" [dsFieldHelp]="'fieldHelp.projects.status' | translate">
                <span class="ds-caption">{{ 'projects.edit.status' | translate }}<ds-help-tip /></span>
                <select class="pd__form-input" [(ngModel)]="edit.status" name="edStatus">
                  <option value="active">{{ 'projects.status.active' | translate }}</option>
                  @if (edit.kind === 'initiative') {
                    <option value="completed">{{ 'projects.status.completed' | translate }}</option>
                  }
                  <option value="archived">{{ 'projects.status.archived' | translate }}</option>
                </select>
              </label>
              <!-- Who sees the project: the author's and admins' call, like a task's.
                   Anyone else who edits it sees the current choice. -->
              <ds-access-block [options]="accessOptions" [value]="edit.access" [readonly]="!canDelete(d)"
                               [noteKey]="canDelete(d) ? '' : 'access.note.projectReadonly'"
                               (valueChange)="edit.access = $any($event)">
                <op-who-sees [source]="audience(d, edit.access)" />
              </ds-access-block>
              <div class="pd__modal-actions">
                <ds-button variant="ghost" type="button"
                           [disabled]="busy()" (click)="formModal.requestClose()">
                  {{ 'common.cancel' | translate }}
                </ds-button>
                <ds-button variant="primary" type="submit"
                           [loading]="busy()" [disabled]="!edit.name.trim()" [disabledReason]="('disabledReason.nameRequired' | translate)">
                  {{ 'common.save' | translate }}
                </ds-button>
              </div>
            </form>
          </div>
        </ds-modal>
      }

      <!-- Delete confirm -->
      <ds-modal [open]="confirmDelete()" size="sm" (closed)="confirmDelete.set(false)">
        <div class="pd__modal">
          <h2 class="ds-h2 pd__modal-title">{{ 'projects.delete.title' | translate }}</h2>
          <p class="ds-hint pd__delete-text">{{ 'projects.delete.body' | translate }}</p>
          <div class="pd__modal-actions">
            <ds-button variant="ghost" type="button"
                       [disabled]="busy()" (click)="confirmDelete.set(false)">
              {{ 'common.cancel' | translate }}
            </ds-button>
            <ds-button variant="danger" type="button"
                       [loading]="busy()" (click)="submitDelete()">
              {{ 'common.delete' | translate }}
            </ds-button>
          </div>
        </div>
      </ds-modal>

      @if (openTaskId(); as tid) {
        <op-task-panel [taskId]="tid"
                       [embedded]="true"
                       (close)="closeTaskPanel()"
                       (switchTo)="panel.open($event)" />
      }
    </ds-page>
  `,
  styles: [`
    /* The project's colour beside its name — the same mark its tasks wear. */
    .pd__dot { width: 11px; height: 11px; border-radius: var(--radius-pill); background: var(--mark); }
    .pd__desc { margin: 0; color: var(--text-secondary); font-size: 0.9375rem; white-space: pre-line; overflow-wrap: anywhere; }
    /* Prose keeps a readable line; the lists under it take the column. */
    .pd__info { display: flex; flex-direction: column; gap: 0.625rem; max-width: 56rem; }
    .pd__info-block {
      padding: 0.625rem 0.875rem; border-radius: var(--radius-md);
      box-shadow: var(--edge-contrast);
    }
    .pd__info-block--why { background: var(--status-review-bg); }
    .pd__info-block--success { background: var(--status-done-bg); }
    .pd__info-label {
      text-transform: uppercase; letter-spacing: 0.06em;
      color: var(--text-secondary); margin-bottom: 0.125rem;
    }
    .pd__info-text { margin: 0; font-size: 0.9375rem; color: var(--text-primary); white-space: pre-wrap; }
    .pd__people { display: flex; flex-direction: column; gap: 0.25rem; }
    .pd__info-tags { display: flex; gap: 0.375rem; flex-wrap: wrap; }
    .pd__tag { font-size: 0.75rem; color: var(--accent); }
    .pd__meta { display: inline-flex; gap: 0.5rem; align-items: center; }
    .pd__kind { display: inline-flex; align-items: center; gap: 0.25rem; }
    .pd__slug {
      font-family: var(--font-mono); font-size: 0.8125rem; color: var(--text-secondary);
      background: none; border: 0; padding: 0; cursor: pointer;
    }
    .pd__slug:hover { color: var(--text-primary); }
    .pd__link {
      display: inline-flex; align-items: center; gap: 0.125rem;
      font-size: 0.875rem; color: var(--accent); text-decoration: none; overflow-wrap: anywhere;
    }
    .pd__link:hover { text-decoration: underline; }
    .pd__head-actions { display: flex; gap: 0.375rem; }

    .pd__tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(7rem, 1fr)); gap: 0.625rem; }
    .pd__tile {
      padding: 0.625rem 0.875rem;
      background: var(--surface-raised);
      border-radius: var(--radius-md);
      box-shadow: var(--shadow-card);
    }
    .pd__tile--warn { background: var(--status-blocked-bg); }
    .pd__tile-date { font-size: 1rem; font-weight: 600; }

    .pd__tasks-head {
      display: flex; align-items: center; gap: 0.625rem;
      padding: 0.625rem 0.875rem;
      background: var(--surface-sunken);
      text-transform: uppercase; letter-spacing: 0.06em;
      color: var(--text-muted);
    }
    .pd__tasks-add {
      margin-left: auto;
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.25rem 0.5rem;
      background: var(--accent-soft); color: var(--accent);
      border-radius: var(--radius-sm);
      font-size: 0.6875rem; font-weight: 600; letter-spacing: 0.04em;
      text-decoration: none;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .pd__tasks-toggle { margin-left: auto; }
    .pd__tasks-toggle + .pd__tasks-add { margin-left: 0; }
    .pd__tasks-add:hover { background: var(--accent); color: var(--accent-fg); }
    .pd__tasks-empty {
      padding: 1.5rem 0.875rem; text-align: center; color: var(--text-muted); margin: 0;
    }
    .pd__tasks { list-style: none; margin: 0; padding: 0; }
    .pd__task {
      display: grid; grid-template-columns: auto 1fr auto;
      gap: 0.625rem; align-items: center;
      padding: 0.5625rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
      cursor: pointer;
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .pd__task:hover { background: var(--surface-sunken); }
    .pd__task:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
    .pd__task:last-child, li:last-child > .pd__task { border-bottom: none; }
    .pd__initiative { color: inherit; text-decoration: none; }
    .pd__task-title { font-size: 0.875rem; color: var(--text-primary); }
    .pd__task--closed .pd__task-title { color: var(--text-secondary); }
    .pd__tasks-more { display: flex; justify-content: center; padding: 0.375rem 0.75rem; }
    .pd__tasks-sep {
      padding: 0.75rem 0.875rem 0.375rem;
      color: var(--text-muted);
    }
    .pd__task-date { color: var(--text-muted); }
    .pd__task-date--bad { color: var(--status-blocked-fg); font-weight: 600; }

    .pd__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 2rem 1rem; color: var(--text-muted); font-size: 0.875rem;
    }

    .pd__modal { padding: 1.25rem; display: flex; flex-direction: column; gap: 0.75rem; }
    .pd__modal-title { margin: 0; }
    .pd__form { display: flex; flex-direction: column; gap: 0.625rem; }
    .pd__form-row { display: flex; flex-direction: column; gap: 0.25rem; }
    .pd__form-grid { display: grid; grid-template-columns: 1fr; gap: 0.625rem; }
    @media (min-width: 480px) { .pd__form-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
    .pd__form-metric {
      display: grid; grid-template-columns: 1fr; gap: 0.375rem;
      margin-bottom: 0.375rem; align-items: center;
    }
    @media (min-width: 640px) {
      .pd__form-metric { grid-template-columns: 2fr 1fr 1fr auto; }
    }
    .pd__form-link {
      display: grid; grid-template-columns: 1fr auto; gap: 0.375rem;
      margin-bottom: 0.375rem; align-items: center;
    }
    .pd__form-link > input[type=url] { grid-column: 1; }
    .pd__form-link > button { grid-row: 1; grid-column: 2; }
    @media (min-width: 640px) {
      .pd__form-link { grid-template-columns: 1fr 2fr auto; }
      .pd__form-link > input[type=url] { grid-column: auto; }
      .pd__form-link > button { grid-row: auto; grid-column: auto; }
    }
    .pd__metric-remove {
      display: inline-flex; align-items: center; justify-content: center;
      width: 28px; height: 28px; background: transparent; border: none;
      cursor: pointer; color: var(--text-muted); border-radius: 50%; padding: 0;
    }
    .pd__metric-remove:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .pd__metric-add {
      display: inline-flex; align-items: center; gap: 0.25rem;
      margin-top: 0.25rem; padding: 0.25rem 0.625rem;
      background: transparent; border: 1px dashed var(--border-default);
      border-radius: var(--radius-pill); cursor: pointer;
      color: var(--text-secondary); font-size: 0.75rem;
    }
    .pd__metric-add:hover { color: var(--accent); border-color: var(--accent); }
    .pd__form-input {
      min-width: 0;
      padding: 0.4375rem 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-default);
      border-radius: var(--radius-sm);
      color: var(--text-primary); font: inherit;
    }
    .pd__form-input:focus { outline: none; border-color: var(--accent); }
    .pd__form-textarea { resize: vertical; min-height: 64px; }
    .pd__access { display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem; }
    .pd__who-btn {
      background: none; border: none; padding: 0; cursor: pointer; font: inherit; font-size: 0.8125rem; color: var(--accent);
    }
    op-project-access-chip:empty { display: none; }
    .pd__who { display: block; margin-top: 0.75rem; }
    .pd__modal-actions {
      display: flex; justify-content: flex-end; gap: 0.5rem; margin-top: 0.5rem;
    }
    .pd__delete-text { margin: 0; }
    .pd__files-head {
      display: flex; align-items: center; gap: 0.5rem;
      text-transform: uppercase; letter-spacing: 0.06em;
      color: var(--text-muted); margin-bottom: 0.5rem;
    }
  `]
})
export class ProjectDetailComponent implements OnInit {
  protected readonly reads = new CreationReads();
  protected readonly markClass = markClass;

  protected readonly store = inject(ProjectsStore);
  protected readonly session = inject(SessionStore);
  protected readonly people = inject(PeopleStore);
  private readonly responsibility = inject(ResponsibilityStore);
  private readonly api = inject(ApiService);
  private readonly appConfig = inject(AppConfigService);

  /** Process-map cascade for the edit modal's process selectors. */
  protected readonly macroOptions = computed(() => this.responsibility.macros());
  /** A method, not a computed(): `edit` is a plain object, so a computed
   *  would never see the macro change and keep the first (empty) list. */
  protected processOptions() {
    const macro = this.edit.processMacro;
    if (!macro) return [];
    const m = this.responsibility.macros().find((x) => x.name === macro);
    return m?.processes ?? [];
  }
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly detail = signal<ProjectDetail | null>(null);
  protected readonly notFound = signal(false);
  protected readonly showClosed = signal(false);
  protected readonly fromMaterials = this.route.snapshot.queryParamMap.get('from') === 'materials';
  protected readonly backLink = this.fromMaterials ? '/projects/materials' : '/projects';
  protected readonly listQuery = Object.fromEntries(
    (this.fromMaterials ? ['q', 'project', 'category'] : ['q', 'scope', 'kind', 'unit', 'direction', 'mode', 'inactive'])
      .map((key) => [key, this.route.snapshot.queryParamMap.get(key)]).filter(([, value]) => value !== null),
  );
  protected readonly cardQuery = this.fromMaterials ? { ...this.listQuery, from: 'materials' } : this.listQuery;
  protected readonly loadFailed = signal(false);
  protected readonly filesState = signal<'loading' | 'failed' | 'ready'>('loading');
  private request?: Subscription;
  private projectId = '';
  /** The tasks come a page at a time: active ones on opening, closed and
   *  archived ones only once the toggle asks for them. */
  protected readonly active = new PagedTasks<Task>((offset, limit) =>
    this.store.tasksPage(this.projectId, 'active', offset, limit));
  protected readonly closed = new PagedTasks<Task>((offset, limit) =>
    this.store.tasksPage(this.projectId, 'closed', offset, limit));
  protected readonly closedCount = computed(() => {
    const s = this.detail()?.summary;
    return s ? s.done + s.archived : 0;
  });
  protected readonly shownTotal = computed(() => {
    const total = this.detail()?.summary.total ?? 0;
    return this.showClosed() ? total : total - this.closedCount();
  });
  /** Active tasks, then — when asked for — closed ones below a divider. */
  protected readonly visibleTasks = computed(() =>
    this.showClosed() ? [...this.active.items(), ...this.closed.items()] : this.active.items());
  protected readonly firstClosedId = computed(() =>
    this.showClosed() ? this.closed.items()[0]?.id ?? null : null);
  /** The last active row, when more active ones are left to show. */
  protected readonly activeMoreAfter = computed(() => {
    const items = this.active.items();
    return this.active.hasMore() || this.active.failed() ? items[items.length - 1]?.id ?? null : null;
  });
  private readonly _projectFiles = signal<DsFileMeta[]>([]);
  protected readonly projectFiles = this._projectFiles.asReadonly();
  protected readonly editOpen = signal(false);
  protected readonly confirmDelete = signal(false);
  protected readonly busy = signal(false);
  protected readonly panel = taskPanelUrlState();
  protected readonly openTaskId = this.panel.openTaskId;

  protected readonly priorities = PRIORITIES;
  protected readonly kindIcon = KIND_ICON;
  protected readonly accessOptions = projectAccessOptions();
  protected readonly moreActions = computed<DsMenuAction[]>(() => {
    this.i18n.lang();
    const d = this.detail();
    if (!d || !this.canDelete(d)) return [];
    return [{ key: 'delete', icon: 'delete', label: this.translate.instant('common.delete'), danger: true }];
  });
  protected runMore(key: string): void {
    if (key === 'delete') this.confirmDelete.set(true);
  }
  protected readonly whoOpen = signal(false);
  protected audience(p: Project, access?: AccessChoice): string {
    return projectAudience(p.id, p.updatedAt, access);
  }
  /** Server cap on Project.links. */
  protected readonly maxLinks = 20;
  private readonly dialogs = inject(ConfirmService);
  private readonly i18n = inject(TranslationService);
  protected readonly kindOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    return [
      { value: 'initiative', label: this.translate.instant('projects.kind.initiative'), icon: KIND_ICON.initiative },
      { value: 'product', label: this.translate.instant('projects.kind.product'), icon: KIND_ICON.product },
    ];
  });

  protected edit: {
    plan: ReturnType<typeof planFields>;
    kind: ProjectKind;
    parentId: string;
    links: LinkRow[];
    name: string;
    description: string;
    startDate: string;
    endDate: string;
    status: ProjectStatus;
    ownerUnitId: string;
    access: AccessChoice;
    priority: string;
    color: string;
    processMacro: string;
    processName: string;
    kpiBonus: number | null;
    metrics: { name: string; value: number | null; unit: string }[];
    responsible: { email: string; name: string }[];
    participants: { email: string; name: string }[];
  } = {
    kind: 'initiative',
    plan: planFields(),
    parentId: '',
    links: [],
    name: '',
    description: '',
    startDate: '',
    endDate: '',
    status: 'active' as ProjectStatus,
    ownerUnitId: '',
    access: '',
    priority: 'medium',
    color: '',
    processMacro: '',
    processName: '',
    kpiBonus: null,
    metrics: [{ name: '', value: null, unit: '' }],
    responsible: [],
    participants: [],
  };

  private baseline = '';
  private readonly plan = viewChild(ProjectPlan);

  protected dirty(): boolean {
    return !!this.plan()?.dirty() || (this.editOpen() && JSON.stringify(this.edit) !== this.baseline);
  }

  canLeave(): boolean | Promise<boolean> {
    if (this.busy() || this.plan()?.busy()) return false;
    return !this.dirty() || this.dialogs.ask({
      message: this.translate.instant('ds.modal.discardBody'),
      confirmLabel: this.translate.instant('ds.modal.discard'),
      cancelLabel: this.translate.instant('ds.modal.keepEditing'),
      danger: true,
    });
  }

  protected beforeUnload(event: BeforeUnloadEvent): void {
    if (this.busy() || this.plan()?.busy() || this.dirty()) event.preventDefault();
  }

  ngOnInit(): void {
    this.reads.load('processes', () => this.responsibility.load());
    this.reads.load('units', () => this.org.ensureLoaded());
    // The list feeds the parent-product name and the parent picker; a deep
    // link to /projects/:id arrives with it empty.
    if (this.store.projects().length === 0) {
      this.reads.load('projects', () => this.store.load());
    }
    const id = this.route.snapshot.paramMap.get('id');
    if (!id) { this.notFound.set(true); return; }
    this.projectId = id;
    this.store.removed$.pipe(takeUntilDestroyed(this.destroyRef)).subscribe(removed => {
      if (removed !== id) return;
      this.request?.unsubscribe();
      this.editOpen.set(false);
      this.confirmDelete.set(false);
      this.detail.set(null);
      this.notFound.set(true);
    });
    this.destroyRef.onDestroy(() => { this.editOpen.set(false); this.active.dispose(); this.closed.dispose(); });
    this.load();
    this.loadFiles(id);
    this.active.load();
  }

  /** The slug is the project's short link: /p/<slug> on the short-link
   *  domain when the server names one, else on this origin. */
  protected copyShortLink(slug: string): void {
    const link = this.appConfig.link(`/p/${slug}`);
    copyText(link).then((ok) => ok
      ? this.toasts.success(this.translate.instant('taskPanel.linkCopied'))
      : this.toasts.danger(this.translate.instant('taskPanel.copyLinkError')));
  }

  protected load(): void {
    this.request?.unsubscribe();
    this.loadFailed.set(false);
    this.request = this.store.get(this.projectId).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (d) => this.detail.set(d),
      error: (e) => {
        if (e.status === 404 || e.status === 403) {
          this.detail.set(null);
          this.notFound.set(true);
        } else this.loadFailed.set(true);
      },
    });
  }

  /** Reads the counts and the rows on screen again, after something on the
   *  page may have changed them. A closed half not on view is forgotten. */
  private reload(): void {
    this.load();
    this.active.refresh();
    if (this.showClosed()) this.closed.refresh();
    else this.closed.clear();
  }

  protected setShowClosed(on: boolean): void {
    this.showClosed.set(on);
    if (on && !this.closed.loaded() && !this.closed.loading()) this.closed.load();
  }

  protected loadFiles(id: string): void {
    this.filesState.set('loading');
    this.api.get<DsFileMeta[]>(`/files?scope=project&scopeRef=${encodeURIComponent(id)}`).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (rows) => {
        this._projectFiles.set(Array.isArray(rows) ? rows : []);
        this.filesState.set('ready');
      },
      error: () => this.filesState.set('failed'),
    });
  }

  protected onFileUploaded(meta: DsFileMeta): void {
    this._projectFiles.update((cur) => [...cur, meta]);
  }

  protected onFileDeleted(id: string): void {
    this._projectFiles.update((cur) => cur.filter((f) => f.id !== id));
  }

  protected readonly perms = inject(PermissionService);
  private readonly org = inject(OrgStore);

  /** Every active department, labelled by name with the path as the hint. */
  protected readonly unitOptions = computed<DsSelectOption[]>(() =>
    this.org.departments()
      .filter((u) => u.active)
      .map((u) => ({ value: u.id, label: u.name, hint: u.path }))
      .sort((a, b) => (a.hint ?? '').localeCompare(b.hint ?? '')));

  protected unitName(unitId: string): string { return this.org.nameOf(unitId); }

  /** Only its responsible or an admin sees the access field (canDelete); an unchanged
   *  value is not sent, so another editor never carries it along. */
  private accessPatch(d: Project): Pick<PatchProjectPayload, 'visibility' | 'restricted'> {
    if (!this.canDelete(d) || this.edit.access === projectAccessValue(d)) return {};
    return this.edit.access === 'restricted'
      ? { restricted: true, visibility: '' }
      : { restricted: false, visibility: this.edit.access };
  }

  /** Mirrors projects.CanEdit. */
  protected canEdit(p: Project): boolean { return this.perms.canEditProject(this.store.byId(p.id) ?? p); }

  /** Deleting, like who sees it, stays with its responsible and admins. */
  protected canDelete(p: Project): boolean { return this.perms.canLeadProject(p); }

  /** Mirrors tasks.CanAddToProject: an admin, any chief, or one of the
   *  project's responsible. */
  protected canAddTask(p: Project): boolean { return this.perms.canAddToProject(p); }

  /** KPI bonus is managers-only server-side (403 otherwise) — hide the
   *  edit field for non-managers so they don't hit a silent rejection. */
  protected canSetKpi(): boolean {
    return this.session.isChief() || this.session.isSystemAdmin();
  }

  /** File-attach gate mirrors the server: creator, system admin, or a
   *  listed responsible may attach (responsibles can't otherwise edit
   *  the project, but they can hang evidence/briefs on it). A chief who
   *  edits the project is not among them. */
  protected canAttachFiles(p: Project): boolean { return this.canDelete(p); }

  protected isClosed(t: Task): boolean {
    return isClosedStatus(t.status);
  }

  protected isOverdue(t: Task): boolean {
    return overdueForDoer(t);
  }

  protected pct(v: number): number {
    return Math.round(v * 100);
  }

  protected chipToken(status: ProjectStatus): string {
    switch (status) {
      case 'active':    return 'in_progress';
      case 'completed': return 'done';
      case 'archived':  return 'archived';
      default:          return 'review';
    }
  }

  protected rangeLabel(p: Project): string {
    const fmt = (s?: string): string => {
      if (!s) return '';
      return new Date(s.slice(0, 10) + 'T12:00:00').toLocaleDateString(this.translate.currentLang || 'uk',
        { day: 'numeric', month: 'short' });
    };
    if (p.startDate && p.endDate) return fmt(p.startDate) + ' – ' + fmt(p.endDate);
    if (p.startDate) return fmt(p.startDate) + ' →';
    if (p.endDate)   return '→ ' + fmt(p.endDate);
    return '';
  }

  /** Parent picker: active products, plus the current parent if it has
   *  since been archived — otherwise the select would silently show
   *  "no product" while still holding the id. */
  protected parentOptions(d: Project): Project[] {
    const opts = this.store.activeProducts().filter((p) => p.id !== d.id);
    const cur = d.parentId ? this.store.byId(d.parentId) : undefined;
    return cur && !opts.some((p) => p.id === cur.id) ? [...opts, cur] : opts;
  }

  /** A product never completes — moving the form to product takes the
   *  completed status back to active (the server does the same). */
  protected setEditKind(k: ProjectKind): void {
    this.edit.kind = k;
    if (k === 'product' && this.edit.status === 'completed') this.edit.status = 'active';
  }

  protected addLink(): void {
    if (this.edit.links.length >= this.maxLinks) return;
    this.edit.links = [...this.edit.links, { label: '', url: '' }];
  }
  protected removeLink(i: number): void {
    this.edit.links = this.edit.links.filter((_, idx) => idx !== i);
  }

  protected openEdit(p: Project): void {
    this.edit = {
      plan: planFields(p),
      kind: p.kind,
      parentId: p.parentId ?? '',
      links: (p.links ?? []).map((l) => ({ label: l.label, url: l.url })),
      name: p.name,
      description: p.description ?? '',
      startDate: (p.startDate ?? '').slice(0, 10),
      endDate: (p.endDate ?? '').slice(0, 10),
      status: p.status,
      ownerUnitId: p.ownerUnitId ?? '',
      access: projectAccessValue(p),
      priority: p.priority ?? 'medium',
      color: p.color ?? '',
      processMacro: p.processMacro ?? '',
      processName: p.processName ?? '',
      kpiBonus: p.kpiBonus ?? null,
      metrics: p.targetMetrics && p.targetMetrics.length > 0
        ? p.targetMetrics.map((m) => ({ name: m.name, value: m.value, unit: m.unit }))
        : [{ name: '', value: null, unit: '' }],
      responsible: [...(p.responsible ?? [])],
      participants: [...(p.participants ?? [])],
    };
    this.reads.load('people', () => this.people.ensureLoaded());
    this.baseline = JSON.stringify(this.edit);
    this.editOpen.set(true);
  }

  protected addMetric(): void {
    this.edit.metrics = [...this.edit.metrics, { name: '', value: null, unit: '' }];
  }
  protected removeMetric(i: number): void {
    if (this.edit.metrics.length <= 1) return;
    this.edit.metrics = this.edit.metrics.filter((_, idx) => idx !== i);
  }

  protected async submitEdit(d: ProjectDetail): Promise<void> {
    if (this.busy()) return;
    const name = this.edit.name.trim();
    if (!name) return;
    const product = this.edit.kind === 'product';
    // Becoming a product clears dates, success criteria, KPI, metrics and
    // the parent server-side — say so before it happens.
    if (product && d.kind === 'initiative' && hasInitiativeOnlyData(d)) {
      const ok = await this.dialogs.ask({
        title: this.translate.instant('projects.edit.toProductTitle'),
        message: this.translate.instant('projects.edit.toProductBody'),
        confirmLabel: this.translate.instant('projects.edit.toProductConfirm'),
        danger: true,
      });
      if (!ok || !this.editOpen() || this.busy()) return;
    }
    this.busy.set(true);
    // Always send the metrics array on patch — empty array clears
    // every previously-saved target. Blank-name rows are dropped here
    // for free; the server re-filters with cleanTargetMetrics as
    // belt-and-suspenders.
    const targetMetrics = this.edit.metrics
      .map((m) => ({
        name: (m.name ?? '').trim(),
        value: m.value == null ? 0 : Number(m.value),
        unit: (m.unit ?? '').trim(),
      }))
      .filter((m) => m.name.length > 0);
    const patch: PatchProjectPayload = {
      ...planPayload(this.edit.plan),
      name,
      links: cleanLinkRows(this.edit.links),
      description: this.edit.description.trim(),
      status: product && this.edit.status === 'completed' ? 'active' : this.edit.status,
      ownerUnitId: this.edit.ownerUnitId || undefined,
      ...this.accessPatch(d),
      priority: this.edit.priority || undefined,
      color: this.edit.color ?? '',
      processMacro: this.edit.processMacro ?? '',
      processName: this.edit.processName ?? '',
      responsible: this.edit.responsible,
      participants: this.edit.participants,
    };
    if (this.edit.kind !== d.kind) patch.kind = this.edit.kind;
    // A product carries none of the initiative-only fields — sending any
    // of them is a 422 (not_for_product); a switch clears them server-side.
    if (!product) {
      patch.parentId = this.edit.parentId;
      patch.startDate = this.edit.startDate || '';
      patch.endDate = this.edit.endDate || '';
      patch.targetMetrics = targetMetrics;
    }
    // Only send kpiBonus when the user may set it — otherwise a
    // non-manager editing a project that already carries a bonus would
    // be rejected with 403 for a field they never touched.
    if (!product && this.canSetKpi()) {
      patch.kpiBonus = this.edit.kpiBonus == null ? 0 : Number(this.edit.kpiBonus);
    }
    this.store.patch(d.id, patch).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (p) => {
        this.busy.set(false);
        this.editOpen.set(false);
        this.detail.set({ ...p, summary: d.summary, initiatives: d.initiatives });
        // Refetch detail so the tasks list + summary stay in sync (the
        // patch endpoint only returns the project metadata).
        this.reload();
        this.toasts.success(this.translate.instant('projects.saved'));
      },
      error: (e) => {
        this.busy.set(false);
        const key = projectErrorKey(e?.error?.code);
        this.toasts.danger(accessErrorText(this.translate, e) ?? (key ? this.translate.instant(key)
          : e?.error?.error ?? this.translate.instant('projects.errors.saveFailed')));
      },
    });
  }

  protected submitDelete(): void {
    const d = this.detail();
    if (!d || this.busy()) return;
    this.busy.set(true);
    this.store.delete(d.id).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.busy.set(false);
        this.toasts.success(this.translate.instant('projects.deleted'));
        this.router.navigate([this.backLink], { queryParams: this.listQuery });
      },
      error: (e) => {
        this.busy.set(false);
        this.confirmDelete.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('projects.errors.deleteFailed'));
      },
    });
  }

  protected closeTaskPanel(): void {
    this.panel.close();
    // Refetch so the tasks list reflects whatever the panel changed
    // (status moves, deletes, etc).
    const d = this.detail();
    if (d) this.reload();
  }
}
