import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { CreationReads } from '../tasks/task-creation';
import { ProjectReadsComponent } from './project-reads';
import { ProjectPlanFields, planFields, planPayload } from './project-plan-fields';
import { bindQueryParams } from '../../core/list-query';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { rememberedSignal } from '../../core/remembered';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ProjectsStore } from '../../state/projects.store';
import { PeopleStore } from '../../state/people.store';
import { SessionStore } from '../../state/session.store';
import { ResponsibilityStore } from '../../state/responsibility.store';
import { AccessChoice, Project, ProjectKind, PRIORITIES } from '../../shared/models';
import { accessErrorText } from '../../core/access-errors';
import { projectAccessOptions, projectDraftAudience } from '../../shared/access';
import { WhoSeesComponent } from '../../shared/who-sees.component';
import { AccessBlockComponent } from '../../../ui/primitives/access-block.component';
import { ProjectAccessChipComponent } from './project-access-chip.component';
import { TranslationService } from '../../core/i18n/translation.service';
import { KIND_ICON, LinkRow, cleanLinkRows, projectErrorKey } from './project-kind';
import { PROJECTS_VIEW_PATH, ProjectsView, projectsViewOptions } from './projects-view';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { markClass } from '../../../ui/colors';
import { ColorPickerComponent } from '../../../ui/primitives/color-picker.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ProgressComponent } from '../../../ui/primitives/progress.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PrioDotComponent } from '../../../ui/primitives/prio-dot.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';
import { DsFilter, DsFilterChange, manyValues } from '../../../ui/toolbar-filters';
import { SegComponent, DsSegOption } from '../../../ui/primitives/seg.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { FieldHelpDirective, HelpTipComponent, PersonPickerComponent, SearchBoxComponent, SelectComponent } from '../../../ui';
import { matchesQuery } from '../../../ui/search';
import type { DsSelectOption } from '../../../ui/primitives/select.component';
import { OrgStore } from '../../state/org.store';
import { PermissionService } from '../../core/permissions.service';

const PROJECTS_SCOPE_KEY = 'projects.scope';
const PROJECTS_INACTIVE_KEY = 'projects.showInactive';

function readShowInactive(): boolean {
  try {
    return localStorage.getItem(PROJECTS_INACTIVE_KEY) === '1';
  } catch {
    return false;
  }
}

/** Card order: higher priority first; a project without one goes last. */
const PRIORITY_RANK: Record<string, number> = { critical: 0, high: 1, medium: 2, low: 3 };

function readProjectsScope(): 'mine' | 'all' {
  try {
    return localStorage.getItem(PROJECTS_SCOPE_KEY) === 'all' ? 'all' : 'mine';
  } catch {
    return 'mine';
  }
}

/**
 * Projects — the "manual playbook-run" — a user-built container that
 * groups tasks under one umbrella. List + create flow lives here;
 * each row links to /projects/:id for the detail page.
 *
 * Two kinds share the list (see ProjectKind): products — standing
 * systems — and initiatives, optionally inside a product. The create
 * form shows only the fields of the chosen kind.
 *
 * Scope (mine / all) and the filter chips (status, kind, department) work
 * client-side
 * because the dataset is small (no expected pagination at Stage-1
 * volume); same posture as /playbooks.
 */
