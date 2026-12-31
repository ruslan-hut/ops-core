import {
  ChangeDetectionStrategy, Component, ElementRef, HostListener, Injector, OnInit,
  afterNextRender, computed, inject, signal
} from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { PlaybooksStore } from '../../state/playbooks.store';
import { UsersStore } from '../../state/users.store';
import { OrgStore } from '../../state/org.store';
import { PlaybookStep, Priority } from '../../shared/models';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { DsSelectOption, HelpTipComponent, SelectComponent } from '../../../ui';

type Step = Omit<PlaybookStep, 'order'>;
interface Draft { name: string; description: string; steps: Step[] }
type LoadState = 'loading' | 'ready' | 'failed';

@Component({
  selector: 'op-playbook-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    FormsModule, TranslateModule, ButtonComponent, CardComponent,
    IconComponent, SectionComponent, PageComponent, HelpTipComponent, SelectComponent,
  ],
  template: `
<ds-page [heading]="(id ? 'playbooks.edit' : 'playbooks.new') | translate"
         [back]="{ label: 'playbooks.title' | translate, link: '/playbooks' }">
  @if (templateState() !== 'ready') {
    <ds-card padding="lg">
      @switch (templateState()) {
        @case ('loading') { <p role="status">{{ 'common.loading' | translate }}</p> }
        @case ('missing') { <p role="alert">{{ 'playbooks.notFound' | translate }}</p> }
        @case ('failed') {
          <div class="pbf__notice" role="alert">
            {{ 'playbooks.editor.loadFailed' | translate }}
            <ds-button size="toolbar" variant="secondary" (click)="loadTemplate()">{{ 'errors.retry' | translate }}</ds-button>
          </div>
        }
      }
    </ds-card>
  } @else {
    <form (submit)="submit($event)" class="ds-form ds-form--full" [attr.aria-busy]="busy()">
      <div class="ds-form__main" [attr.inert]="busy() ? '' : null">
        <ds-section [heading]="'playbooks.editor.general' | translate">
          <ds-card>
            <div class="pbf__general">
              <label class="pbf__field">
                <span class="ds-caption">{{ 'playbooks.fields.name' | translate }} *</span>
                <input required [(ngModel)]="f.name" name="name" class="pbf__input"
                  [attr.aria-invalid]="submitted() && !f.name.trim() || null"
                  [attr.aria-describedby]="submitted() && !f.name.trim() ? 'name-error' : null"
                  [placeholder]="'playbooks.fields.namePlaceholder' | translate" />
                @if (submitted() && !f.name.trim()) {
                  <span class="pbf__error" role="alert" id="name-error">{{ 'playbooks.editor.nameRequired' | translate }}</span>
                }
              </label>
              <label class="pbf__field">
                <span class="ds-caption">{{ 'playbooks.fields.description' | translate }}</span>
                <input [(ngModel)]="f.description" name="desc" class="pbf__input"
                  [placeholder]="'playbooks.editor.description' | translate" />
              </label>
            </div>
          </ds-card>
        </ds-section>

        <ds-section [heading]="('playbooks.steps.title' | translate) + ' · ' + f.steps.length">
          <ds-card>
            <div class="pbf__steps">
              <p class="ds-hint">{{ 'playbooks.hints.steps' | translate }}</p>
              @for (directory of directories; track directory.key) {
                @if (directory.state() === 'loading') {
                  <p role="status">{{ ('playbooks.editor.' + directory.key + 'Loading') | translate }}</p>
                } @else if (directory.state() === 'failed') {
                  <div class="pbf__notice" role="alert">
                    {{ ('playbooks.editor.' + directory.key + 'Failed') | translate }}
                    <ds-button type="button" size="toolbar" variant="secondary" (click)="directory.retry()">
                      {{ 'errors.retry' | translate }}
                    </ds-button>
                  </div>
                }
              }

              @for (s of f.steps; track s.id; let i = $index) {
                <section class="pbf__step-row" [attr.aria-label]="stepLabel(s, i)">
                  <div class="pbf__grid">
                    <span class="pbf__num ds-tabular">{{ i + 1 }}</span>
                    <div class="pbf__field pbf__title">
                      <div class="ds-caption">
                        <label [for]="'title-' + i">{{ 'playbooks.steps.fields.title' | translate }} *</label>
                        <ds-help-tip [text]="'fieldHelp.playbooks.step.title' | translate" />
                      </div>
                      <input required [(ngModel)]="s.title" [name]="'st_' + s.id" [id]="'title-' + i"
                        class="pbf__input pbf__input--step-title" [placeholder]="'playbooks.steps.titlePlaceholder' | translate"
                        [attr.aria-invalid]="submitted() && !s.title.trim() || null"
                        [attr.aria-describedby]="submitted() && !s.title.trim() ? 'title-error-' + i : null" />
                      @if (submitted() && !s.title.trim()) {
                        <span class="pbf__error" role="alert" [id]="'title-error-' + i">{{ 'playbooks.editor.titleRequired' | translate }}</span>
                      }
                    </div>
                    @for (day of days; track day.key) {
                      <div class="pbf__field" [class]="'pbf__' + day.label">
                        <div class="ds-caption">
                          <label [for]="day.key + i">{{ ('playbooks.steps.fields.' + day.label) | translate }}</label>
                          <ds-help-tip [text]="('fieldHelp.playbooks.step.' + day.label) | translate" />
                        </div>
                        <input required type="number" min="0" step="1" class="pbf__input" [(ngModel)]="s[day.key]"
                          [name]="day.key + s.id" [id]="day.key + i"
                          [attr.aria-invalid]="submitted() && !validDays(s[day.key]) || null"
                          [attr.aria-describedby]="submitted() && !validDays(s[day.key]) ? day.key + '-error-' + i : null" />
                        @if (submitted() && !validDays(s[day.key])) {
                          <span class="pbf__error" role="alert" [id]="day.key + '-error-' + i">{{ 'playbooks.editor.invalidDays' | translate }}</span>
                        }
                      </div>
                    }
                    <div class="pbf__field pbf__role">
                      <div class="ds-caption">{{ 'playbooks.steps.fields.role' | translate }}
                        <ds-help-tip [text]="'fieldHelp.playbooks.step.role' | translate" />
                      </div>
                      <ds-select [options]="positionOptions()" [clearable]="true" [disabled]="positions() !== 'ready'"
                        [ngModel]="s.ownerUnitId || ''" (ngModelChange)="choosePosition(s, $event)" [name]="'sou_' + s.id"
                        [placeholder]="s.ownerUnitId || ('playbooks.steps.fields.rolePlaceholder' | translate)"
                        [ariaLabel]="'playbooks.steps.fields.role' | translate" />
                      @if (s.ownerRole) {
                        <span class="ds-hint">{{ 'playbooks.steps.fields.legacyRole' | translate: {code: s.ownerRole} }}</span>
                        <ds-button type="button" variant="ghost" size="toolbar" (click)="s.ownerRole = ''">
                          {{ 'playbooks.editor.clearRole' | translate }}
                        </ds-button>
                      }
                    </div>
                    <div class="pbf__field pbf__person">
                      <div class="ds-caption">
                        <label [for]="'person-' + i">{{ 'playbooks.editor.person' | translate }}</label>
                        <ds-help-tip [text]="'fieldHelp.playbooks.step.defaultResponsible' | translate" />
                      </div>
                      <select [id]="'person-' + i" [name]="'sdr_' + s.id" class="pbf__input pbf__input--user"
                        [disabled]="people() !== 'ready'" [ngModel]="s.defaultResponsible?.email || ''"
                        (ngModelChange)="choosePerson(s, $event)">
                        <option value="">{{ 'playbooks.editor.noPerson' | translate }}</option>
                        @if (s.defaultResponsible; as saved) {
                          @if (!byEmail().has(saved.email)) {
                            <option [value]="saved.email">{{ saved.name || saved.email }} · {{ 'playbooks.editor.unavailable' | translate }}</option>
                          }
                        }
                        @for (u of usersStore.users(); track u.id) {
                          <option [value]="u.email">{{ u.name || u.email }}</option>
                        }
                      </select>
                      @if (people() === 'ready' && s.defaultResponsible && !byEmail().has(s.defaultResponsible.email)) {
                        <span class="ds-hint">{{ s.defaultResponsible.email }} · {{ 'playbooks.editor.unavailable' | translate }}</span>
                      }
                    </div>
                    <div class="pbf__field pbf__priority">
                      <div class="ds-caption">
                        <label [for]="'priority-' + i">{{ 'task.fields.priority' | translate }}</label>
                        <ds-help-tip [text]="'createTask.hints.priority' | translate" />
                      </div>
                      <select [(ngModel)]="s.priority" [name]="'sp_' + s.id" [id]="'priority-' + i" class="pbf__input">
                        @for (priority of priorities; track priority) {
                          <option [value]="priority">{{ ('task.priority.' + priority) | translate }}</option>
                        }
                      </select>
                    </div>
                    <ds-button class="pbf__del-step" type="button" variant="ghost" size="icon"
                      [ariaLabel]="('common.remove' | translate) + ' ' + stepLabel(s, i)" (click)="removeStep(s, i)">
                      <ds-icon name="remove_circle_outline" [size]="20" />
                    </ds-button>
                  </div>
                  <button type="button" class="pbf__toggle" [attr.aria-expanded]="expanded() === s.id"
                    (click)="toggleDetails(s)">
                    <ds-icon [name]="expanded() === s.id ? 'expand_less' : 'expand_more'" [size]="18" />
                    {{ 'playbooks.editor.details' | translate }}
                    @if (s.description) { <ds-icon name="description" [size]="16" /> }
                  </button>
                  @if (s.dependsOn.length) {
                    <div class="pbf__summary">{{ 'runs.steps.dependsOn' | translate }} · {{ dependencies(s) }}</div>
                  }
                  @if (expanded() === s.id) {
                    <div class="pbf__details">
                      <label class="pbf__field">
                        <span class="ds-caption">{{ 'playbooks.editor.instruction' | translate }}</span>
                        <textarea class="pbf__input" rows="3" [name]="'description_' + s.id" [(ngModel)]="s.description"></textarea>
                      </label>
                      <fieldset>
                        <legend class="ds-caption">{{ 'runs.steps.dependsOn' | translate }}</legend>
                        @if (f.steps.length === 1) { <p class="ds-hint">{{ 'playbooks.editor.another' | translate }}</p> }
                        @for (other of f.steps; track other.id; let j = $index) {
                          @if (other !== s) {
                            <label class="pbf__choice">
                              <input type="checkbox" [checked]="s.dependsOn.includes(other.id)"
                                [disabled]="blocked.has(other.id)" (change)="toggleDependency(s, other.id)" />
                              {{ stepLabel(other, j) }}
                              @if (blocked.has(other.id)) { <span class="ds-hint">{{ 'playbooks.editor.cycle' | translate }}</span> }
                            </label>
                          }
                        }
                      </fieldset>
                    </div>
                  }
                </section>
              } @empty {
                <p class="ds-hint">{{ 'playbooks.editor.empty' | translate }}</p>
              }
              <div class="pbf__add-step-action">
                <ds-button type="button" variant="secondary" size="toolbar" (click)="addBlankStep()">
                  <ds-icon ds-button-leading name="add" [size]="16" />
                  {{ 'playbooks.steps.add' | translate }}
                </ds-button>
              </div>
            </div>
          </ds-card>
        </ds-section>
      </div>
      <div class="ds-form__bar">
        @if (errMsg()) { <div class="pbf__error" role="alert">{{ errMsg() }}</div> }
        @if (busy()) { <span role="status">{{ 'playbooks.saving' | translate }}</span> }
        <ds-button type="button" variant="ghost" size="toolbar" [disabled]="busy()" (click)="cancel()">
          {{ 'common.cancel' | translate }}
        </ds-button>
        <ds-button type="submit" variant="primary" size="toolbar" [loading]="busy()">{{ 'common.save' | translate }}</ds-button>
      </div>
    </form>
  }
</ds-page>
  `,
  styles: [`
    .pbf__steps { container-type: inline-size; }
    .pbf__steps > .ds-hint { margin: 0 0 0.75rem; }
    .pbf__grid .ds-caption { display: flex; align-items: center; min-height: 1rem; }
    .pbf__general, .pbf__details { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1rem; }
    .pbf__field { display: flex; flex-direction: column; min-width: 0; gap: 0.25rem; overflow-wrap: anywhere; }
    .pbf__input {
      width: 100%; min-width: 0; box-sizing: border-box; height: 2.5rem; padding: 0 0.625rem;
      background: var(--surface-canvas); color: var(--text-primary);
      border: 1px solid var(--border-default); border-radius: var(--radius-sm);
      font-family: inherit; font-size: 0.875rem;
    }
    textarea.pbf__input { height: auto; padding-block: 0.5rem; resize: vertical; }
    .pbf__input:focus, .pbf__toggle:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
    .pbf__input[aria-invalid=true] { border-color: var(--status-blocked-fg); }
    .pbf__notice, .pbf__error { color: var(--status-blocked-fg); font-size: 0.875rem; overflow-wrap: anywhere; }
    .pbf__notice { display: flex; align-items: center; flex-wrap: wrap; gap: 0.75rem; }
    .ds-form__bar .pbf__error { flex: 1 1 16rem; }
    .pbf__step-row { border-top: 1px solid var(--border-subtle); padding: 1rem 0 0.5rem; }
    .pbf__grid {
      display: grid; align-items: start; gap: 0.75rem;
      grid-template-columns: 2rem minmax(12rem, 2fr) 6.25rem 8.75rem minmax(9.5rem, 1fr) minmax(12rem, 1.3fr) 8.5rem 2.5rem;
      grid-template-areas: "num title offset duration role person priority del";
    }
    .pbf__num { grid-area: num; color: var(--text-secondary); text-align: center; padding-top: 1.75rem; }
    .pbf__title { grid-area: title; }
    .pbf__offset { grid-area: offset; }
    .pbf__duration { grid-area: duration; }
    .pbf__role { grid-area: role; }
    .pbf__person { grid-area: person; }
    .pbf__priority { grid-area: priority; }
    .pbf__del-step { grid-area: del; margin-top: 1.25rem; }
    .pbf__details { padding-block: 0.75rem; }
    .pbf__details fieldset { min-width: 0; padding: 0; margin: 0; border: 0; }
    .pbf__choice, .pbf__toggle {
      display: flex; align-items: center; gap: 0.5rem; min-height: 2.75rem;
      font-size: 0.875rem; cursor: pointer; overflow-wrap: anywhere;
    }
    .pbf__choice input { accent-color: var(--accent); flex-shrink: 0; }
    .pbf__toggle {
      background: transparent; padding: 0; border: 0; font-family: inherit;
      color: var(--text-secondary); text-align: left;
    }
    .pbf__toggle:hover { color: var(--text-primary); }
    .pbf__summary { font-size: 0.875rem; overflow-wrap: anywhere; }
    .pbf__add-step-action { border-top: 1px solid var(--border-subtle); padding-top: 0.75rem; }
    @container (max-width: 68.5rem) {
      .pbf__grid {
        grid-template-columns: 2rem minmax(0, 1fr) minmax(0, 1fr) 10rem 2.5rem;
        grid-template-areas: "num title offset duration del" ". role person priority .";
      }
    }
    @container (max-width: 42rem) {
      .pbf__grid {
        grid-template-columns: 2rem minmax(0, 1fr) minmax(0, 1fr) 2.5rem;
        grid-template-areas: "num title title del" "offset offset duration duration"
          "role role role role" "person person person person" "priority priority priority priority";
        gap: 0.625rem;
      }
      .pbf__details { grid-template-columns: minmax(0, 1fr); }
      .pbf__input { font-size: 1rem; }
    }
    @media (max-width: 767.98px) {
      .pbf__general { grid-template-columns: minmax(0, 1fr); }
      .ds-form__bar { position: static; }
      .pbf__general .pbf__input { font-size: 1rem; }
    }
  `]
})
export class PlaybookFormComponent implements OnInit {
  private readonly store = inject(PlaybooksStore);
  protected readonly usersStore = inject(UsersStore);
  private readonly org = inject(OrgStore);
  private readonly router = inject(Router);
  private readonly translate = inject(TranslateService);
  private readonly dialogs = inject(ConfirmService);
  private readonly toast = inject(ToastService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);

