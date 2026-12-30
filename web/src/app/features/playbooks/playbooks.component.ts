import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { RouterLink } from '@angular/router';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { PlaybooksStore, stepRoleKey } from '../../state/playbooks.store';
import { OrgStore } from '../../state/org.store';
import { SessionStore } from '../../state/session.store';
import { UsersStore } from '../../state/users.store';
import { Person, Playbook, PlaybookRun, PlaybookStep } from '../../shared/models';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { ToastService } from '../../../ui/primitives/toast.service';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';

@Component({
  selector: 'op-playbooks',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    DatePipe, FormsModule, RouterLink, TranslateModule,
    CardComponent, ButtonComponent, ChipComponent, IconComponent, ModalComponent, PageComponent,
    FieldHelpDirective, HelpTipComponent,
  ],
  template: `
<ds-page [heading]="'playbooks.title' | translate">
  <ds-button ngProjectAs="[ds-page-actions]" variant="primary" size="toolbar" routerLink="/playbooks/new"
             [ariaLabel]="'playbooks.new' | translate">
    <ds-icon ds-button-leading name="add" [size]="18" />
    <span class="ds-label-wide">{{ 'playbooks.new' | translate }}</span>
  </ds-button>

  <!-- ── Library ─────────────────────────────────────────── -->
  <h2 class="pb__section-label ds-h3">{{ 'playbooks.library' | translate }}</h2>
  @if (libLoading()) {
    <p class="ds-body-sm pb__loading">{{ 'common.loading' | translate }}</p>
  } @else if (libFailed()) {
  <!-- An empty library and an unanswered request are different things. -->
  <ds-card padding="lg">
    <div class="pb__empty" role="alert">
      <ds-icon name="cloud_off" [size]="32" />
      <span>{{ 'errors.unreachable' | translate }}</span>
      <ds-button variant="secondary" size="sm" (click)="loadLibrary()">
        <ds-icon ds-button-leading name="refresh" [size]="16" />
        {{ 'errors.retry' | translate }}
      </ds-button>
    </div>
  </ds-card>
  } @else {
  <div class="pb__desktop">
    @if (store.list().length === 0) {
      <ds-card padding="none">
        <p class="pb__empty">
          <ds-icon name="assignment" [size]="32" />
          <span>{{ 'playbooks.empty' | translate }}</span>
        </p>
      </ds-card>
    } @else {
      <div class="ds-table-wrap ds-table-wrap--fit">
      <table class="ds-table">
        <thead>
          <tr>
            <th>{{ 'playbooks.fields.name' | translate }}</th>
            <th class="ds-table__num">{{ 'playbooks.fields.steps' | translate }}</th>
            <th class="ds-table__p2">{{ 'playbooks.fields.description' | translate }}</th>
            <th class="ds-table__p3">{{ 'playbooks.fields.author' | translate }}</th>
            <th class="ds-table__p3">{{ 'playbooks.fields.created' | translate }}</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          @for (p of store.list(); track p.id) {
            <tr class="pb__lib-row" (click)="togglePlaybook(p.id)">
              <td class="pb__name">
                <div class="pb__name-in">
                  <button type="button" class="pb__expand-btn" (click)="togglePlaybook(p.id); $event.stopPropagation()"
                    [attr.aria-expanded]="expandedPlaybookId() === p.id"
                    [attr.aria-label]="p.name">
                    <ds-icon [name]="expandedPlaybookId() === p.id ? 'expand_more' : 'chevron_right'" [size]="16" />
                  </button>
                  <span>{{ p.name }}</span>
                </div>
              </td>
              <td class="ds-table__num">{{ p.steps.length }}</td>
              <td class="pb__muted ds-table__p2">{{ p.description || '—' }}</td>
              <td class="pb__muted ds-table__p3">{{ p.createdBy }}</td>
              <td class="pb__muted ds-table__p3">{{ p.createdAt | date:'d MMM yyyy' }}</td>
              <td (click)="$event.stopPropagation()">
                <div class="pb__row-actions">
                  <ds-button variant="primary" size="sm" (click)="openInstantiate(p)">
                    <ds-icon ds-button-leading name="play_arrow" [size]="16" />
                    {{ 'playbooks.run' | translate }}
                  </ds-button>
                  @if (canManage(p.createdBy)) {
                    <ds-button variant="secondary" size="sm" [routerLink]="['/playbooks', p.id, 'edit']"
                               [ariaLabel]="'common.edit' | translate" [title]="'common.edit' | translate">
                      <ds-icon ds-button-leading name="edit" [size]="16" />
                      <span class="ds-table__p3">{{ 'common.edit' | translate }}</span>
                    </ds-button>
                    <ds-button variant="ghost" size="sm" [loading]="isPending(p.id)" (click)="archivePlaybook(p.id)"
                               [ariaLabel]="'common.archive' | translate" [title]="'common.archive' | translate">
                      <ds-icon ds-button-leading name="archive" [size]="16" />
                      <span class="ds-table__p3">{{ 'common.archive' | translate }}</span>
                    </ds-button>
                    <ds-button variant="danger" size="sm" [loading]="isPending(p.id)" (click)="deletePlaybook(p.id)"
                               [ariaLabel]="'common.delete' | translate" [title]="'common.delete' | translate">
                      <ds-icon ds-button-leading name="delete" [size]="16" />
                      <span class="ds-table__p3">{{ 'common.delete' | translate }}</span>
                    </ds-button>
                  }
                </div>
              </td>
            </tr>
            @if (expandedPlaybookId() === p.id) {
              <tr class="pb__lib-detail">
                <td colspan="6">
                  <p class="pb__detail-meta">
                    @if (p.description) { <span class="ds-table__folded">{{ p.description }}</span> }
                    {{ 'playbooks.fields.author' | translate }}: {{ p.createdBy }} · {{ p.createdAt | date:'d MMM yyyy' }}
                  </p>
                  @if (p.steps.length === 0) {
                    <p class="pb__empty pb__empty--inline">
                      <ds-icon name="info" [size]="20" />
                      <span>{{ 'playbooks.steps.empty' | translate }}</span>
                    </p>
                  } @else {
                    <table class="pb__steps-table">
                      <thead>
                        <tr>
                          <th>#</th>
                          <th>{{ 'playbooks.steps.fields.title' | translate }}</th>
                          <th>{{ 'playbooks.steps.fields.offset' | translate }}</th>
                          <th>{{ 'playbooks.steps.fields.duration' | translate }}</th>
                          <th>{{ 'playbooks.steps.fields.role' | translate }}</th>
                          <th>{{ 'runs.steps.dependsOn' | translate }}</th>
                        </tr>
                      </thead>
                      <tbody>
                        @for (s of p.steps; track s.id; let i = $index) {
                          <tr>
                            <td class="pb__step-num ds-tabular">{{ i + 1 }}</td>
                            <td class="pb__step-title">{{ s.title }}</td>
                            <td class="ds-tabular">{{ s.offsetDays }}</td>
                            <td class="ds-tabular">{{ s.durationDays }}</td>
                            <td class="pb__muted">{{ stepRoleLabel(s) || '—' }}</td>
                            <td class="pb__muted">{{ dependencyTitles(p, s) || '—' }}</td>
                          </tr>
                        }
                      </tbody>
                    </table>
                  }
                </td>
              </tr>
            }
          }
        </tbody>
      </table>
      </div>
    }
  </div>

  <div class="pb__mobile">
    @if (store.list().length === 0) {
      <ds-card padding="lg">
        <p class="pb__empty">
          <ds-icon name="assignment" [size]="32" />
          <span>{{ 'playbooks.empty' | translate }}</span>
        </p>
      </ds-card>
    } @else {
      @for (p of store.list(); track p.id) {
        <ds-card padding="md">
          <div class="pb__card-head">
            <button type="button" class="pb__expand-btn" (click)="togglePlaybook(p.id)"
                    [attr.aria-expanded]="expandedPlaybookId() === p.id">
              <ds-icon [name]="expandedPlaybookId() === p.id ? 'expand_more' : 'chevron_right'" [size]="18" />
              <span class="pb__card-name">{{ p.name }}</span>
            </button>
            <span class="pb__card-count ds-tabular">{{ p.steps.length }}</span>
          </div>
          @if (p.description) {
            <div class="pb__card-desc">{{ p.description }}</div>
          }
          <div class="pb__card-meta">
            <span>{{ p.createdBy }}</span>
            <span>·</span>
            <span>{{ p.createdAt | date:'d MMM yyyy' }}</span>
          </div>
          @if (expandedPlaybookId() === p.id) {
            @if (p.steps.length === 0) {
              <p class="pb__empty pb__empty--inline">
                <ds-icon name="info" [size]="20" />
                <span>{{ 'playbooks.steps.empty' | translate }}</span>
              </p>
            } @else {
              <ol class="pb__card-steps">
                @for (s of p.steps; track s.id; let i = $index) {
                  <li>
                    <span class="pb__step-num ds-tabular">{{ i + 1 }}</span>
                    <div class="pb__step-body">
                      <div class="pb__step-title">{{ s.title }}</div>
                      <div class="pb__step-sub">
                        {{ 'playbooks.steps.offsetDuration' | translate: { offset: s.offsetDays, duration: s.durationDays } }}
                        @if (stepRoleLabel(s)) { · {{ stepRoleLabel(s) }} }
                      </div>
                    </div>
                  </li>
                }
              </ol>
            }
          }
          <div class="pb__card-actions">
            <ds-button variant="primary" size="sm" (click)="openInstantiate(p)">
              <ds-icon ds-button-leading name="play_arrow" [size]="16" />
              {{ 'playbooks.run' | translate }}
            </ds-button>
            @if (canManage(p.createdBy)) {
              <ds-button variant="secondary" size="sm" [routerLink]="['/playbooks', p.id, 'edit']"
                         [ariaLabel]="'common.edit' | translate">
                <ds-icon name="edit" [size]="16" />
              </ds-button>
              <ds-button variant="ghost" size="sm" [loading]="isPending(p.id)" (click)="archivePlaybook(p.id)"
                         [ariaLabel]="'common.archive' | translate">
                <ds-icon name="archive" [size]="16" />
              </ds-button>
              <ds-button variant="danger" size="sm" [loading]="isPending(p.id)" (click)="deletePlaybook(p.id)"
                         [ariaLabel]="'common.delete' | translate">
                <ds-icon name="delete" [size]="16" />
              </ds-button>
            }
          </div>
        </ds-card>
      }
    }
  </div>
  }

  <!-- ── Runs ────────────────────────────────────────────── -->
  <h2 class="pb__section-label ds-h3">{{ 'playbooks.runs.title' | translate }}</h2>
  @if (runsLoading()) {
    <p class="ds-body-sm pb__loading">{{ 'common.loading' | translate }}</p>
  } @else if (runsFailed()) {
  <ds-card padding="lg">
    <div class="pb__empty" role="alert">
      <ds-icon name="cloud_off" [size]="32" />
      <span>{{ 'errors.unreachable' | translate }}</span>
      <ds-button variant="secondary" size="sm" (click)="loadRuns()">
        <ds-icon ds-button-leading name="refresh" [size]="16" />
        {{ 'errors.retry' | translate }}
      </ds-button>
    </div>
  </ds-card>
  } @else {
  <div class="pb__desktop">
    @if (activeRuns().length === 0) {
      <ds-card padding="none">
        <p class="pb__empty">
          <ds-icon name="pending_actions" [size]="32" />
          <span>{{ 'playbooks.runs.empty' | translate }}</span>
        </p>
      </ds-card>
    } @else {
      <div class="ds-table-wrap ds-table-wrap--fit">
      <table class="ds-table">
        <thead>
          <tr>
            <th>{{ 'playbooks.runs.fields.name' | translate }}</th>
            <th class="ds-table__p2">{{ 'playbooks.runs.fields.playbook' | translate }}</th>
            <th>{{ 'playbooks.runs.fields.startDate' | translate }}</th>
            <th>{{ 'playbooks.runs.fields.status' | translate }}</th>
            <th class="ds-table__num ds-table__p2">{{ 'playbooks.runs.fields.tasks' | translate }}</th>
            <th class="ds-table__p3">{{ 'playbooks.fields.author' | translate }}</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          @for (run of store.runs(); track run.id) {
            <tr [class.pb__run--cancelled]="run.status === 'cancelled'">
              <td class="pb__name">
                <a [routerLink]="'/runs/' + run.id" class="pb__run-link">{{ run.name }}</a>
              </td>
              <td class="pb__muted ds-table__p2">{{ run.playbookName }}</td>
              <td class="pb__muted">{{ run.startDate | date:'d MMM yyyy' }}</td>
              <td>
                <ds-chip variant="neutral" size="sm"
                  [class.pb__run-status--active]="run.status === 'active'"
                  [class.pb__run-status--done]="run.status === 'completed'"
                  [class.pb__run-status--cancelled]="run.status === 'cancelled'">
                  {{ ('playbooks.runs.status.' + run.status) | translate }}
                </ds-chip>
              </td>
              <td class="ds-table__num ds-table__p2">{{ run.taskCount }}</td>
              <td class="pb__muted ds-table__p3">{{ run.createdBy }}</td>
              <td>
                <div class="pb__row-actions">
                  @if (run.status === 'active') {
                    @if (canManage(run.createdBy)) {
                      <ds-button variant="secondary" size="sm" (click)="openReschedule(run)"
                                 [ariaLabel]="'playbooks.runs.reschedule' | translate" [title]="'playbooks.runs.reschedule' | translate">
                        <ds-icon ds-button-leading name="edit_calendar" [size]="16" />
                        <span class="ds-table__p3">{{ 'playbooks.runs.reschedule' | translate }}</span>
                      </ds-button>
                      <ds-button variant="danger" size="sm" [loading]="isPending(run.id)" (click)="cancelRun(run)"
                                 [ariaLabel]="'playbooks.runs.cancel' | translate" [title]="'playbooks.runs.cancel' | translate">
                        <ds-icon ds-button-leading name="cancel" [size]="16" />
                        <span class="ds-table__p3">{{ 'playbooks.runs.cancel' | translate }}</span>
                      </ds-button>
                    }
                  }
                  @if (isAdmin()) {
                    <ds-button variant="danger" size="sm" [loading]="isPending(run.id)" (click)="deleteRun(run)"
                               [ariaLabel]="'playbooks.runs.delete' | translate" [title]="'playbooks.runs.delete' | translate">
                      <ds-icon ds-button-leading name="delete_forever" [size]="16" />
                      <span class="ds-table__p3">{{ 'playbooks.runs.delete' | translate }}</span>
                    </ds-button>
                  }
                </div>
              </td>
            </tr>
          }
        </tbody>
      </table>
      </div>
    }
  </div>

  <div class="pb__mobile">
    @if (activeRuns().length === 0) {
      <ds-card padding="lg">
        <p class="pb__empty">
          <ds-icon name="pending_actions" [size]="32" />
          <span>{{ 'playbooks.runs.empty' | translate }}</span>
        </p>
      </ds-card>
    } @else {
      @for (run of store.runs(); track run.id) {
        <ds-card padding="md" [class.pb__run--cancelled]="run.status === 'cancelled'">
          <div class="pb__card-head">
            <a [routerLink]="'/runs/' + run.id" class="pb__run-link pb__card-name">{{ run.name }}</a>
            <ds-chip variant="neutral" size="sm"
              [class.pb__run-status--active]="run.status === 'active'"
              [class.pb__run-status--done]="run.status === 'completed'"
              [class.pb__run-status--cancelled]="run.status === 'cancelled'">
              {{ ('playbooks.runs.status.' + run.status) | translate }}
            </ds-chip>
          </div>
          <div class="pb__card-desc">{{ run.playbookName }}</div>
          <div class="pb__card-meta">
            <span>{{ run.startDate | date:'d MMM yyyy' }}</span>
            <span>·</span>
            <span>{{ run.taskCount }} {{ 'playbooks.runs.fields.tasks' | translate }}</span>
            <span>·</span>
            <span>{{ run.createdBy }}</span>
          </div>
          @if ((run.status === 'active' && canManage(run.createdBy)) || isAdmin()) {
            <div class="pb__card-actions">
              @if (run.status === 'active' && canManage(run.createdBy)) {
                <ds-button variant="secondary" size="sm" (click)="openReschedule(run)">
                  <ds-icon ds-button-leading name="edit_calendar" [size]="16" />
                  {{ 'playbooks.runs.reschedule' | translate }}
                </ds-button>
                <ds-button variant="danger" size="sm" [loading]="isPending(run.id)" (click)="cancelRun(run)">
                  <ds-icon ds-button-leading name="cancel" [size]="16" />
                  {{ 'playbooks.runs.cancel' | translate }}
                </ds-button>
              }
              @if (isAdmin()) {
                <ds-button variant="danger" size="sm" [loading]="isPending(run.id)" (click)="deleteRun(run)">
                  <ds-icon ds-button-leading name="delete_forever" [size]="16" />
                  {{ 'playbooks.runs.delete' | translate }}
                </ds-button>
              }
            </div>
          }
        </ds-card>
      }
    }
  </div>
  }
  <p class="pb__hint ds-hint ds-hide-phone">{{ 'playbooks.hint' | translate }}</p>
</ds-page>

<!-- ── Instantiate modal ───────────────────────────────── -->
<ds-modal [open]="!!instantiateTarget()" size="md" (closed)="instantiateTarget.set(null)"
  [ariaLabel]="'playbooks.instantiate.title' | translate">
  <div class="pb__modal">
    <h2 class="ds-h2 pb__modal-title">{{ 'playbooks.instantiate.title' | translate }}</h2>
    <p class="pb__modal-sub pb__muted">{{ instantiateTarget()?.name }}</p>
    <form (submit)="submitInstantiate($event)" class="pb__modal-form">
      <label class="pb__field" [dsFieldHelp]="'fieldHelp.playbooks.instantiate.runName' | translate">
        <span class="ds-caption">{{ 'playbooks.instantiate.runName' | translate }} *<ds-help-tip /></span>
        <input required [(ngModel)]="inst.name" name="rname" class="pb__input"
          [placeholder]="'playbooks.instantiate.runNamePlaceholder' | translate" />
      </label>
      <label class="pb__field" [dsFieldHelp]="'fieldHelp.playbooks.instantiate.startDate' | translate">
        <span class="ds-caption">{{ 'playbooks.instantiate.startDate' | translate }} *<ds-help-tip /></span>
        <input required type="date" [(ngModel)]="inst.startDate" name="rdate" class="pb__input" />
      </label>

      <div class="pb__assign-section">
        <div class="pb__assign-head">
          <span class="ds-caption">{{ 'playbooks.instantiate.assignments' | translate }}</span>
          @if (instantiateTarget(); as p) {
            <span class="pb__assign-count ds-caption">
              {{ 'playbooks.instantiate.taskCount' | translate: { count: p.steps.length } }}
            </span>
          }
        </div>

        <label class="pb__field">
          <span class="ds-caption">{{ 'playbooks.instantiate.defaultResponsible' | translate }}</span>
          <select [(ngModel)]="inst.defaultEmail" name="def" class="pb__input">
            <option value="">{{ 'playbooks.instantiate.noResponsible' | translate }}</option>
            @for (u of users(); track u.id) {
              <option [value]="u.email">{{ u.name || u.email }}</option>
            }
          </select>
          <span class="pb__assign-hint ds-hint">
            {{ 'playbooks.instantiate.defaultHint' | translate }}
          </span>
        </label>

        @if (uniqueRoles().length > 0) {
          <div class="pb__assign-roles">
            <span class="ds-caption pb__assign-roles-title">
              {{ 'playbooks.instantiate.perRole' | translate }}<ds-help-tip [text]="'fieldHelp.playbooks.instantiate.perRole' | translate" />
            </span>
            @for (role of uniqueRoles(); track role.key) {
              <label class="pb__assign-role" [dsFieldHelp]="'fieldHelp.playbooks.instantiate.perRole' | translate">
                <span class="pb__assign-role-code">{{ role.label }}</span>
                <select [(ngModel)]="inst.roleEmails[role.key]" [name]="'role_' + role.key" class="pb__input">
                  <option value="">{{ 'playbooks.instantiate.useDefault' | translate }}</option>
                  @for (u of users(); track u.id) {
                    <option [value]="u.email">{{ u.name || u.email }}</option>
                  }
                </select>
              </label>
            }
          </div>
        }
      </div>

      @if (instErr()) {
        <div class="pb__error"><ds-icon name="error" [size]="16" /><span>{{ instErr() }}</span></div>
      }
      <div class="pb__actions">
        <ds-button type="submit" variant="primary" [loading]="busy()">
          <ds-icon ds-button-leading name="play_arrow" [size]="16" />
          {{ 'playbooks.instantiate.launch' | translate }}
        </ds-button>
        <ds-button type="button" variant="ghost" (click)="instantiateTarget.set(null)">{{ 'common.cancel' | translate }}</ds-button>
      </div>
    </form>
  </div>
</ds-modal>

<!-- ── Reschedule modal ────────────────────────────────── -->
<ds-modal [open]="!!rescheduleTarget()" size="sm" (closed)="rescheduleTarget.set(null)"
  [ariaLabel]="'playbooks.runs.reschedule' | translate">
  <div class="pb__modal">
    <h2 class="ds-h2 pb__modal-title">{{ 'playbooks.runs.reschedule' | translate }}</h2>
    <p class="pb__modal-sub pb__muted">{{ rescheduleTarget()?.name }}</p>
    <form (submit)="submitReschedule($event)" class="pb__modal-form">
      <label class="pb__field" [dsFieldHelp]="'fieldHelp.runs.startDate' | translate">
        <span class="ds-caption">{{ 'playbooks.instantiate.startDate' | translate }} *<ds-help-tip /></span>
        <input required type="date" [(ngModel)]="resched.startDate" name="ndate" class="pb__input" />
      </label>
      @if (reschedErr()) {
        <div class="pb__error"><ds-icon name="error" [size]="16" /><span>{{ reschedErr() }}</span></div>
      }
      <div class="pb__actions">
        <ds-button type="submit" variant="primary" [loading]="busy()">{{ 'common.save' | translate }}</ds-button>
        <ds-button type="button" variant="ghost" (click)="rescheduleTarget.set(null)">{{ 'common.cancel' | translate }}</ds-button>
      </div>
    </form>
  </div>
</ds-modal>
  `,
  styles: [`
    .pb__hint { max-width: 70ch; margin: 0; }
    .pb__section-label { margin: 0.75rem 0 -0.25rem; }

    /* ── Create form ── */
    .pb__form { background: var(--surface-raised); border-radius: var(--radius-md); box-shadow: var(--shadow-card); padding: 1.25rem; display: flex; flex-direction: column; gap: 0.875rem; }
    .pb__row { display: grid; gap: 0.75rem; }
    .pb__row--2 { grid-template-columns: 1fr; }
    @media (min-width: 768px) { .pb__row--2 { grid-template-columns: 1fr 1fr; } }
    .pb__field { display: flex; flex-direction: column; gap: 0.25rem; }
    .pb__input { height: 2.25rem; padding: 0 0.75rem; border: 1px solid var(--border-default); border-radius: var(--radius-sm); background: var(--surface-canvas); color: var(--text-primary); font-size: 0.875rem; font-family: inherit; width: 100%; box-sizing: border-box; }
    .pb__input:focus { outline: 2px solid var(--accent); outline-offset: 1px; }

    /* Steps editor */
    .pb__steps-section { display: flex; flex-direction: column; gap: 0.5rem; }
    .pb__steps-header { display: flex; align-items: center; gap: 0.5rem; }
    .pb__steps-count { background: var(--surface-sunken); border-radius: 999px; padding: 0.1em 0.5em; }
    .pb__steps-table { width: 100%; border-collapse: collapse; font-size: 0.8125rem; }
    .pb__steps-table thead th { text-align: left; font-family: var(--font-compact-narrow); font-weight: 600; font-size: 0.625rem; letter-spacing: 0.06em; text-transform: uppercase; color: var(--text-muted); padding: 0.375rem 0.5rem; background: var(--surface-sunken); }
    .pb__steps-table tbody td { padding: 0.375rem 0.5rem; border-bottom: 1px solid var(--border-subtle); }
    .pb__steps-table tbody tr:last-child > * { border-bottom: none; }
    .pb__step-num { color: var(--text-muted); width: 2rem; }
    .pb__step-title { font-weight: 500; }
    .pb__del-step { background: none; border: none; cursor: pointer; color: var(--text-muted); padding: 0.25rem; border-radius: var(--radius-sm); display: flex; align-items: center; }
    .pb__del-step:hover { color: var(--status-blocked-fg); background: var(--status-blocked-bg); }

    .pb__add-step { display: flex; gap: 0.5rem; align-items: center; flex-wrap: wrap; padding: 0.5rem; background: var(--surface-sunken); border-radius: var(--radius-sm); }
    .pb__input--step-title { flex: 2; min-width: 140px; }
    .pb__input--num { width: 5rem; flex: none; }
    .pb__input--role { width: 7rem; flex: none; }
    .pb__input--prio { width: 8rem; flex: none; height: 2.25rem; }
    .pb__input--user { width: 9rem; flex: none; height: 2.25rem; }

    .pb__actions { display: flex; gap: 0.5rem; padding-top: 0.25rem; }
    .pb__error { display: flex; align-items: center; gap: 0.375rem; color: var(--status-blocked-fg); font-size: 0.8125rem; }

    /* ── Tables ── */
    .pb__name  { color: var(--text-primary); font-weight: 500; }
    /* Flex lives on an inner div — display:flex on a <td> drops it out of
       the table layout (row heights and borders stop lining up). */
    .pb__name-in { display: flex; align-items: center; gap: 0.375rem; }
    .pb__detail-meta { margin: 0 0 0.375rem; color: var(--text-secondary); font-size: 0.8125rem; }
    .pb__loading { color: var(--text-muted); margin: 0; }
    .pb__lib-row { cursor: pointer; }
    .pb__lib-row:hover td { background: var(--surface-sunken); }
    .pb__expand-btn { background: none; border: none; cursor: pointer; color: var(--text-muted); padding: 0.125rem; border-radius: var(--radius-sm); display: inline-flex; align-items: center; }
    .pb__expand-btn:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .pb__lib-detail td { background: var(--surface-sunken); padding: 0.75rem 1.25rem; }
    .pb__empty--inline { padding: 0.75rem; flex-direction: row; }
    .pb__run-link { color: var(--accent); text-decoration: none; font-weight: 500; }
    .pb__run-link:hover { text-decoration: underline; }
    .pb__muted { color: var(--text-secondary); font-size: 0.8125rem; }
    .pb__row-actions { white-space: nowrap; display: flex; gap: 0.375rem; justify-content: flex-end; }
    .pb__empty { display: flex; flex-direction: column; align-items: center; gap: 0.5rem; padding: 2rem 1rem; color: var(--text-muted); font-size: 0.875rem; }

    /* Run status coloring */
    .pb__run--cancelled td { opacity: 0.6; }
    .pb__run-status--active  { --chip-fg: var(--status-in-progress-fg); --chip-bg: var(--status-in-progress-bg); }
    .pb__run-status--done    { --chip-fg: var(--status-done-fg);        --chip-bg: var(--status-done-bg); }
    .pb__run-status--cancelled { --chip-fg: var(--text-muted);          --chip-bg: var(--surface-sunken); }

    /* ── Modal ── */
    .pb__modal { padding: 1.5rem; display: flex; flex-direction: column; gap: 1rem; }
    .pb__modal-title { margin: 0; }
    .pb__modal-sub { margin: -0.5rem 0 0; font-size: 0.875rem; }
    .pb__modal-form { display: flex; flex-direction: column; gap: 0.875rem; }

    /* ── Mobile cards ── */
    .pb__desktop { display: none; }
    .pb__mobile { display: flex; flex-direction: column; gap: 0.625rem; }
    @media (min-width: 768px) {
      .pb__desktop { display: block; }
      .pb__mobile { display: none; }
    }
    .pb__card-head {
      display: flex; align-items: flex-start; justify-content: space-between;
      gap: 0.75rem; margin-bottom: 0.25rem;
    }
    .pb__card-head .pb__expand-btn {
      display: inline-flex; align-items: center; gap: 0.25rem;
      background: none; border: none; padding: 0; cursor: pointer; text-align: left;
      color: var(--text-primary); flex: 1; min-width: 0;
    }
    .pb__card-name {
      font-family: var(--font-display);
      font-weight: 600; font-size: 1rem; color: var(--text-primary);
      min-width: 0; overflow-wrap: anywhere;
    }
    .pb__card-count {
      background: var(--surface-sunken); border-radius: 999px;
      padding: 0.1em 0.6em; font-size: 0.75rem; color: var(--text-secondary);
    }
    .pb__card-desc {
      font-size: 0.8125rem; color: var(--text-secondary); margin-bottom: 0.375rem;
    }
    .pb__card-meta {
      display: flex; flex-wrap: wrap; gap: 0.375rem;
      font-size: 0.75rem; color: var(--text-muted); margin-bottom: 0.5rem;
    }
    .pb__card-steps {
      list-style: none; padding: 0.625rem; margin: 0 0 0.5rem;
      background: var(--surface-sunken); border-radius: var(--radius-sm);
      display: flex; flex-direction: column; gap: 0.5rem;
    }
    .pb__card-steps li { display: flex; gap: 0.5rem; align-items: flex-start; }
    .pb__step-body { flex: 1; min-width: 0; }
    .pb__step-sub { font-size: 0.75rem; color: var(--text-muted); }
    .pb__card-actions {
      display: flex; flex-wrap: wrap; gap: 0.375rem; justify-content: flex-end;
    }
    .pb__mobile .pb__run--cancelled { opacity: 0.6; }

    /* Assignments block in the instantiate modal */
    .pb__assign-section {
      display: flex; flex-direction: column; gap: 0.625rem;
      padding: 0.875rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-md);
    }
    .pb__assign-head {
      display: flex; justify-content: space-between; align-items: baseline;
    }
    .pb__assign-count { color: var(--text-muted); }
    .pb__assign-hint { color: var(--text-muted); margin-top: 0.125rem; }
    .pb__assign-roles {
      display: flex; flex-direction: column; gap: 0.5rem;
      padding-top: 0.75rem;
    }
    .pb__assign-roles-title { color: var(--text-secondary); }
    .pb__assign-role {
      display: grid;
      grid-template-columns: 1fr;
      gap: 0.25rem 0.5rem;
      align-items: center;
    }
    @media (min-width: 480px) {
      .pb__assign-role { grid-template-columns: minmax(8rem, 2fr) 3fr; }
    }
    /* Position names, not short codes — wrap rather than truncate. */
    .pb__assign-role-code {
      font-weight: 600; font-size: 0.8125rem;
      color: var(--accent);
      overflow-wrap: anywhere;
    }
  `]
})
export class PlaybooksComponent implements OnInit {
  protected readonly store   = inject(PlaybooksStore);
  protected readonly usersStore = inject(UsersStore);
  private readonly session   = inject(SessionStore);
  private readonly translate = inject(TranslateService);
  private readonly dialogs = inject(ConfirmService);
  private readonly toasts = inject(ToastService);

