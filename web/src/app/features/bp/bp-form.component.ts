import { CdkTrapFocus } from '@angular/cdk/a11y';
import { firstValueFrom } from 'rxjs';
import { Component, ElementRef, EventEmitter, HostListener, Input, OnInit, Output, inject, signal } from '@angular/core';
import { DatePipe } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { BpStore } from '../../state/bp.store';
import { OrgStore } from '../../state/org.store';
import { BP_STATUSES, BP_TRANSITIONS, BpStatus, BusinessProcess } from '../../shared/models';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';
import { dialogOpen } from '../../../ui/overlay';

interface ChecklistItem {
  key: keyof BpFormData;
  labelKey: string;
  /** Field-help text key — what this checklist point asks for. */
  helpKey: string;
  multiline?: boolean;
  placeholderKey?: string;
}

interface BpFormData {
  title: string;
  macroProcess: string;
  description: string;
  trigger: string;
  steps: string;
  /** Owning units, primary first. A process can be co-owned; every listed
   *  unit's chief gets full review authority over it. */
  ownerUnitIds: string[];
  controlMethod: string;
  consequences: string;
  artifactUrl: string;
}

@Component({
  selector: 'op-bp-form',
  standalone: true,
  imports: [
    CdkTrapFocus, DatePipe, FormsModule, TranslateModule,
    ButtonComponent, ChipComponent, IconComponent,
    FieldHelpDirective, HelpTipComponent
  ],
  template: `
    <div class="bpf__scrim" (click)="requestClose()" role="presentation"></div>

    <div class="bpf" role="dialog" aria-modal="true" aria-labelledby="bp-dialog-title"
         cdkTrapFocus [cdkTrapFocusAutoCapture]="true">
      <header class="bpf__head">
        <div class="bpf__head-main">
          <div class="bpf__head-row">
            @if (!isNew()) {
              <ds-chip variant="status" [token]="bp.status" size="sm">
                {{ ('bp.status.' + bp.status) | translate }}
              </ds-chip>
            }
            <span class="bpf__score ds-tabular"
                  [class.bpf__score--good]="score() === 7"
                  [class.bpf__score--warn]="score() > 0 && score() < 7"
                  [class.bpf__score--muted]="score() === 0">
              {{ score() }}/7
            </span>
          </div>
          <h2 id="bp-dialog-title" class="ds-h2 bpf__title">
            {{ isNew() ? ('bp.createNew' | translate) : (form.title || ('common.untitled' | translate)) }}
          </h2>
        </div>
        <button type="button" class="bpf__close" [disabled]="busy()" (click)="requestClose()" [attr.aria-label]="'common.close' | translate">
          <ds-icon name="close" [size]="20" />
        </button>
      </header>

      <div class="bpf__bar-wrap">
        <div class="bpf__bar">
          <div class="bpf__bar-fill"
               [class.bpf__bar-fill--good]="score() === 7"
               [class.bpf__bar-fill--warn]="score() > 0 && score() < 7"
               [class.bpf__bar-fill--muted]="score() === 0"
               [style.width.%]="(score() / 7) * 100"></div>
        </div>
      </div>

      <form (ngSubmit)="save()" class="bpf__form">
        <label class="bpf__field">
          <span class="ds-caption">{{ 'bp.fields.name' | translate }} *</span>
          <input cdkFocusInitial required [(ngModel)]="form.title" name="title" class="bpf__input"
                 [class.bpf__input--invalid]="titleInvalid()" [attr.aria-invalid]="titleInvalid()"
                 [attr.aria-describedby]="titleInvalid() ? 'bp-title-error' : null" />
          @if (titleInvalid()) {
            <span id="bp-title-error" class="bpf__field-error" role="alert">{{ 'bp.titleRequired' | translate }}</span>
          }
          <p class="ds-hint">{{ 'bp.hints.name' | translate }}</p>
        </label>

        <label class="bpf__field">
          <span class="ds-caption">{{ 'bp.macroProcess' | translate }}</span>
          <input [(ngModel)]="form.macroProcess" name="macroProcess" class="bpf__input" />
          <p class="ds-hint">{{ 'bp.hints.macroProcess' | translate }}</p>
        </label>

        <div class="bpf__checklist">
          <div class="ds-caption">{{ 'bp.fields.checklist' | translate }}</div>
          @if (score() < checklist.length) {
            <p class="ds-hint bpf__checklist-hint">{{ 'bp.hints.checklist' | translate }}</p>
          }

          @for (item of checklist; track item.key; let i = $index) {
            <div class="bpf__check-item" [dsFieldHelp]="item.helpKey | translate">
              <div class="bpf__check-label">
                <ds-icon
                  [name]="isFilled(item.key) ? 'check_circle' : 'radio_button_unchecked'"
                  [size]="16"
                  [class.bpf__check-icon--on]="isFilled(item.key)"
                />
                <label [attr.for]="'bp-' + item.key">{{ i + 1 }}. {{ item.labelKey | translate }}</label>
                <ds-help-tip />
              </div>
              @if (item.multiline) {
                <textarea [(ngModel)]="form[item.key]" [id]="'bp-' + item.key" [name]="item.key" rows="2"
                          [placeholder]="item.placeholderKey ? (item.placeholderKey | translate) : ''"
                          class="bpf__input bpf__textarea"></textarea>
              } @else if (item.key === 'ownerUnitIds') {
                <div class="bpf__owners">
                  @for (u of form.ownerUnitIds; track u; let first = $first) {
                    <span class="bpf__owner" [class.bpf__owner--primary]="first">
                      <button
                        type="button" class="bpf__owner-name"
                        [disabled]="first"
                        [title]="(first ? 'bp.owner.isPrimary' : 'bp.owner.makePrimary') | translate"
                        (click)="makePrimary(u)">
                        @if (first) { <ds-icon name="star" [size]="13" /> }
                        {{ org.pathOf(u) }}
                      </button>
                      <button
                        type="button" class="bpf__owner-drop"
                        [attr.aria-label]="'bp.owner.remove' | translate"
                        (click)="removeOwner(u)">
                        <ds-icon name="close" [size]="13" />
                      </button>
                    </span>
                  }
                  <select
                    id="bp-ownerUnitIds" class="bpf__input bpf__owner-add"
                    [value]="''"
                    [attr.aria-label]="'bp.fields.owner' | translate"
                    (change)="addOwner($event)">
                    <option value="">
                      {{ (form.ownerUnitIds.length ? 'bp.owner.add' : 'bp.owner.pick') | translate }}
                    </option>
                    @for (u of org.units(); track u.id) {
                      @if (!form.ownerUnitIds.includes(u.id)) {
                        <option [value]="u.id">{{ u.path }}</option>
                      }
                    }
                  </select>
                </div>
                @if (form.ownerUnitIds.length > 1) {
                  <p class="ds-hint bpf__owner-hint">{{ 'bp.owner.multiHint' | translate }}</p>
                }
              } @else if (item.key === 'artifactUrl') {
                <input id="bp-artifactUrl" type="url" [(ngModel)]="form.artifactUrl" name="artifactUrl"
                       [placeholder]="'bp.fields.artifactPlaceholder' | translate"
                       [class.bpf__input--invalid]="!isArtifactUrlValid()"
                       class="bpf__input" />
                @if (!isArtifactUrlValid()) {
                  <p class="bpf__field-error ds-hint">
                    <ds-icon name="error" [size]="12" />
                    {{ 'bp.fields.artifactInvalid' | translate }}
                  </p>
                }
              } @else {
                <input [(ngModel)]="form[item.key]" [id]="'bp-' + item.key" [name]="item.key"
                       [placeholder]="item.placeholderKey ? (item.placeholderKey | translate) : ''"
                       class="bpf__input" />
              }
            </div>
          }
        </div>

        @if (showReview()) {
          <section class="bpf__review" [class.bpf__review--due]="reviewDue()">
            <div class="bpf__review-head">
              <ds-icon [name]="reviewDue() ? 'event_upcoming' : 'event_available'" [size]="20" />
              <div class="bpf__review-head-text">
                <div class="ds-caption">{{ 'bp.review.title' | translate }}</div>
                @if (reviewDue()) {
                  <p class="bpf__review-due">{{ 'bp.review.due' | translate }}</p>
                } @else if (bp.nextReviewAt) {
                  <p class="bpf__review-meta">
                    {{ 'bp.review.scheduled' | translate: { date: (bp.nextReviewAt | date:'d MMM y') } }}
                  </p>
                }
                @if (bp.lastReviewAt) {
                  <p class="bpf__review-meta">
                    {{ 'bp.review.lastReviewed' | translate: { date: (bp.lastReviewAt | date:'d MMM y') } }}
                  </p>
                }
              </div>
            </div>

            <div class="bpf__field" [dsFieldHelp]="'fieldHelp.bp.reviewNotes' | translate">
              <span class="ds-caption"><label for="bp-review-notes">{{ 'bp.review.notesLabel' | translate }}</label><ds-help-tip /></span>
              <textarea id="bp-review-notes" [(ngModel)]="reviewNotes" name="reviewNotes" rows="2" [readonly]="busy()"
                        [placeholder]="'bp.review.notesPlaceholder' | translate"
                        class="bpf__input bpf__textarea"></textarea>
            </div>

            <p class="bpf__review-hint ds-hint">
              {{ (reviewIsAlive() ? 'bp.review.doneHint' : 'bp.review.deadHint') | translate }}
            </p>

            <div class="bpf__review-actions">
              <ds-button type="button" variant="primary"
                         [loading]="busy()" [disabled]="busy()"
                         (click)="submitReview(true)">
                <ds-icon ds-button-leading name="check_circle" [size]="16" />
                {{ 'bp.review.alive' | translate }}
              </ds-button>
              <ds-button type="button" variant="secondary"
                         [loading]="busy()" [disabled]="busy()"
                         (click)="submitReview(false)">
                <ds-icon ds-button-leading name="undo" [size]="16" />
                {{ 'bp.review.dead' | translate }}
              </ds-button>
            </div>
          </section>
        }

        <div class="bpf__actions">
          @if (err()) {
            <div class="bpf__error" role="alert">
              <ds-icon name="error" [size]="16" />
              <span>{{ err() }}</span>
            </div>
          }
          <ds-button type="submit" [loading]="busy()" variant="primary">
            {{ (isNew() ? 'common.create' : 'common.save') | translate }}
          </ds-button>

          @if (!isNew()) {
            @for (target of allowedMoves(); track target) {
              <ds-button type="button" variant="secondary" size="md"
                         [disabled]="busy() || !canMoveTo(target)"
                         [disabledReason]="moveBlock(target) ? (moveBlock(target) | translate) : null"
                         (click)="move(target)">
                <ds-icon ds-button-leading name="arrow_forward" [size]="16" />
                {{ ('bp.status.' + target) | translate }}
              </ds-button>
            }
          }

          @if (!isNew()) {
            <span class="bpf__spacer"></span>
            <ds-button type="button" variant="danger" [disabled]="busy()" (click)="remove()">
              <ds-icon ds-button-leading name="delete" [size]="16" />
              {{ 'common.delete' | translate }}
            </ds-button>
          }
        </div>
      </form>
    </div>
  `,
  styles: [`
    .bpf__scrim {
      position: fixed; inset: 0; z-index: var(--z-drawer);
      background: var(--overlay-scrim);
      backdrop-filter: blur(2px);
      animation: bpf-fade var(--motion-base) var(--motion-ease);
    }
    .bpf {
      position: fixed; top: 0; right: 0; bottom: 0;
      width: 100%; max-width: 640px;
      z-index: calc(var(--z-drawer) + 1);
      display: flex; flex-direction: column;
      background: var(--surface-overlay);
      box-shadow: var(--shadow-4);
      overflow-y: auto;
      animation: bpf-slide var(--motion-base) var(--motion-ease);
    }
    @keyframes bpf-fade  { from { opacity: 0; } to { opacity: 1; } }
    @keyframes bpf-slide { from { transform: translateX(16px); opacity: 0; } to { transform: translateX(0); opacity: 1; } }

    .bpf__head {
      display: flex; gap: 0.75rem; align-items: flex-start;
      padding: 1rem 1.25rem;
    }
    .bpf__head-main { flex: 1; min-width: 0; }
    .bpf__head-row  { display: flex; align-items: center; gap: 0.5rem; margin-bottom: 0.25rem; }
    .bpf__title     { margin: 0; overflow-wrap: anywhere; }
    .bpf__close {
      align-items: center; justify-content: center; width: 40px; height: 40px; flex: none;
      background: transparent; border: none; cursor: pointer;
      color: var(--text-muted); display: inline-flex; padding: 0.25rem;
      border-radius: var(--radius-sm);
    }
    .bpf__close:hover { color: var(--text-primary); background: var(--surface-sunken); }
    .bpf__score { font-size: 0.75rem; font-weight: 600; }
    .bpf__score--good  { color: var(--status-done-fg); }
    .bpf__score--warn  { color: var(--status-review-fg); }
    .bpf__score--muted { color: var(--text-muted); }

    .bpf__bar-wrap { padding: 0.75rem 1.25rem 0; }
    .bpf__bar { height: 4px; background: var(--surface-sunken); border-radius: var(--radius-pill); overflow: hidden; }
    .bpf__bar-fill { height: 100%; transition: width var(--motion-base) var(--motion-ease); }
    .bpf__bar-fill--good  { background: var(--status-done-fg); }
    .bpf__bar-fill--warn  { background: var(--status-review-fg); }
    .bpf__bar-fill--muted { background: var(--border-strong); }

    .bpf__form { display: flex; flex-direction: column; gap: 0.875rem; padding: 1rem 1.25rem 1.5rem; }
    .bpf__field { display: flex; flex-direction: column; gap: 0.25rem; }
    .bpf__input {
      min-width: 0; min-height: 40px;
      padding: 0.5rem 0.625rem;
      background: var(--surface-canvas);
      color: var(--text-primary);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      font: inherit; font-size: 0.875rem;
    }
    .bpf__textarea { min-height: 60px; resize: vertical; }
    .bpf__input--invalid { border-color: var(--status-blocked-fg); }
    .bpf__field-error {
      display: inline-flex; align-items: center; gap: 0.25rem;
      color: var(--status-blocked-fg);
      margin: 0;
    }

    .bpf__checklist { display: flex; flex-direction: column; gap: 0.625rem; padding-top: 0.75rem; border-top: 1px solid var(--border-subtle); }
    .bpf__check-item { display: flex; flex-direction: column; gap: 0.25rem; }
    .bpf__check-label {
      display: inline-flex; align-items: center; gap: 0.375rem;
      font-size: 0.75rem; font-weight: 500; color: var(--text-secondary);
    }
    .bpf__check-icon--on { color: var(--status-done-fg); }

    .bpf__review {
      display: flex; flex-direction: column; gap: 0.625rem;
      padding: 0.875rem 1rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-md);
    }
    .bpf__review--due {
      background: var(--status-review-bg);
    }
    .bpf__review-head {
      display: flex; align-items: flex-start; gap: 0.5rem;
      color: var(--text-secondary);
    }
    .bpf__review--due .bpf__review-head { color: var(--status-review-fg); }
    .bpf__review-head-text { flex: 1; min-width: 0; }
    .bpf__review-due {
      margin: 0.125rem 0 0;
      font-size: 0.8125rem;
      font-weight: 500;
      color: var(--status-review-fg);
    }
    .bpf__review-meta {
      margin: 0.125rem 0 0;
      font-size: 0.75rem;
      color: var(--text-muted);
    }
    .bpf__review-hint { color: var(--text-muted); }
    .bpf__checklist-hint { max-width: 60ch; margin-top: 0.25rem; }
    .bpf__owners { display: flex; flex-wrap: wrap; gap: 0.375rem; align-items: center; }
    .bpf__owner {
      display: inline-flex; align-items: center; overflow: hidden;
      border-radius: var(--radius-sm);
      background: var(--surface-sunken);
    }
    .bpf__owner--primary { background: var(--accent-soft); }
    .bpf__owner-name {
      display: inline-flex; align-items: center; gap: 0.25rem;
      padding: 0.25rem 0.5rem; border: 0; background: none; cursor: pointer;
      font: inherit; font-size: 0.8125rem; color: var(--text-primary);
      transition: background var(--motion-fast) var(--motion-ease);
    }
    .bpf__owner-name:hover:not(:disabled) { background: var(--surface-raised); }
    .bpf__owner-name:disabled { cursor: default; color: var(--accent); }
    .bpf__owner-drop {
      display: inline-flex; padding: 0.25rem; border: 0; background: none;
      cursor: pointer; color: var(--text-muted);
      border-left: 1px solid var(--border-subtle);
      transition: color var(--motion-fast) var(--motion-ease);
    }
    .bpf__owner-drop:hover { color: var(--status-blocked-fg); }
    .bpf__owner-name, .bpf__owner-drop { min-height: 40px; }
    .bpf__owner-drop { min-width: 40px; align-items: center; justify-content: center; }
    .bpf__owner-add { max-width: min(22rem, 100%); }
    .bpf__owner-hint { margin-top: 0.25rem; }
    .bpf__review-actions { display: flex; flex-wrap: wrap; gap: 0.5rem; }

    .bpf__error {
      flex-basis: 100%;
      display: flex; align-items: center; gap: 0.5rem;
      padding: 0.5rem 0.75rem;
      background: var(--status-blocked-bg); color: var(--status-blocked-fg);
      border-radius: var(--radius-md);
      font-size: 0.8125rem;
    }
    .bpf__actions {
      position: sticky; bottom: 0;
      display: flex; flex-wrap: wrap; gap: 0.5rem;
      padding-top: 0.875rem;
      border-top: 1px solid var(--border-subtle);
      background: var(--surface-overlay);
    }
    .bpf__spacer { flex: 1; }
    @media (max-width: 480px) {
      .bpf__actions { padding-block: 0.5rem; gap: 0.375rem; }
      .bpf__spacer { display: none; }
    }
  `]
})
export class BpFormComponent implements OnInit {
  @Input({ required: true }) bp!: BusinessProcess;
  @Output() close = new EventEmitter<void>();