  readonly id = inject(ActivatedRoute).snapshot.paramMap.get('id');
  readonly templateState = signal<LoadState | 'missing'>('ready');
  readonly people = signal<LoadState>('ready');
  readonly positions = signal<LoadState>('ready');
  readonly directories = [
    {key: 'people', state: this.people, retry: () => this.loadPeople()},
    {key: 'positions', state: this.positions, retry: () => this.loadPositions()}
  ];
  readonly byEmail = computed(() => new Map(this.usersStore.users().map(u => [u.email, u])));
  readonly positionOptions = computed<DsSelectOption[]>(() => this.org.units()
    .filter(u => u.kind === 'position')
    .map(u => ({ value: u.id, label: u.name, hint: u.path, inactive: !u.active })));
  readonly days = [{key: 'offsetDays', label: 'offset'}, {key: 'durationDays', label: 'duration'}] as const;
  readonly priorities: Priority[] = ['low', 'medium', 'high', 'critical'];
  readonly busy = signal(false);
  readonly submitted = signal(false);
  readonly errMsg = signal('');
  readonly expanded = signal('');
  blocked = new Set<string>();
  f: Draft = { name: '', description: '', steps: [] };
  private baseline = JSON.stringify(this.f);

  ngOnInit(): void {
    if (!this.usersStore.users().length) this.loadPeople();
    this.loadPositions();
    if (this.id) this.loadTemplate();
  }

