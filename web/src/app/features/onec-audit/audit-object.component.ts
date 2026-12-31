import { DatePipe, DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, computed, effect, inject, signal, untracked } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Subject, Subscription, concatMap, from, map, switchMap, takeUntil, timer } from 'rxjs';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { MarkdownComponent } from '../../../ui/primitives/markdown.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { SessionStore } from '../../state/session.store';
import { decorateRefs, nameRefs } from '../../shared/audit-refs';
import {
  AuditCard, AuditCheck, AuditReport, OneCAuditStore, REPORT_STAGES,
} from '../../state/onec-audit.store';
import { cardRefs, checkToken, duration, statusToken, tooLong, usd, verdictToken } from './audit-view';

type Tab = 'reports' | 'checks' | 'runs';

/**
 * One object of the 1C audit section (/onec-audit/:id): its stage reports with their
 * versions, the plan of checks with the owner's decisions, the acceptance of
 * the conclusions and the agent's runs. Every text is the agent's and is
 * shown as data: Markdown without HTML, references named through the store.
 */
@Component({
  selector: 'op-audit-object',
  imports: [
    DatePipe, DecimalPipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, CardComponent, ChipComponent, IconComponent, InputComponent, MarkdownComponent,
    ModalComponent, PageComponent, SegComponent, SelectComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="card()?.object?.metaName ?? ''" [back]="{ label: 'onecAudit.title' | translate, link: '/onec-audit', query: queueQuery() }">
      @if (card(); as c) {
        <ds-chip ngProjectAs="[ds-page-meta]" variant="status" [token]="statusToken(c.object.status)">{{ ('onecAudit.status.' + c.object.status) | translate }}</ds-chip>
      }
      @if (droppable()) {
        <ds-button ngProjectAs="[ds-page-actions]" size="toolbar" variant="ghost" [disabled]="locked()"
                   [ariaLabel]="'onecAudit.drop.button' | translate" [title]="'onecAudit.drop.button' | translate" (click)="openDrop()">
          <ds-icon ds-button-leading name="remove_circle_outline" [size]="18" />
          <span class="ds-label-wide">{{ 'onecAudit.drop.button' | translate }}</span>
        </ds-button>
      }

      @if (failed()) {
        <ds-card padding="lg">
          <div class="ao__state" role="alert">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ (card() ? 'onecAudit.stale' : 'onecAudit.loadFailed') | translate }}</span>
            <ds-button variant="secondary" size="sm" [disabled]="refreshing()" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        </ds-card>
      } @else if (!card()) {
        <p class="ao__state">{{ 'common.loading' | translate }}</p>
      }
      @if (card(); as c) {
        <div class="ds-record" [attr.inert]="failed() ? '' : null">
        <div class="ds-record__main">
        @if (c.object.drop; as d) {
          <ds-card padding="md" class="ao__decide">
            <div class="ao__decide-row">
              <div class="ao__decide-body">
                <strong>{{ 'onecAudit.drop.banner' | translate: { date: (d.at | date: 'd MMM y, HH:mm') } }}</strong>
                <span class="ao__pre">{{ d.reason }}</span>
              </div>
              @if (owner()) {
                <ds-button variant="secondary" size="sm" [loading]="busyKey() === 'restore'" [disabled]="locked()" (click)="restore()">
                  <ds-icon ds-button-leading name="undo" [size]="16" />{{ 'onecAudit.drop.restore' | translate }}
                </ds-button>
              }
            </div>
          </ds-card>
        } @else if (c.object.status === 'plan_review' && owner() && proposed() > 0) {
          <ds-card padding="md" class="ao__decide">
            <div class="ao__decide-row">
              <span>{{ 'onecAudit.plan.waiting' | translate: { count: proposed() } }}</span>
              <ds-button variant="secondary" size="sm" [loading]="busyKey() === 'approveAll'" [disabled]="locked()" (click)="approveAll()">
                <ds-icon ds-button-leading name="done_all" [size]="16" />{{ 'onecAudit.plan.approveAll' | translate }}
              </ds-button>
            </div>
          </ds-card>
        }
        @if (c.object.acceptance?.state === 'accepted') {
          <div class="ao__decide-body">
            <strong>{{ 'onecAudit.accept.accepted' | translate }}
              @if (c.object.acceptance?.version) { · v{{ c.object.acceptance?.version }} }
              · {{ c.object.acceptance?.at | date: 'd MMM y, HH:mm' }}
            </strong>
            @if (c.object.acceptance?.comment; as note) { <span class="ao__pre">{{ named(note) }}</span> }
          </div>
        }
        @if (c.object.acceptance?.state === 'returned' && c.object.acceptance?.comment) {
          <p class="ao__note">
            <ds-icon name="undo" [size]="16" />
            {{ 'onecAudit.accept.returnedWith' | translate }} {{ named(c.object.acceptance!.comment!) }}
          </p>
        }

        <ds-seg [options]="tabs()" [value]="tab()" (change)="tab.set($event)" iconOnly="mobile-rest" [ariaLabel]="'onecAudit.title' | translate" />

        @if (tab() !== 'reports' && c.object.status === 'conclusions_review' && owner()) {
          <ds-button size="sm" variant="secondary" (click)="pickVersion(6, latestVersion()); tab.set('reports')">{{ 'onecAudit.reviewLatest' | translate }}</ds-button>
        }
        @switch (tab()) {
          @case ('reports') {
            <div class="ao__list">
              @for (s of stages; track s) {
                @if (report(s); as r) {
                  <ds-card padding="md">
                    <div class="ao__rep-head">
                      <h2 class="ao__rep-title"><span class="ao__stage ao__stage--done ds-tabular" aria-hidden="true">{{ s }}</span>{{ ('onecAudit.stageName.' + s) | translate }}</h2>
                      @if ((versions()[s]?.length ?? 0) > 1) {
                        <ds-select class="ao__ver" [options]="versions()[s] ?? []" [ariaLabel]="'onecAudit.version' | translate"
                                   [ngModel]="'' + (pendingVersions()[s] ?? r.version)" (ngModelChange)="pickVersion(s, +$event)" />
                      }
                      <span class="ao__sub ds-tabular">{{ r.at | date: 'd MMM y, HH:mm' }}</span>
                    </div>
                    @if (pendingVersions()[s]) { <p role="status">{{ 'common.loading' | translate }}</p> }
                    <ds-markdown [source]="r.markdown ?? ''" [decorate]="decorate()" [flush]="true" />
                  </ds-card>
                  @if (s === 6 && c.object.status === 'conclusions_review' && owner() && !pendingVersions()[6]) {
                    @if (r.version !== latestVersion()) {
                      <div class="ao__decide-row" role="status">
                        {{ 'onecAudit.archive' | translate: { version: r.version } }}
                        <ds-button size="sm" variant="secondary" (click)="pickVersion(6, latestVersion())">{{ 'onecAudit.reviewLatest' | translate }}</ds-button>
                      </div>
                    } @else {
                      <ds-card padding="md" class="ao__decide">
                        <div class="ao__decide-body" [attr.inert]="busyKey() ? '' : null">
                          <strong>{{ 'onecAudit.accept.title' | translate }} · v{{ r.version }}</strong>
                          <span class="ao__sub">{{ 'onecAudit.accept.hint' | translate }}</span>
                          <ds-input [multiline]="true" [rows]="2" [label]="'onecAudit.accept.comment' | translate"
                                    [error]="tooLong(acceptComment()) ? ('onecAudit.tooLong' | translate) : undefined" [hint]="'onecAudit.agentReads' | translate"
                                    [ngModel]="acceptComment()" (ngModelChange)="acceptComment.set($event)" />
                          <div class="ao__actions">
                            <ds-button variant="secondary" size="sm" [loading]="busyKey() === 'return'" [disabled]="locked() || !acceptComment().trim() || tooLong(acceptComment())"
                                       [disabledReason]="!acceptComment().trim() ? ('onecAudit.accept.needComment' | translate) : null" (click)="accept(false)">
                              <ds-icon ds-button-leading name="undo" [size]="16" />{{ 'onecAudit.accept.return' | translate }}
                            </ds-button>
                            <ds-button variant="primary" size="sm" [loading]="busyKey() === 'accept'" [disabled]="locked() || tooLong(acceptComment())" (click)="accept(true)">
                              <ds-icon ds-button-leading name="task_alt" [size]="16" />{{ 'onecAudit.accept.accept' | translate }}
                            </ds-button>
                          </div>
                        </div>
                      </ds-card>
                    }
                  }
                } @else {
                  <p class="ao__missing"><span class="ao__stage ds-tabular" aria-hidden="true">{{ s }}</span>{{ 'onecAudit.notWritten' | translate: { name: ('onecAudit.stageName.' + s) | translate } }}</p>
                }
              }
            </div>
          }
          @case ('checks') {
            <div class="ao__list">
              @if (owner() && c.checks.length > 0) {
                <p class="ao__note"><ds-icon name="visibility" [size]="16" />{{ 'onecAudit.agentReads' | translate }}</p>
              }
              @for (ch of c.checks; track ch.id) {
                <ds-card padding="md">
                  <div class="ao__check" role="group" [attr.aria-labelledby]="'hyp-' + ch.id">
                    <div class="ao__check-head">
                      <ds-chip variant="status" [token]="checkToken(ch.status)">{{ ('onecAudit.check.' + ch.status) | translate }}</ds-chip>
                      @if (ch.verdict) {
                        <ds-chip variant="status" [token]="verdictToken(ch.verdict)">{{ ('onecAudit.verdict.' + ch.verdict) | translate }}</ds-chip>
                      }
                      @if (ch.taskId) { <a class="ao__link ds-mono" [routerLink]="['/task', ch.taskId]">{{ ch.taskId }}</a> }
                    </div>
                    <div class="ao__check-body">
                      <h2 class="ao__hyp" [id]="'hyp-' + ch.id">#{{ ch.n }} · {{ named(ch.hypothesis) }}</h2>
                      @if (ch.agentPriority) {
                        <span class="ao__sub">{{ 'onecAudit.recommendation' | translate }} · {{ ('onecAudit.priority.' + ch.agentPriority) | translate }}</span>
                      }
                      @if (ch.rationale) { <p class="ao__sub ao__pre">{{ named(ch.rationale) }}</p> }
                      @if (ch.conclusion) {
                        <div class="ao__concl">
                          <ds-markdown [source]="ch.conclusion" [decorate]="decorate()" [flush]="true" />
                        </div>
                      }
                      @if (ch.comments.length > 0) {
                        <ul class="ao__comments">
                          @for (cm of ch.comments; track cm.id) {
                            <li><span class="ao__sub ds-tabular">{{ ('onecAudit.role.' + cm.byRole) | translate }}, {{ cm.at | date: 'd MMM, HH:mm' }}</span>
                              <span class="ao__pre">{{ named(cm.text) }}</span></li>
                          }
                        </ul>
                      }
                    </div>
                    @if (owner() && ch.status !== 'done' && canDecide()) {
                      <div class="ao__check-actions">
                        <ds-select class="ao__cprio" [options]="checkPriorities()" [ariaLabel]="'onecAudit.check.priority' | translate"
                                   [disabled]="locked()"
                                   [ngModel]="shown()[ch.id] ?? ('' + prio(ch))" (ngModelChange)="decide(ch, undefined, +$event)" />
                        @if (ch.status !== 'approved') {
                          <ds-button size="sm" variant="secondary" [ariaLabel]="('onecAudit.check.approve' | translate) + ' #' + ch.n" [loading]="busyKey() === 'approved:' + ch.id" [disabled]="locked()" (click)="decide(ch, 'approved')">
                            <ds-icon ds-button-leading name="check" [size]="16" />{{ 'onecAudit.check.approve' | translate }}
                          </ds-button>
                        }
                        @if (ch.status !== 'rejected') {
                          <ds-button size="sm" variant="ghost" [ariaLabel]="('onecAudit.check.reject' | translate) + ' #' + ch.n" [loading]="busyKey() === 'rejected:' + ch.id" [disabled]="locked()" (click)="decide(ch, 'rejected')">
                            <ds-icon ds-button-leading name="close" [size]="16" />{{ 'onecAudit.check.reject' | translate }}
                          </ds-button>
                        }
                      </div>
                    }
                    @if (owner()) {
                    <div class="ao__check-comment">
                    @if (drafts()[ch.id] === undefined) {
                      <ds-button class="ao__add-comment" size="sm" variant="ghost" (click)="setDraft(ch.id, '')">
                        <ds-icon ds-button-leading name="add_comment" [size]="16" />{{ 'onecAudit.comment.add' | translate }}
                      </ds-button>
                    } @else {
                      <div class="ao__comment">
                        <ds-input size="sm" [placeholder]="'onecAudit.comment.placeholder' | translate"
                                  [ariaLabel]="'onecAudit.comment.placeholder' | translate"
                                  [error]="tooLong(drafts()[ch.id] ?? '') ? ('onecAudit.tooLong' | translate) : undefined" [ngModel]="drafts()[ch.id] ?? ''" (ngModelChange)="setDraft(ch.id, $event)" (keydown.escape)="closeDraft(ch.id)" />
                        <ds-button size="sm" variant="ghost" [disabled]="!(drafts()[ch.id] ?? '').trim() || tooLong(drafts()[ch.id] ?? '') || commenting() !== null || failed()" [loading]="commenting() === ch.id"
                                   [ariaLabel]="'onecAudit.comment.send' | translate" (click)="comment(ch)">
                          <ds-icon name="send" [size]="16" />
                        </ds-button>
                      </div>
                    }
                    </div>
                    }
                  </div>
                </ds-card>
              } @empty {
                <p class="ao__missing">{{ 'onecAudit.noChecks' | translate }}</p>
              }
            </div>
          }
          @case ('runs') {
            @if (c.runs.length === 0) {
              <p class="ao__missing">{{ 'onecAudit.noRuns' | translate }}</p>
            } @else {
              <p class="ao__sub ds-tabular">{{ 'onecAudit.runs.total' | translate: { count: c.runs.length, cost: usd(totalCost()) } }}</p>
              <ds-card class="ao__desktop" padding="none">
                <table class="ds-table">
                  <thead>
                    <tr>
                      <th>{{ 'onecAudit.runs.at' | translate }}</th>
                      <th>{{ 'onecAudit.runs.step' | translate }}</th>
                      <th>{{ 'onecAudit.runs.model' | translate }}</th>
                      <th class="ao__num">{{ 'onecAudit.runs.tokens' | translate }}</th>
                      <th class="ao__num">{{ 'onecAudit.runs.cost' | translate }}</th>
                      <th class="ao__num">{{ 'onecAudit.runs.duration' | translate }}</th>
                      <th>{{ 'onecAudit.runs.outcome' | translate }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    @for (r of c.runs; track r.id) {
                      <tr>
                        <td class="ds-tabular">{{ r.at | date: 'd MMM, HH:mm' }}</td>
                        <td>{{ stepLabel(r.step) }}</td>
                        <td class="ds-mono">{{ r.model || '—' }}</td>
                        <td class="ao__num ds-tabular">{{ r.tokensIn | number }} / {{ r.tokensOut | number }}</td>
                        <td class="ao__num ds-tabular">{{ usd(r.costUsd) }}</td>
                        <td class="ao__num ds-tabular">{{ duration(r.durationMs) }}</td>
                        <td>
                          <ds-chip variant="status" [token]="outcomeToken(r.outcome)">{{ ('onecAudit.outcome.' + r.outcome) | translate }}</ds-chip>
                          @if (r.note) { <div class="ao__sub">{{ named(r.note) }}</div> }
                        </td>
                      </tr>
                    }
                  </tbody>
                </table>
              </ds-card>
              <ul class="ao__mobile">
                @for (r of c.runs; track r.id) {
                  <li>
                    <ds-card padding="md">
                      <div class="ao__run">
                        <span class="ao__check-head">
                          <strong>{{ stepLabel(r.step) }}</strong>
                          <ds-chip variant="status" [token]="outcomeToken(r.outcome)">{{ ('onecAudit.outcome.' + r.outcome) | translate }}</ds-chip>
                        </span>
                        <span class="ao__sub ds-tabular">{{ r.at | date: 'd MMM, HH:mm' }} · {{ usd(r.costUsd) }} · {{ duration(r.durationMs) }}</span>
                        <span class="ao__sub ds-tabular">@if (r.model) { {{ r.model }} · }{{ 'onecAudit.runs.tokens' | translate }} {{ r.tokensIn | number }} / {{ r.tokensOut | number }}</span>
                        @if (r.note) { <span class="ao__sub">{{ named(r.note) }}</span> }
                      </div>
                    </ds-card>
                  </li>
                }
              </ul>
            }
          }
        }
        </div>

        <aside class="ds-record__side">
          <ds-card padding="md">
            <dl class="ds-props">
              <dt>{{ 'onecAudit.col.type' | translate }}</dt>
              <dd>{{ c.object.metaType }}</dd>
              <dt>{{ 'onecAudit.col.origin' | translate }}</dt>
              <dd>{{ ('onecAudit.origin.' + c.object.origin.kind) | translate }}@if (c.object.origin.reason) {: {{ named(c.object.origin.reason) }}}</dd>
              <dt>{{ 'onecAudit.queuePriority' | translate }}</dt>
              <dd>
                <ds-select class="ao__prio" [options]="objectPriorities" [disabled]="!owner() || locked()" [help]="'fieldHelp.onecAudit.priority' | translate"
                           [ariaLabel]="'onecAudit.queuePriority' | translate"
                           [ngModel]="shown()['object'] ?? ('' + c.object.priority)" (ngModelChange)="setPriority(+$event)" />
              </dd>
              <dt>{{ 'onecAudit.tasks' | translate }}</dt>
              <dd class="ao__tasks" [class.ao__tasks--editing]="editingTasks()">
                @if (editingTasks()) {
                  <div class="ao__task-editor" (keydown.escape)="cancelTasks()">
                    @for (id of tasksDraft(); track id) {
                      <ds-button size="sm" variant="ghost" [disabled]="locked()" (click)="removeTask(id)"
                                 [ariaLabel]="('onecAudit.unlink' | translate) + ' ' + id">
                        {{ id.length === 37 ? id.slice(0, 9) : id }} <ds-icon name="close" [size]="14" />
                      </ds-button>
                    }
                    <ds-select [remote]="true" [autoReset]="true" [options]="taskOptions()" [disabled]="locked()"
                               [placeholder]="'onecAudit.taskSearch' | translate" [ariaLabel]="'onecAudit.taskSearch' | translate"
                               [emptyText]="taskMessage() ? (taskMessage() | translate) : ''"
                               (queryChange)="searchTasks($event)" (valueChange)="addTask($event)" />
                    <div class="ao__actions">
                      <ds-button size="sm" variant="ghost" [disabled]="locked()" (click)="cancelTasks()">{{ 'common.cancel' | translate }}</ds-button>
                      <ds-button size="sm" variant="primary" [disabled]="locked()" [loading]="busyKey() === 'tasks'" (click)="saveTasks()">{{ 'common.save' | translate }}</ds-button>
                    </div>
                  </div>
                } @else {
                  @for (t of c.object.taskIds; track t) {
                    <a class="ao__link ds-mono" [routerLink]="['/task', t]">{{ t }}</a>
                  } @empty { <span class="ao__sub">{{ 'onecAudit.noTasks' | translate }}</span> }
                  @if (owner()) {
                    <ds-button size="sm" variant="ghost" [disabled]="locked()" [ariaLabel]="'onecAudit.editTasks' | translate" (click)="startTasks()">
                      <ds-icon name="edit" [size]="16" />
                    </ds-button>
                  }
                }
              </dd>
            </dl>
          </ds-card>
        </aside>
        </div>
      }
    </ds-page>

    <ds-modal [open]="dropping()" (closed)="closeDrop()" [ariaLabel]="'onecAudit.drop.title' | translate">
      <div class="ds-modal__header"><h2 class="ds-h3">{{ 'onecAudit.drop.title' | translate }}</h2></div>
      <div class="ds-modal__body ao__decide-body" [attr.inert]="busyKey() === 'drop' ? '' : null">
        <span class="ao__sub">{{ 'onecAudit.drop.reasonHint' | translate }}</span>
        <ds-input [label]="'onecAudit.drop.reason' | translate" [help]="'fieldHelp.onecAudit.dropReason' | translate"
                  [multiline]="true" [rows]="3" [error]="tooLong(dropReason()) ? ('onecAudit.tooLong' | translate) : undefined" [ngModel]="dropReason()" (ngModelChange)="dropReason.set($event)" />
      </div>
      <div class="ds-modal__footer">
        <ds-button variant="ghost" [disabled]="busyKey() === 'drop'" (click)="closeDrop()">{{ 'common.cancel' | translate }}</ds-button>
        <ds-button variant="danger" [loading]="busyKey() === 'drop'" [disabled]="locked() || !dropReason().trim() || tooLong(dropReason())" (click)="drop()">
          {{ 'onecAudit.drop.submit' | translate }}
        </ds-button>
      </div>
    </ds-modal>
  `,
  styles: [`
    @media (max-width: 767.98px) {
      ds-seg { --seg-columns: auto auto auto; }
    }
    .ds-record__main { container-type: inline-size; min-width: 0; }
    .ao__task-editor { width: 100%; min-width: 0; }
    .ao__tasks--editing { grid-column: 1 / -1; }
    .ao__task-editor .ao__actions { justify-content: flex-start; }
    .ao__task-editor ds-select { display: block; margin-block: .5rem; }
    .ao__desktop { overflow-x: auto; }
    .ao__desktop td { overflow-wrap: anywhere; }
    .ao__link:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    /* A report is read, not scanned: its lines keep a readable length. */
    .ao__list ds-markdown { display: block; max-width: 56rem; }
    .ao__sub { font-size: 0.8125rem; color: var(--text-secondary); }
    .ao__pre { white-space: pre-wrap; overflow-wrap: anywhere; }
    .ao__state { display: flex; flex-direction: column; align-items: center; gap: 0.75rem; margin: 0; padding: 1.5rem 0; color: var(--text-secondary); }
    .ao__decide-body { display: flex; flex-direction: column; gap: 0.5rem; }
    .ao__decide-row { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 0.5rem; }
    .ao__actions { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 0.5rem; }
    .ao__note { font-size: 0.8125rem; display: flex; align-items: flex-start; gap: 0.375rem; margin: 0; color: var(--text-secondary); white-space: pre-wrap; }
    .ao__tasks { display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem; min-height: 2rem; }
    .ao__prio { display: block; width: 6rem; }
    .ao__link { color: var(--accent); text-decoration: none; }
    .ao__link:hover { text-decoration: underline; }
    .ao__list { display: flex; flex-direction: column; gap: 0.75rem; }
    .ao__missing { display: flex; align-items: center; gap: 0.625rem; font-size: 0.875rem; margin: 0; padding-inline: 0.25rem; color: var(--text-muted); }
    .ao__stage {
      display: inline-grid; place-items: center; flex: none; width: 1.75rem; height: 1.75rem; border-radius: var(--radius-sm);
      font-family: var(--font-compact-narrow); font-size: 0.9375rem; font-weight: 600;
      background: var(--surface-sunken); color: var(--text-muted);
    }
    .ao__stage--done { background: var(--status-done-bg); color: var(--status-done-fg); }
    .ao__rep-head { display: flex; align-items: center; flex-wrap: wrap; gap: 0.5rem 0.75rem; margin-bottom: 0.75rem; }
    .ao__rep-title { display: flex; align-items: center; gap: 0.625rem; margin: 0; flex: 1 1 auto; font-family: var(--font-display); font-size: 1.125rem; font-weight: 600; line-height: 1.3; color: var(--text-primary); }
    .ao__ver { width: 7rem; }
    .ao__check { display: grid; grid-template-areas: "head" "body" "actions" "comment"; gap: 0.75rem; }
    .ao__check-comment { grid-area: comment; }
    .ao__check > .ao__check-head { grid-area: head; }
    .ao__check-body { grid-area: body; display: flex; flex-direction: column; gap: 0.5rem; min-width: 0; }
    .ao__check-actions { grid-area: actions; display: flex; align-items: center; flex-wrap: wrap; gap: 0.5rem; }
    @container (min-width: 48rem) {
      .ao__check { grid-template-columns: 1fr auto; grid-template-areas: "head actions" "body body" "comment comment"; align-items: center; }
    }
    .ao__check-head { display: flex; align-items: center; flex-wrap: wrap; gap: 0.5rem; }
    .ao__cprio { width: 8.5rem; }
    .ao__hyp { font-size: 1rem; margin: 0; font-weight: 500; overflow-wrap: anywhere; }
    .ao__concl { padding: 0.75rem; border-radius: var(--radius-md); background: var(--surface-sunken); }
    .ao__comments { display: flex; flex-direction: column; gap: 0.375rem; list-style: none; margin: 0; padding: 0; font-size: 0.875rem; }
    .ao__comments li { display: flex; flex-direction: column; gap: 0.125rem; }
    .ao__add-comment { align-self: flex-start; margin-inline-start: -0.5rem; }
    .ao__comment { display: flex; align-items: flex-start; gap: 0.375rem; }
    .ao__comment ds-input { flex: 1 1 auto; min-width: 0; }
    .ao__num { text-align: right; white-space: nowrap; }
    .ao__run { display: flex; flex-direction: column; gap: 0.25rem; overflow-wrap: anywhere; }
    .ao__desktop { display: none; }
    .ao__mobile { display: flex; flex-direction: column; gap: 0.5rem; list-style: none; margin: 0; padding: 0; }
    @container (min-width: 48rem) {
      .ao__desktop { display: block; }
      .ao__mobile { display: none; }
    }
  `],
})
export class AuditObjectComponent {
  private readonly store = inject(OneCAuditStore);
  private readonly session = inject(SessionStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);

  private readonly leaving = new Subject<void>();
  protected readonly queueQuery = toSignal(inject(ActivatedRoute).queryParams);
  protected readonly tooLong = tooLong;
  protected readonly refreshing = signal(false);
  protected readonly locked = computed(() => this.busyKey() !== null || this.failed() || this.refreshing());
  protected readonly latestVersion = computed(() => this.card()?.reports.find(r => r.stage === 6)?.version ?? 0);
  protected readonly pendingVersions = signal<Record<number, number | undefined>>({});
  private readonly versionRequests = new Map<number, Subscription>();
  private taskRequest?: Subscription;
  protected readonly taskOptions = signal<DsSelectOption[]>([]);
  protected readonly taskMessage = signal('');
  private readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), { initialValue: '' });
  private readonly lang = toSignal(this.translate.onLangChange.pipe(map((e) => e.lang)),
    { initialValue: this.translate.currentLang });

  /** The latest stage first: on acceptance the owner reads the conclusions. */
  protected readonly stages = [...REPORT_STAGES].reverse();
  protected readonly statusToken = statusToken;
  protected readonly checkToken = checkToken;
  protected readonly verdictToken = verdictToken;
  protected readonly usd = usd;
  protected readonly duration = duration;

  protected readonly card = signal<AuditCard | null>(null);
  protected readonly failed = signal(false);
  protected readonly busyKey = signal<string | null>(null);
  protected readonly commenting = signal<string | null>(null);
  protected readonly tab = signal<Tab>('reports');
  protected readonly acceptComment = signal('');
  protected readonly drafts = signal<Record<string, string | undefined>>({});
  protected readonly dropping = signal(false);
  protected readonly dropReason = signal('');
  protected readonly editingTasks = signal(false);
  private originalTasks: string[] = [];
  protected readonly tasksDraft = signal<string[]>([]);
  /** A priority select's value while its write is in flight or after it failed
   *  (keyed by check id, 'object' for the object's): the select shows what is
   *  stored, not what was picked and refused. */
  protected readonly shown = signal<Record<string, string | undefined>>({});
  /** An older version picked for a stage, over the latest. */
  private readonly picked = signal<Record<number, AuditReport>>({});
  private tabChosen = false;
  private loadSeq = 0;

  /** Decisions are the owner's: an agent's account does not take them. */
  protected readonly owner = computed(() => this.session.systemRole() !== 'agent');
  protected readonly droppable = computed(() => {
    const s = this.card()?.object.status;
    return this.owner() && !!s && s !== 'dropped' && s !== 'accepted';
  });
  protected readonly canDecide = computed(() => {
    const s = this.card()?.object.status;
    return s === 'plan_review' || s === 'checking';
  });
  protected readonly proposed = computed(() => this.card()?.checks.filter((c) => c.status === 'proposed').length ?? 0);
  protected readonly totalCost = computed(() => (this.card()?.runs ?? []).reduce((s, r) => s + r.costUsd, 0));

  protected readonly decorate = computed(() => {
    const names = this.store.names();
    return (html: string) => decorateRefs(html, names);
  });

  protected readonly tabs = computed<DsSegOption<Tab>[]>(() => {
    this.lang();
    const c = this.card();
    const t = (k: string, p?: object) => this.translate.instant(k, p);
    return [
      { value: 'reports', label: t('onecAudit.tab.reports'), icon: 'description' },
      { value: 'checks', label: t('onecAudit.tab.checks', { count: c?.checks.length ?? 0 }), icon: 'checklist' },
      { value: 'runs', label: t('onecAudit.tab.runs'), icon: 'history' },
    ];
  });

  /** Each stage's versions as select options, newest first. */
  protected readonly versions = computed<Record<number, DsSelectOption[] | undefined>>(() => {
    const out: Record<number, DsSelectOption[] | undefined> = {};
    for (const v of this.card()?.versions ?? []) {
      (out[v.stage] ??= []).unshift({ value: String(v.version), label: 'v' + v.version });
    }
    return out;
  });

  protected readonly objectPriorities: DsSelectOption[] =
    Array.from({ length: 99 }, (_, i) => ({ value: String(i + 1), label: String(i + 1) }));
  protected readonly checkPriorities = computed<DsSelectOption[]>(() => {
    this.lang();
    return [1, 2, 3].map((n) => ({ value: String(n), label: this.translate.instant('onecAudit.priority.' + n) }));
  });

  constructor() {
    effect(() => {
      const id = this.id();
      untracked(() => {
        this.reset();
        if (id) this.load();
      });
    });
    effect(() => {
      const ch = this.store.changed();
      const c = untracked(() => this.card());
      if (ch && c && ch.id === c.object.id) untracked(() => this.load());
    });
  }

  /** Another object opened in the same component: nothing of the last one stays. */
  private reset(): void {
    this.leaving.next();
    this.pendingVersions.set({});
    this.versionRequests.clear();
    this.refreshing.set(false);
    this.loadSeq++;
    this.card.set(null);
    this.failed.set(false);
    this.busyKey.set(null);
    this.commenting.set(null);
    this.tab.set('reports');
    this.acceptComment.set('');
    this.drafts.set({});
    this.editingTasks.set(false);
    this.tasksDraft.set([]);
    this.dropping.set(false);
    this.dropReason.set('');
    this.shown.set({});
    this.picked.set({});
    this.tabChosen = false;
  }

  /** Reads the card; an answer overtaken by a later read is dropped. */
  load(): void {
    const n = ++this.loadSeq;
    this.refreshing.set(true);
    this.store.card(this.id()).pipe(takeUntil(this.leaving), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (c) => {
        if (n !== this.loadSeq) return;
        const previous = this.report(6);
        const latest = c.reports.find(r => r.stage === 6);
        if (previous && latest && previous.version !== latest.version) {
          this.picked.update(p => ({ ...p, 6: previous }));
        }
        this.failed.set(false);
        this.refreshing.set(false);
        this.card.set(c);
        this.shown.set({});
        if (!this.tabChosen) {
          this.tabChosen = true;
          if (c.object.status === 'plan_review' || c.object.status === 'checking') this.tab.set('checks');
        }
        this.store.resolve(cardRefs(c));
      },
      error: () => {
        if (n !== this.loadSeq) return;
        this.refreshing.set(false);
        this.failed.set(true);
      },
    });
  }

  protected named(text: string): string {
    return nameRefs(text, this.store.names());
  }

  protected report(stage: number): AuditReport | undefined {
    return this.picked()[stage] ?? this.card()?.reports.find((r) => r.stage === stage);
  }

  protected pickVersion(stage: number, version: number): void {
    this.versionRequests.get(stage)?.unsubscribe();
    this.pendingVersions.update(v => ({ ...v, [stage]: undefined }));
    const latest = this.card()?.reports.find((r) => r.stage === stage);
    if (latest?.version === version) {
      this.picked.update((p) => { const n = { ...p }; delete n[stage]; return n; });
      return;
    }
    const id = this.id();
    this.pendingVersions.update(v => ({ ...v, [stage]: version }));
    const finish = () => this.pendingVersions.update(v => ({ ...v, [stage]: undefined }));
    this.versionRequests.set(stage, this.store.stageVersions(id, stage).pipe(takeUntil(this.leaving), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (all) => {
        finish();
        const r = all.find((v) => v.version === version);
        const c = this.card();
        if (!r || !c || this.id() !== id) {
          this.toast.danger(this.translate.instant('onecAudit.loadFailed'));
          return;
        }
        this.picked.update((p) => ({ ...p, [stage]: r }));
        this.store.resolve(cardRefs({ object: c.object, reports: [r], versions: [], checks: [], runs: [] }));
      },
      error: () => {
        finish();
        this.toast.danger(this.translate.instant('onecAudit.loadFailed'));
      },
    }));
  }

  protected stepLabel(step: string): string {
    const stage = /^stage(\d)$/.exec(step);
    const key = stage ? 'onecAudit.stage.' + stage[1] : 'onecAudit.step.' + step;
    const t = this.translate.instant(key);
    return t === key ? step : t;
  }

  protected outcomeToken(o: string): string {
    return o === 'ok' ? 'done' : o === 'limit' ? 'review' : 'blocked';
  }

  protected prio(ch: AuditCheck): number {
    return ch.ownerPriority || 2;
  }

  protected setDraft(id: string, text: string): void {
    this.drafts.update((d) => ({ ...d, [id]: text }));
  }

  /** Esc on an empty composer folds it back into its button. */
  protected closeDraft(id: string): void {
    if ((this.drafts()[id] ?? '').trim()) return;
    this.drafts.update((d) => ({ ...d, [id]: undefined }));
  }

  protected decide(ch: AuditCheck, status?: 'approved' | 'rejected', priority?: number): void {
    if (this.locked()) return;
    if (!status && (priority === undefined || priority === this.prio(ch))) return;
    if (priority !== undefined) this.show(ch.id, String(priority));
    this.busyKey.set((status ?? 'priority') + ':' + ch.id);
    this.store.decide(ch.id, { status, priority }).pipe(takeUntil(this.leaving), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { this.busyKey.set(null); this.load(); },
      error: (err) => {
        if (priority !== undefined) this.show(ch.id, String(this.prio(ch)));
        this.refused(err);
      },
    });
  }

  /** Approves every proposed check one by one, then reads the card once. */
  protected approveAll(): void {
    const ids = (this.card()?.checks ?? []).filter((c) => c.status === 'proposed').map((c) => c.id);
    if (ids.length === 0 || this.locked()) return;
    this.busyKey.set('approveAll');
    let done = 0;
    from(ids).pipe(
      concatMap((id) => this.store.decide(id, { status: 'approved' })),
      takeUntil(this.leaving),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe({
      next: () => {
        if (++done === ids.length) { this.busyKey.set(null); this.load(); }
      },
      error: () => {
        this.busyKey.set(null);
        this.toast.danger(this.translate.instant('onecAudit.plan.approvedPart', { done, total: ids.length }));
        this.load();
      },
    });
  }

  protected comment(ch: AuditCheck): void {
    const draft = this.drafts()[ch.id] ?? '';
    const text = draft.trim();
    if (!text || tooLong(text) || this.failed() || this.commenting() !== null) return;
    this.commenting.set(ch.id);
    this.store.comment(ch.id, text).pipe(takeUntil(this.leaving), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.commenting.set(null);
        if (this.drafts()[ch.id] === draft) this.drafts.update(d => ({ ...d, [ch.id]: undefined }));
        this.load();
      },
      error: err => {
        this.commenting.set(null);
        this.showFailure(err);
      },
    });
  }

  protected accept(ok: boolean): void {
    const version = this.latestVersion();
    const comment = this.acceptComment().trim();
    if (this.locked() || !this.owner() || this.card()?.object.status !== 'conclusions_review' ||
        !version || this.report(6)?.version !== version || this.pendingVersions()[6] ||
        tooLong(comment) || (!ok && !comment)) return;
    this.busyKey.set(ok ? 'accept' : 'return');
    this.store.accept(this.id(), ok, comment, version).pipe(takeUntil(this.leaving), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.busyKey.set(null);
        this.acceptComment.set('');
        this.toast.success(this.translate.instant(ok ? 'onecAudit.accept.accepted' : 'onecAudit.accept.returned'));
        this.load();
      },
      error: err => this.refused(err),
    });
  }

  protected setPriority(p: number): void {
    const c = this.card();
    if (!c || p === c.object.priority || this.locked()) return;
    this.show('object', String(p));
    this.busyKey.set('priority');
    this.store.patch(c.object.id, { priority: p }).pipe(takeUntil(this.leaving), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { this.busyKey.set(null); this.load(); },
      error: err => { this.show('object', String(c.object.priority)); this.refused(err); },
    });
  }

  protected openDrop(): void {
    this.dropReason.set('');
    this.dropping.set(true);
  }

  protected closeDrop(): void {
    if (this.busyKey() !== 'drop') this.dropping.set(false);
  }

  protected drop(): void {
    const reason = this.dropReason().trim();
    if (!reason || tooLong(reason) || this.locked()) return;
    this.busyKey.set('drop');
    this.store.drop(this.id(), reason).pipe(takeUntil(this.leaving), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.busyKey.set(null);
        this.dropping.set(false);
        this.toast.success(this.translate.instant('onecAudit.drop.done'));
        this.load();
      },
      error: err => this.refused(err),
    });
  }

  protected restore(): void {
    if (this.locked()) return;
    this.busyKey.set('restore');
    this.store.restore(this.id()).pipe(takeUntil(this.leaving), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (o) => {
        this.busyKey.set(null);
        const status = this.translate.instant('onecAudit.status.' + o.status);
        this.toast.success(this.translate.instant('onecAudit.drop.restored', { status }));
        this.load();
      },
      error: err => this.refused(err),
    });
  }

  protected startTasks(): void {
    this.originalTasks = this.card()?.object.taskIds ?? [];
    this.tasksDraft.set(this.originalTasks);
    this.editingTasks.set(true);
    this.searchTasks('');
  }

  protected cancelTasks(): void {
    if (this.busyKey() === 'tasks') return;
    this.taskRequest?.unsubscribe();
    this.editingTasks.set(false);
    this.tasksDraft.set([]);
  }

  protected searchTasks(query: string): void {
    this.taskRequest?.unsubscribe();
    this.taskOptions.set([]);
    this.taskMessage.set('common.loading');
    this.taskRequest = timer(180).pipe(
      switchMap(() => this.store.findTasks(query.trim())),
      takeUntil(this.leaving),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe({
      next: tasks => {
        this.taskOptions.set((tasks ?? []).map(t => ({ value: t.id, label: t.title, hint: t.id })));
        this.taskMessage.set('onecAudit.noTaskMatch');
      },
      error: () => this.taskMessage.set('onecAudit.taskError'),
    });
  }

  protected addTask(id: string): void {
    if (this.locked() || !this.taskOptions().some(t => t.value === id)) return;
    this.tasksDraft.update(ids => ids.includes(id) ? ids : [...ids, id]);
  }

  protected removeTask(id: string): void {
    if (!this.locked()) this.tasksDraft.update(ids => ids.filter(t => t !== id));
  }

  protected saveTasks(): void {
    const c = this.card();
    if (!c || this.locked() || !this.editingTasks()) return;
    this.busyKey.set('tasks');
    const kept = c.object.taskIds.filter(id => !this.originalTasks.includes(id) || this.tasksDraft().includes(id));
    const added = this.tasksDraft().filter(id => !this.originalTasks.includes(id));
    const taskIds = [...new Set([...kept, ...added])];
    this.store.patch(c.object.id, { taskIds }).pipe(takeUntil(this.leaving), takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { this.busyKey.set(null); this.cancelTasks(); this.load(); },
      error: err => this.refused(err),
    });
  }

  private show(key: string, value: string): void {
    this.shown.update((m) => ({ ...m, [key]: value }));
  }

  private refused(err: { status?: number }): void {
    this.busyKey.set(null);
    this.showFailure(err);
  }

  private showFailure(err: { status?: number }): void {
    const key = err.status === 409 ? 'conflict' : err.status === 0 ? 'network' : 'saveFailed';
    this.toast.danger(this.translate.instant('onecAudit.' + key));
    if (err.status === 409) this.load();
  }
}
