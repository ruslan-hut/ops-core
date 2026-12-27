import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, OnInit, inject, input, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { CleanupMode, CleanupRun, WorkstationStatus, WorkstationsStore } from '../../state/workstations.store';
import { bytesParts, flagText, runSeconds } from './workstation-view';

/**
 * One office PC (/security/workstations/:computer): what it is missing, its
 * settings — an admin's to change — and its runs, newest first.
 */
@Component({
  selector: 'op-workstation',
  imports: [
    DatePipe, FormsModule, RouterLink, TranslateModule,
    ButtonComponent, CardComponent, ChipComponent, IconComponent, InputComponent, SectionComponent, SelectComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="wd">
      <header class="wd__head">
        <a class="wd__back" routerLink="/security" [attr.aria-label]="'security.back' | translate">
          <ds-icon name="arrow_back" [size]="20" />
        </a>
        <h1 class="ds-h1 wd__title">{{ computer() }}</h1>
        @if (pc(); as w) {
          @if (!w.active) { <ds-chip variant="neutral">{{ 'security.retired' | translate }}</ds-chip> }
        }
      </header>

      @if (failed()) {
        <ds-card padding="lg">
          <div class="wd__state">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ (notFound() ? 'security.notFound' : 'security.loadFailed') | translate }}</span>
          </div>
        </ds-card>
      } @else {
      @if (pc(); as w) {
        @if (w.flags.length > 0) {
          <div class="wd__flags">
            @for (f of w.flags; track f.code) {
              <ds-chip variant="status" token="blocked">{{ flagLabel(f).key | translate: flagLabel(f).params }}</ds-chip>
            }
          </div>
        }

        <dl class="wd__dl">
          <dt>{{ 'security.col.mode' | translate }}</dt>
          <dd>{{ w.lastRun?.mode ?? '—' }} · {{ 'security.expected' | translate: { mode: w.expectedMode } }}</dd>
          <dt>{{ 'security.firstSeen' | translate }}</dt>
          <dd class="ds-tabular">{{ w.firstSeenAt | date: 'dd.MM.yyyy HH:mm' }}</dd>
          <dt>{{ 'security.lastReport' | translate }}</dt>
          <dd class="ds-tabular">{{ (w.lastReportAt | date: 'dd.MM.yyyy HH:mm') || '—' }}</dd>
          <dt>{{ 'security.col.errors30d' | translate }}</dt>
          <dd class="ds-tabular">{{ w.errors30d }} · {{ 'security.runs30d' | translate: { n: w.runs30d } }}</dd>
          @if (w.lastRun?.osVersion || w.lastRun?.scriptVersion) {
            <dt>{{ 'security.versions' | translate }}</dt>
            <dd class="ds-mono">{{ w.lastRun?.osVersion }} · {{ w.lastRun?.scriptVersion }}</dd>
          }
          @if (w.note && !canEdit()) {
            <dt>{{ 'security.note' | translate }}</dt>
            <dd>{{ w.note }}</dd>
          }
        </dl>

        @if (canEdit()) {
          <ds-section class="wd__edit-section" [heading]="'security.settings' | translate">
            <div class="wd__edit">
              <ds-select [label]="'security.state' | translate" [help]="'fieldHelp.security.state' | translate"
                         [options]="stateOptions()" [ngModel]="editState()" (ngModelChange)="editState.set($event)" />
              <ds-select [label]="'security.expectedMode' | translate" [help]="'fieldHelp.security.expectedMode' | translate"
                         [options]="modeOptions" [ngModel]="editMode()" (ngModelChange)="editMode.set($event)" />
              <ds-input class="wd__note" [label]="'security.note' | translate" [help]="'fieldHelp.security.note' | translate"
                        [maxlength]="500" [ngModel]="editNote()" (ngModelChange)="editNote.set($event)" />
              <ds-button variant="primary" size="sm" [loading]="saving()" (click)="save()">{{ 'common.save' | translate }}</ds-button>
            </div>
          </ds-section>
        }

        <ds-section [heading]="'security.history' | translate">
          @if (runs().length === 0) {
            <p class="wd__muted">{{ 'security.noRuns' | translate }}</p>
          } @else {
            <ds-card class="wd__desktop" padding="none">
              <table class="ds-table">
                <thead>
                  <tr>
                    <th>{{ 'security.run.started' | translate }}</th>
                    <th>{{ 'security.run.trigger' | translate }}</th>
                    <th>{{ 'security.col.mode' | translate }}</th>
                    <th>{{ 'security.run.user' | translate }}</th>
                    <th class="wd__num">{{ 'security.run.profiles' | translate }}</th>
                    <th class="wd__num">{{ 'security.run.deleted' | translate }}</th>
                    <th class="wd__num">{{ 'security.run.wouldDelete' | translate }}</th>
                    <th class="wd__num">{{ 'security.run.size' | translate }}</th>
                    <th class="wd__num">{{ 'security.run.errors' | translate }}</th>
                    <th class="wd__num">{{ 'security.run.skipped' | translate }}</th>
                    <th class="wd__num">{{ 'security.run.duration' | translate }}</th>
                    <th>{{ 'security.run.boot' | translate }}</th>
                  </tr>
                </thead>
                <tbody>
                  @for (r of runs(); track r.runId) {
                    <tr>
                      <td class="ds-tabular">{{ r.startedAt | date: 'dd.MM.yyyy HH:mm' }}</td>
                      <td>{{ ('security.trigger.' + r.trigger) | translate }}</td>
                      <td [class.wd__warn]="r.mode !== w.expectedMode">{{ r.mode }}</td>
                      <td class="wd__sub">{{ r.user || '—' }}</td>
                      <td class="wd__num ds-tabular">{{ r.profiles }}</td>
                      <td class="wd__num ds-tabular">{{ r.deleted }}</td>
                      <td class="wd__num ds-tabular">{{ r.wouldDelete }}</td>
                      <td class="wd__num ds-tabular">{{ size(r).value }} {{ ('security.units.' + size(r).unit) | translate }}</td>
                      <td class="wd__num ds-tabular" [class.wd__warn]="r.errors > 0">{{ r.errors }}</td>
                      <td class="wd__num ds-tabular">{{ r.skipped }}</td>
                      <td class="wd__num ds-tabular">{{ 'security.seconds' | translate: { n: seconds(r) } }}</td>
                      <td class="wd__sub ds-tabular">{{ (r.bootTime | date: 'dd.MM HH:mm') || '—' }}</td>
                    </tr>
                  }
                </tbody>
              </table>
            </ds-card>

            <ul class="wd__mobile">
              @for (r of runs(); track r.runId) {
                <li>
                  <ds-card padding="md">
                    <div class="wd__card-head">
                      <span class="ds-tabular">{{ r.startedAt | date: 'dd.MM.yyyy HH:mm' }}</span>
                      <span>{{ ('security.trigger.' + r.trigger) | translate }}</span>
                    </div>
                    <dl class="wd__dl">
                      <dt>{{ 'security.col.mode' | translate }}</dt>
                      <dd [class.wd__warn]="r.mode !== w.expectedMode">{{ r.mode }}</dd>
                      <dt>{{ r.mode === 'Clean' ? ('security.run.deleted' | translate) : ('security.run.wouldDelete' | translate) }}</dt>
                      <dd class="ds-tabular">{{ r.mode === 'Clean' ? r.deleted : r.wouldDelete }} · {{ size(r).value }} {{ ('security.units.' + size(r).unit) | translate }}</dd>
                      <dt>{{ 'security.run.errors' | translate }}</dt>
                      <dd class="ds-tabular" [class.wd__warn]="r.errors > 0">{{ r.errors }}</dd>
                    </dl>
                  </ds-card>
                </li>
              }
            </ul>
          }
        </ds-section>
      } @else {
        <p class="wd__muted">{{ 'common.loading' | translate }}</p>
      }
      }
    </div>
  `,
  styles: [`
    .wd { padding: 1rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1280px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .wd { padding: 1.5rem 2rem; } }
    .wd__head { display: flex; align-items: center; gap: 0.5rem; min-width: 0; }
    .wd__title { margin: 0; overflow-wrap: anywhere; }
    .wd__back {
      display: inline-grid; place-items: center; width: 2.5rem; height: 2.5rem; flex: none;
      border-radius: var(--radius-md); color: var(--text-secondary);
    }
    .wd__back:hover { background: var(--surface-sunken); color: var(--text-primary); }
    .wd__back:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .wd__state {
      display: flex; flex-direction: column; align-items: center; gap: 0.75rem;
      margin: 0; padding: 1.5rem 0; text-align: center; color: var(--text-secondary);
    }
    .wd__flags { display: flex; flex-wrap: wrap; gap: 0.375rem; }
    .wd__dl { display: grid; grid-template-columns: auto 1fr; gap: 0.25rem 1rem; margin: 0; font-size: 0.875rem; }
    .wd__dl dt { color: var(--text-secondary); }
    .wd__dl dd { margin: 0; overflow-wrap: anywhere; }
    .wd__edit { display: flex; flex-direction: column; gap: 0.75rem; }
    @media (min-width: 768px) {
      .wd__edit { flex-direction: row; align-items: flex-end; flex-wrap: wrap; }
      .wd__edit > ds-select { width: 12rem; }
      .wd__note { flex: 1 1 18rem; }
    }
    .wd__muted { margin: 0; color: var(--text-muted); }
    .wd__sub { color: var(--text-secondary); font-size: 0.8125rem; }
    .wd__num { text-align: right; white-space: nowrap; }
    .wd__warn { color: var(--status-blocked-fg); font-weight: 600; }
    .wd__desktop { display: none; }
    .wd__mobile { display: flex; flex-direction: column; gap: 0.625rem; list-style: none; margin: 0; padding: 0; }
    .wd__card-head { display: flex; justify-content: space-between; gap: 0.5rem; margin-bottom: 0.5rem; font-weight: 500; }
    @media (min-width: 768px) {
      .wd__desktop { display: block; overflow-x: auto; }
      .wd__mobile { display: none; }
    }
  `],
})
export class WorkstationComponent implements OnInit {
  private readonly store = inject(WorkstationsStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);

  /** The route's :computer. */
  readonly computer = input.required<string>();

  protected readonly pc = signal<WorkstationStatus | null>(null);
  protected readonly runs = signal<CleanupRun[]>([]);
  protected readonly canEdit = signal(false);
  protected readonly failed = signal(false);
  protected readonly notFound = signal(false);
  protected readonly saving = signal(false);

  protected readonly editState = signal('active');
  protected readonly editMode = signal<string>('Clean');
  protected readonly editNote = signal('');

  protected readonly modeOptions: DsSelectOption[] = [
    { value: 'Clean', label: 'Clean' },
    { value: 'DryRun', label: 'DryRun' },
  ];
  protected readonly stateOptions = signal<DsSelectOption[]>([]);

  protected readonly flagLabel = flagText;
  protected readonly size = (r: CleanupRun) => bytesParts(r.bytes);
  protected readonly seconds = runSeconds;

  ngOnInit(): void {
    this.stateOptions.set([
      { value: 'active', label: this.translate.instant('security.active') },
      { value: 'retired', label: this.translate.instant('security.retired') },
    ]);
    this.store.get(this.computer()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => {
        this.runs.set(r.runs);
        this.canEdit.set(r.canEdit);
        this.show(r.workstation);
      },
      error: (e) => {
        this.notFound.set(e?.status === 404);
        this.failed.set(true);
      },
    });
  }

  save(): void {
    const w = this.pc();
    if (!w) return;
    this.saving.set(true);
    this.store.patch(w.computer, {
      active: this.editState() === 'active',
      expectedMode: this.editMode() as CleanupMode,
      note: this.editNote(),
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (r) => {
        this.saving.set(false);
        this.show(r.workstation);
        this.toast.success(this.translate.instant('security.saved'));
      },
      error: () => {
        this.saving.set(false);
        this.toast.danger(this.translate.instant('security.saveFailed'));
      },
    });
  }

  private show(w: WorkstationStatus): void {
    this.pc.set(w);
    this.editState.set(w.active ? 'active' : 'retired');
    this.editMode.set(w.expectedMode);
    this.editNote.set(w.note ?? '');
  }
}