  protected readonly users = this.usersStore.users;
  private readonly org = inject(OrgStore);

  /** A step's owner as a reader sees it: the 1C position's name, or the
   *  legacy role code on steps that predate positions. */
  protected stepRoleLabel(s: Pick<PlaybookStep, 'ownerRole' | 'ownerUnitId'>): string {
    return s.ownerUnitId ? this.org.nameOf(s.ownerUnitId) : (s.ownerRole ?? '');
  }

  /** Unique step owners (keyed by stepRoleKey — the same key the server
   *  matches assignments on) in the playbook currently being instantiated.
   *  Drives the per-role assignment block in the modal. */
  protected readonly uniqueRoles = computed<{ key: string; label: string }[]>(() => {
    const p = this.instantiateTarget();
    if (!p) return [];
    const seen = new Map<string, string>();
    for (const s of p.steps) {
      const key = stepRoleKey(s);
      if (key && !seen.has(key)) seen.set(key, this.stepRoleLabel(s));
    }
    return Array.from(seen, ([key, label]) => ({ key, label }))
      .sort((a, b) => a.label.localeCompare(b.label));
  });

  protected readonly instantiateTarget = signal<Playbook | null>(null);
  protected readonly rescheduleTarget  = signal<PlaybookRun | null>(null);
  protected readonly expandedPlaybookId = signal<string | null>(null);
  protected readonly busy     = signal(false);
  protected readonly instErr   = signal('');
  protected readonly reschedErr = signal('');

