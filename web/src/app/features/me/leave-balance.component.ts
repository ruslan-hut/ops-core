import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, inject, signal } from '@angular/core';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { MeStore } from '../../state/me.store';
import { VacationsStore } from '../../state/vacations.store';
import { VacationStatus } from '../../shared/models';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';

/**
 * Leave-balance pane on /me — vacation balance card, sick-leave balance card,
 * the request/report modals for both, and the manager queue for vacation
 * decisions. Reads from MeStore (dashboard payload) for the balance figures
 * and from VacationsStore for the per-user requests + sick records.
 *
 * Self-contained: when a request lands, the component triggers a MeStore
 * reload so the parent's vacation/sick balance counters reflect the new
 * pending entry without bespoke plumbing.
 */
@Component({
  selector: 'op-me-leave',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    LiveDatePipe, FormsModule, TranslateModule,
    CardComponent, ButtonComponent, ChipComponent, IconComponent, ModalComponent, SectionComponent,
    FieldHelpDirective, HelpTipComponent,
  ],
  template: `
@if (data(); as d) {
  <!-- Vacation balance -->
  @if (d.profile.hireDate) {
    <ds-section [heading]="'me.sections.vacation' | translate">
      <ds-card>
        <p class="leave__hint ds-hint">{{ 'me.vacation.hint' | translate }}</p>
        <div class="leave__grid">
          <div class="leave__cell leave__cell--primary">
            <div class="ds-caption leave__label">{{ 'me.vacation.available' | translate }}</div>
            <div class="leave__value ds-tabular">
              {{ d.vacation.available }}
              <span class="leave__of ds-caption">/ {{ d.vacation.annualLimit }}</span>
            </div>
          </div>
          <div class="leave__cell">
            <div class="ds-caption leave__label">{{ 'me.vacation.accrued' | translate }}</div>
            <div class="leave__value ds-tabular">{{ d.vacation.accrued }}</div>
          </div>
          <div class="leave__cell">
            <div class="ds-caption leave__label">{{ 'me.vacation.used' | translate }}</div>
            <div class="leave__value ds-tabular">{{ d.vacation.used }}</div>
          </div>
        </div>
        <div class="leave__meta">
          @if (!d.vacation.eligible) {
            <div class="leave__row">
              <ds-icon name="lock_clock" [size]="14" />
              <span class="ds-hint">
                {{ 'me.vacation.lockedUntil' | translate: { date: (d.vacation.canUseFrom | date:'d MMM y') } }}
              </span>
            </div>
          }
          <div class="leave__row">
            <ds-icon name="event_repeat" [size]="14" />
            <span class="ds-hint">
              {{ 'me.vacation.anniversary' | translate: {
                date: (d.vacation.anniversaryDate | date:'d MMM y'),
                days: d.vacation.daysUntilAnniversary
              } }}
            </span>
          </div>
          <div class="leave__row leave__row--muted">
            <ds-icon name="info" [size]="14" />
            <span class="ds-hint">{{ 'me.vacation.policyHint' | translate }}</span>
          </div>
        </div>

        <div class="leave__actions">
          <ds-button variant="primary" size="sm" [disabled]="vacationState() === 'loading'" (click)="openVacationRequest()">
            <ds-icon ds-button-leading name="add" [size]="16" />
            {{ 'me.vacation.submit' | translate }}
          </ds-button>
        </div>

        @if (vacationState() === 'failed') {
          <p role="alert">{{ 'me.vacationLoadFailed' | translate }}</p>
          <ds-button size="sm" variant="secondary" [ariaLabel]="('common.retry' | translate) + ' — ' + ('me.sections.vacation' | translate)"
                     (click)="loadVacations()">{{ 'common.retry' | translate }}</ds-button>
        } @else if (vacationState() === 'loading') {
          <p role="status">{{ 'common.loading' | translate }}</p>
        } @else if (myVacationRequests().length > 0) {
          <div class="leave__history">
            <div class="ds-caption leave__sub-title">{{ 'me.vacation.myHistory' | translate }}</div>
            <ul class="leave__list leave__list--compact">
              @for (req of myVacationRequests(); track req.id) {
                <li>
                  <div class="leave__list-row">
                    <ds-chip variant="status"
                      [token]="vacChipToken(req.status)"
                      size="sm">
                      {{ ('me.vacation.status.' + req.status) | translate }}
                    </ds-chip>
                    <div class="leave__list-main">
                      <div class="leave__list-title">
                        {{ req.startDate | date:'d MMM' }} — {{ req.endDate | date:'d MMM yyyy' }}
                        <span class="ds-hint leave__list-meta">
                          · {{ 'me.vacation.daysShort' | translate: { days: req.days } }}
                          @if (req.atOwnExpense) {
                            · {{ 'me.vacation.atOwnExpenseShort' | translate }}
                          }
                        </span>
                      </div>
                      @if (req.decisionNote) {
                        <div class="ds-hint leave__list-meta">
                          {{ 'me.vacation.decisionBy' | translate: { name: req.approverName || req.approverEmail } }}: {{ req.decisionNote }}
                        </div>
                      } @else if (req.notes) {
                        <div class="ds-hint leave__list-meta">{{ req.notes }}</div>
                      }
                    </div>
                    @if (req.status === 'pending' || (req.status === 'approved' && canCancel(req.startDate))) {
                      <button type="button" class="leave__cancel"
                        (click)="cancelVacation(req.id)"
                        [title]="'me.vacation.cancel' | translate">
                        <ds-icon name="close" [size]="14" />
                      </button>
                    }
                  </div>
                </li>
              }
            </ul>
          </div>
        }

        @if (vacationState() === 'ready' && vacToDecide().length > 0) {
          <div class="leave__history">
            <div class="ds-caption leave__sub-title">{{ 'me.vacation.queue' | translate }}</div>
            <p class="leave__hint leave__hint--sub ds-hint">{{ 'me.vacation.queueHint' | translate }}</p>
            <ul class="leave__list leave__list--compact">
              @for (req of vacToDecide(); track req.id) {
                <li>
                  <div class="leave__list-row leave__queue-row">
                    <ds-chip variant="status" token="review" size="sm">
                      {{ 'me.vacation.status.pending' | translate }}
                    </ds-chip>
                    <div class="leave__list-main">
                      <div class="leave__list-title">
                        {{ req.userName || req.userEmail }}
                        <span class="ds-hint leave__list-meta">
                          · {{ req.startDate | date:'d MMM' }} — {{ req.endDate | date:'d MMM yyyy' }}
                          · {{ 'me.vacation.daysShort' | translate: { days: req.days } }}
                          @if (req.atOwnExpense) {
                            · {{ 'me.vacation.atOwnExpenseShort' | translate }}
                          }
                        </span>
                      </div>
                      @if (req.notes) {
                        <div class="ds-hint leave__list-meta">{{ req.notes }}</div>
                      }
                    </div>
                    <div class="leave__decide">
                      <ds-button variant="primary" size="sm"
                                 [loading]="decidingId() === req.id" [disabled]="!!decidingId()"
                                 (click)="approveVacation(req.id)">
                        <ds-icon ds-button-leading name="check" [size]="14" />
                        {{ 'me.vacation.approve' | translate }}
                      </ds-button>
                      <ds-button variant="ghost" size="sm" [disabled]="!!decidingId()"
                                 (click)="rejectVacation(req.id)">
                        <ds-icon ds-button-leading name="close" [size]="14" />
                        {{ 'me.vacation.reject' | translate }}
                      </ds-button>
                    </div>
                  </div>
                </li>
              }
            </ul>
          </div>
        }
      </ds-card>
    </ds-section>
  }

  <!-- Sick leave (Phase H2.3) -->
  @if (d.sick) {
    <ds-section [heading]="'me.sections.sick' | translate">
      <ds-card>
        <p class="leave__hint ds-hint">{{ 'me.sick.hint' | translate }}</p>
        <div class="leave__grid">
          <div class="leave__cell leave__cell--primary">
            <div class="ds-caption leave__label">{{ 'me.sick.thisYear' | translate }}</div>
            <div class="leave__value ds-tabular">
              {{ d.sick.usedThisYear }}
              <span class="leave__of ds-caption">/ {{ d.sick.annualLimit }}</span>
            </div>
          </div>
          <div class="leave__cell">
            <div class="ds-caption leave__label">{{ 'me.sick.thisQuarter' | translate }}</div>
            <div class="leave__value ds-tabular">
              {{ d.sick.usedThisQuarter }}
              <span class="leave__of ds-caption">/ {{ d.sick.quarterLimit }}</span>
            </div>
          </div>
        </div>

        <div class="leave__actions">
          <ds-button variant="primary" size="sm" (click)="openSickReport()"
            [disabled]="sickState() === 'loading' || d.sick.remainingQuarter === 0"
            [disabledReason]="(sickState() === 'loading' ? 'common.loading' : 'disabledReason.sickQuarterUsed') | translate">
            <ds-icon ds-button-leading name="medical_services" [size]="16" />
            {{ 'me.sick.report' | translate }}
          </ds-button>
        </div>

        @if (sickState() === 'failed') {
          <p role="alert">{{ 'me.sickLoadFailed' | translate }}</p>
          <ds-button size="sm" variant="secondary" [ariaLabel]="('common.retry' | translate) + ' — ' + ('me.sections.sick' | translate)"
                     (click)="loadSicks()">{{ 'common.retry' | translate }}</ds-button>
        } @else if (sickState() === 'loading') {
          <p role="status">{{ 'common.loading' | translate }}</p>
        } @else if (mySickRecords().length > 0) {
          <div class="leave__history">
            <div class="ds-caption leave__sub-title">{{ 'me.sick.history' | translate }}</div>
            <ul class="leave__list leave__list--compact">
              @for (rec of mySickRecords(); track rec.id) {
                <li>
                  <div class="leave__list-row">
                    <ds-icon name="sick" [size]="20" class="leave__bonus-icon" />
                    <div class="leave__list-main">
                      <div class="leave__list-title">
                        {{ rec.date | date:'d MMM yyyy' }}
                        <span class="ds-hint leave__list-meta">
                          · {{ 'me.vacation.daysShort' | translate: { days: rec.days } }}
                        </span>
                      </div>
                      @if (rec.notes) {
                        <div class="ds-hint leave__list-meta">{{ rec.notes }}</div>
                      }
                    </div>
                    <button type="button" class="leave__cancel"
                      (click)="deleteSickRecord(rec.id)"
                      [title]="'common.delete' | translate">
                      <ds-icon name="close" [size]="14" />
                    </button>
                  </div>
                </li>
              }
            </ul>
          </div>
        }
      </ds-card>
    </ds-section>
  }
}

<!-- Vacation request modal -->
<ds-modal [open]="vacModalOpen()" size="md" (closed)="vacModalOpen.set(false)"
  [ariaLabel]="'me.vacation.submit' | translate">
  <div class="leave__modal">
    <h2 class="ds-h2 leave__modal-title">{{ 'me.vacation.submit' | translate }}</h2>
    <form (submit)="submitVacation($event)" class="leave__modal-form">
      <div class="leave__modal-row">
        <label class="leave__modal-field" [dsFieldHelp]="'fieldHelp.me.vacationStart' | translate">
          <span class="ds-caption">{{ 'me.vacation.form.startDate' | translate }} *<ds-help-tip /></span>
          <input required type="date" [(ngModel)]="vacForm.startDate" name="vstart" class="leave__input" />
        </label>
        <label class="leave__modal-field" [dsFieldHelp]="'fieldHelp.me.vacationEnd' | translate">
          <span class="ds-caption">{{ 'me.vacation.form.endDate' | translate }} *<ds-help-tip /></span>
          <input required type="date" [(ngModel)]="vacForm.endDate" name="vend" class="leave__input" />
        </label>
      </div>
      @if (vacFormDays() > 0) {
        <p class="leave__hint ds-hint">
          {{ 'me.vacation.form.computedDays' | translate: { days: vacFormDays() } }}
        </p>
      }
      <label class="leave__modal-checkbox">
        <input type="checkbox" [(ngModel)]="vacForm.atOwnExpense" name="vown" />
        <span>{{ 'me.vacation.form.atOwnExpense' | translate }}</span>
      </label>
      <p class="leave__hint ds-hint">{{ 'me.vacation.form.atOwnExpenseHint' | translate }}</p>

      <label class="leave__modal-field" [dsFieldHelp]="'fieldHelp.me.vacationNotes' | translate">
        <span class="ds-caption">{{ 'me.vacation.form.notes' | translate }}<ds-help-tip /></span>
        <textarea [(ngModel)]="vacForm.notes" name="vnotes" rows="3"
          [placeholder]="'me.vacation.form.notesPlaceholder' | translate"
          class="leave__input leave__textarea"></textarea>
      </label>

      @if (vacFormErr()) {
        <div class="leave__modal-err">
          <ds-icon name="error" [size]="16" />
          <span>{{ vacFormErr() }}</span>
        </div>
      }

      <div class="leave__modal-actions">
        <ds-button type="submit" variant="primary" [loading]="vacBusy()">
          {{ 'me.vacation.submit' | translate }}
        </ds-button>
        <ds-button type="button" variant="ghost" (click)="vacModalOpen.set(false)">
          {{ 'common.cancel' | translate }}
        </ds-button>
      </div>
    </form>
  </div>
</ds-modal>

<!-- Sick leave report modal -->
<ds-modal [open]="sickModalOpen()" size="md" (closed)="sickModalOpen.set(false)"
  [ariaLabel]="'me.sick.report' | translate">
  <div class="leave__modal">
    <h2 class="ds-h2 leave__modal-title">{{ 'me.sick.report' | translate }}</h2>
    <form (submit)="submitSick($event)" class="leave__modal-form">
      <div class="leave__modal-row">
        <label class="leave__modal-field" [dsFieldHelp]="'fieldHelp.me.sickDate' | translate">
          <span class="ds-caption">{{ 'me.sick.form.date' | translate }}<ds-help-tip /></span>
          <input type="date" [(ngModel)]="sickForm.date" name="sdate" class="leave__input" />
        </label>
        <label class="leave__modal-field">
          <span class="ds-caption">{{ 'me.sick.form.days' | translate }}</span>
          <input type="number" min="1" max="5" [(ngModel)]="sickForm.days" name="sdays" class="leave__input" />
        </label>
      </div>
      <p class="leave__hint ds-hint">{{ 'me.sick.form.daysHint' | translate }}</p>
      <label class="leave__modal-field">
        <span class="ds-caption">{{ 'me.sick.form.notes' | translate }}</span>
        <textarea [(ngModel)]="sickForm.notes" name="snotes" rows="2"
          [placeholder]="'me.sick.form.notesPlaceholder' | translate"
          class="leave__input leave__textarea"></textarea>
      </label>

      @if (sickFormErr()) {
        <div class="leave__modal-err">
          <ds-icon name="error" [size]="16" />
          <span>{{ sickFormErr() }}</span>
        </div>
      }

      <div class="leave__modal-actions">
        <ds-button type="submit" variant="primary" [loading]="sickBusy()">
          {{ 'me.sick.report' | translate }}
        </ds-button>
        <ds-button type="button" variant="ghost" (click)="sickModalOpen.set(false)">
          {{ 'common.cancel' | translate }}
        </ds-button>
      </div>
    </form>
  </div>
</ds-modal>
  `,
  styles: [`
    /* The vacation and sick-leave sections are siblings inside this one
       component, so the page's column gap never reaches between them. */
    :host { display: block; }
    :host > ds-section + ds-section { display: block; margin-top: 1.5rem; }

    /* Balance card grid */
    .leave__grid {
      display: grid;
      grid-template-columns: 1fr;
      gap: 0.5rem;
      margin-bottom: 0.375rem;
    }
    @media (min-width: 480px) {
      .leave__grid { grid-template-columns: 1.4fr 1fr 1fr; }
    }
    .leave__cell {
      padding: 0.5rem 0.625rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-md);
      display: flex; flex-direction: column; gap: 0.125rem;
    }
    .leave__cell--primary { background: var(--accent-soft); color: var(--accent); }
    .leave__label {
      color: var(--text-primary);
      letter-spacing: 0.06em; text-transform: uppercase;
      font-size: 0.6875rem;
    }
    .leave__value {
      font-family: var(--font-display);
      font-weight: 700; font-size: 1.5rem; line-height: 1;
    }
    .leave__cell--primary .leave__value { color: var(--accent-soft-fg); }
    .leave__of { font-weight: 500; color: var(--text-primary); margin-left: 0.25rem; font-size: 0.875rem; }
    .leave__meta {
      display: flex; flex-direction: column; gap: 0.375rem;
      padding: 0 0 0.5rem;
    }
    .leave__row {
      display: inline-flex; align-items: center; gap: 0.375rem;
      color: var(--text-secondary);
    }
    .leave__row--muted { color: var(--text-muted); }
    .leave__actions { display: flex; justify-content: flex-end; padding: 0 0 0.625rem; }
    .leave__history {
      padding: 0.5rem 0 0;
      margin-top: 0.5rem;
      border-top: 1px solid var(--border-subtle);
    }
    .leave__cancel {
      background: none; border: none; cursor: pointer;
      color: var(--text-muted); padding: 0.25rem;
      border-radius: var(--radius-sm); display: inline-flex;
    }
    .leave__cancel:hover { color: var(--status-blocked-fg); background: var(--surface-sunken); }
    /* Chip + person + two buttons don't fit 360px on one line: wrap, and
       below 480px give the decision buttons their own line. */
    .leave__queue-row { gap: 0.5rem; align-items: center; flex-wrap: wrap; }
    .leave__decide { display: flex; flex-wrap: wrap; gap: 0.25rem; flex-shrink: 0; }
    @media (max-width: 479px) {
      .leave__queue-row .leave__list-main { flex-basis: 100%; order: 1; }
      .leave__queue-row .leave__decide { flex-basis: 100%; order: 2; justify-content: flex-end; }
    }
    .leave__bonus-icon { color: var(--accent); flex-shrink: 0; }

    /* Inline list — kept here so the component is fully self-styled. */
    .leave__list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.25rem; }
    .leave__list--compact { gap: 0.125rem; }
    .leave__list-row {
      display: flex; align-items: center; gap: 0.625rem;
      width: 100%;
      padding: 0.5rem 0.625rem;
      background: transparent; border: none;
      border-radius: var(--radius-sm);
      text-align: left;
      color: inherit; text-decoration: none;
    }
    .leave__list-main { flex: 1; min-width: 0; }
    .leave__list-title {
      font-size: 0.875rem; color: var(--text-primary); font-weight: 500;
    }
    .leave__list-meta {
      color: var(--text-muted);
      display: inline-flex; align-items: center; gap: 0.25rem; flex-wrap: wrap;
    }
    .leave__sub-title {
      color: var(--text-muted); margin: 0.5rem 0 0.25rem;
      letter-spacing: 0.06em; text-transform: uppercase;
    }
    .leave__sub-title:first-child { margin-top: 0; }
    .leave__hint {
      color: var(--text-muted); margin: 0 0 0.5rem;
      font-size: 0.75rem; line-height: 1.4;
    }
    .leave__hint--sub { margin-top: -0.125rem; margin-bottom: 0.375rem; }

    /* Modals */
    .leave__modal { padding: 1.5rem; display: flex; flex-direction: column; gap: 1rem; }
    .leave__modal-title { margin: 0; }
    .leave__modal-form { display: flex; flex-direction: column; gap: 0.875rem; }
    .leave__modal-row { display: grid; grid-template-columns: 1fr 1fr; gap: 0.75rem; }
    @media (max-width: 480px) { .leave__modal-row { grid-template-columns: 1fr; } }
    .leave__modal-field { display: flex; flex-direction: column; gap: 0.25rem; }
    .leave__input {
      height: 2.25rem; padding: 0 0.75rem;
      border: 1px solid var(--border-default);
      border-radius: var(--radius-sm);
      background: var(--surface-canvas); color: var(--text-primary);
      font-size: 0.875rem; font-family: inherit;
      width: 100%; box-sizing: border-box;
    }
    .leave__textarea { height: auto; padding: 0.5rem 0.75rem; resize: vertical; min-height: 60px; }
    .leave__input:focus { outline: 2px solid var(--accent); outline-offset: 1px; }
    .leave__modal-checkbox {
      display: inline-flex; align-items: center; gap: 0.5rem;
      font-size: 0.875rem; cursor: pointer;
    }
    .leave__modal-err {
      display: flex; align-items: center; gap: 0.375rem;
      color: var(--status-blocked-fg); font-size: 0.8125rem;
    }
    .leave__modal-actions { display: flex; gap: 0.5rem; }
  `],
})
export class LeaveBalanceComponent implements OnInit {
  private readonly destroyRef = inject(DestroyRef);
  protected readonly vacationState = signal<'loading' | 'failed' | 'ready'>('loading');
  protected readonly sickState = signal<'loading' | 'failed' | 'ready'>('loading');

