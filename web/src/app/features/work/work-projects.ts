import { ChangeDetectionStrategy, Component, DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule } from '@ngx-translate/core';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ProjectsStore } from '../../state/projects.store';

@Component({
  selector: 'op-work-projects',
  imports: [ButtonComponent, TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (failed()) {
      <div role="alert" class="ds-body-sm">
        {{ 'projects.errors.loadFailed' | translate }}
        <ds-button size="sm" variant="secondary" [ariaLabel]="'work.retryProjects' | translate" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
      </div>
    }
  `,
  styles: [`:host { display: contents; }`],
})
export class WorkProjects {
  private readonly projects = inject(ProjectsStore);
  private readonly destroyRef = inject(DestroyRef);
  protected readonly failed = signal(false);

  constructor() {
    if (!this.projects.projects().length) this.load();
  }

  protected load(): void {
    this.failed.set(false);
    this.projects.load().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      error: () => this.failed.set(true),
    });
  }
}