  /** Load state per section — the store keeps only the lists, so without
   *  these a slow or failed request reads as "no playbooks yet". */
  protected readonly libLoading = signal(false);
  protected readonly libFailed = signal(false);
  protected readonly runsLoading = signal(false);
  protected readonly runsFailed = signal(false);

  /** Playbooks / runs with an archive, delete or cancel in flight. */
  private readonly pending = signal<ReadonlySet<string>>(new Set());
  protected isPending(id: string): boolean { return this.pending().has(id); }
  private setPending(id: string, on: boolean): void {
    this.pending.update((cur) => {
      const next = new Set(cur);
      if (on) next.add(id); else next.delete(id);
      return next;
    });
  }

  // Instantiate form state
  inst: {
    name: string;
    startDate: string;
    /** Email of the run-wide default responsible. Empty = no default. */
    defaultEmail: string;
    /** Role-code → email. Empty value means "use default for this role". */
    roleEmails: Record<string, string>;
  } = { name: '', startDate: '', defaultEmail: '', roleEmails: {} };

  // Reschedule form state
  resched = { startDate: '' };

  readonly activeRuns = this.store.runs;

  ngOnInit(): void {
    this.loadLibrary();
    this.loadRuns();
    // Warm the users list so the instantiate modal's selects are populated
    // the moment it opens. Silent on error — the picker just stays empty
    // and the user can still launch with no assignments.
    if (this.usersStore.users().length === 0) {
      this.usersStore.load().subscribe({ error: () => {/* no picker */} });
    }
    this.org.ensureLoaded().subscribe({ error: () => {/* names fall back to a placeholder */} });
  }