  ngOnInit(): void {
    this.loadVacations();
    this.loadSicks();
  }

  protected loadVacations(): void {
    this.vacationState.set('loading');
    this.vacationsStore.load().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => this.vacationState.set('ready'),
      error: () => this.vacationState.set('failed'),
    });
  }

  protected loadSicks(): void {
    this.sickState.set('loading');
    this.vacationsStore.loadSicks().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => this.sickState.set('ready'),
      error: () => this.sickState.set('failed'),
    });
  }

  private readonly store = inject(MeStore);
  private readonly vacationsStore = inject(VacationsStore);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);
  private readonly dialogs = inject(ConfirmService);

  protected readonly data = this.store.data;

  protected readonly vacModalOpen = signal(false);
  protected readonly vacBusy = signal(false);
  protected readonly vacFormErr = signal('');
  vacForm: { startDate: string; endDate: string; atOwnExpense: boolean; notes: string } =
    this.blankVacForm();

  /** Request currently being approved/rejected — blocks a double submit. */
  protected readonly decidingId = signal<string | null>(null);

  protected readonly myVacationRequests = this.vacationsStore.mine;
  protected readonly vacToDecide = this.vacationsStore.pendingForMeToDecide;

  protected readonly sickModalOpen = signal(false);
  protected readonly sickBusy = signal(false);
  protected readonly sickFormErr = signal('');
  sickForm: { date: string; days: number; notes: string } = this.blankSickForm();
  protected readonly mySickRecords = this.vacationsStore.sicks;

  /** A method, not a computed: `vacForm` is a plain ngModel-bound field, so
   *  a computed would never see it change and would stay at its first value. */
  protected vacFormDays(): number {
    const s = this.vacForm.startDate;
    const e = this.vacForm.endDate;
    if (!s || !e) return 0;
    const sd = new Date(s).getTime();
    const ed = new Date(e).getTime();
    if (Number.isNaN(sd) || Number.isNaN(ed) || ed < sd) return 0;
    return Math.floor((ed - sd) / 86_400_000) + 1;
  }

  /** Maps the four vacation statuses to the design-system status palette
   *  so the chip colours match the rest of the app: pending=review,
   *  approved=done, rejected=blocked, cancelled=archived. */
  protected vacChipToken(status: VacationStatus): 'review' | 'done' | 'blocked' | 'archived' {
    switch (status) {
      case 'approved': return 'done';
      case 'rejected': return 'blocked';
      case 'cancelled': return 'archived';
      default: return 'review';
    }
  }

  /** A vacation that's already approved can still be cancelled while the
   *  start date is in the future; once the day arrives it locks. */
  protected canCancel(startISO: string): boolean {
    return new Date(startISO).getTime() > Date.now();
  }

  protected openVacationRequest(): void {
    this.vacForm = this.blankVacForm();
    this.vacFormErr.set('');
    this.vacModalOpen.set(true);
  }

  protected submitVacation(e: Event): void {
    e.preventDefault();
    if (!this.vacForm.startDate || !this.vacForm.endDate) return;
    this.vacBusy.set(true);
    this.vacFormErr.set('');
    this.vacationsStore.create({
      startDate: this.vacForm.startDate,
      endDate: this.vacForm.endDate,
      atOwnExpense: this.vacForm.atOwnExpense,
      notes: this.vacForm.notes.trim() || undefined,
    }).subscribe({
      next: () => {
        this.vacBusy.set(false);
        this.vacModalOpen.set(false);
        this.toast.success(this.translate.instant('me.vacation.toast.submitted'));
        this.store.load();
      },
      error: (err) => {
        this.vacBusy.set(false);
        const code = err?.error?.code;
        const msg = code
          ? this.translate.instant('me.vacation.errors.' + code)
          : (err?.error?.error ?? this.translate.instant('common.error'));
        this.vacFormErr.set(msg.startsWith('me.vacation.errors.') ? this.translate.instant('common.error') : msg);
      },
    });
  }

  protected async cancelVacation(id: string): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('me.vacation.cancelConfirm'),
      confirmLabel: this.translate.instant('me.vacation.cancel'),
      cancelLabel: this.translate.instant('common.back'),
      danger: true,
    });
    if (!ok) return;
    this.vacationsStore.cancel(id).subscribe({
      next: () => {
        this.toast.success(this.translate.instant('me.vacation.toast.cancelled'));
        this.store.load();
      },
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
  }

  protected async approveVacation(id: string, note?: string, force = false): Promise<void> {
    if (this.decidingId() && note === undefined) return;
    // The note is optional, so a dismissed dialog approves without one —
    // exactly what the `?? ''` around the old prompt() did.
    const noteText = note !== undefined
      ? note
      : (await this.dialogs.prompt({
          label: this.translate.instant('me.vacation.approveNote'),
          required: false,
          multiline: true,
          confirmLabel: this.translate.instant('me.vacation.approve'),
        }) ?? '').trim();
    this.decidingId.set(id);
    this.vacationsStore.approve(id, noteText, force).subscribe({
      next: () => {
        this.decidingId.set(null);
        this.toast.success(this.translate.instant('me.vacation.toast.approved'));
      },
      error: async (err) => {
        this.decidingId.set(null);
        // 409 with `overlap_in_department` means another teammate is already
        // on leave during these dates. Surface the conflict list inline and
        // let the manager force-override after they confirm. The list arrives
        // as newlines inside the message — the dialog renders it pre-wrapped.
        if (err?.status === 409 && err?.error?.code === 'overlap_in_department') {
          const conflicts = err.error?.details?.conflicts ?? [];
          const lines = conflicts.map((c: { userName: string; startDate: string; endDate: string }) =>
            `· ${c.userName}: ${c.startDate} — ${c.endDate}`).join('\n');
          const ok = await this.dialogs.ask({
            message: this.translate.instant('me.vacation.overlapPrompt', { list: lines }),
            confirmLabel: this.translate.instant('me.vacation.approve'),
            cancelLabel: this.translate.instant('common.back'),
            danger: true,
          });
          if (ok) this.approveVacation(id, noteText, true);
          return;
        }
        this.toast.danger(this.translate.instant('common.error'));
      },
    });
  }

  protected async rejectVacation(id: string): Promise<void> {
    if (this.decidingId()) return;
    const note = (await this.dialogs.prompt({
      label: this.translate.instant('me.vacation.rejectNote'),
      multiline: true,
      confirmLabel: this.translate.instant('me.vacation.reject'),
    }) ?? '').trim();
    if (!note) return;
    this.decidingId.set(id);
    this.vacationsStore.reject(id, note).subscribe({
      next: () => {
        this.decidingId.set(null);
        this.toast.success(this.translate.instant('me.vacation.toast.rejected'));
      },
      error: () => {
        this.decidingId.set(null);
        this.toast.danger(this.translate.instant('common.error'));
      },
    });
  }

  protected openSickReport(): void {
    this.sickForm = this.blankSickForm();
    const today = new Date();
    this.sickForm.date = today.toISOString().slice(0, 10);
    this.sickFormErr.set('');
    this.sickModalOpen.set(true);
  }

  protected submitSick(e: Event): void {
    e.preventDefault();
    this.sickBusy.set(true);
    this.sickFormErr.set('');
    this.vacationsStore.createSick({
      date: this.sickForm.date || undefined,
      days: this.sickForm.days || 1,
      notes: this.sickForm.notes.trim() || undefined,
    }).subscribe({
      next: () => {
        this.sickBusy.set(false);
        this.sickModalOpen.set(false);
        this.toast.success(this.translate.instant('me.sick.toast.reported'));
        this.store.load();
      },
      error: (err) => {
        this.sickBusy.set(false);
        const code = err?.error?.code;
        const msgKey = code ? `me.sick.errors.${code}` : 'common.error';
        const msg = this.translate.instant(msgKey);
        this.sickFormErr.set(msg.startsWith('me.sick.errors.') ? this.translate.instant('common.error') : msg);
      },
    });
  }

  protected async deleteSickRecord(id: string): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.translate.instant('me.sick.deleteConfirm'),
      confirmLabel: this.translate.instant('common.delete'),
      danger: true,
    });
    if (!ok) return;
    this.vacationsStore.deleteSick(id).subscribe({
      next: () => {
        this.toast.success(this.translate.instant('me.sick.toast.deleted'));
        this.store.load();
      },
      error: () => this.toast.danger(this.translate.instant('common.error')),
    });
  }

  private blankVacForm() {
    return { startDate: '', endDate: '', atOwnExpense: false, notes: '' };
  }
  private blankSickForm() {
    return { date: '', days: 1, notes: '' };
  }
}