  @Output() saved = new EventEmitter<BusinessProcess>();
  private readonly host: ElementRef<HTMLElement> = inject(ElementRef);
  private readonly store = inject(BpStore);
  /** Public: the template resolves unit ids to names through it. */
  readonly org = inject(OrgStore);
  private readonly translate = inject(TranslateService);
  private readonly dialogs = inject(ConfirmService);

  readonly busy = signal(false);
  protected readonly attempted = signal(false);

  protected titleInvalid(): boolean {
    return this.attempted() && !this.form.title.trim();
  }
  readonly err = signal<string | null>(null);

  // Liveness review (Phase C). reviewIsAlive tracks which button the user
  // most recently hovered/clicked so the hint copy stays in sync. The
  // textarea contents survive between alive/dead clicks within one open of
  // the form so the user can switch their answer without retyping notes.
  reviewNotes = '';
  readonly reviewIsAlive = signal(true);

  readonly checklist: ChecklistItem[] = [
    { key: 'description',   labelKey: 'task.fields.description', helpKey: 'fieldHelp.bp.description',   multiline: true },
    { key: 'trigger',       labelKey: 'bp.fields.trigger',       helpKey: 'fieldHelp.bp.trigger',       placeholderKey: 'bp.fields.trigger' },
    { key: 'steps',         labelKey: 'bp.fields.steps',         helpKey: 'fieldHelp.bp.steps',         multiline: true },
    { key: 'ownerUnitIds',  labelKey: 'bp.fields.owner',         helpKey: 'fieldHelp.bp.ownerUnitIds' },
    { key: 'controlMethod', labelKey: 'bp.fields.controlMethod', helpKey: 'fieldHelp.bp.controlMethod' },
    { key: 'consequences',  labelKey: 'bp.fields.consequences',  helpKey: 'fieldHelp.bp.consequences' },
    { key: 'artifactUrl',   labelKey: 'bp.fields.verification',  helpKey: 'fieldHelp.bp.artifactUrl' }
  ];

