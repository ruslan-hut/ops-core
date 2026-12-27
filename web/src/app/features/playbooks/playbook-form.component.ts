import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { PlaybooksStore, PlaybookCreate, PlaybookPatch } from '../../state/playbooks.store';
import { UsersStore } from '../../state/users.store';
import { OrgStore } from '../../state/org.store';
import { PlaybookStep, Priority } from '../../shared/models';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { DsSelectOption, FieldHelpDirective, HelpTipComponent, SelectComponent } from '../../../ui';

interface StepDraft {
  /** Existing step id round-trips on edit so the server preserves DAG
   *  references; new steps leave it empty and the server stamps one. */
  id?: string;
  title: string;
  description: string;
  offsetDays: number;
  durationDays: number;
  /** Legacy process-role code — carried through untouched so an old step
   *  keeps its per-role key until someone picks a position for it. */
  ownerRole: string;
  /** 1C position picked from the org tree. */
  ownerUnitId: string;
  defaultResponsibleEmail: string;
  priority: Priority;
  /** Step ids this step waits on. Carried through untouched — the form has
   *  no editor for it, but dropping it here would erase the dependency
   *  graph on every save. */
  dependsOn: string[];
}

/**
 * Dedicated create/edit screen for a playbook (routes /playbooks/new and
 * /playbooks/:id/edit). Mirrors the users/:id pattern: one component
 * handles both flows, distinguished by the presence of the :id param.
 *
 * On submit, the create path uses PlaybooksStore.create; the edit path
 * uses PlaybooksStore.patch. Either way the user lands back on
 * /playbooks afterwards, where the realtime hub keeps the list current.
 */