@Component({
  selector: 'op-projects',
  host: { '(window:beforeunload)': 'beforeUnload($event)' },
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ProjectReadsComponent, ProjectPlanFields,
    PageComponent, ToolbarComponent,
    AccessBlockComponent,
    WhoSeesComponent,
    ProjectAccessChipComponent, ProgressComponent,
    LiveDatePipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, CardComponent, IconComponent, PrioDotComponent, ModalComponent, SegComponent,
    FieldHelpDirective, HelpTipComponent, PersonPickerComponent, SelectComponent, SearchBoxComponent,
    ColorPickerComponent,
  ],
  template: `
    <ds-page [heading]="'projects.title' | translate">
      <ds-seg ngProjectAs="[ds-page-views]" [manual]="true" [inline]="true" iconOnly="mobile"
              [options]="viewOptions()" [value]="'projects'"
              [ariaLabel]="'projects.views.label' | translate"
              (change)="switchView($any($event))" />
      <!-- An icon on a phone: the FAB there creates tasks, not projects. -->
      <ds-button ngProjectAs="[ds-page-actions]" variant="primary" size="toolbar" (click)="openCreate()"
                 [ariaLabel]="'projects.actions.create' | translate">
        <ds-icon ds-button-leading name="add" [size]="18" />
        <span class="ds-label-wide">{{ 'projects.actions.create' | translate }}</span>
      </ds-button>

      <!-- Whose projects: mine (author / responsible / participant) or all.
           Remembered per device, like the Work scope lens. -->
      <ds-toolbar [filters]="filters()" (filterChange)="applyFilter($event)" (reset)="resetFilters()">
        <span ngProjectAs="[ds-toolbar-scope]" class="pj__scope">
          <ds-seg [inline]="true" iconOnly="tablet"
                  [options]="scopeOptions()"
                  [value]="scope()"
                  [ariaLabel]="'projects.scope.label' | translate"
                  (change)="setScope($event)" />
          <ds-help-tip class="ds-hide-phone" [text]="'fieldHelp.projects.scope' | translate" />
        </span>
        <ds-search-box size="toolbar" [(value)]="query"
                       [placeholder]="'projects.search.placeholder' | translate" />
      </ds-toolbar>

      <op-project-reads [reads]="reads" />
      @if (loading()) {
        <p class="ds-body-sm pj__loading">{{ 'common.loading' | translate }}</p>
      }
      @if (loadFailed()) {
        <!-- "No projects yet" would be wrong: we never got the list. -->
        <ds-card padding="lg">
          <div class="pj__empty" role="alert">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'projects.errors.loadFailed' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="reload()">
              <ds-icon ds-button-leading name="refresh" [size]="16" />
              {{ 'errors.retry' | translate }}
            </ds-button>
          </div>
        </ds-card>
      }
      @if (filtered().length) {
        <div class="pj__list">
          @for (p of filtered(); track p.id) {
            <ds-card padding="md" class="pj__card" [class]="markClass(p.color)"
                     [muted]="!isActive(p)" [class.pj__card--inactive]="!isActive(p)">
              <a [routerLink]="['/projects', p.id]" [queryParams]="listQuery()" class="pj__card-link">
                @let percent = progress().get(p.id);
                @if (percent !== undefined) {
                  <ds-progress class="pj__progress" [ring]="true" [value]="percent"
                               [ariaLabel]="'projects.detail.completion' | translate" />
                }
                <div class="pj__card-head">
                  @let high = isActive(p) && p.priority === 'high';
                  <div class="pj__card-name" [class.pj__card-name--high]="high"
                       [attr.title]="high ? ('task.priority.high' | translate) : null">
                    @if (p.color) { <span class="pj__dot" aria-hidden="true"></span> }
                    <span>{{ p.name }}</span>
                    @if (high) {
                      <span class="sr-only">{{ 'task.fields.priority' | translate }}: {{ 'task.priority.high' | translate }}</span>
                    }
                  </div>
                  <!-- A finished project says which way it finished; its
                       priority no longer matters. -->
                  @if (!isActive(p)) {
                    <span class="pj__card-state ds-caption">
                      <ds-icon [name]="p.status === 'archived' ? 'inventory_2' : 'task_alt'" [size]="12" />
                      {{ ('projects.status.' + p.status) | translate }}
                    </span>
                  } @else if (!high) {
                    <ds-prio-dot class="pj__prio" [priority]="p.priority" />
                  }
                </div>
                @if (p.description) {
                  <div class="pj__card-desc">{{ p.description }}</div>
                }
                <div class="pj__card-meta">
                  <span class="pj__card-meta-item pj__card-kind ds-caption">
                    <ds-icon [name]="kindIcon[p.kind]" [size]="12" />
                    {{ ('projects.kind.' + p.kind) | translate }}
                  </span>
                  @if (p.slug) {
                    <span class="pj__card-meta-item pj__slug ds-caption">{{ p.slug }}</span>
                  }
                  <op-project-access-chip [project]="p" />
                  @if (p.kind === 'initiative' && p.parentId && store.byId(p.parentId); as parent) {
                    <span class="pj__card-meta-item ds-caption">
                      <ds-icon [name]="kindIcon.product" [size]="12" />
                      {{ parent.name }}
                    </span>
                  }
                </div>
                <div class="pj__card-meta pj__footer">
                  @if (deptKey(p)) {
                    <span class="pj__card-meta-item ds-caption">
                      <ds-icon name="apartment" [size]="12" />
                      {{ deptLabel(deptKey(p)) }}
                    </span>
                  }
                  @if (p.kind !== 'product' && (p.startDate || p.endDate)) {
                    <span class="pj__card-meta-item ds-tabular">
                      <ds-icon name="event" [size]="12" />
                      {{ rangeLabel(p) }}
                    </span>
                  }
                  <span class="pj__card-meta-item ds-caption">
                    <ds-icon name="schedule" [size]="12" />
                    {{ p.updatedAt | date:'d MMM' }}
                  </span>
                </div>
              </a>
            </ds-card>
          }
        </div>
      } @else if (!loading() && !loadFailed()) {
        <ds-card padding="lg">
          <div class="pj__empty">
            <ds-icon [name]="store.projects().length ? 'search_off' : 'workspaces'" [size]="32" />
            <span>{{ (store.projects().length ? 'projects.search.noMatch' : 'projects.empty') | translate }}</span>
          </div>
        </ds-card>
      }

      <p class="pj__hint ds-hint ds-hide-phone">{{ 'projects.hint' | translate }}</p>

      <ds-modal #formModal [open]="createOpen()" size="md" [confirmClose]="dirty() && !busy()" (closed)="!busy() && createOpen.set(false)"
                [ariaLabel]="'projects.create.title' | translate">
        <div class="pj__modal">
          <h2 class="ds-h2 pj__modal-title">{{ 'projects.create.title' | translate }}</h2>
          <op-project-reads [reads]="reads" />
          <form [attr.inert]="busy() ? '' : null" (submit)="submitCreate(); $event.preventDefault()" class="pj__form">
            <div class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.kind' | translate">
              <span class="ds-caption">{{ 'projects.create.kind' | translate }}<ds-help-tip /></span>
              <ds-seg [options]="kindOptions()" [value]="draft.kind"
                      [ariaLabel]="'projects.create.kind' | translate"
                      (change)="draft.kind = $any($event)" />
            </div>
            <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.name' | translate">
              <span class="ds-caption">{{ 'projects.create.name' | translate }} *<ds-help-tip /></span>
              <input type="text" class="pj__form-input" required maxlength="200"
                     [(ngModel)]="draft.name" name="pjName"
                     [placeholder]="'projects.create.namePlaceholder' | translate" />
            </label>
            <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.slug' | translate">
              <span class="ds-caption">{{ 'projects.create.slug' | translate }} *<ds-help-tip /></span>
              <input type="text" class="pj__form-input pj__slug" required maxlength="100"
                     pattern="[A-Za-z0-9][A-Za-z0-9._\-]*" autocomplete="off" spellcheck="false"
                     [(ngModel)]="draft.slug" name="pjSlug"
                     [placeholder]="'projects.create.slugPlaceholder' | translate" />
            </label>
            @if (draft.kind === 'initiative' && store.activeProducts().length > 0) {
              <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.parent' | translate">
                <span class="ds-caption">{{ 'projects.create.parent' | translate }}<ds-help-tip /></span>
                <select class="pj__form-input" [(ngModel)]="draft.parentId" name="pjParent">
                  <option value="">{{ 'projects.create.parentNone' | translate }}</option>
                  @for (p of store.activeProducts(); track p.id) {
                    <option [value]="p.id">{{ p.name }}</option>
                  }
                </select>
              </label>
            }
            <op-project-plan-fields [fields]="draft.plan" />
            <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.description' | translate">
              <span class="ds-caption">{{ 'projects.create.description' | translate }}<ds-help-tip /></span>
              <textarea class="pj__form-input pj__form-textarea" rows="3"
                        [(ngModel)]="draft.description" name="pjDesc"
                        [placeholder]="'projects.create.descriptionPlaceholder' | translate"></textarea>
            </label>
            <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.why' | translate">
              <span class="ds-caption">{{ 'projects.create.why' | translate }}<ds-help-tip /></span>
              <textarea class="pj__form-input pj__form-textarea" rows="2"
                        [(ngModel)]="draft.why" name="pjWhy"
                        [placeholder]="'projects.create.whyPlaceholder' | translate"></textarea>
            </label>
            @if (draft.kind === 'initiative') {
              <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.successCriteria' | translate">
                <span class="ds-caption">{{ 'projects.create.successCriteria' | translate }}<ds-help-tip /></span>
                <textarea class="pj__form-input pj__form-textarea" rows="2"
                          [(ngModel)]="draft.successCriteria" name="pjSuccess"
                          [placeholder]="'projects.create.successCriteriaPlaceholder' | translate"></textarea>
              </label>
            }
            <div class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.links' | translate">
              <span class="ds-caption">{{ 'projects.links.label' | translate }}<ds-help-tip /></span>
              @for (l of draft.links; track $index) {
                <div class="pj__form-link">
                  <input type="text" class="pj__form-input" maxlength="80"
                         [(ngModel)]="l.label" [name]="'pjLinkLabel' + $index"
                         [placeholder]="'projects.links.labelPlaceholder' | translate" />
                  <input type="url" class="pj__form-input"
                         [(ngModel)]="l.url" [name]="'pjLinkUrl' + $index"
                         [placeholder]="'projects.links.urlPlaceholder' | translate" />
                  <button type="button" class="pj__metric-remove" (click)="removeLink($index)"
                          [attr.aria-label]="'common.remove' | translate">
                    <ds-icon name="close" [size]="14" />
                  </button>
                </div>
              }
              @if (draft.links.length < maxLinks) {
                <button type="button" class="pj__metric-add" (click)="addLink()">
                  <ds-icon name="add" [size]="14" />
                  <span>{{ 'projects.links.add' | translate }}</span>
                </button>
              }
            </div>
            <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.tags' | translate">
              <span class="ds-caption">{{ 'projects.create.tags' | translate }}<ds-help-tip /></span>
              <input type="text" class="pj__form-input"
                     [(ngModel)]="draft.tags" name="pjTags"
                     [placeholder]="'projects.create.tagsPlaceholder' | translate" />
            </label>
            <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.priority' | translate">
              <span class="ds-caption">{{ 'projects.create.priority' | translate }}<ds-help-tip /></span>
              <select class="pj__form-input" [(ngModel)]="draft.priority" name="pjPriority">
                @for (p of priorities; track p.key) {
                  <option [value]="p.key">{{ p.labelKey | translate }}</option>
                }
              </select>
            </label>
            <div class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.color' | translate">
              <span class="ds-caption">{{ 'projects.create.color' | translate }}<ds-help-tip /></span>
              <ds-color-picker [value]="draft.color" (valueChange)="draft.color = $event" />
            </div>
            @if (macroOptions().length > 0) {
              <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.processMacro' | translate">
                <span class="ds-caption">{{ 'projects.create.processMacro' | translate }}<ds-help-tip /></span>
                <select class="pj__form-input" [(ngModel)]="draft.processMacro" name="pjMacro"
                        (ngModelChange)="draft.processName = ''">
                  <option value="">{{ 'projects.create.processAny' | translate }}</option>
                  @for (m of macroOptions(); track m.name) {
                    <option [value]="m.name">{{ m.name }}</option>
                  }
                </select>
              </label>
              @if (processOptions().length > 0) {
                <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.processName' | translate">
                  <span class="ds-caption">{{ 'projects.create.processName' | translate }}<ds-help-tip /></span>
                  <select class="pj__form-input" [(ngModel)]="draft.processName" name="pjProc">
                    <option value="">{{ 'projects.create.processAny' | translate }}</option>
                    @for (p of processOptions(); track p.name) {
                      <option [value]="p.name">{{ p.name }}</option>
                    }
                  </select>
                </label>
              }
            }
            @if (draft.kind === 'initiative' && canSetKpi()) {
              <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.kpiBonus' | translate">
                <span class="ds-caption">{{ 'projects.create.kpiBonus' | translate }}<ds-help-tip /></span>
                <input type="number" min="0" step="any" class="pj__form-input"
                       [(ngModel)]="draft.kpiBonus" name="pjKpi"
                       [placeholder]="'projects.create.kpiBonusPlaceholder' | translate" />
              </label>
            }
            @if (draft.kind === 'initiative') {
              <div class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.targetMetric' | translate">
                <span class="ds-caption">{{ 'projects.create.targetMetric.label' | translate }}<ds-help-tip /></span>
                @for (m of draft.metrics; track $index) {
                  <div class="pj__form-metric">
                    <input type="text" class="pj__form-input" maxlength="80"
                           [(ngModel)]="m.name" [name]="'pjMetName' + $index"
                           [placeholder]="'projects.create.targetMetric.namePlaceholder' | translate" />
                    <input type="number" step="any" class="pj__form-input"
                           [(ngModel)]="m.value" [name]="'pjMetValue' + $index"
                           [placeholder]="'projects.create.targetMetric.valuePlaceholder' | translate" />
                    <input type="text" class="pj__form-input" maxlength="16"
                           [(ngModel)]="m.unit" [name]="'pjMetUnit' + $index"
                           [placeholder]="'projects.create.targetMetric.unitPlaceholder' | translate" />
                    @if (draft.metrics.length > 1) {
                      <button type="button" class="pj__metric-remove" (click)="removeMetric($index)"
                              [attr.aria-label]="'common.remove' | translate">
                        <ds-icon name="close" [size]="14" />
                      </button>
                    }
                  </div>
                }
                <button type="button" class="pj__metric-add" (click)="addMetric()">
                  <ds-icon name="add" [size]="14" />
                  <span>{{ 'task.targetMetric.add' | translate }}</span>
                </button>
              </div>
            }
            <!-- Divs, not labels: a label forwards a click on its caption to
                 its first control — here a chip's remove button. -->
            <div class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.responsible' | translate">
              <span class="ds-caption">{{ 'projects.create.responsible' | translate }}<ds-help-tip /></span>
              <ds-person-picker [people]="people.assignableOptions()" [value]="draft.responsible"
                                [ariaLabel]="'projects.create.responsible' | translate"
                                [placeholder]="'projects.create.responsiblePick' | translate"
                                (valueChange)="draft.responsible = $event" />
            </div>
            <div class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.participants' | translate">
              <span class="ds-caption">{{ 'projects.create.participants' | translate }}<ds-help-tip /></span>
              <ds-person-picker [people]="people.options()" [value]="draft.participants"
                                [ariaLabel]="'projects.create.participants' | translate"
                                [placeholder]="'projects.create.participantsPick' | translate"
                                (valueChange)="draft.participants = $event" />
            </div>
            @if (draft.kind === 'initiative') {
              <div class="pj__form-grid">
                <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.startDate' | translate">
                  <span class="ds-caption">{{ 'projects.create.startDate' | translate }}<ds-help-tip /></span>
                  <input type="date" class="pj__form-input"
                         [(ngModel)]="draft.startDate" name="pjStart" />
                </label>
                <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.endDate' | translate">
                  <span class="ds-caption">{{ 'projects.create.endDate' | translate }}<ds-help-tip /></span>
                  <input type="date" class="pj__form-input"
                         [(ngModel)]="draft.endDate" name="pjEnd" />
                </label>
              </div>
            }
            @if (perms.canChooseUnit()) {
              <!-- Admins and chiefs choose the department; otherwise it is
                   the first responsible's, else the author's. -->
              <label class="pj__form-row" [dsFieldHelp]="'fieldHelp.projects.department' | translate">
                <span class="ds-caption">{{ 'projects.create.department' | translate }}<ds-help-tip /></span>
                <ds-select [options]="unitOptions()" [clearable]="true"
                           [placeholder]="'projects.create.departmentAuto' | translate"
                           [ariaLabel]="'projects.create.department' | translate"
                           [(ngModel)]="draft.ownerUnitId" name="pjUnit" />
              </label>
            }
            <ds-access-block [options]="accessOptions" [value]="draft.access"
                             (valueChange)="draft.access = $any($event)">
              <op-who-sees [source]="audience()" />
            </ds-access-block>
            <div class="pj__modal-actions">
              <ds-button variant="ghost" type="button"
                         [disabled]="busy()" (click)="formModal.requestClose()">
                {{ 'common.cancel' | translate }}
              </ds-button>
              <ds-button variant="primary" type="submit"
                         [loading]="busy()" [disabled]="!draft.name.trim() || !draft.slug.trim()" [disabledReason]="((draft.name.trim() ? 'projects.create.slugRequired' : 'disabledReason.nameRequired') | translate)">
                {{ 'projects.actions.create' | translate }}
              </ds-button>
            </div>
          </form>
        </div>
      </ds-modal>
    </ds-page>
  `,
  styles: [`
    .pj__hint { text-wrap: balance; color: var(--text-muted); margin: 0; max-width: 70ch; }
    @media (max-width: 1023.98px) { .pj__scope ds-help-tip { display: none; } }
    .pj__scope { --seg-accent: var(--text-primary); display: inline-flex; align-items: center; gap: 0.25rem; }

    .pj__list { display: grid; grid-template-columns: minmax(0, 1fr); gap: 0.625rem; }
    @media (min-width: 768px) { .pj__list { grid-template-columns: repeat(auto-fill, minmax(20rem, 1fr)); } }
    .pj__card { transition: transform var(--motion-fast) var(--motion-ease); }
    .pj__dot {
      display: inline-block; width: 9px; height: 9px;
      border-radius: var(--radius-pill); background: var(--mark);
      flex: none; margin-top: 0.45em;
    }
    .pj__card:hover { transform: translateY(-1px); }
    .pj__card--inactive .pj__card-name { color: var(--text-secondary); }
    .pj__prio { margin-top: 0.25rem; }
    .pj__card-state {
      flex: none; display: inline-flex; align-items: center; gap: 0.25rem;
      color: var(--text-muted);
    }
    .pj__card-link {
      display: grid; grid-template-columns: minmax(0, 1fr) auto;
      grid-template-rows: auto auto auto 1fr;
      min-height: 9rem; height: 100%; color: inherit; text-decoration: none;
    }
    .pj__progress {
      grid-area: 1 / 2 / 3; margin-left: 0.75rem;
      --accent: color-mix(in srgb, var(--mark, var(--status-done-fg)) 40%,
        color-mix(in srgb, var(--text-muted) 70%, var(--surface-raised)));
    }
    .pj__card-head {
      grid-area: 1 / 1;
      display: flex; align-items: flex-start;
      gap: 0.5rem; margin-bottom: 0.375rem;
    }
    .pj__card-name {
      display: flex; align-items: flex-start; gap: 0.5rem;
      font-family: var(--font-display);
      font-weight: 600; font-size: 1rem; color: var(--text-primary);
      min-width: 0; overflow-wrap: anywhere;
    }
    .pj__card-name--high { color: var(--priority-high-fg); }
    .pj__loading { color: var(--text-muted); margin: 0; }
    .pj__card-desc {
      grid-area: 2 / 1; overflow-wrap: anywhere;
      font-size: 0.8125rem; color: var(--text-secondary);
      margin-bottom: 0.5rem;
      display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical;
      overflow: hidden; line-clamp: 2;
    }
    .pj__card-meta {
      grid-area: 3 / 1 / 4 / -1; display: flex; flex-wrap: wrap; align-items: center;
      gap: 0.25rem 0.5rem; overflow-wrap: anywhere;
    }
    .pj__footer { grid-row: 4; align-self: end; padding-top: 1rem; gap: 0.75rem; }
    .pj__slug::before { content: ''; width: 3px; height: 3px; border-radius: 50%; background: currentColor; }
    .pj__card-meta-item {
      display: inline-flex; align-items: center; gap: 0.25rem;
      color: var(--text-muted); font-size: 0.75rem;
    }

    .pj__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 2rem 1rem; color: var(--text-muted); font-size: 0.875rem;
    }

    .pj__modal { padding: 1.25rem; display: flex; flex-direction: column; gap: 0.75rem; }
    .pj__modal-title { margin: 0; }
    .pj__form { display: flex; flex-direction: column; gap: 0.625rem; }
    .pj__form-row { display: flex; flex-direction: column; gap: 0.25rem; }
    .pj__form-grid {
      display: grid; grid-template-columns: 1fr; gap: 0.625rem;
    }
    @media (min-width: 480px) { .pj__form-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
    .pj__form-metric {
      display: grid; grid-template-columns: 1fr; gap: 0.375rem;
      margin-bottom: 0.375rem; align-items: center;
    }
    @media (min-width: 640px) {
      .pj__form-metric { grid-template-columns: 2fr 1fr 1fr auto; }
    }
    .pj__form-link {
      display: grid; grid-template-columns: 1fr auto; gap: 0.375rem;
      margin-bottom: 0.375rem; align-items: center;
    }
    .pj__form-link > input[type=url] { grid-column: 1; }
    .pj__form-link > button { grid-row: 1; grid-column: 2; }
    @media (min-width: 640px) {
      .pj__form-link { grid-template-columns: 1fr 2fr auto; }
      .pj__form-link > input[type=url] { grid-column: auto; }
      .pj__form-link > button { grid-row: auto; grid-column: auto; }
    }
    .pj__metric-remove {
      display: inline-flex; align-items: center; justify-content: center;
      width: 28px; height: 28px; background: transparent; border: none;
      cursor: pointer; color: var(--text-muted); border-radius: 50%; padding: 0;
    }
    .pj__metric-remove:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .pj__metric-add {
      display: inline-flex; align-items: center; gap: 0.25rem;
      margin-top: 0.25rem; padding: 0.25rem 0.625rem;
      background: transparent; border: 1px dashed var(--border-default);
      border-radius: var(--radius-pill); cursor: pointer;
      color: var(--text-secondary); font-size: 0.75rem;
    }
    .pj__metric-add:hover { color: var(--accent); border-color: var(--accent); }
    .pj__form-input {
      min-width: 0;
      padding: 0.4375rem 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-default);
      border-radius: var(--radius-sm);
      color: var(--text-primary); font: inherit;
    }
    .pj__form-input:focus { outline: none; border-color: var(--accent); }
    .pj__form-textarea { resize: vertical; min-height: 64px; }
    .pj__modal-actions {
      display: flex; justify-content: flex-end; gap: 0.5rem;
      margin-top: 0.5rem;
    }
  `]
})
export class ProjectsComponent implements OnInit {
  protected readonly reads = new CreationReads();
  readonly store = inject(ProjectsStore);
  protected readonly people = inject(PeopleStore);
  private readonly session = inject(SessionStore);
  private readonly responsibility = inject(ResponsibilityStore);

