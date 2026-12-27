import { ChangeDetectionStrategy, Component, ViewEncapsulation, computed, inject, input } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';

import { DocumentMeta } from '../../state/documents.store';
import { OrgStore } from '../../state/org.store';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { IconComponent } from '../../../ui/primitives/icon.component';

interface AccessLabel {
  /** Literal text (a unit name) or an i18n key. */
  text: string;
  translate: boolean;
  titleKey: string;
}

/**
 * Who a closed document is for: its restricted section, its owner department,
 * every chief, named people or its projects. Renders nothing for a document the whole company reads.
 * The host loads the org units (OrgStore.ensureLoaded) for department names.
 */
@Component({
  selector: 'op-doc-access-badge',
  imports: [TranslateModule, BadgeComponent, IconComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (label(); as l) {
      <ds-badge variant="accent" [attr.title]="l.titleKey | translate"
                role="img"
                [attr.aria-label]="(l.translate ? (l.text | translate) : l.text) + '. ' + (l.titleKey | translate)">
        <ds-icon name="lock" [size]="12" /> {{ l.translate ? (l.text | translate) : l.text }}
      </ds-badge>
      @if (explain()) {
        <span class="dab__explain ds-caption" aria-hidden="true">{{ l.titleKey | translate }}</span>
      }
    }
  `,
  styles: [`
    op-doc-access-badge:has(.dab__explain) {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.375rem;
    }
    .dab__explain { color: var(--text-secondary); }
  `],
  encapsulation: ViewEncapsulation.None
})
export class DocAccessBadgeComponent {
  readonly doc = input.required<Pick<DocumentMeta, 'section' | 'access' | 'ownerUnitId'>>();
  /** Spell out who reads it next to the badge — the reader's header, where a
   *  phone has no hover to show the title. */
  readonly explain = input(false);

  private readonly org = inject(OrgStore);

  protected readonly label = computed<AccessLabel | null>(() => {
    const d = this.doc();
    if (d.section) {
      return { text: `accessSections.names.${d.section}`, translate: true, titleKey: 'wiki.docs.sectionClosed' };
    }
    if (d.access === 'department' && d.ownerUnitId) {
      return { text: this.org.nameOf(d.ownerUnitId), translate: false, titleKey: 'wiki.docs.access.departmentTitle' };
    }
    if (d.access === 'chiefs') {
      return { text: 'wiki.docs.access.chiefsShort', translate: true, titleKey: 'wiki.docs.access.chiefsTitle' };
    }
    if (d.access === 'people') {
      return { text: 'wiki.docs.access.peopleShort', translate: true, titleKey: 'wiki.docs.access.peopleTitle' };
    }
    if (d.access === 'project') {
      return { text: 'wiki.docs.access.projectShort', translate: true, titleKey: 'wiki.docs.access.projectTitle' };
    }
    return null;
  });
}