@Component({
  selector: 'op-playbook-form',
  standalone: true,
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    FormsModule, RouterLink, TranslateModule,
    ButtonComponent, CardComponent, IconComponent, SectionComponent, EyebrowComponent,
    FieldHelpDirective, HelpTipComponent, SelectComponent,
  ],
  template: `
<div class="pbf">
  <header class="pbf__head">
    <div>
      <ds-eyebrow domain="process" />
      <h1 class="ds-h1 pbf__title">
        {{ (isEdit() ? 'playbooks.edit' : 'playbooks.new') | translate }}
      </h1>
    </div>
    <ds-button variant="ghost" size="sm" routerLink="/playbooks">
      <ds-icon ds-button-leading name="arrow_back" [size]="16" />
      {{ 'common.back' | translate }}
    </ds-button>
  </header>

  @if (loading()) {
    <ds-card padding="lg">
      <p class="pbf__empty">
        <ds-icon name="hourglass_empty" [size]="32" />
        <span>{{ 'common.loading' | translate }}</span>
      </p>
    </ds-card>
  } @else if (notFound()) {
    <ds-card padding="lg">
      <p class="pbf__empty">
        <ds-icon name="error_outline" [size]="32" />
        <span>{{ 'playbooks.notFound' | translate }}</span>
      </p>
    </ds-card>
  } @else {
    <form (submit)="submit($event)" class="pbf__form">
      <ds-section [heading]="'playbooks.fields.name' | translate">
        <ds-card>
          <div class="pbf__row pbf__row--2">
            <label class="pbf__field">
              <span class="ds-caption">{{ 'playbooks.fields.name' | translate }} *</span>
              <input required [(ngModel)]="f.name" name="name" class="pbf__input"
                [placeholder]="'playbooks.fields.namePlaceholder' | translate" />
              <p class="ds-hint">{{ 'playbooks.hints.name' | translate }}</p>
            </label>
            <label class="pbf__field">
              <span class="ds-caption">{{ 'playbooks.fields.description' | translate }}</span>
              <input [(ngModel)]="f.description" name="desc" class="pbf__input" />
              <p class="ds-hint">{{ 'playbooks.hints.description' | translate }}</p>
            </label>
          </div>
        </ds-card>
      </ds-section>

      <ds-section [heading]="'playbooks.steps.title' | translate"
        [eyebrow]="stepCountLabel()">
        <ds-card>
          <p class="ds-hint pbf__steps-hint">{{ 'playbooks.hints.steps' | translate }}</p>
          @if (f.steps.length === 0) {
            <p class="pbf__empty pbf__empty--inline">
              <ds-icon name="info" [size]="20" />
              <span>{{ 'playbooks.steps.empty' | translate }}</span>
            </p>
          }

          <!-- Column captions. Desktop gets one header row over the grid; the
               stacked mobile layout repeats the caption above each field
               instead. The numeric fields default to 0/1, so a placeholder
               alone never shows and can't be the label. -->
          @if (f.steps.length > 0) {
            <div class="pbf__step-head ds-caption" aria-hidden="true">
              <span>#</span>
              <span>{{ 'playbooks.steps.fields.title' | translate }}<ds-help-tip [text]="'fieldHelp.playbooks.step.title' | translate" [focusable]="false" /></span>
              <span>{{ 'playbooks.steps.fields.offset' | translate }}<ds-help-tip [text]="'fieldHelp.playbooks.step.offset' | translate" [focusable]="false" /></span>
              <span>{{ 'playbooks.steps.fields.duration' | translate }}<ds-help-tip [text]="'fieldHelp.playbooks.step.duration' | translate" [focusable]="false" /></span>
              <span>{{ 'playbooks.steps.fields.role' | translate }}<ds-help-tip [text]="'fieldHelp.playbooks.step.role' | translate" [focusable]="false" /></span>
              <span>{{ 'playbooks.steps.fields.defaultResponsible' | translate }}<ds-help-tip [text]="'fieldHelp.playbooks.step.defaultResponsible' | translate" [focusable]="false" /></span>
              <span>{{ 'task.fields.priority' | translate }}<ds-help-tip [text]="'createTask.hints.priority' | translate" [focusable]="false" /></span>
              <span></span>
            </div>
          }

          @for (s of f.steps; track $index; let i = $index) {
            <div class="pbf__step-row">
              <span class="pbf__step-num ds-tabular">{{ i + 1 }}</span>
              <label class="pbf__cell" [dsFieldHelp]="'fieldHelp.playbooks.step.title' | translate">
                <span class="pbf__cell-label ds-caption" aria-hidden="true">{{ 'playbooks.steps.fields.title' | translate }}<ds-help-tip /></span>
                <input [(ngModel)]="s.title" [name]="'st_' + i" class="pbf__input pbf__input--step-title"
                  [attr.aria-label]="'playbooks.steps.fields.title' | translate"
                  [placeholder]="'playbooks.steps.titlePlaceholder' | translate" />
              </label>
              <label class="pbf__cell" [dsFieldHelp]="'fieldHelp.playbooks.step.offset' | translate">
                <span class="pbf__cell-label ds-caption" aria-hidden="true">{{ 'playbooks.steps.fields.offset' | translate }}<ds-help-tip /></span>
                <input type="number" [(ngModel)]="s.offsetDays" [name]="'so_' + i" class="pbf__input pbf__input--num"
                  min="0" [attr.aria-label]="'playbooks.steps.fields.offset' | translate" />
              </label>
              <label class="pbf__cell" [dsFieldHelp]="'fieldHelp.playbooks.step.duration' | translate">
                <span class="pbf__cell-label ds-caption" aria-hidden="true">{{ 'playbooks.steps.fields.duration' | translate }}<ds-help-tip /></span>
                <input type="number" [(ngModel)]="s.durationDays" [name]="'sd_' + i" class="pbf__input pbf__input--num"
                  min="0" [attr.aria-label]="'playbooks.steps.fields.duration' | translate" />
              </label>
              <label class="pbf__cell" [dsFieldHelp]="'fieldHelp.playbooks.step.role' | translate">
                <span class="pbf__cell-label ds-caption" aria-hidden="true">{{ 'playbooks.steps.fields.role' | translate }}<ds-help-tip /></span>
                <ds-select [options]="positionOptions()" [clearable]="true"
                  [(ngModel)]="s.ownerUnitId" [name]="'sou_' + i"
                  [placeholder]="(s.ownerRole && !s.ownerUnitId
                    ? 'playbooks.steps.fields.legacyRole'
                    : 'playbooks.steps.fields.rolePlaceholder') | translate: { code: s.ownerRole }"
                  [ariaLabel]="'playbooks.steps.fields.role' | translate" />
              </label>
              <label class="pbf__cell" [dsFieldHelp]="'fieldHelp.playbooks.step.defaultResponsible' | translate">
                <span class="pbf__cell-label ds-caption" aria-hidden="true">{{ 'playbooks.steps.fields.defaultResponsible' | translate }}<ds-help-tip /></span>
                <select [(ngModel)]="s.defaultResponsibleEmail" [name]="'sdr_' + i" class="pbf__input pbf__input--user"
                  [attr.aria-label]="'playbooks.steps.fields.defaultResponsible' | translate">
                  <option value="">{{ 'playbooks.steps.fields.defaultResponsiblePlaceholder' | translate }}</option>
                  @for (u of users(); track u.id) {
                    <option [value]="u.email">{{ u.name || u.email }}</option>
                  }
                </select>
              </label>
              <label class="pbf__cell" [dsFieldHelp]="'createTask.hints.priority' | translate">
                <span class="pbf__cell-label ds-caption" aria-hidden="true">{{ 'task.fields.priority' | translate }}<ds-help-tip /></span>
                <select [(ngModel)]="s.priority" [name]="'sp_' + i" class="pbf__input pbf__input--prio"
                  [attr.aria-label]="'task.fields.priority' | translate">
                  <option value="low">{{ 'task.priority.low' | translate }}</option>
                  <option value="medium">{{ 'task.priority.medium' | translate }}</option>
                  <option value="high">{{ 'task.priority.high' | translate }}</option>
                  <option value="critical">{{ 'task.priority.critical' | translate }}</option>
                </select>
              </label>
              <button type="button" class="pbf__del-step" (click)="removeStep(i)"
                [attr.aria-label]="'common.remove' | translate"
                [title]="'common.remove' | translate">
                <ds-icon name="remove_circle_outline" [size]="16" />
              </button>
            </div>
          }

          <div class="pbf__add-step-action">
            <ds-button type="button" variant="secondary" size="sm" (click)="addBlankStep()">
              <ds-icon ds-button-leading name="add" [size]="16" />
              {{ 'playbooks.steps.add' | translate }}
            </ds-button>
          </div>
        </ds-card>
      </ds-section>

      @if (errMsg()) {
        <div class="pbf__error">
          <ds-icon name="error" [size]="16" />
          <span>{{ errMsg() }}</span>
        </div>
      }
      <div class="pbf__actions">
        <ds-button type="submit" variant="primary" [loading]="busy()">
          {{ 'common.save' | translate }}
        </ds-button>
        <ds-button type="button" variant="ghost" routerLink="/playbooks">
          {{ 'common.cancel' | translate }}
        </ds-button>
      </div>
    </form>
  }
</div>
  `,
  styles: [`
    .pbf { padding: 1.25rem; display: flex; flex-direction: column; gap: 1rem; max-width: 1100px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .pbf { padding: 2rem; } }
    .pbf__head { display: flex; flex-wrap: wrap; align-items: flex-start; justify-content: space-between; gap: 0.75rem 1rem; }
    .pbf__title { margin: 0; }
    .pbf__form { display: flex; flex-direction: column; gap: 1rem; }
    .pbf__row { display: grid; gap: 0.75rem; }
    .pbf__row--2 { grid-template-columns: 1fr 1fr; }
    @media (max-width: 480px) { .pbf__row--2 { grid-template-columns: 1fr; } }
    .pbf__field { display: flex; flex-direction: column; gap: 0.25rem; }
    .pbf__input {
      height: 2.25rem; padding: 0 0.75rem;
      border: 1px solid var(--border-default);
      border-radius: var(--radius-sm);
      background: var(--surface-canvas); color: var(--text-primary);
      font-size: 0.875rem; font-family: inherit;
      width: 100%; box-sizing: border-box;
    }
    .pbf__input:focus { outline: 2px solid var(--accent); outline-offset: 1px; }
    .pbf__muted { color: var(--text-muted); }
    .pbf__steps-hint { padding: 0 0 0.5rem; }

    /* Editable step row — same grid as the add-step row in the legacy form,
       extended with a leading "#" column so the step number is visible. The
       header row shares the track list so captions sit over their inputs. */
    .pbf__step-row, .pbf__step-head {
      display: grid;
      grid-template-columns: 1.5rem 1.4fr 0.6fr 0.6fr 1.1fr 1fr 0.8fr 1.75rem;
      gap: 0.375rem;
      align-items: center;
    }
    .pbf__step-row {
      padding: 0.5rem 0;
      border-bottom: 1px solid var(--border-subtle);
    }
    .pbf__step-row:last-of-type { border-bottom: none; }
    .pbf__step-head {
      padding: 0 0 0.25rem;
      color: var(--text-muted);
      border-bottom: 1px solid var(--border-subtle);
    }
    .pbf__step-head span:first-child { text-align: right; }
    .pbf__cell { display: flex; flex-direction: column; gap: 0.25rem; min-width: 0; }
    .pbf__cell-label { display: none; color: var(--text-muted); }
    @media (max-width: 1099.98px) {
      .pbf__step-head { display: none; }
      .pbf__cell-label { display: block; }
      .pbf__step-row {
        grid-template-columns: 1fr;
        padding: 0.75rem 0;
        gap: 0.5rem;
      }
      .pbf__step-row .pbf__step-num {
        font-weight: 600; color: var(--text-secondary);
        text-align: left;
      }
    }
    .pbf__step-num {
      color: var(--text-muted);
      font-size: 0.875rem;
      text-align: right;
    }
    .pbf__del-step {
      background: none; border: none; cursor: pointer;
      color: var(--text-muted); padding: 0.25rem;
      border-radius: var(--radius-sm); display: inline-flex;
      justify-self: center;
    }
    .pbf__del-step:hover { color: var(--status-blocked-fg); background: var(--surface-sunken); }
    .pbf__input--num { text-align: right; }

    .pbf__add-step-action {
      padding: 0.625rem 0 0;
      margin-top: 0.25rem;
      border-top: 1px solid var(--border-subtle);
    }

    .pbf__actions { display: flex; gap: 0.5rem; }
    .pbf__error {
      display: flex; align-items: center; gap: 0.375rem;
      color: var(--status-blocked-fg); font-size: 0.8125rem;
    }
    .pbf__empty {
      display: flex; flex-direction: column; align-items: center;
      gap: 0.5rem; padding: 2rem;
      color: var(--text-muted); font-size: 0.875rem;
    }
    .pbf__empty--inline {
      flex-direction: row; padding: 1rem 0;
      border-bottom: 1px solid var(--border-subtle);
    }
  `],
})
export class PlaybookFormComponent implements OnInit {
  private readonly store = inject(PlaybooksStore);
  private readonly usersStore = inject(UsersStore);
  private readonly org = inject(OrgStore);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly toast = inject(ToastService);