  form: BpFormData = {
    title: '',
    macroProcess: '',
    description: '',
    trigger: '',
    steps: '',
    ownerUnitIds: [],
    controlMethod: '',
    consequences: '',
    artifactUrl: ''
  };

  /** Mirrors the server's validArtifactURL guard: empty is fine (the row stays
   *  unticked), otherwise must be an absolute http(s) URL. We block submit
   *  client-side so the user sees the issue inline rather than via a 422. */
  // Methods, not computeds: `form` is a plain ngModel-bound object, so a
  // computed would memoise its first value and never see an edit.
  isArtifactUrlValid(): boolean {
    const v = (this.form.artifactUrl ?? '').trim();
    if (v === '') return true;
    try {
      const u = new URL(v);
      return u.protocol === 'http:' || u.protocol === 'https:';
    } catch {
      return false;
    }
  }

  score(): number {
    return this.checklist.filter(item => this.isFilled(item.key)).length;
  }

  isFilled(key: keyof BpFormData): boolean {
    const v = this.form[key];
    return Array.isArray(v) ? v.length > 0 : !!v?.trim();
  }

  addOwner(event: Event): void {
    const el = event.target as HTMLSelectElement;
    const id = el.value;
    el.value = '';
    // Appended, not inserted: the first-picked unit stays primary, so adding a
    // co-owner never quietly moves the process to a different department.
    if (id && !this.form.ownerUnitIds.includes(id)) {
      this.form.ownerUnitIds = [...this.form.ownerUnitIds, id];
    }
  }

