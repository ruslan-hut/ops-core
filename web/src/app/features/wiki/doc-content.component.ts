import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PortalDocument } from '../../state/documents.store';
import { WikiSectionsComponent } from './wiki-sections.component';

/** What a document says, or why it can't be read here: its sections, a link
 *  to an external source, or a note that the content is closed to the reader. */
@Component({
  selector: 'op-doc-content',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, CardComponent, IconComponent, WikiSectionsComponent],
  template: `
    @let d = doc();
    @if (d.contentRestricted) {
      <ds-card padding="md">
        <div class="note" role="note">
          <ds-icon name="lock" [size]="32" />
          <p class="title">{{ 'wiki.docs.contentRestricted.title' | translate }}
            ({{ ('wiki.docs.contentRestricted.to.' + restrictedTo()) | translate }})</p>
          <p>{{ 'wiki.docs.contentRestricted.note' | translate }}</p>
        </div>
      </ds-card>
    } @else if (d.status === 'link_only' && d.source?.url) {
      <ds-card padding="md">
        <div class="note">
          <ds-icon name="link" [size]="32" />
          <p>{{ 'wiki.docs.linkOnlyNote' | translate }}</p>
          <a [href]="d.source?.url" target="_blank" rel="noopener">
            <ds-icon name="open_in_new" [size]="16" />
            <span>{{ 'wiki.docs.openSource' | translate }}</span>
          </a>
        </div>
      </ds-card>
    } @else {
      <op-wiki-sections [sections]="d.sections ?? []" [collapsible]="true"
                        [initialGroups]="initialGroups()" (groupsChanged)="groupsChanged.emit($event)" />
    }
  `,
  styles: [`
    :host { display: block; min-width: 0; }
    .note {
      display: flex; flex-direction: column; align-items: center; gap: 0.625rem;
      padding: 1.5rem 1rem; text-align: center; color: var(--text-secondary);
    }
    p { margin: 0; font-size: 0.9375rem; }
    .title { color: var(--text-primary); font-weight: 600; }
    a {
      display: inline-flex; align-items: center; gap: 0.375rem;
      color: var(--accent); font-weight: 600; text-decoration: none;
    }
    a:hover { text-decoration: underline; }
  `],
})
export class DocContent {
  readonly doc = input.required<PortalDocument>();
  readonly initialGroups = input<'all' | ReadonlySet<number>>('all');
  readonly groupsChanged = output<ReadonlySet<number>>();
  /** Who the content is for, as an i18n suffix of wiki.docs.contentRestricted.to. */
  protected readonly restrictedTo = computed(() => this.doc().section ? 'section' : this.doc().access || 'section');
}