  loadLibrary(): void {
    this.libLoading.set(this.store.list().length === 0);
    this.libFailed.set(false);
    this.store.load().subscribe({
      next: () => this.libLoading.set(false),
      error: () => { this.libLoading.set(false); this.libFailed.set(this.store.list().length === 0); },
    });
  }

  loadRuns(): void {
    this.runsLoading.set(this.store.runs().length === 0);
    this.runsFailed.set(false);
    this.store.loadRuns().subscribe({
      next: () => this.runsLoading.set(false),
      error: () => { this.runsLoading.set(false); this.runsFailed.set(this.store.runs().length === 0); },
    });
  }

  // ── Helpers ──────────────────────────────────────────────────────────────

  canManage(createdBy: string): boolean {
    const me = this.session.user();
    return !!me && (this.session.isSystemAdmin() || me.email === createdBy);
  }

  /** Hard delete of a run is a system-admin cleanup tool, any status. */
  isAdmin(): boolean {
    return this.session.isSystemAdmin();
  }

  togglePlaybook(id: string): void {
    this.expandedPlaybookId.update((v) => (v === id ? null : id));
  }

  dependencyTitles(p: Playbook, s: PlaybookStep): string {
    if (!s.dependsOn?.length) return '';
    const byId = new Map(p.steps.map((x) => [x.id, x.title]));
    return s.dependsOn.map((id) => byId.get(id) ?? id).join(', ');
  }

