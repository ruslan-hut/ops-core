import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { OrgStore } from '../../state/org.store';

/** Keep the content audience visible with Save even while previewing. */
@Component({
  selector: 'op-editor-audience',
  imports: [TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <span role="status">
      {{ 'wiki.editor.audience' | translate }}
      @if (section()) {
        {{ ('accessSections.names.' + section()) | translate }}
      } @else {
        @switch (access()) {
          @case ('department') { {{ org.nameOf(owner()) || ('wiki.docs.access.department' | translate) }} }
          @case ('people') { {{ 'wiki.docs.access.peopleShort' | translate }} ({{ readers().length }}) }
          @case ('chiefs') { {{ 'wiki.docs.access.chiefsShort' | translate }} }
          @case ('project') { {{ 'wiki.docs.access.project' | translate }} }
          @default { {{ 'wiki.docs.access.company' | translate }} }
        }
      }
    </span>
  `,
  styles: [`
    :host { flex: 1 1 100%; color: var(--text-secondary); font-size: 0.8125rem; overflow-wrap: anywhere; }
  `],
})
export class EditorAudienceComponent {
  protected readonly org = inject(OrgStore);
  readonly access = input.required<string>();
  readonly owner = input.required<string>();
  readonly readers = input.required<readonly string[]>();
  readonly section = input('');
}