  /** KPI bonus is managers-only on the server (403 otherwise) — hide
   *  the field for everyone else so they never hit a silent rejection.
   *  Mirrors task-new's canSetKpi(). */
  protected readonly canSetKpi = computed(() =>
    this.session.isChief() || this.session.isSystemAdmin());
  private readonly toasts = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly i18n = inject(TranslationService);
  private readonly dialogs = inject(ConfirmService);
  private readonly router = inject(Router);

  /** Process-map cascade for the process selectors. macroOptions is
   *  the top tier; processOptions narrows to the chosen macro. Empty
   *  until the responsibility map loads (then the fields appear). */
  readonly macroOptions = computed(() => this.responsibility.macros());
  /** A method, not a computed(): `draft` is a plain object, so a computed
   *  would never see the macro change and keep the first (empty) list. */
  processOptions() {
    const macro = this.draft.processMacro;
    if (!macro) return [];
    const m = this.responsibility.macros().find((x) => x.name === macro);
    return m?.processes ?? [];
  }

  protected readonly showInactive = signal<boolean>(readShowInactive());
  protected readonly kindFilters: ('all' | ProjectKind)[] = ['all', 'product', 'initiative'];
  protected readonly kindFilter = rememberedSignal<'all' | ProjectKind>('projects.kind', 'all', ['all', 'product', 'initiative']);
  protected readonly kindIcon = KIND_ICON;
  protected readonly accessOptions = projectAccessOptions();
  /** Who the form as it stands would admit. */
  protected audience(): string {
    return projectDraftAudience({
      access: this.draft.access, responsible: this.draft.responsible,
      participants: this.draft.participants, ownerUnitId: this.draft.ownerUnitId,
    });
  }
  /** Server cap on Project.links. */
  protected readonly maxLinks = 20;
  protected readonly kindOptions = computed<DsSegOption[]>(() => {
    this.i18n.lang();
    return [
      { value: 'initiative', label: this.translate.instant('projects.kind.initiative'), icon: KIND_ICON.initiative },
      { value: 'product', label: this.translate.instant('projects.kind.product'), icon: KIND_ICON.product },
    ];
  });
  protected readonly deptFilter = signal<Set<string>>(new Set());
  protected readonly scope = signal<'mine' | 'all'>(readProjectsScope());

