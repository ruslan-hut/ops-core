import { ChangeDetectionStrategy, Component, DestroyRef, Directive, computed, inject, input, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { Observable } from 'rxjs';
import { ButtonComponent, CardComponent, ConfirmService, IconComponent, ModalComponent } from '../../../ui';
import { Project } from '../../shared/models';
import { ProjectsStore } from '../../state/projects.store';

export type ReadState = 'loading' | 'failed' | 'ready';

@Directive()
export abstract class PlanBlock<T> {
  readonly project = input.required<Project>();
  readonly editable = input.required<boolean>();
  readonly store = inject(ProjectsStore);
  readonly translate = inject(TranslateService);
  private readonly dialogs = inject(ConfirmService);
  private readonly destroyRef = inject(DestroyRef);
  readonly busy = signal(false);
  readonly error = signal('');
  readonly draft = signal<T | null>(null);
  private baseline = '';

  start(value: T): void {
    this.error.set('');
    this.baseline = JSON.stringify(value);
    this.draft.set(value);
  }

  dirty(): boolean {
    return !!this.draft() && JSON.stringify(this.draft()) !== this.baseline;
  }

  async remove(title: string, request: Observable<void>): Promise<void> {
    if (await this.dialogs.ask({
      message: this.translate.instant('projects.plan.delete', { title }),
      confirmLabel: this.translate.instant('common.delete'), danger: true,
    })) this.write(request);
  }

  write(request: Observable<unknown>): void {
    if (!this.editable() || this.busy()) return;
    this.busy.set(true);
    this.error.set('');
    request.pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => {
        this.busy.set(false);
        this.draft.set(null);
      },
      error: e => {
        this.busy.set(false);
        const code = e?.error?.code;
        const known = ['relation_exists', 'relation_cycle', 'decision_cycle', 'invalid_task',
          'invalid_milestone', 'too_many_milestones', 'too_many_tasks', 'too_many_projects'];
        this.error.set('projects.plan.' + (known.includes(code) ? code : 'saveFailed'));
      },
    });
  }
}

@Directive()
export abstract class MapBlock<T> extends PlanBlock<T> {
  readonly state = input.required<ReadState>();
  readonly retry = output<void>();
  readonly projects = computed(() => {
    const all = new Map(this.store.projects().map(p => [p.id, p]));
    for (const p of this.store.map()?.projects ?? []) all.set(p.id, p);
    all.set(this.project().id, this.project());
    return all;
  });
  readonly others = computed(() => [...this.projects().values()].filter(p => p.id !== this.project().id)
    .map(p => ({ value: p.id, label: p.name })));
}

/** Edit and delete of one row, named after it for a screen reader. */
@Component({
  selector: 'op-plan-actions',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ButtonComponent, IconComponent, TranslateModule],
  styles: [`:host { display: flex; align-items: start; }`],
  template: `
    <ds-button size="icon" variant="ghost" [disabled]="disabled()" [ariaLabel]="('common.edit' | translate) + ': ' + name()"
               (click)="edit.emit()"><ds-icon name="edit" [size]="18" /></ds-button>
    <ds-button size="icon" variant="ghost" [disabled]="disabled()" [ariaLabel]="('common.delete' | translate) + ': ' + name()"
               (click)="remove.emit()"><ds-icon name="delete" [size]="18" /></ds-button>
  `,
})
export class PlanActions {
  readonly name = input.required<string>();
  readonly disabled = input(false);
  readonly edit = output<void>();
  readonly remove = output<void>();
}

@Component({
  selector: 'op-plan-block',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ButtonComponent, CardComponent, ModalComponent, TranslateModule],
  styles: [`
    header, footer { display: flex; align-items: center; flex-wrap: wrap; gap: .5rem; }
    header { justify-content: space-between; }
    h2 { margin: 0; }
    footer { justify-content: flex-end; }
    .editor { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1rem; padding: 1.25rem; }
    [role=alert] { color: var(--text-primary); }
  `],
  template: `
    @let b = block();
    <ds-card padding="md">
      <header>
        <h2 class="ds-h3">{{ heading() | translate }}</h2>
        @if (b.editable() && state() === 'ready') {
          <ds-button size="sm" variant="secondary" [disabled]="b.busy()" (click)="add.emit()">
            {{ addLabel() | translate }}
          </ds-button>
        }
      </header>
      @if (state() === 'failed') {
        <p role="alert">{{ 'projects.plan.loadFailed' | translate }}
          <ds-button size="sm" variant="secondary" (click)="retry.emit()">{{ 'common.retry' | translate }}</ds-button>
        </p>
      } @else if (state() === 'loading') {
        <p class="ds-hint">{{ 'common.loading' | translate }}</p>
      } @else {
        <ng-content />
      }
      @if (b.error() && !b.draft()) { <p role="alert">{{ b.error() | translate }}</p> }
    </ds-card>
    <ds-modal #modal size="md" [open]="!!b.draft()" [confirmClose]="dirty() && !b.busy()"
              [ariaLabel]="heading() | translate" (closed)="close()">
      <div class="editor" [attr.inert]="b.busy() ? '' : null">
        <h2 class="ds-h2">{{ heading() | translate }}</h2>
        <ng-content select="[editor]" />
        @if (b.error()) { <div role="alert">{{ b.error() | translate }}</div> }
        <footer>
          <ds-button variant="ghost" (click)="modal.requestClose()">{{ 'common.cancel' | translate }}</ds-button>
          <ds-button [loading]="b.busy()" [disabled]="!valid() || !b.editable()" (click)="save.emit()">
            {{ 'common.save' | translate }}
          </ds-button>
        </footer>
      </div>
    </ds-modal>
  `,
})
export class PlanBlockView {
  readonly block = input.required<PlanBlock<unknown>>();
  readonly heading = input.required<string>();
  readonly addLabel = input.required<string>();
  readonly state = input<ReadState>('ready');
  readonly valid = input.required<boolean>();
  readonly dirty = input.required<boolean>();
  readonly add = output<void>();
  readonly save = output<void>();
  readonly retry = output<void>();

  protected close(): void {
    if (this.block().busy()) return;
    this.block().draft.set(null);
    this.block().error.set('');
  }
}
