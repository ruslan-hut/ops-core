import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { ButtonComponent, InputComponent, SelectComponent } from '../../../ui';
import { TranslationService } from '../../core/i18n/translation.service';
import { PermissionService } from '../../core/permissions.service';
import { ProjectRelation } from '../../shared/models';
import { CreateRelationPayload } from '../../state/projects.store';
import { MapBlock, PlanBlockView } from './plan-block';

type Draft = CreateRelationPayload & { id: string };

@Component({
  selector: 'op-project-relations',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [FormsModule, RouterLink, TranslateModule, ButtonComponent, InputComponent, SelectComponent, PlanBlockView],
  styleUrl: './plan-block.css',
  template: `
    <op-plan-block [block]="this" [dirty]="dirty()" heading="projects.plan.relations" addLabel="projects.plan.addRelation"
                   [state]="state()" (retry)="retry.emit()" [valid]="valid()" (add)="edit()" (save)="save()">
      @for (r of rows(); track r.id) {
        @let other = r.from === project().id ? r.to : r.from;
        <article>
          <div>{{ wording(r) | translate }} <a [routerLink]="['/projects', other]">{{ projects().get(other)?.name }}</a></div>
          <p>{{ r.note }}</p>
          @if (point(r.from, r.fromMilestoneId); as from) {
            <span class="ds-body-sm">{{ projects().get(r.from)?.name }}: {{ from }}</span>
          }
          @if (point(r.to, r.toMilestoneId); as to) {
            <span class="ds-body-sm">{{ projects().get(r.to)?.name }}: {{ to }}</span>
          }
          @if (canChange(r.from)) {
            <div class="actions">
              <ds-button size="sm" variant="ghost" [disabled]="busy()" (click)="edit(r)">{{ 'common.edit' | translate }}</ds-button>
              <ds-button size="sm" variant="ghost" [disabled]="busy()" (click)="remove(r.note, store.deleteRelation(r.id))">
                {{ 'common.delete' | translate }}
              </ds-button>
            </div>
          }
        </article>
      } @empty {
        <p class="empty ds-hint">{{ 'projects.plan.noRelations' | translate }}</p>
      }
      <div editor>
        @if (draft(); as d) {
          <strong>{{ projects().get(d.from)?.name }}</strong>
          <ds-select [label]="'projects.plan.type' | translate" [help]="'projects.plan.typeHelp' | translate"
                     [options]="types()" [(ngModel)]="d.type" />
          @if (d.id) {
            <strong>{{ projects().get(d.to)?.name }}</strong>
          } @else {
            <ds-select [label]="'projects.plan.other' | translate" [help]="'projects.plan.otherHelp' | translate"
                       [options]="others()" [ngModel]="d.to" (ngModelChange)="d.to = $event; d.toMilestoneId = ''" />
          }
          <ds-input [label]="'projects.plan.reason' | translate" [help]="'projects.plan.reasonHelp' | translate"
                    [multiline]="true" [maxlength]="500" [(ngModel)]="d.note" />
          @if (points(d.from).length) {
            <ds-select [label]="'projects.plan.point' | translate:{ name: projects().get(d.from)?.name }"
                       [help]="'projects.plan.linkHelp' | translate" [clearable]="true" [options]="points(d.from)"
                       [(ngModel)]="d.fromMilestoneId" />
          }
          @if (points(d.to).length) {
            <ds-select [label]="'projects.plan.point' | translate:{ name: projects().get(d.to)?.name }"
                       [help]="'projects.plan.linkHelp' | translate" [clearable]="true" [options]="points(d.to)"
                       [(ngModel)]="d.toMilestoneId" />
          }
        }
      </div>
    </op-plan-block>
  `,
})
export class ProjectRelations extends MapBlock<Draft> {
  private readonly permissions = inject(PermissionService);
  private readonly i18n = inject(TranslationService);
  readonly rows = computed(() => (this.store.map()?.relations ?? []).filter(r =>
    r.from === this.project().id || r.to === this.project().id));
  readonly types = computed(() => {
    this.i18n.lang();
    return ['depends_on', 'affects', 'replaces'].map(value => ({
      value, label: this.translate.instant('projects.plan.out.' + value),
    }));
  });

  wording(r: ProjectRelation): string {
    return 'projects.plan.' + (r.from === this.project().id ? 'out.' : 'in.') + r.type;
  }

  canChange(from: string): boolean {
    const source = this.projects().get(from);
    return this.editable() && !!source && (from === this.project().id || this.permissions.canEditProject(source));
  }

  point(id: string, mid?: string): string | undefined {
    return this.projects().get(id)?.milestones?.find(m => m.id === mid)?.title;
  }

  points(id: string) {
    return (this.projects().get(id)?.milestones ?? []).map(m => ({ value: m.id, label: m.title }));
  }

  edit(r?: ProjectRelation): void {
    this.start({ id: r?.id ?? '', from: r?.from ?? this.project().id, to: r?.to ?? '',
      type: r?.type ?? 'depends_on', note: r?.note ?? '',
      fromMilestoneId: r?.fromMilestoneId ?? '', toMilestoneId: r?.toMilestoneId ?? '' });
  }

  valid(): boolean {
    const d = this.draft();
    return !!d?.note.trim() && this.canChange(d.from) && this.projects().has(d.to);
  }

  save(): void {
    const d = this.draft();
    if (!d || !this.valid()) return;
    const body = { type: d.type, note: d.note.trim(), fromMilestoneId: d.fromMilestoneId, toMilestoneId: d.toMilestoneId };
    this.write(d.id ? this.store.patchRelation(d.id, body) : this.store.addRelation({ ...body, from: d.from, to: d.to }));
  }
}
