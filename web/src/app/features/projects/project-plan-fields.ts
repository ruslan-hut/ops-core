import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { InputComponent, SelectComponent } from '../../../ui';
import { TranslationService } from '../../core/i18n/translation.service';
import { Project, ProjectMode } from '../../shared/models';
import { ProjectsStore } from '../../state/projects.store';

export function planFields(project?: Project) {
  return {
    direction: project?.direction ?? '',
    mode: project?.mode ?? '',
    retireOn: project?.retireOn?.slice(0, 10) ?? '',
  };
}

export function planPayload(fields: ReturnType<typeof planFields>) {
  return {
    direction: fields.direction.trim(),
    mode: fields.mode,
    retireOn: fields.mode === 'retiring' ? fields.retireOn : undefined,
  };
}

@Component({
  selector: 'op-project-plan-fields',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [FormsModule, TranslateModule, InputComponent, SelectComponent],
  styles: [`:host { display: grid; gap: .75rem; min-width: 0; }`],
  template: `
    <ds-input [label]="'projects.plan.direction' | translate" [help]="'projects.plan.directionHelp' | translate"
              [maxlength]="60" [suggestions]="directions()" [(ngModel)]="fields().direction" />
    <ds-select [label]="'projects.plan.mode' | translate" [help]="'projects.plan.modeHelp' | translate"
               [options]="modes()" [ngModel]="fields().mode" (ngModelChange)="changeMode($event)" />
    @if (fields().mode === 'retiring') {
      <ds-input type="date" [label]="'projects.plan.retireOn' | translate" [help]="'projects.plan.retireHelp' | translate"
                [(ngModel)]="fields().retireOn" />
    }
  `,
})
export class ProjectPlanFields {
  readonly fields = input.required<ReturnType<typeof planFields>>();
  private readonly store = inject(ProjectsStore);
  private readonly i18n = inject(TranslationService);
  private readonly translate = inject(TranslateService);
  protected readonly directions = computed(() =>
    [...new Set(this.store.projects().map(p => p.direction).filter((d): d is string => !!d))].sort());
  protected readonly modes = computed(() => {
    this.i18n.lang();
    return ['', 'focus', 'paused', 'retiring'].map(value => ({
      value, label: this.translate.instant('projects.plan.modes.' + (value || 'ordinary')),
    }));
  });

  protected changeMode(mode: ProjectMode): void {
    this.fields().mode = mode;
    if (mode !== 'retiring') this.fields().retireOn = '';
  }
}