  removeOwner(id: string): void {
    this.form.ownerUnitIds = this.form.ownerUnitIds.filter((u) => u !== id);
  }

  makePrimary(id: string): void {
    if (!this.form.ownerUnitIds.includes(id)) return;
    this.form.ownerUnitIds = [id, ...this.form.ownerUnitIds.filter((u) => u !== id)];
  }

  ngOnInit(): void {
    this.org.ensureLoaded().subscribe();
    this.form = {
      title: this.bp.title,
      macroProcess: this.bp.macroProcess ?? '',
      description: this.bp.description,
      trigger: this.bp.trigger,
      steps: this.bp.steps,
      ownerUnitIds: [...(this.bp.ownerUnitIds ?? [])],
      controlMethod: this.bp.controlMethod,
      consequences: this.bp.consequences,
      artifactUrl: this.bp.artifactUrl
    };
    this.pristine = JSON.stringify(this.form);
  }

  /** Snapshot of the form as opened — Esc and scrim clicks ask before
   *  dropping edits made since. */
  private pristine = '';

  @HostListener('document:keydown.escape')
  onEscape(): void {
    // A dialog over the drawer (confirm, prompt, quick-create) owns Esc.
    if (dialogOpen()) return;
    void this.requestClose();
  }

  private dirty(): boolean {
    return JSON.stringify(this.form) !== this.pristine || !!this.reviewNotes.trim();
  }

