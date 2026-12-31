import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { TranslationService } from '../../core/i18n/translation.service';
import { bindQueryParams } from '../../core/list-query';
import { SegComponent } from '../../../ui/primitives/seg.component';
import type { DsSegOption } from '../../../ui/primitives/seg.component';
import { ToolbarComponent } from '../../../ui/primitives/toolbar.component';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { TemplatesStore } from '../../state/templates.store';
import { SessionStore } from '../../state/session.store';
import { PRIORITIES, Priority, Template } from '../../shared/models';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { ToastService } from '../../../ui/primitives/toast.service';

import { FieldHelpDirective, HelpTipComponent, SearchBoxComponent } from '../../../ui';
import { matchesQuery } from '../../../ui/search';

import { LibraryViewHost, ownedBy } from '../library/library.view';

@Component({
  selector: 'op-templates',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    LiveDatePipe, SegComponent, ToolbarComponent,
    FormsModule, TranslateModule,
    CardComponent, ButtonComponent, ChipComponent, IconComponent, ModalComponent,
    FieldHelpDirective, HelpTipComponent, SearchBoxComponent,
  ],
  template: `
    <div class="tpl">
      <!-- The page header belongs to the Library screen that hosts this view. -->

      <ds-toolbar class="ds-tb--stack">
        <span ngProjectAs="[ds-toolbar-scope]" class="tpl__scope">
          <ds-seg [inline]="true" [options]="scopeOptions()"
                  [value]="onlyMine() ? 'mine' : 'all'"
                  [ariaLabel]="'library.scope.label' | translate"
                  (change)="onlyMine.set($event === 'mine')" />
          <ds-help-tip class="ds-hide-phone" [text]="'fieldHelp.templates.onlyMine' | translate" />
        </span>
        <ds-search-box size="toolbar" [(value)]="query"
                       [placeholder]="'templates.search.placeholder' | translate" />
      </ds-toolbar>

      @if (loadFailed() && templates.list().length) {
        <div role="alert" class="ds-body-sm">
          {{ 'library.stale' | translate }}
          <ds-button size="sm" variant="secondary" (click)="reload()">{{ 'errors.retry' | translate }}</ds-button>
        </div>
      }

      @if (loading()) {
        <p class="ds-body-sm tpl__loading">{{ 'common.loading' | translate }}</p>
      } @else if (loadFailed() && !templates.list().length) {
        <!-- Not the "no templates yet" card: we never got an answer. -->
        <ds-card padding="lg">
          <div class="tpl__empty" role="alert">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'errors.unreachable' | translate }}</span>
            <ds-button variant="secondary" size="sm" (click)="reload()">
              <ds-icon ds-button-leading name="refresh" [size]="16" />
              {{ 'errors.retry' | translate }}
            </ds-button>
          </div>
        </ds-card>
      } @else if (!visible().length) {
        <ds-card padding="none">
          <div class="tpl__empty">
            <ds-icon name="folder_open" [size]="32" />
            <span>{{ emptyKey() | translate }}</span>
            @if (!templates.list().length) {
              <p class="tpl__hint ds-hint">{{ 'templates.hint' | translate }}</p>
            } @else if (onlyMine()) {
              <ds-button variant="secondary" size="sm" (click)="onlyMine.set(false)">{{ 'library.showAll' | translate }}</ds-button>
            }
          </div>
        </ds-card>
      } @else {
        <div class="lib-list">
          <div class="tpl__desktop ds-table-wrap ds-table-wrap--fit">
            <table class="ds-table">
              <thead>
                <tr>
                  <th>{{ 'templates.fields.name' | translate }}</th>
                  <th class="ds-table__p2">{{ 'templates.fields.process' | translate }}</th>
                  <th>{{ 'templates.fields.priority' | translate }}</th>
                  <th class="ds-table__num ds-table__p2">{{ 'templates.fields.stepsCount' | translate }}</th>
                  <th class="ds-table__p2">{{ 'templates.fields.author' | translate }}</th>
                  <th class="ds-table__p2">{{ 'templates.fields.created' | translate }}</th>
                  <th scope="col" class="lib-actions">{{ 'library.actions' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (t of visible(); track t.id) {
                  <tr>
                    <td class="tpl__name">
                      {{ t.name }}
                      <span class="ds-table__folded">
                        @if (t.processName) { {{ t.processName }} · }
                        {{ 'templates.fields.stepsCount' | translate }}: {{ t.steps.length }} · {{ t.createdBy }} · {{ t.createdAt | date:'d MMM, HH:mm' }}
                      </span>
                    </td>
                    <td class="tpl__muted ds-table__p2">{{ t.processName || '—' }}</td>
                    <td>
                      <ds-chip variant="priority" [token]="t.priority" size="sm">
                        {{ ('task.priority.' + t.priority) | translate }}
                      </ds-chip>
                    </td>
                    <td class="ds-table__num ds-table__p2">{{ t.steps.length }}</td>
                    <td class="tpl__muted ds-table__p2">{{ t.createdBy }}</td>
                    <td class="tpl__muted ds-table__p2">{{ t.createdAt | date:'d MMM, HH:mm' }}</td>
                    <td>
                      <div class="tpl__actions">
                        <ds-button variant="secondary" size="sm" (click)="useTemplate(t)" [ariaLabel]="('templates.use' | translate) + ' ' + t.name">
                          <ds-icon ds-button-leading name="add_task" [size]="16" />
                          {{ 'templates.use' | translate }}
                        </ds-button>
                        @if (canManage(t.createdBy)) {
                          <ds-button variant="ghost" size="sm" (click)="openEdit(t)" [ariaLabel]="('common.edit' | translate) + ' ' + t.name" [title]="'common.edit' | translate">
                            <ds-icon ds-button-leading name="edit" [size]="16" />
                            <span class="ds-table__p3">{{ 'common.edit' | translate }}</span>
                          </ds-button>
                          <ds-button variant="ghost" size="sm" (click)="remove(t)" [ariaLabel]="('common.delete' | translate) + ' ' + t.name" [title]="'common.delete' | translate">
                            <ds-icon ds-button-leading name="delete" [size]="16" />
                            <span class="ds-table__p3">{{ 'common.delete' | translate }}</span>
                          </ds-button>
                        }
                      </div>
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
          <div class="tpl__mobile">
            @for (t of visible(); track t.id) {
              <ds-card padding="md">
                <div class="tpl__card-head">
                  <div class="tpl__card-name">{{ t.name }}</div>
                  <ds-chip variant="priority" [token]="t.priority" size="sm">
                    {{ ('task.priority.' + t.priority) | translate }}
                  </ds-chip>
                </div>
                @if (t.processName) {
                  <div class="tpl__card-process">{{ t.processName }}</div>
                }
                <dl class="tpl__card-grid">
                  <dt>{{ 'templates.fields.stepsCount' | translate }}</dt>
                  <dd class="ds-tabular">{{ t.steps.length }}</dd>
                  <dt>{{ 'templates.fields.author' | translate }}</dt>
                  <dd>{{ t.createdBy }}</dd>
                  <dt>{{ 'templates.fields.created' | translate }}</dt>
                  <dd>{{ t.createdAt | date:'d MMM, HH:mm' }}</dd>
                </dl>
                <div class="tpl__card-actions">
                  <ds-button variant="secondary" size="sm" (click)="useTemplate(t)" [ariaLabel]="('templates.use' | translate) + ' ' + t.name">
                    <ds-icon ds-button-leading name="add_task" [size]="16" />
                    {{ 'templates.use' | translate }}
                  </ds-button>
                  @if (canManage(t.createdBy)) {
                    <ds-button variant="ghost" size="sm" (click)="openEdit(t)" [ariaLabel]="('common.edit' | translate) + ' ' + t.name">
                      <ds-icon ds-button-leading name="edit" [size]="16" />
                      {{ 'common.edit' | translate }}
                    </ds-button>
                    <ds-button variant="ghost" size="sm" (click)="remove(t)" [ariaLabel]="('common.delete' | translate) + ' ' + t.name">
                      <ds-icon ds-button-leading name="delete" [size]="16" />
                      {{ 'common.delete' | translate }}
                    </ds-button>
                  }
                </div>
              </ds-card>
            }
          </div>
        </div>
      }

      <!-- Edit modal — opens when editing(); contents driven by form{} -->
      <ds-modal #editor [confirmClose]="!saving() && dirty()" [open]="editing() !== null" size="md" (closed)="closeEdit()"
                [ariaLabel]="(editing() === 'new' ? 'templates.newTemplate' : 'templates.edit.title') | translate">
        @if (editing()) {
          <div class="tpl__modal">
            <h2 class="ds-h2 tpl__modal-title">{{ (editing() === 'new' ? 'templates.newTemplate' : 'templates.edit.title') | translate }}</h2>
            <form (submit)="submitEdit(); $event.preventDefault()" class="tpl__form">
              <fieldset class="tpl__form" [disabled]="saving()">
                <label class="tpl__form-row" [dsFieldHelp]="'fieldHelp.templates.name' | translate">
                  <span class="ds-caption">{{ 'templates.fields.name' | translate }} *<ds-help-tip /></span>
                  <input type="text" class="tpl__form-input" required maxlength="120"
                         [(ngModel)]="form.name" name="tplName" />
                </label>
                <label class="tpl__form-row" [dsFieldHelp]="'fieldHelp.templates.process' | translate">
                  <span class="ds-caption">{{ 'templates.fields.process' | translate }}<ds-help-tip /></span>
                  <input type="text" class="tpl__form-input" maxlength="120"
                         [(ngModel)]="form.processName" name="tplProcessName" />
                </label>
                <label class="tpl__form-row" [dsFieldHelp]="'fieldHelp.templates.processMacro' | translate">
                  <span class="ds-caption">{{ 'templates.edit.processMacro' | translate }}<ds-help-tip /></span>
                  <input type="text" class="tpl__form-input" maxlength="60"
                         [(ngModel)]="form.processMacro" name="tplProcessMacro" />
                </label>
                <label class="tpl__form-row" [dsFieldHelp]="'fieldHelp.templates.ownerRole' | translate">
                  <span class="ds-caption">{{ 'templates.edit.ownerRole' | translate }}<ds-help-tip /></span>
                  <input type="text" class="tpl__form-input" maxlength="40"
                         [(ngModel)]="form.ownerRole" name="tplOwnerRole" />
                </label>
                <label class="tpl__form-row" [dsFieldHelp]="'fieldHelp.templates.priority' | translate">
                  <span class="ds-caption">{{ 'templates.fields.priority' | translate }}<ds-help-tip /></span>
                  <select class="tpl__form-input" [(ngModel)]="form.priority" name="tplPriority">
                    @for (p of priorities; track p.key) {
                      <option [value]="p.key">{{ p.labelKey | translate }}</option>
                    }
                  </select>
                </label>
                <label class="tpl__form-row" [dsFieldHelp]="'fieldHelp.templates.description' | translate">
                  <span class="ds-caption">{{ 'templates.edit.description' | translate }}<ds-help-tip /></span>
                  <textarea class="tpl__form-input tpl__form-textarea" rows="3" maxlength="1000"
                            [(ngModel)]="form.description" name="tplDescription"></textarea>
                </label>
                <label class="tpl__form-row" [dsFieldHelp]="'fieldHelp.templates.steps' | translate">
                  <span class="ds-caption">{{ 'templates.edit.steps' | translate }}<ds-help-tip /></span>
                  <textarea class="tpl__form-input tpl__form-textarea" rows="5"
                            [(ngModel)]="form.stepsText" name="tplSteps"
                            [placeholder]="'templates.edit.stepsPlaceholder' | translate"></textarea>
                  <span class="ds-hint tpl__form-hint">{{ 'templates.edit.stepsHint' | translate }}</span>
                </label>
                <div class="tpl__form-actions">
                  <ds-button type="button" variant="ghost" size="sm" [disabled]="saving()" (click)="editor.requestClose()">
                    {{ 'common.cancel' | translate }}
                  </ds-button>
                  <ds-button type="submit" variant="primary" size="sm" [loading]="saving()"
                             [disabled]="saving() || !form.name.trim()" [disabledReason]="('disabledReason.nameRequired' | translate)">
                    <ds-icon ds-button-leading name="save" [size]="16" />
                    {{ 'common.save' | translate }}
                  </ds-button>
                </div>
              </fieldset>
            </form>
          </div>
        }
      </ds-modal>

      <!-- Delete confirm. Inline rather than via ConfirmService because it
           owns a busy state: the button spins while the delete is in flight. -->
      <ds-modal [open]="deleting() !== null" size="sm" (closed)="closeDelete()"
                [ariaLabel]="'templates.deleteTitle' | translate">
        @if (deleting(); as cur) {
          <div class="tpl__confirm">
            <h2 class="ds-h2 tpl__modal-title">{{ 'templates.deleteTitle' | translate }}</h2>
            <p class="tpl__confirm-text">
              {{ 'templates.deleteConfirm' | translate: { name: cur.name } }}
            </p>
            <div class="tpl__form-actions">
              <ds-button type="button" variant="ghost" size="sm" (click)="closeDelete()">
                {{ 'common.cancel' | translate }}
              </ds-button>
              <ds-button type="button" variant="danger" size="sm" [loading]="removing()"
                         (click)="confirmDelete()">
                <ds-icon ds-button-leading name="delete" [size]="16" />
                {{ 'common.delete' | translate }}
              </ds-button>
            </div>
          </div>
        }
      </ds-modal>
    </div>
  `,
  styles: [`
    .tpl { display: flex; flex-direction: column; gap: 1rem; }
    ds-toolbar { container-type: inline-size; }
    @container (max-width: 25rem) {
      ds-search-box { min-width: 100%; }
    }
    .ds-table thead .lib-actions { text-align: right; }
    .lib-list { container: library-list / inline-size; }

    .tpl__scope { --seg-accent: var(--text-primary); display: inline-flex; align-items: center; gap: 0.25rem; }

    .tpl__empty {
      display: flex; flex-direction: column; align-items: center; gap: 0.5rem;
      padding: 2rem 1rem; color: var(--text-muted); font-size: 0.875rem;
    }
    .tpl__name  { overflow-wrap: anywhere; min-width: 10rem; color: var(--text-primary); font-weight: 500; }
    .tpl__muted { overflow-wrap: anywhere; color: var(--text-secondary); font-size: 0.8125rem; }
    .tpl__actions { display: flex; gap: 0.375rem; justify-content: flex-end; }
    .tpl__hint { text-align: center; max-width: 70ch; margin: 0; }
    .tpl__loading { color: var(--text-muted); }

    .tpl__desktop { display: none; }
    .tpl__mobile { padding-bottom: 4.5rem; overflow-wrap: anywhere; display: flex; flex-direction: column; gap: 0.625rem; }
    @container library-list (min-width: 46rem) {
      .tpl__desktop { display: block; }
      .tpl__mobile { display: none; }
    }
    .tpl__card-head {
      display: flex; align-items: flex-start; justify-content: space-between;
      gap: 0.75rem; margin-bottom: 0.25rem;
    }
    .tpl__card-name {
      font-family: var(--font-display);
      font-weight: 600; font-size: 1rem; color: var(--text-primary);
      min-width: 0; overflow-wrap: anywhere;
    }
    .tpl__card-process {
      font-size: 0.8125rem; color: var(--text-secondary); margin-bottom: 0.5rem;
    }
    .tpl__card-grid {
      display: grid; grid-template-columns: auto 1fr; gap: 0.25rem 0.75rem;
      margin: 0 0 0.5rem; font-size: 0.8125rem;
    }
    .tpl__card-grid dt {
      color: var(--text-muted); font-size: 0.6875rem; text-transform: uppercase;
      letter-spacing: 0.06em; align-self: center;
      font-family: var(--font-compact-narrow);
    }
    .tpl__card-grid dd { margin: 0; color: var(--text-primary); }
    .tpl__card-actions { display: flex; flex-wrap: wrap; gap: 0.375rem; justify-content: flex-end; }

    /* Edit modal */
    fieldset.tpl__form { border: 0; padding: 0; margin: 0; min-width: 0; }
    .tpl__modal { display: flex; flex-direction: column; gap: 0.75rem; padding: 1rem; }
    .tpl__modal-title { margin: 0 0 0.25rem; }
    .tpl__form { display: flex; flex-direction: column; gap: 0.625rem; }
    .tpl__form-row { display: flex; flex-direction: column; gap: 0.25rem; }
    .tpl__form-input {
      width: 100%;
      padding: 0.5rem 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-sm);
      color: var(--text-primary); font: inherit; font-size: 0.875rem;
    }
    .tpl__form-input:focus { outline: none; border-color: var(--accent); }
    .tpl__form-textarea { resize: vertical; min-height: 4rem; }
    .tpl__form-hint { color: var(--text-muted); font-size: 0.75rem; }
    .tpl__form-actions {
      display: flex; gap: 0.5rem; justify-content: flex-end;
      margin-top: 0.5rem;
    }

    /* Delete confirm */
    .tpl__confirm { display: flex; flex-direction: column; gap: 0.75rem; padding: 1rem; }
    .tpl__confirm-text { margin: 0; font-size: 0.875rem; color: var(--text-secondary); }
  `]
})
export class TemplatesComponent implements OnInit, LibraryViewHost {
  readonly templates = inject(TemplatesStore);
  private readonly session = inject(SessionStore);
  private readonly i18n = inject(TranslationService);
  private readonly translate = inject(TranslateService);
  private readonly toasts = inject(ToastService);
  private readonly router = inject(Router);