  // ── Archive / Delete ──────────────────────────────────────────────────────

  async archivePlaybook(id: string): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('playbooks.archiveConfirm'),
      confirmLabel: this.translate.instant('common.archive'),
    });
    if (!ok || this.isPending(id)) return;
    this.setPending(id, true);
    this.store.archive(id).subscribe({
      next: () => this.setPending(id, false),
      error: (e) => {
        this.setPending(id, false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('playbooks.errors.archiveFailed'));
      },
    });
  }

  async deletePlaybook(id: string): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('playbooks.deleteConfirm'),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok || this.isPending(id)) return;
    this.setPending(id, true);
    this.store.delete(id).subscribe({
      next: () => this.setPending(id, false),
      error: (e) => {
        this.setPending(id, false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('playbooks.errors.deleteFailed'));
      },
    });
  }

  // ── Instantiate ───────────────────────────────────────────────────────────

  openInstantiate(p: Playbook): void {
    this.instantiateTarget.set(p);
    // Default to the launcher — they made the conscious "Launch" click,
    // so by default the run lands on them. If it should belong to COO or
    // anyone else, switching the dropdown is one click away.
    const me = this.session.user();
    this.inst = {
      name: '',
      startDate: '',
      defaultEmail: me?.email ?? '',
      roleEmails: {}
    };
    this.instErr.set('');
  }

  submitInstantiate(e: Event): void {
    e.preventDefault();
    const target = this.instantiateTarget();
    if (!target || !this.inst.name.trim() || !this.inst.startDate) return;
    this.busy.set(true);
    this.instErr.set('');
    // Convert local date string to ISO
    const startDate = new Date(this.inst.startDate).toISOString();

    // Build the assignments payload. Empty selections (the "use default"
    // option) are dropped so the server sees only roles with explicit
    // overrides — keeps the request body small and the resolver branchy
    // logic simple.
    const userByEmail: Record<string, Person> = {};
    for (const u of this.users()) {
      userByEmail[u.email] = { email: u.email, name: u.name };
    }
    const assignments: Record<string, Person> = {};
    for (const [role, email] of Object.entries(this.inst.roleEmails)) {
      if (!email) continue;
      const p = userByEmail[email];
      if (p) assignments[role] = p;
    }
    const defaultResponsible = this.inst.defaultEmail
      ? userByEmail[this.inst.defaultEmail]
      : undefined;

    this.store.instantiate(target.id, {
      name: this.inst.name.trim(),
      startDate,
      defaultResponsible,
      assignments: Object.keys(assignments).length > 0 ? assignments : undefined
    }).subscribe({
      next: () => { this.busy.set(false); this.instantiateTarget.set(null); },
      error: () => { this.busy.set(false); this.instErr.set(this.translate.instant('common.error')); }
    });
  }

  // ── Reschedule ────────────────────────────────────────────────────────────

  openReschedule(run: PlaybookRun): void {
    this.rescheduleTarget.set(run);
    // Pre-fill with current start date
    this.resched.startDate = run.startDate.slice(0, 10);
    this.reschedErr.set('');
  }

  submitReschedule(e: Event): void {
    e.preventDefault();
    const run = this.rescheduleTarget();
    if (!run || !this.resched.startDate) return;
    this.busy.set(true);
    this.reschedErr.set('');
    const startDate = new Date(this.resched.startDate).toISOString();
    this.store.reschedule(run.id, startDate).subscribe({
      next: () => { this.busy.set(false); this.rescheduleTarget.set(null); },
      error: () => { this.busy.set(false); this.reschedErr.set(this.translate.instant('common.error')); }
    });
  }

  // ── Cancel ────────────────────────────────────────────────────────────────

  async cancelRun(run: PlaybookRun): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('playbooks.runs.cancelConfirm', { name: run.name }),
      confirmLabel: this.translate.instant('playbooks.runs.cancelAction'),
      cancelLabel: this.translate.instant('common.back'),
      danger: true,
    });
    if (!ok || this.isPending(run.id)) return;
    this.setPending(run.id, true);
    this.store.cancelRun(run.id).subscribe({
      next: () => this.setPending(run.id, false),
      error: (e) => {
        this.setPending(run.id, false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('playbooks.errors.cancelRunFailed'));
      },
    });
  }

  // ── Delete (admin) ────────────────────────────────────────────────────────

  async deleteRun(run: PlaybookRun): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('playbooks.runs.deleteConfirm', { name: run.name, count: run.taskCount }),
      confirmLabel: this.translate.instant('playbooks.runs.deleteAction'),
      cancelLabel: this.translate.instant('common.back'),
      danger: true,
    });
    if (!ok || this.isPending(run.id)) return;
    this.setPending(run.id, true);
    this.store.deleteRun(run.id).subscribe({
      next: () => {
        this.setPending(run.id, false);
        this.toasts.success(this.translate.instant('playbooks.runs.deleted'));
      },
      error: (e) => {
        this.setPending(run.id, false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('playbooks.errors.deleteRunFailed'));
      },
    });
  }

}
