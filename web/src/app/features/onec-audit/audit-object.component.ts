import { DatePipe, DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, computed, effect, inject, signal, untracked } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { concatMap, from, map } from 'rxjs';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { MarkdownComponent } from '../../../ui/primitives/markdown.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { SessionStore } from '../../state/session.store';
import { decorateRefs, nameRefs } from '../../shared/audit-refs';
import {
  AuditCard, AuditCheck, AuditReport, OneCAuditStore, REPORT_STAGES,
} from '../../state/onec-audit.store';
import { cardRefs, checkToken, duration, statusToken, usd, verdictToken } from './audit-view';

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
    ModalComponent, SegComponent, SelectComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ao">
      <a class="ao__back" routerLink="/onec-audit">
        <ds-icon name="arrow_back" [size]="16" />{{ 'onecAudit.title' | translate }}
      </a>

      @if (failed()) {
        <ds-card padding="lg">
          <div class="ao__state">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'onecAudit.loadFailed' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </div>
        </ds-card>
      } @else if (!card()) {
        <p class="ao__state">{{ 'common.loading' | translate }}</p>
      }
      @if (card(); as c) {
        <header class="ao__head">
          <div class="ao__titles">
            <h1 class="ds-h1 ao__title">{{ c.object.metaName }}</h1>
            <span class="ao__sub">
              {{ c.object.metaType }}, {{ ('onecAudit.origin.' + c.object.origin.kind) | translate }}@if (c.object.origin.reason) {: {{ named(c.object.origin.reason) }}}
            </span>
            <div class="ao__tasks">
              <span class="ao__sub">{{ 'onecAudit.tasks' | translate }}</span>
              @if (editingTasks()) {
                <ds-input size="sm" [placeholder]="'onecAudit.tasksPlaceholder' | translate" [ariaLabel]="'onecAudit.tasks' | translate"
                          [ngModel]="tasksDraft()" (ngModelChange)="tasksDraft.set($event)" />
                <ds-button size="sm" variant="primary" (click)="saveTasks()">{{ 'common.save' | translate }}</ds-button>
              } @else {
                @for (t of c.object.taskIds; track t) {
                  <a class="ao__link ds-mono" [routerLink]="['/task', t]">{{ t }}</a>
                } @empty { <span class="ao__sub">{{ 'onecAudit.noTasks' | translate }}</span> }
                @if (owner()) {
                  <ds-button size="sm" variant="ghost" [ariaLabel]="'onecAudit.editTasks' | translate" (click)="startTasks()">
                    <ds-icon name="edit" [size]="16" />
                  </ds-button>
                }
              }
            </div>
          </div>
          <div class="ao__side">
            <ds-chip variant="status" [token]="statusToken(c.object.status)">{{ ('onecAudit.status.' + c.object.status) | translate }}</ds-chip>
            <label class="ao__prio-row">
              <span class="ao__sub">{{ 'onecAudit.queuePriority' | translate }}</span>
              <ds-select class="ao__prio" [options]="objectPriorities" [disabled]="!owner() || busyKey() !== null" [help]="'fieldHelp.onecAudit.priority' | translate"
                         [ariaLabel]="'onecAudit.queuePriority' | translate"
                         [ngModel]="shown()['object'] ?? ('' + c.object.priority)" (ngModelChange)="setPriority(+$event)" />
            </label>
            @if (owner() && c.object.status !== 'dropped' && c.object.status !== 'accepted') {
              <ds-button size="sm" variant="ghost" [disabled]="busyKey() !== null" (click)="openDrop()">
                <ds-icon name="remove_circle_outline" [size]="16" />{{ 'onecAudit.drop.button' | translate }}
              </ds-button>
            }
          </div>
        </header>

        @if (c.object.drop; as d) {
          <ds-card padding="md" class="ao__decide">
            <div class="ao__decide-row">
              <div class="ao__decide-body">
                <strong>{{ 'onecAudit.drop.banner' | translate: { date: (d.at | date: 'd MMM y, HH:mm') } }}</strong>
                <span class="ao__pre">{{ d.reason }}</span>
              </div>
              @if (owner()) {
                <ds-button variant="secondary" size="sm" [loading]="busyKey() === 'object'" (click)="restore()">
                  <ds-icon name="undo" [size]="16" />{{ 'onecAudit.drop.restore' | translate }}
                </ds-button>
              }
            </div>
          </ds-card>
        } @else if (c.object.status === 'conclusions_review' && owner()) {
          <ds-card padding="md" class="ao__decide">
            <div class="ao__decide-body">
              <strong>{{ 'onecAudit.accept.title' | translate }}</strong>
              <span class="ao__sub">{{ 'onecAudit.accept.hint' | translate }}</span>
              <ds-input [multiline]="true" [rows]="2" [label]="'onecAudit.accept.comment' | translate"
                        [hint]="'onecAudit.agentReads' | translate"
                        [ngModel]="acceptComment()" (ngModelChange)="acceptComment.set($event)" />
              <div class="ao__actions">
                <ds-button variant="secondary" size="sm" [loading]="busyKey() === 'object'" [disabled]="!acceptComment().trim()"
                           [disabledReason]="'onecAudit.accept.needComment' | translate" (click)="accept(false)">
                  <ds-icon name="undo" [size]="16" />{{ 'onecAudit.accept.return' | translate }}
                </ds-button>
                <ds-button variant="primary" size="sm" [loading]="busyKey() === 'object'" (click)="accept(true)">
                  <ds-icon name="task_alt" [size]="16" />{{ 'onecAudit.accept.accept' | translate }}
                </ds-button>
              </div>
            </div>
          </ds-card>
        } @else if (c.object.status === 'plan_review' && owner() && proposed() > 0) {
          <ds-card padding="md" class="ao__decide">
            <div class="ao__decide-row">
              <span>{{ 'onecAudit.plan.waiting' | translate: { count: proposed() } }}</span>
              <ds-button variant="secondary" size="sm" [loading]="busyKey() === 'object'" (click)="approveAll()">
                <ds-icon name="done_all" [size]="16" />{{ 'onecAudit.plan.approveAll' | translate }}
              </ds-button>
            </div>
          </ds-card>
        }
        @if (c.object.acceptance?.state === 'returned' && c.object.acceptance?.comment) {
          <p class="ao__note">
            <ds-icon name="undo" [size]="16" />
            {{ 'onecAudit.accept.returnedWith' | translate }} {{ named(c.object.acceptance!.comment!) }}
          </p>
        }

        <ds-seg [options]="tabs()" [value]="tab()" (change)="tab.set($event)" iconOnly="mobile" />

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
                                   [ngModel]="'' + r.version" (ngModelChange)="pickVersion(s, +$event)" />
                      }
                      <span class="ao__sub ds-tabular">{{ r.at | date: 'd MMM y, HH:mm' }}</span>
                    </div>
                    <ds-markdown [source]="r.markdown ?? ''" [decorate]="decorate()" [flush]="true" />
                  </ds-card>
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
                  <div class="ao__check">
                    <div class="ao__check-head">
                      <span class="ao__n ds-tabular">#{{ ch.n }}</span>
                      <ds-chip variant="status" [token]="checkToken(ch.status)">{{ ('onecAudit.check.' + ch.status) | translate }}</ds-chip>
                      @if (ch.verdict) {
                        <ds-chip variant="status" [token]="verdictToken(ch.verdict)">{{ ('onecAudit.verdict.' + ch.verdict) | translate }}</ds-chip>
                      }
                      @if (ch.taskId) { <a class="ao__link ds-mono" [routerLink]="['/task', ch.taskId]">{{ ch.taskId }}</a> }
                    </div>
                    @if (owner() && ch.status !== 'done' && canDecide()) {
                      <div class="ao__check-actions">
                        <ds-select class="ao__cprio" [options]="checkPriorities()" [ariaLabel]="'onecAudit.check.priority' | translate"
                                   [disabled]="busyKey() !== null"
                                   [ngModel]="shown()[ch.id] ?? ('' + prio(ch))" (ngModelChange)="decide(ch, undefined, +$event)" />
                        @if (ch.status !== 'approved') {
                          <ds-button size="sm" variant="secondary" [loading]="busyKey() === ch.id" [disabled]="busyKey() !== null" (click)="decide(ch, 'approved')">
                            <ds-icon name="check" [size]="16" />{{ 'onecAudit.check.approve' | translate }}
                          </ds-button>
                        }
                        @if (ch.status !== 'rejected') {
                          <ds-button size="sm" variant="ghost" [loading]="busyKey() === ch.id" [disabled]="busyKey() !== null" (click)="decide(ch, 'rejected')">
                            <ds-icon name="close" [size]="16" />{{ 'onecAudit.check.reject' | translate }}
                          </ds-button>
                        }
                      </div>
                    }
                    <div class="ao__check-body">
                    <p class="ao__hyp">{{ named(ch.hypothesis) }}</p>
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
                    @if (owner()) {
                    <div class="ao__check-comment">
                    @if (drafts()[ch.id] === undefined) {
                      <ds-button class="ao__add-comment" size="sm" variant="ghost" (click)="setDraft(ch.id, '')">
                        <ds-icon name="add_comment" [size]="16" />{{ 'onecAudit.comment.add' | translate }}
                      </ds-button>
                    } @else {
                      <div class="ao__comment">
                        <ds-input size="sm" [placeholder]="'onecAudit.comment.placeholder' | translate"
                                  [ariaLabel]="'onecAudit.comment.placeholder' | translate"
                                  [ngModel]="drafts()[ch.id] ?? ''" (ngModelChange)="setDraft(ch.id, $event)" (keydown.escape)="closeDraft(ch.id)" />
                        <ds-button size="sm" variant="ghost" [disabled]="!(drafts()[ch.id] ?? '').trim() || commenting() === ch.id"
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
                        <span class="ao__sub ds-tabular">{{ r.at | date: 'd MMM, HH:mm' }}; {{ usd(r.costUsd) }}, {{ duration(r.durationMs) }}</span>
                        @if (r.note) { <span class="ao__sub">{{ named(r.note) }}</span> }
                      </div>
                    </ds-card>
                  </li>
                }
              </ul>
            }
          }
        }
      }
    </div>

    <ds-modal [open]="dropping()" (closed)="dropping.set(false)" [ariaLabel]="'onecAudit.drop.title' | translate">
      <div class="ds-modal__header"><h2 class="ds-h3">{{ 'onecAudit.drop.title' | translate }}</h2></div>
      <div class="ds-modal__body ao__decide-body">
        <span class="ao__sub">{{ 'onecAudit.drop.reasonHint' | translate }}</span>
        <ds-input [label]="'onecAudit.drop.reason' | translate" [help]="'fieldHelp.onecAudit.dropReason' | translate"
                  [multiline]="true" [rows]="3" [ngModel]="dropReason()" (ngModelChange)="dropReason.set($event)" />
      </div>
      <div class="ds-modal__footer">
        <ds-button variant="ghost" (click)="dropping.set(false)">{{ 'common.cancel' | translate }}</ds-button>
        <ds-button variant="danger" [loading]="busyKey() === 'object'" [disabled]="!dropReason().trim()" (click)="drop()">
          {{ 'onecAudit.drop.submit' | translate }}
        </ds-button>
      </div>
    </ds-modal>
  `,
  styles: [`
    .ao { padding: 1rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1100px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .ao { padding: 1.5rem 2rem; } }
    .ao__back { display: inline-flex; align-items: center; gap: 0.25rem; font-size: 0.875rem; color: var(--text-secondary); text-decoration: none; width: max-content; }
    .ao__back:focus-visible, .ao__link:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .ao__back:hover { color: var(--text-primary); }
    .ao__head { display: flex; flex-direction: column; gap: 0.75rem; }
    @media (min-width: 768px) { .ao__head { flex-direction: row; align-items: flex-start; justify-content: space-between; } }
    .ao__side { display: flex; align-items: center; flex-wrap: wrap; gap: 0.75rem; }
    @media (min-width: 768px) { .ao__side { flex-direction: column; align-items: flex-end; gap: 0.5rem; } }
    .ao__prio-row { display: flex; align-items: center; gap: 0.5rem; }
    .ao__titles { display: flex; flex-direction: column; gap: 0.25rem; min-width: 0; }
    .ao__title { margin: 0; overflow-wrap: anywhere; }
    .ao__sub { font-size: 0.8125rem; color: var(--text-secondary); }
    .ao__pre { white-space: pre-wrap; overflow-wrap: anywhere; }
    .ao__state { display: flex; flex-direction: column; align-items: center; gap: 0.75rem; margin: 0; padding: 1.5rem 0; color: var(--text-secondary); }
    .ao__decide-body { display: flex; flex-direction: column; gap: 0.5rem; }
    .ao__decide-row { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 0.5rem; }
    .ao__actions { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: 0.5rem; }
    .ao__note { font-size: 0.8125rem; display: flex; align-items: flex-start; gap: 0.375rem; margin: 0; color: var(--text-secondary); white-space: pre-wrap; }
    .ao__tasks { display: flex; flex-wrap: wrap; align-items: center; gap: 0.25rem 0.5rem; min-height: 2rem; }
    .ao__prio { width: 6rem; }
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
    @media (min-width: 768px) {
      .ao__check { grid-template-columns: 1fr auto; grid-template-areas: "head actions" "body body" "comment comment"; align-items: center; }
    }
    .ao__check-head { display: flex; align-items: center; flex-wrap: wrap; gap: 0.5rem; }
    .ao__n { font-family: var(--font-compact-narrow); color: var(--text-secondary); }
    .ao__cprio { width: 8.5rem; }
    .ao__hyp { margin: 0; font-weight: 500; overflow-wrap: anywhere; }
    .ao__concl { padding: 0.75rem; border-radius: var(--radius-md); background: var(--surface-sunken); }
    .ao__comments { display: flex; flex-direction: column; gap: 0.375rem; list-style: none; margin: 0; padding: 0; font-size: 0.875rem; }
    .ao__comments li { display: flex; flex-direction: column; gap: 0.125rem; }
    .ao__add-comment { align-self: flex-start; margin-inline-start: -0.5rem; }
    .ao__comment { display: flex; align-items: flex-start; gap: 0.375rem; }
    .ao__comment ds-input { flex: 1 1 auto; min-width: 0; }
    .ao__num { text-align: right; white-space: nowrap; }
    .ao__run { display: flex; flex-direction: column; gap: 0.25rem; }
    .ao__desktop { display: none; }
    .ao__mobile { display: flex; flex-direction: column; gap: 0.5rem; list-style: none; margin: 0; padding: 0; }
    @media (min-width: 768px) {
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
  /** What a write is in flight for: a check id, or 'object' for the whole card. */
  protected readonly busyKey = signal<string | null>(null);
  protected readonly commenting = signal<string | null>(null);
  protected readonly tab = signal<Tab>('reports');
  protected readonly acceptComment = signal('');
  protected readonly drafts = signal<Record<string, string | undefined>>({});
  protected readonly dropping = signal(false);
  protected readonly dropReason = signal('');
  protected readonly editingTasks = signal(false);
  protected readonly tasksDraft = signal('');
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
    [1, 5, 10, 20, 30, 40, 50, 60, 70, 80, 90, 99].map((n) => ({ value: String(n), label: String(n) }));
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
    this.loadSeq++;
    this.card.set(null);
    this.failed.set(false);
    this.busyKey.set(null);
    this.commenting.set(null);
    this.tab.set('reports');
    this.acceptComment.set('');
    this.drafts.set({});
    this.editingTasks.set(false);
    this.tasksDraft.set('');
    this.dropping.set(false);
    this.dropReason.set('');
    this.shown.set({});
    this.picked.set({});
    this.tabChosen = false;
  }

  /** Reads the card; an answer overtaken by a later read is dropped. */
  load(): void {
    const n = ++this.loadSeq;
    this.failed.set(false);
    this.store.card(this.id()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (c) => {
        if (n !== this.loadSeq) return;
        this.card.set(c);
        this.shown.set({});
        if (!this.tabChosen) {
          this.tabChosen = true;
          if (c.object.status === 'plan_review' || c.object.status === 'checking') this.tab.set('checks');
        }
        this.store.resolve(cardRefs(c));
      },
      error: () => { if (n === this.loadSeq) this.failed.set(true); },
    });
  }

  protected named(text: string): string {
    return nameRefs(text, this.store.names());
  }

  protected report(stage: number): AuditReport | undefined {
    return this.picked()[stage] ?? this.card()?.reports.find((r) => r.stage === stage);
  }

  protected pickVersion(stage: number, version: number): void {
    const latest = this.card()?.reports.find((r) => r.stage === stage);
    if (latest?.version === version) {
      this.picked.update((p) => { const n = { ...p }; delete n[stage]; return n; });
      return;
    }
    const id = this.id();
    this.store.stageVersions(id, stage).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (all) => {
        const r = all.find((v) => v.version === version);
        const c = this.card();
        if (!r || !c || this.id() !== id) return;
        this.picked.update((p) => ({ ...p, [stage]: r }));
        this.store.resolve(cardRefs({ object: c.object, reports: [r], versions: [], checks: [], runs: [] }));
      },
      error: () => this.toast.danger(this.translate.instant('onecAudit.loadFailed')),
    });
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

  /** The owner's priority, else the one the agent proposed. */
  protected prio(ch: AuditCheck): number {
    return ch.ownerPriority || ch.agentPriority || 2;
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
    if (this.busyKey() !== null) return;
    if (!status && (priority === undefined || priority === this.prio(ch))) return;
    if (priority !== undefined) this.show(ch.id, String(priority));
    this.busyKey.set(ch.id);
    this.store.decide(ch.id, { status, priority }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { this.busyKey.set(null); this.load(); },
      error: () => {
        if (priority !== undefined) this.show(ch.id, String(this.prio(ch)));
        this.refused();
      },
    });
  }

  /** Approves every proposed check one by one, then reads the card once. */
  protected approveAll(): void {
    const ids = (this.card()?.checks ?? []).filter((c) => c.status === 'proposed').map((c) => c.id);
    if (ids.length === 0 || this.busyKey() !== null) return;
    this.busyKey.set('object');
    let done = 0;
    from(ids).pipe(
      concatMap((id) => this.store.decide(id, { status: 'approved' })),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe({
      next: () => done++,
      complete: () => { this.busyKey.set(null); this.load(); },
      error: () => {
        this.busyKey.set(null);
        this.toast.danger(this.translate.instant('onecAudit.plan.approvedPart', { done, total: ids.length }));
        this.load();
      },
    });
  }

  protected comment(ch: AuditCheck): void {
    const text = (this.drafts()[ch.id] ?? '').trim();
    if (!text || this.commenting() !== null) return;
    this.commenting.set(ch.id);
    this.store.comment(ch.id, text).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { this.commenting.set(null); this.drafts.update((d) => ({ ...d, [ch.id]: undefined })); this.load(); },
      error: () => { this.commenting.set(null); this.refused(); },
    });
  }

  protected accept(ok: boolean): void {
    if (this.busyKey() !== null) return;
    this.busyKey.set('object');
    this.store.accept(this.id(), ok, this.acceptComment().trim()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.busyKey.set(null);
        this.acceptComment.set('');
        this.toast.success(this.translate.instant(ok ? 'onecAudit.accept.accepted' : 'onecAudit.accept.returned'));
        this.load();
      },
      error: () => this.refused(),
    });
  }

  protected setPriority(p: number): void {
    const c = this.card();
    if (!c || p === c.object.priority || this.busyKey() !== null) return;
    this.show('object', String(p));
    this.busyKey.set('object');
    this.store.patch(c.object.id, { priority: p }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { this.busyKey.set(null); this.load(); },
      error: () => { this.show('object', String(c.object.priority)); this.refused(); },
    });
  }

  protected openDrop(): void {
    this.dropReason.set('');
    this.dropping.set(true);
  }

  protected drop(): void {
    const reason = this.dropReason().trim();
    if (!reason || this.busyKey() !== null) return;
    this.busyKey.set('object');
    this.store.drop(this.id(), reason).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.busyKey.set(null);
        this.dropping.set(false);
        this.toast.success(this.translate.instant('onecAudit.drop.done'));
        this.load();
      },
      error: () => this.refused(),
    });
  }

  protected restore(): void {
    if (this.busyKey() !== null) return;
    this.busyKey.set('object');
    this.store.restore(this.id()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (o) => {
        this.busyKey.set(null);
        const status = this.translate.instant('onecAudit.status.' + o.status);
        this.toast.success(this.translate.instant('onecAudit.drop.restored', { status }));
        this.load();
      },
      error: () => this.refused(),
    });
  }

  protected startTasks(): void {
    this.tasksDraft.set((this.card()?.object.taskIds ?? []).join(', '));
    this.editingTasks.set(true);
  }

  protected saveTasks(): void {
    const c = this.card();
    if (!c || this.busyKey() !== null) return;
    const ids = this.tasksDraft().split(/[\s,]+/).map((s) => s.trim()).filter(Boolean);
    this.busyKey.set('object');
    this.store.patch(c.object.id, { taskIds: ids }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => { this.busyKey.set(null); this.editingTasks.set(false); this.load(); },
      error: () => this.refused(),
    });
  }

  private show(key: string, value: string): void {
    this.shown.update((m) => ({ ...m, [key]: value }));
  }

  private refused(): void {
    this.busyKey.set(null);
    this.toast.danger(this.translate.instant('onecAudit.saveFailed'));
  }
}