  readonly headerAction = computed(() => ({
    labelKey: 'templates.newTemplate', icon: 'add', run: () => this.openEdit(),
  }));
  readonly priorities = PRIORITIES;
  readonly editing = signal<Template | 'new' | null>(null);
  readonly saving = signal(false);
  readonly deleting = signal<Template | null>(null);
  readonly removing = signal(false);
  /** First-load state — the store keeps only the list, so an empty list
   *  can't tell "none yet" from "still asking" or "couldn't ask". */
  readonly loading = signal(false);
  readonly loadFailed = signal(false);

  /** "Only mine" — on by default: the list you came to act on is your own.
   *  Local to the view, so it resets on each visit rather than stranding
   *  someone on a filter they forgot they set. */
  readonly onlyMine = signal(true);

  constructor() {
    bindQueryParams([
      { key: 'q', get: () => this.query(), set: (v) => this.query.set(v) },
      { key: 'scope', get: () => (this.onlyMine() ? 'mine' : 'all'), set: (v) => this.onlyMine.set(v !== 'all') },
    ]);
  }

  protected readonly scopeOptions = computed<DsSegOption<string>[]>(() => {
    this.i18n.lang();
    return [
      { value: 'mine', label: this.translate.instant('library.scope.mine') },
      { value: 'all', label: this.translate.instant('library.scope.all') },
    ];
  });
  /** Search box: every word must hit the name, process, description or a
   *  step (the shared rule, ui/search.ts) — a template is found by what it
   *  is for, not only by its exact name. */
  readonly query = signal('');
  readonly visible = computed(() => {
    const base = this.onlyMine()
      ? ownedBy(this.templates.list(), this.session.user()?.email)
      : this.templates.list();
    const q = this.query();
    return q.trim()
      ? base.filter((t) => matchesQuery(q, t.name, t.processName, t.processMacro, t.description, (t.steps ?? []).join(' ')))
      : base;
  });
  /** Filtered to nothing while others exist → say how to see them. */
  readonly emptyKey = computed(() =>
    this.query().trim() ? 'templates.search.noMatch'
      : this.onlyMine() && this.templates.list().length > 0 ? 'library.emptyMine' : 'templates.empty');