  private loadPeople(): void {
    this.people.set('loading');
    this.usersStore.load().subscribe({
      next: () => this.people.set('ready'),
      error: () => this.people.set('failed')
    });
  }

  private loadPositions(): void {
    this.positions.set('loading');
    this.org.ensureLoaded().subscribe({
      next: () => this.positions.set('ready'),
      error: () => this.positions.set('failed')
    });
  }

  loadTemplate(): void {
    if (!this.id) return;
    this.templateState.set('loading');
    this.store.loadTemplate(this.id).subscribe({
      next: p => {
        if (p.archived) {
          this.templateState.set('missing');
          return;
        }
        this.f = {
          name: p.name, description: p.description ?? '',
          steps: p.steps.map(({order, ...step}) => ({...step, dependsOn: step.dependsOn ?? []}))
        };
        this.baseline = JSON.stringify(this.f);
        this.templateState.set('ready');
      },
      error: e => this.templateState.set(e.status === 404 ? 'missing' : 'failed')
    });
  }

  async canLeave(): Promise<boolean> {
    if (this.busy()) return false;
    return this.baseline === JSON.stringify(this.f) || this.dialogs.ask({
      message: this.translate.instant('playbooks.editor.discard'),
      confirmLabel: this.translate.instant('playbooks.editor.leave'), danger: true
    });
  }