  @HostListener('window:beforeunload', ['$event'])
  beforeUnload(event: BeforeUnloadEvent): void {
    if (this.busy() || this.dirty()) event.preventDefault();
  }

  async canLeave(): Promise<boolean> {
    if (this.busy()) return false;
    if (!this.dirty()) return true;
    return this.dialogs.ask({
      message: this.translate.instant('ds.modal.discardBody'),
      confirmLabel: this.translate.instant('ds.modal.discard'),
      danger: true,
    });
  }

  async requestClose(): Promise<void> {
    if (await this.canLeave()) this.close.emit();
  }

  isNew(): boolean { return this.bp.id === ''; }

  /** Review section is shown only for done BPs. */
  showReview(): boolean { return !this.isNew() && this.bp.status === 'done'; }

  /** True once next_review_at has passed (or is unset, treat as overdue once done). */
  reviewDue(): boolean {
    if (this.bp.status !== 'done') return false;
    if (!this.bp.nextReviewAt) return true;
    return new Date(this.bp.nextReviewAt).getTime() <= Date.now();
  }

  allowedMoves(): BpStatus[] { return BP_TRANSITIONS[this.bp.status] ?? []; }

  moveBlock(target: BpStatus): string {
    if (this.reviewNotes.trim()) return 'bp.reviewPending';
    return target === 'done' && this.score() !== 7 ? 'disabledReason.bpScoreNotSeven' : '';
  }