  /** Shared by create and edit. stepsText is the textarea
   *  string; split into a string[] on submit. Pre-populated from the
   *  currently-editing template in openEdit(). */
  form: {
    name: string;
    processName: string;
    processMacro: string;
    ownerRole: string;
    priority: Priority;
    description: string;
    stepsText: string;
  } = {
    name: '', processName: '', processMacro: '', ownerRole: '',
    priority: 'medium', description: '', stepsText: '',
  };

  ngOnInit(): void { this.reload(); }

  reload(): void {
    // Only a cold list shows the spinner; a revisit keeps the cached rows.
    this.loading.set(this.templates.list().length === 0);
    this.loadFailed.set(false);
    this.templates.load().subscribe({
      next: () => this.loading.set(false),
      error: () => {
        this.loading.set(false);
        this.loadFailed.set(true);
      },
    });
  }

  canManage(createdBy: string): boolean {
    const me = this.session.user();
    return !!me && (this.session.isSystemAdmin() || me.email === createdBy);
  }

  /** Open the full new-task form pre-filled from this template. Anyone may —
   *  using a template is not editing it. */
  useTemplate(t: Template): void {
    this.router.navigate(['/tasks/new'], { queryParams: { template: t.id } });
  }

  private initialForm = '';

  dirty(): boolean {
    return !!this.editing() && JSON.stringify(this.form) !== this.initialForm;
  }