  @HostListener('window:beforeunload', ['$event'])
  beforeUnload(event: BeforeUnloadEvent): void {
    if (this.busy() || this.baseline !== JSON.stringify(this.f)) event.preventDefault();
  }

  cancel(): void {
    if (!this.busy()) void this.router.navigate(['/playbooks']);
  }

  choosePosition(s: Step, value: string): void {
    s.ownerUnitId = value;
    if (value) s.ownerRole = '';
  }

  choosePerson(s: Step, email: string): void {
    const person = this.byEmail().get(email);
    if (!email) s.defaultResponsible = undefined;
    else if (person) s.defaultResponsible = {email, name: person.name || email};
  }

  stepLabel(s: Step, index: number): string {
    return (index + 1) + '. ' + (s.title.trim() || this.translate.instant('playbooks.steps.fields.title'));
  }

  dependencies(s: Step): string {
    return this.f.steps.flatMap((step, i) => s.dependsOn.includes(step.id) ? [this.stepLabel(step, i)] : []).join(', ');
  }

  toggleDetails(step: Step): void {
    this.expanded.set(this.expanded() === step.id ? '' : step.id);
    this.updateBlocked();
  }

  // A step may wait on any other step except itself and its direct or
  // transitive dependants. Only one dependency picker is open at a time.
  private updateBlocked(): void {
    this.blocked.clear();
    if (!this.expanded()) return;
    const children = new Map<string, string[]>();
    for (const step of this.f.steps) {
      for (const parent of step.dependsOn) {
        const ids = children.get(parent) ?? [];
        ids.push(step.id);
        children.set(parent, ids);
      }
    }
    const queue = [this.expanded()];
    for (const id of queue) {
      if (this.blocked.has(id)) continue;
      this.blocked.add(id);
      queue.push(...(children.get(id) ?? []));
    }
  }