  protected readonly listQuery = computed(() => ({
    q: this.query() || null, scope: this.scope(), kind: this.kindFilter(),
    unit: [...this.deptFilter()].join(',') || null, inactive: this.showInactive() ? '1' : null,
  }));

  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.query(), set: (v) => this.query.set(v) },
      { key: 'scope', get: () => this.scope(), set: (v) => this.scope.set(v === 'all' ? 'all' : 'mine') },
      { key: 'kind', get: () => this.kindFilter(), set: (v) => {
        if ((this.kindFilters as readonly string[]).includes(v)) this.kindFilter.set(v as ReturnType<typeof this.kindFilter>);
      } },
      { key: 'unit', get: () => [...this.deptFilter()].join(','), set: (v) => this.deptFilter.set(new Set(v.split(',').filter(Boolean))) },
      { key: 'inactive', get: () => (this.showInactive() ? '1' : ''), set: (v) => this.showInactive.set(v === '1') },
    ]);
  }

  /** What the toolbar draws; search and scope stand in the row itself. */
  protected readonly filters = computed<DsFilter[]>(() => {
    this.i18n.lang();
    const t = (key: string) => this.translate.instant(key) as string;
    const kind = this.kindFilter();
    const inactive = this.inactiveCount();
    const out: DsFilter[] = [{
      key: 'kind', kind: 'one', group: 'what', label: t('projects.filters.kind'), value: kind === 'all' ? '' : kind,
      options: this.kindFilters.filter((k) => k !== 'all').map((k) => ({
        value: k, label: t('projects.kindFilter.' + k), hint: String(this.kindCountOf(k)),
      })),
    }];
    // Hidden until a project carries a department.
    if (this.deptOptions().length > 0 || this.deptFilter().size > 0) {
      out.push({ key: 'unit', kind: 'many', group: 'who', label: t('kanban.deptFilter'), options: this.deptOptions(), value: [...this.deptFilter()] });
    }
    out.push({
      key: 'inactive', kind: 'flag', group: 'state', value: this.showInactive(),
      label: inactive ? `${t('projects.showInactive')} · ${inactive}` : t('projects.showInactive'),
    });
    return out;
  });

  protected applyFilter(change: DsFilterChange): void {
    if ('kind' in change) this.kindFilter.set((change['kind'] || 'all') as 'all' | ProjectKind);
    if ('unit' in change) this.deptFilter.set(new Set(manyValues(change['unit'])));
    if ('inactive' in change) this.setShowInactive(change['inactive'] === '1');
  }

  protected resetFilters(): void {
    this.kindFilter.set('all');
    this.deptFilter.set(new Set());
    this.setShowInactive(false);
  }

  private readonly deptOptions = computed<DsSelectOption[]>(() =>
    this.allDepartments().map((d) => ({ value: d, label: this.deptLabel(d) })));
  protected readonly createOpen = signal(false);
  protected readonly busy = signal(false);
  /** First-load state; the store keeps only the list. */
  protected readonly loading = signal(false);
  protected readonly loadFailed = signal(false);

  /** Priority options for the create form select; reuses the shared
   *  PRIORITIES display table (labelKey resolved through translate). */
  protected readonly priorities = PRIORITIES;

  protected draft: {
    plan: ReturnType<typeof planFields>;
    kind: ProjectKind; parentId: string; links: LinkRow[];
    name: string; slug: string; description: string; why: string; successCriteria: string;
    tags: string; kpiBonus: number | null; priority: string; color: string;
    processMacro: string; processName: string;
    metrics: { name: string; value: number | null; unit: string }[];
    startDate: string; endDate: string; ownerUnitId: string; access: AccessChoice;
    responsible: { email: string; name: string }[];
    participants: { email: string; name: string }[];
  } = {
    kind: 'initiative', parentId: '', links: [], plan: planFields(),
    name: '', slug: '', description: '', why: '', successCriteria: '',
    tags: '', kpiBonus: null, priority: 'medium', color: '',
    processMacro: '', processName: '',
    metrics: [{ name: '', value: null, unit: '' }],
    startDate: '', endDate: '', ownerUnitId: '', access: '',
    responsible: [], participants: [],
  };


  protected readonly perms = inject(PermissionService);
  private readonly org = inject(OrgStore);

  /** Every active department, labelled by name with the path as the hint. */
  protected readonly unitOptions = computed<DsSelectOption[]>(() =>
    this.org.departments()
      .filter((u) => u.active)
      .map((u) => ({ value: u.id, label: u.name, hint: u.path }))
      .sort((a, b) => (a.hint ?? '').localeCompare(b.hint ?? '')));

  /** A project's department as a filter key: its unit, or for a project
   *  the migration could not place, the old free-text label. */
  protected deptKey(p: Project): string {
    if (p.ownerUnitId) return 'u:' + p.ownerUnitId;
    const d = (p.department ?? '').trim();
    return d ? 't:' + d : '';
  }

  protected deptLabel(key: string): string {
    return key.startsWith('u:') ? this.org.nameOf(key.slice(2)) : key.slice(2);
  }

  /** The departments present on the loaded projects, sorted by label —
   *  the filter chip row. */
  protected readonly allDepartments = computed<string[]>(() => {
    this.org.units(); // re-sort once names arrive
    const set = new Set<string>();
    for (const p of this.store.projects()) {
      const k = this.deptKey(p);
      if (k) set.add(k);
    }
    return Array.from(set).sort((a, b) => this.deptLabel(a).localeCompare(this.deptLabel(b)));
  });

  /** Mine = the caller leads it or takes part in it — the same rule as tasks
   *  (shared/task-mine.ts): creating a project doesn't make it yours. */
  private isMine(p: Project, meLower: string): boolean {
    if (!meLower) return false;
    return [...(p.responsible ?? []), ...(p.participants ?? [])]
      .some((x) => (x.email ?? '').toLowerCase() === meLower);
  }

  private readonly meLower = computed(() => (this.session.user()?.email ?? '').toLowerCase());

  /** Projects inside the scope lens — what the status chips count and filter. */
  private readonly inScope = computed<Project[]>(() => {
    const all = this.store.projects();
    if (this.scope() === 'all') return all;
    const me = this.meLower();
    return all.filter((p) => this.isMine(p, me));
  });

  protected readonly viewOptions = computed<DsSegOption<ProjectsView>[]>(() => {
    this.i18n.lang();
    return projectsViewOptions((k) => this.i18n.t(k));
  });

  protected switchView(v: ProjectsView): void {
    void this.router.navigate([PROJECTS_VIEW_PATH[v]]);
  }

  protected readonly scopeOptions = computed<DsSegOption<'mine' | 'all'>[]>(() => {
    this.i18n.lang();
    const all = this.store.projects();
    const me = this.meLower();
    const mine = all.filter((p) => this.isMine(p, me)).length;
    return [
      { value: 'mine', icon: 'person', label: this.translate.instant('projects.scope.mine', { count: mine }) },
      { value: 'all', icon: 'public', label: this.translate.instant('projects.scope.all', { count: all.length }) },
    ];
  });

  protected setScope(s: 'mine' | 'all'): void {
    this.scope.set(s);
    try {
      localStorage.setItem(PROJECTS_SCOPE_KEY, s);
    } catch { /* private mode — the choice just won't survive a reload */ }
  }

  protected setShowInactive(next: boolean): void {
    this.showInactive.set(next);
    try {
      localStorage.setItem(PROJECTS_INACTIVE_KEY, next ? '1' : '0');
    } catch { /* private mode — the choice just won't survive a reload */ }
  }

  protected readonly markClass = markClass;

  protected isActive(p: Project): boolean {
    return p.status === 'active';
  }

  /** Cards in view: active ones (plus inactive when asked for), higher
   *  priority first; the sort is stable, so ties keep the server order. */
  /** Search box: every word must hit the name, slug, description, tags or
   *  the product an initiative belongs to (the shared rule, ui/search.ts). */
  protected readonly query = signal('');

  protected readonly filtered = computed<Project[]>(() => {
    const all = this.showInactive();
    const k = this.kindFilter();
    const q = this.query();
    const rank = (p: Project): number => PRIORITY_RANK[p.priority ?? ''] ?? 4;
    const names = new Map(this.store.projects().map((p: Project) => [p.id, p.name] as const));
    return this.inDepts()
      .filter((p) => (all || this.isActive(p)) && (k === 'all' || p.kind === k))
      .filter((p) => !q.trim() || matchesQuery(q, p.name, p.slug, p.description,
        (p.tags ?? []).join(' '), p.parentId ? names.get(p.parentId) : ''))
      .sort((a, b) => rank(a) - rank(b));
  });

  /** Inactive projects within the department and kind narrowing — the
   *  count on the "show inactive" chip. */
  protected readonly inactiveCount = computed<number>(() => {
    const k = this.kindFilter();
    return this.inDepts().filter((p) => !this.isActive(p) && (k === 'all' || p.kind === k)).length;
  });

  /** Projects narrowed by scope and the department chips — the base the
   *  status and kind counts are taken from. */
  private readonly inDepts = computed<Project[]>(() => {
    const d = this.deptFilter();
    return this.inScope().filter((p) => {
      if (d.size === 0) return true;
      const k = this.deptKey(p);
      return !!k && d.has(k);
    });
  });



  protected addMetric(): void {
    this.draft.metrics = [...this.draft.metrics, { name: '', value: null, unit: '' }];
  }
  protected removeMetric(i: number): void {
    if (this.draft.metrics.length <= 1) return;
    this.draft.metrics = this.draft.metrics.filter((_, idx) => idx !== i);
  }

  protected addLink(): void {
    if (this.draft.links.length >= this.maxLinks) return;
    this.draft.links = [...this.draft.links, { label: '', url: '' }];
  }
  protected removeLink(i: number): void {
    this.draft.links = this.draft.links.filter((_, idx) => idx !== i);
  }

  protected readonly progress = signal(new Map<string, number>());

  protected reload(): void {
    this.loading.set(this.store.projects().length === 0);
    this.loadFailed.set(false);
    this.store.load(true).subscribe({
      next: (projects) => {
        const progress = new Map<string, number>();
        for (const p of projects) {
          if (p.completionPct != null) progress.set(p.id, Math.round(p.completionPct * 100));
        }
        this.progress.set(progress);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.loadFailed.set(true);
        this.toasts.danger(this.translate.instant('projects.errors.loadFailed'));
      },
    });
  }

  private baseline = '';

  protected dirty(): boolean {
    return this.createOpen() && JSON.stringify(this.draft) !== this.baseline;
  }

  canLeave(): boolean | Promise<boolean> {
    if (this.busy()) return false;
    return !this.dirty() || this.dialogs.ask({
      message: this.translate.instant('ds.modal.discardBody'),
      confirmLabel: this.translate.instant('ds.modal.discard'),
      cancelLabel: this.translate.instant('ds.modal.keepEditing'),
      danger: true,
    });
  }

  protected beforeUnload(event: BeforeUnloadEvent): void {
    if (this.busy() || this.dirty()) event.preventDefault();
  }

  ngOnInit(): void {
    this.reload();
    // The directory behind the responsible / participant pickers.
    this.reads.load('people', () => this.people.ensureLoaded());
    // Unit names for the department chips and the department select.
    this.reads.load('units', () => this.org.ensureLoaded());
    this.reads.load('processes', () => this.responsibility.load());
  }

  /** Kind chip count — within the department narrowing and the inactive toggle. */
  protected kindCountOf(k: 'all' | ProjectKind): number {
    const all = this.showInactive();
    return this.inDepts().filter((p) =>
      (all || this.isActive(p)) && (k === 'all' || p.kind === k)).length;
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

  protected openCreate(): void {
    this.draft = {
      kind: 'initiative', parentId: '', links: [], plan: planFields(),
      name: '', slug: '', description: '', why: '', successCriteria: '',
      tags: '', kpiBonus: null, priority: 'medium', color: '',
      processMacro: '', processName: '',
      metrics: [{ name: '', value: null, unit: '' }],
      startDate: '', endDate: '', ownerUnitId: '', access: '',
      responsible: [], participants: [],
    };
    this.baseline = JSON.stringify(this.draft);
    this.createOpen.set(true);
  }

  protected submitCreate(): void {
    const name = this.draft.name.trim();
    const slug = this.draft.slug.trim();
    if (!name || !slug || this.busy()) return;
    this.busy.set(true);
    const targetMetrics = this.draft.metrics
      .map((m) => ({
        name: (m.name ?? '').trim(),
        value: m.value == null ? 0 : Number(m.value),
        unit: (m.unit ?? '').trim(),
      }))
      .filter((m) => m.name.length > 0);
    // A product has no dates, success criteria, KPI, metrics or parent —
    // the server rejects them (not_for_product), so they never leave here.
    const initiative = this.draft.kind === 'initiative';
    const links = cleanLinkRows(this.draft.links);
    this.store.create({
      ...planPayload(this.draft.plan),
      name,
      slug,
      kind: this.draft.kind,
      parentId: initiative ? this.draft.parentId || undefined : undefined,
      links: links.length ? links : undefined,
      description: this.draft.description.trim() || undefined,
      why: this.draft.why.trim() || undefined,
      successCriteria: initiative ? this.draft.successCriteria.trim() || undefined : undefined,
      responsible: this.draft.responsible.length ? this.draft.responsible.slice() : undefined,
      participants: this.draft.participants.length ? this.draft.participants.slice() : undefined,
      tags: this.draft.tags.split(/[,/;]+/).map((s) => s.trim()).filter(Boolean),
      kpiBonus: !initiative || this.draft.kpiBonus == null || this.draft.kpiBonus <= 0 ? undefined : Number(this.draft.kpiBonus),
      targetMetrics: initiative && targetMetrics.length > 0 ? targetMetrics : undefined,
      priority: this.draft.priority || undefined,
      color: this.draft.color || undefined,
      processMacro: this.draft.processMacro || undefined,
      processName: this.draft.processName || undefined,
      startDate: initiative ? this.draft.startDate || undefined : undefined,
      endDate: initiative ? this.draft.endDate || undefined : undefined,
      ownerUnitId: this.draft.ownerUnitId || undefined,
      visibility: this.draft.access === 'chiefs' || this.draft.access === 'all' ? this.draft.access : undefined,
      restricted: this.draft.access === 'restricted' || undefined,
    }).subscribe({
      next: () => {
        this.busy.set(false);
        this.createOpen.set(false);
        this.toasts.success(this.translate.instant('projects.created'));
      },
      error: (e) => {
        this.busy.set(false);
        const key = projectErrorKey(e?.error?.code);
        this.toasts.danger(accessErrorText(this.translate, e) ?? (key ? this.translate.instant(key)
          : e?.error?.error ?? this.translate.instant('projects.errors.createFailed')));
      },
    });
  }
}