  canMoveTo(target: BpStatus): boolean { return !this.moveBlock(target); }

  private focusField(name: string): void {
    const input = this.host.nativeElement.querySelector<HTMLInputElement>('input[name="' + name + '"]');
    input?.focus();
    input?.scrollIntoView({ block: 'center' });
  }

  async save(target?: BpStatus): Promise<void> {
    if (this.busy() || (target && !this.canMoveTo(target))) return;
    this.attempted.set(true);
    this.err.set(null);
    if (this.titleInvalid()) return this.focusField('title');
    if (!this.isArtifactUrlValid()) {
      this.err.set(this.translate.instant('bp.fields.artifactInvalid'));
      return this.focusField('artifactUrl');
    }

    const payload = { ...this.form, ownerUnitIds: [...this.form.ownerUnitIds] };
    const snapshot = JSON.stringify(payload);
    this.busy.set(true);
    let moving = false;
    try {
      if (!target || snapshot !== this.pristine) {
        this.bp = await firstValueFrom(this.isNew() ? this.store.create(payload) : this.store.patch(this.bp.id, payload));
        // A later keystroke must remain dirty even when this request succeeds.
        this.pristine = snapshot;
        this.saved.emit(this.bp);
      }
      if (JSON.stringify(this.form) !== snapshot) {
        this.err.set(this.translate.instant('bp.newerEdits'));
        return;
      }
      if (target) {
        moving = true;
        this.bp = await firstValueFrom(this.store.move(this.bp.id, target));
        this.saved.emit(this.bp);
      }
    } catch {
      this.err.set(this.translate.instant(moving ? 'bp.moveFailed' : 'bp.saveFailed'));
    } finally {
      this.busy.set(false);
    }
  }

  move(target: BpStatus): void { void this.save(target); }

  submitReview(isAlive: boolean): void {
    if (this.busy()) return;
    this.reviewIsAlive.set(isAlive);
    this.busy.set(true);
    this.err.set(null);
    this.store.review(this.bp.id, { isAlive, notes: this.reviewNotes }).subscribe({
      next: (b) => {
        this.busy.set(false);
        this.bp = b;
        this.reviewNotes = '';
        this.saved.emit(b);
      },
      error: () => {
        this.busy.set(false);
        this.err.set(this.translate.instant('bp.reviewFailed'));
      }
    });
  }

  async remove(): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('bp.deleteConfirm'),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok || this.busy()) return;
    this.busy.set(true);
    this.store.delete(this.bp.id).subscribe({
      next: () => { this.busy.set(false); this.close.emit(); },
      error: (e) => {
        this.busy.set(false);
        this.err.set(e?.error?.error ?? this.translate.instant('common.error'));
      }
    });
  }
}