  protected readonly users = this.usersStore.users;

  /** Steps are owned by a 1C position — the same list the responsibility
   *  matrix picks owners from. Inactive posts stay listed (muted) so a step
   *  pointing at one still shows its name instead of a blank. */
  protected readonly positionOptions = computed<DsSelectOption[]>(() =>
    this.org.units()
      .filter((u) => u.kind === 'position')
      .map((u) => ({ value: u.id, label: u.name, hint: u.path, inactive: !u.active }))
  );

  protected readonly playbookId = signal<string | null>(null);
  protected readonly loading = signal(false);
  protected readonly notFound = signal(false);
  protected readonly busy = signal(false);
  protected readonly errMsg = signal('');

  protected readonly isEdit = computed(() => this.playbookId() !== null);
  /** A method, not a computed(): `f` is a plain field, so a computed would
   *  capture the first length and never recompute. */
  protected stepCountLabel(): string { return String(this.f.steps.length); }

  f: { name: string; description: string; steps: StepDraft[] } = this.blankForm();

  ngOnInit(): void {
    if (this.usersStore.users().length === 0) {
      this.usersStore.load().subscribe({ error: () => {/* empty picker is fine */} });
    }
    this.org.ensureLoaded().subscribe({ error: () => {/* empty picker is fine */} });

    const id = this.route.snapshot.paramMap.get('id');
    if (id == null) {
      // /playbooks/new
      this.playbookId.set(null);
      return;
    }
    this.playbookId.set(id);
    this.loading.set(true);
    this.store.load().subscribe({
      next: () => {
        const p = this.store.list().find((x) => x.id === id);
        this.loading.set(false);
        if (!p) {
          this.notFound.set(true);
          return;
        }
        this.f = {
          name: p.name,
          description: p.description ?? '',
          steps: p.steps.map((s) => ({
            id: s.id,
            title: s.title,
            description: s.description ?? '',
            offsetDays: s.offsetDays,
            durationDays: s.durationDays,
            ownerRole: s.ownerRole ?? '',
            ownerUnitId: s.ownerUnitId ?? '',
            defaultResponsibleEmail: s.defaultResponsible?.email ?? '',
            priority: s.priority,
            dependsOn: [...(s.dependsOn ?? [])],
          })),
        };
      },
      error: () => { this.loading.set(false); this.notFound.set(true); },
    });
  }

