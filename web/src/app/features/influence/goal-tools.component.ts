import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, afterNextRender, computed, effect, inject, Injector, input,
  output, signal, untracked, viewChild,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ToastService } from '../../../ui';
import { InfluenceGoalsStore } from '../../state/influence-goals.store';
import { countryName } from './ad-table';
import { InfluenceDrawerComponent } from './drawer.component';
import { fmtDT, notesOf } from './goal-extras';
import { GoalNoteOpen } from './goal-note.component';
import { isQuarterPeriod, isSumPeriod, monthLabel } from './month-options';
import { PeriodBudgetComponent } from './period-budget.component';

/** The comment window's width, the pult's .cpop.wide. */
const POP_WIDTH = 340;

/**
 * Marketing · what opens over the goals: the comment window (the pult's .cpop)
 * and the period-budget drawer. It sits beside the goals band rather
 * than in it, because the table's panel scrolls sideways and would cut the
 * window off; the parent must be a positioned element. It also loads what
 * both show, for the period on screen.
 */
@Component({
  selector: 'op-goal-tools',
  imports: [FormsModule, TranslateModule, InfluenceDrawerComponent, PeriodBudgetComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (note(); as p) {
      <div #pop class="gt__pop" [style.top.px]="p.top" [style.left.px]="p.left">
        <b>{{ 'influence.notes.title' | translate: { country: cname(p.country), period: periodName() } }}</b>
        @if (year()) {
          @for (n of written(); track n.month) {
            <div>{{ label(n.month) }}: {{ n.text }}</div>
          } @empty {
            <div class="gt__mut">{{ 'influence.notes.none' | translate }}</div>
          }
        } @else {
          <textarea #area class="gt__ta" [(ngModel)]="draft" [placeholder]="'influence.notes.placeholder' | translate"
                    [attr.aria-label]="'influence.notes.col' | translate"></textarea>
          <div class="gt__foot">
            <button type="button" class="inf-btn inf-btn--solid" [disabled]="busy()" (click)="saveNote()">{{ 'common.save' | translate }}</button>
            @if (stored()?.updatedAt; as at) {
              <span class="gt__mut">{{ 'influence.notes.changed' | translate: { at: dt(at) } }}</span>
            }
          </div>
        }
      </div>
    }

    @if (budgetOpen()) {
      <op-inf-drawer [heading]="'influence.period.title' | translate" (closed)="budgetOpen.set(false)" (save)="form.submit()">
        <op-period-budget #form [month]="month()" [country]="country()" (saved)="budgetSaved()" />
        <ng-container drawerFoot>
          <button type="button" class="inf-btn inf-btn--solid" (click)="form.submit()">{{ 'influence.period.save' | translate }}</button>
        </ng-container>
      </op-inf-drawer>
    }
  `,
  styles: [`
    :host { display: contents; }
    .gt__pop {
      position: absolute; z-index: var(--z-popover); width: 340px;
      padding: 10px 12px; border-radius: 12px; background: #FFFFFF; color: #000000;
      box-shadow: 0 8px 28px rgba(0, 0, 0, 0.18), 0 0 0 1px rgba(0, 0, 0, 0.06);
      font: 300 12.5px/1.45 var(--font-sans);
    }
    .gt__pop b { display: block; margin-bottom: 4px; font-weight: 800; }
    .gt__pop div { white-space: pre-line; }
    .gt__pop div + div { margin-top: 4px; }
    .gt__ta {
      width: 100%; min-height: 120px; box-sizing: border-box; margin-top: 4px; padding: 8px; resize: vertical;
      border: 1px solid rgba(0, 0, 0, 0.15); border-radius: 8px; font: 300 13px/1.4 var(--font-sans);
    }
    .gt__foot { display: flex; align-items: center; gap: 8px; margin-top: 10px; }
    .gt__mut { color: var(--text-secondary); font-size: 11.5px; }
  `],
})
export class GoalToolsComponent {
  private readonly store = inject(InfluenceGoalsStore);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  readonly month = input.required<string>();
  readonly country = input('');
  /** A period budget was divided into the plans: the goals moved. */
  readonly changed = output<void>();

  protected readonly note = signal<{ country: string; button: HTMLElement; top: number; left: number } | null>(null);
  protected readonly budgetOpen = signal(false);
  protected readonly busy = signal(false);
  protected draft = '';

  protected readonly year = computed(() => isSumPeriod(this.month()));
  protected readonly written = computed(() => notesOf(this.store.notes(), this.note()?.country ?? ''));
  /** The comment as stored, a cleared one included: it has a date too. */
  protected readonly stored = computed(() => this.store.notes()
    .find((n) => n.month === this.month() && n.country === this.note()?.country));

  private readonly pop = viewChild<ElementRef<HTMLElement>>('pop');
  private readonly area = viewChild<ElementRef<HTMLTextAreaElement>>('area');

  protected readonly cname = countryName;
  protected readonly dt = fmtDT;

  constructor() {
    const failed = () => this.toast.danger(this.translate.instant('common.error'));
    this.store.loadBudgets().pipe(takeUntilDestroyed()).subscribe({ error: failed });
    effect(() => {
      const month = this.month();
      untracked(() => {
        this.note.set(null);
        this.store.loadNotes(month).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({ error: failed });
      });
    });

    // A click past the window closes it, as in the pult. Caught on the way
    // down: the table's own buttons stop the click from coming back up.
    const away = (e: MouseEvent): void => {
      const p = this.note();
      const at = e.target as Node;
      if (p && !p.button.contains(at) && !this.pop()?.nativeElement.contains(at)) this.note.set(null);
    };
    document.addEventListener('click', away, true);
    this.destroyRef.onDestroy(() => document.removeEventListener('click', away, true));
  }

  openBudget(): void { this.budgetOpen.set(true); }

  /** Opens a country's comment under its cell; the same cell again closes it. */
  openNote({ country, button }: GoalNoteOpen): void {
    if (this.note()?.button === button) { this.note.set(null); return; }
    const box = this.host.nativeElement.parentElement?.getBoundingClientRect();
    if (!box) return;
    const at = button.getBoundingClientRect();
    const left = Math.max(8, Math.min(at.left - 120, document.documentElement.clientWidth - POP_WIDTH - 16));
    this.note.set({ country, button, top: at.bottom - box.top + 6, left: left - box.left });
    this.draft = this.stored()?.text ?? '';
    afterNextRender(() => this.area()?.nativeElement.focus(), { injector: this.injector });
  }

  protected saveNote(): void {
    const p = this.note();
    if (!p || this.busy()) return;
    this.busy.set(true);
    this.store.saveNote(this.month(), p.country, this.draft.trim()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.busy.set(false);
        if (this.note() === p) this.note.set(null);
        this.toast.success(this.translate.instant('influence.notes.saved'));
      },
      error: () => { this.busy.set(false); this.toast.danger(this.translate.instant('common.error')); },
    });
  }

  protected budgetSaved(): void {
    this.budgetOpen.set(false);
    this.changed.emit();
  }

  protected label(m: string): string { return monthLabel(m, this.translate.currentLang || 'uk'); }

  protected periodName(): string {
    const p = this.month();
    if (isQuarterPeriod(p)) return this.translate.instant('influence.ship.quarter', { q: +p.slice(6), year: p.slice(0, 4) });
    return this.year() ? this.translate.instant('influence.notes.year', { year: p }) : this.label(p);
  }
}