  toggleDependency(s: Step, id: string): void {
    if (this.blocked.has(id) || this.busy()) return;
    s.dependsOn = s.dependsOn.includes(id) ? s.dependsOn.filter(d => d !== id) : [...s.dependsOn, id];
  }

  private focus(selector: string): void {
    afterNextRender(() => {
      const field = this.host.nativeElement.querySelector<HTMLElement>(selector);
      field?.focus({preventScroll: true});
      field?.scrollIntoView({block: 'center'});
    }, {injector: this.injector});
  }

  addBlankStep(): void {
    if (this.busy()) return;
    // The API accepts client IDs so even newly created steps can reference each other.
    this.f.steps.push({
      id: 'ps' + crypto.randomUUID(), title: '', offsetDays: 0, durationDays: 1,
      priority: 'medium', dependsOn: []
    });
    this.focus('#title-' + (this.f.steps.length - 1));
  }

  async removeStep(s: Step, i: number): Promise<void> {
    const affected = this.f.steps.flatMap((other, j) => other.dependsOn.includes(s.id) ? [this.stepLabel(other, j)] : []);
    const key = affected.length ? 'removeLinked' : 'remove';
    const confirmed = await this.dialogs.ask({
      message: this.translate.instant('playbooks.editor.' + key, {step: this.stepLabel(s, i), affected: affected.join(', ')}),
      confirmLabel: this.translate.instant('common.remove'), danger: true
    });
    if (!confirmed || this.busy()) return;
    this.f.steps = this.f.steps.filter(step => step !== s);
    for (const step of this.f.steps) step.dependsOn = step.dependsOn.filter(id => id !== s.id);
    if (this.expanded() === s.id) this.expanded.set('');
    this.updateBlocked();
    this.focus(this.f.steps.length ? '#title-' + Math.min(i, this.f.steps.length - 1) : '.pbf__add-step-action button');
  }