  openEdit(t?: Template): void {
    if (this.saving()) return;
    this.form = {
      name: t?.name ?? '',
      processName: t?.processName ?? '',
      processMacro: t?.processMacro ?? '',
      ownerRole: t?.ownerRole ?? '',
      priority: t?.priority ?? 'medium',
      description: t?.description ?? '',
      stepsText: (t?.steps ?? []).join('\n'),
    };
    this.initialForm = JSON.stringify(this.form);
    this.editing.set(t ?? 'new');
  }

  closeEdit(): void {
    if (!this.saving()) this.editing.set(null);
  }

  submitEdit(): void {
    const target = this.editing();
    if (!target || this.saving() || !this.form.name.trim()) return;
    const patch = {
      name: this.form.name.trim(),
      processName: this.form.processName.trim(),
      processMacro: this.form.processMacro.trim(),
      ownerRole: this.form.ownerRole.trim(),
      priority: this.form.priority,
      description: this.form.description,
      steps: this.form.stepsText.split('\n').map((s) => s.trim()).filter((s) => s.length > 0),
    };
    this.saving.set(true);
    const request = target === 'new' ? this.templates.create(patch) : this.templates.update(target.id, patch);
    request.subscribe({
      next: () => {
        this.saving.set(false);
        this.toasts.success(this.translate.instant('templates.edit.saved'));
        if (this.editing() === target) {
          if (target === 'new') this.query.set('');
          this.closeEdit();
        }
      },
      error: (e) => {
        this.saving.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('templates.edit.saveFailed'));
      },
    });
  }

  /** Opens the delete-confirm modal — the actual delete fires from
   *  confirmDelete() once the user accepts. */
  remove(t: Template): void {
    this.deleting.set(t);
  }

  closeDelete(): void {
    if (this.removing()) return;
    this.deleting.set(null);
  }

  confirmDelete(): void {
    const t = this.deleting();
    if (!t) return;
    this.removing.set(true);
    this.templates.delete(t.id).subscribe({
      next: () => {
        this.removing.set(false);
        this.deleting.set(null);
      },
      error: (e) => {
        this.removing.set(false);
        this.toasts.danger(e?.error?.error ?? this.translate.instant('templates.deleteFailed'));
      },
    });
  }
}