  protected addBlankStep(): void {
    this.f.steps = [...this.f.steps, this.blankStep()];
  }

  protected removeStep(i: number): void {
    this.f.steps = this.f.steps.filter((_, idx) => idx !== i);
  }

  protected userNameByEmail(email?: string): string {
    if (!email) return '';
    const u = this.users().find((x) => x.email === email);
    return u?.name || u?.email || email;
  }

  protected submit(e: Event): void {
    e.preventDefault();
    if (!this.f.name.trim()) {
      this.errMsg.set(this.translate.instant('errors.requiredField', {
        field: this.translate.instant('playbooks.fields.name'),
      }));
      return;
    }
    this.busy.set(true);
    this.errMsg.set('');

    const id = this.playbookId();
    if (id) {
      const payload: PlaybookPatch = {
        name: this.f.name.trim(),
        description: this.f.description.trim(),
        steps: this.toWireSteps(/*keepIds*/ true),
      };
      this.store.patch(id, payload).subscribe({
        next: () => {
          this.busy.set(false);
          this.toast.success(this.translate.instant('playbooks.toast.updated'));
          this.router.navigate(['/playbooks']);
        },
        error: () => {
          this.busy.set(false);
          this.errMsg.set(this.translate.instant('common.error'));
        },
      });
    } else {
      const payload: PlaybookCreate = {
        name: this.f.name.trim(),
        description: this.f.description.trim() || undefined,
        steps: this.toWireSteps(/*keepIds*/ false),
      };
      this.store.create(payload).subscribe({
        next: () => {
          this.busy.set(false);
          this.toast.success(this.translate.instant('playbooks.toast.created'));
          this.router.navigate(['/playbooks']);
        },
        error: () => {
          this.busy.set(false);
          this.errMsg.set(this.translate.instant('common.error'));
        },
      });
    }
  }