  validDays(value: number | null): boolean {
    return value !== null && Number.isSafeInteger(value) && value >= 0;
  }

  submit(e: Event): void {
    e.preventDefault();
    if (this.busy()) return;
    this.submitted.set(true);
    this.errMsg.set('');
    if (!this.f.name.trim() || this.f.steps.some(s =>
      !s.title.trim() || !this.validDays(s.offsetDays) || !this.validDays(s.durationDays))) {
      this.focus('[aria-invalid="true"]');
      return;
    }
    const payload = {
      name: this.f.name.trim(), description: this.f.description.trim(),
      steps: this.f.steps.map(s => ({...s, title: s.title.trim()}))
    };
    this.busy.set(true);
    const save = this.id ? this.store.patch(this.id, payload) : this.store.create(payload);
    save.subscribe({
      next: () => {
        this.baseline = JSON.stringify(this.f);
        this.busy.set(false);
        this.toast.success(this.translate.instant(this.id ? 'playbooks.toast.updated' : 'playbooks.toast.created'));
        void this.router.navigate(['/playbooks']);
      },
      error: e => {
        this.busy.set(false);
        const code = e.error?.code;
        const key = e.status === 403 ? 'forbidden' : e.status === 404 ? 'missing'
          : ['dependency_cycle', 'duplicate_step_id', 'dangling_dependency'].includes(code) ? 'invalidLinks'
          : [400, 422].includes(e.status) ? 'invalid' : 'saveFailed';
        this.errMsg.set(this.translate.instant('playbooks.editor.' + key));
      }
    });
  }
}