  /** Build the wire-format step list. Drops rows the user added but never
   *  filled in (empty title) so the server never sees a half-form row. On
   *  edit the existing ids round-trip so the server keeps stable identities
   *  (and downstream DAG references) through the patch; on create the
   *  server stamps fresh ids. */
  private toWireSteps(keepIds: boolean): Omit<PlaybookStep, 'order'>[] {
    const kept = this.f.steps.filter((s) => s.title.trim() !== '');
    // Dependencies survive only between steps that are still being sent:
    // a removed (or blanked) step can't be waited on. On create the ids are
    // fresh server-side, so there is nothing to point at yet.
    const liveIds = new Set(kept.map((s) => s.id).filter((x): x is string => !!x));
    return kept
      .map((s) => {
        const dr = this.userNameByEmail(s.defaultResponsibleEmail);
        const out: Omit<PlaybookStep, 'order'> = {
          id: keepIds ? (s.id ?? '') : '',
          title: s.title.trim(),
          description: s.description || undefined,
          offsetDays: +s.offsetDays,
          durationDays: +s.durationDays,
          ownerRole: s.ownerRole || undefined,
          ownerUnitId: s.ownerUnitId || undefined,
          priority: s.priority,
          defaultResponsible: s.defaultResponsibleEmail
            ? { email: s.defaultResponsibleEmail, name: dr }
            : undefined,
          dependsOn: keepIds ? s.dependsOn.filter((d) => liveIds.has(d) && d !== s.id) : [],
        };
        return out;
      });
  }

  private blankForm() {
    return { name: '', description: '', steps: [] as StepDraft[] };
  }
  private blankStep(): StepDraft {
    return {
      title: '', description: '', offsetDays: 0, durationDays: 1,
      ownerRole: '', ownerUnitId: '', defaultResponsibleEmail: '', priority: 'medium',
      dependsOn: [],
    };
  }
}
