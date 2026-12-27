import { ChangeDetectionStrategy, Component, computed, inject, input, model } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule } from '@ngx-translate/core';

import { PeopleStore } from '../../state/people.store';
import { WhoSeesComponent } from '../../shared/who-sees.component';
import { DocAccessOption } from '../../shared/access';
import { AccessBlockComponent } from '../../../ui/primitives/access-block.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { DsPersonRef, PersonPickerComponent } from '../../../ui/primitives/person-picker.component';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';

/**
 * Who reads a document, or what a wiki section's new documents start with:
 * the access block (company / chiefs / department / named people, a project
 * where the document serves one), the unit a department document belongs to,
 * the people a closed one is opened to, and — given an audience source — the
 * "who sees" list under it.
 */
@Component({
  selector: 'op-doc-access',
  imports: [
    FormsModule, TranslateModule, AccessBlockComponent, SelectComponent, PersonPickerComponent, WhoSeesComponent,
    FieldHelpDirective, HelpTipComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="da">
      <ds-access-block [options]="options()" [value]="access()" (valueChange)="setAccess($event)"
                       [readonly]="readonly()" [disabled]="disabled()" [noteKey]="noteKey()" />
      @if (access() === 'department' && showOwner()) {
        <ds-select [label]="'wiki.import.metaOwner' | translate"
                   [help]="'fieldHelp.wikiDoc.owner' | translate"
                   [options]="ownerOptions()"
                   [placeholder]="'wiki.rubrics.pickUnit' | translate"
                   [disabled]="readonly() || disabled()"
                   [ngModel]="ownerUnitId()" (ngModelChange)="ownerUnitId.set($event ?? '')" />
      }
      @if (access() === 'people') {
        <div class="da__field" [dsFieldHelp]="'fieldHelp.wikiDoc.readers' | translate">
          <span class="da__label">{{ 'wiki.docs.access.readers' | translate }}<ds-help-tip /></span>
          <ds-person-picker [people]="people.options()" [value]="readerRefs()"
                            [disabled]="readonly() || disabled()"
                            [ariaLabel]="'wiki.docs.access.readers' | translate"
                            [placeholder]="'wiki.docs.access.addReader' | translate"
                            (valueChange)="setReaders($event)" />
        </div>
      }
      @if (audience(); as src) {
        <op-who-sees [source]="src" />
      }
    </div>
  `,
  styles: [`
    :host { display: block; }
    .da { display: flex; flex-direction: column; gap: 0.75rem; }
    .da__field { display: flex; flex-direction: column; gap: 0.375rem; }
    .da__label { color: var(--text-secondary); font-size: 0.8125rem; font-weight: 500; }
  `],
})
export class DocAccessComponent {
  protected readonly people = inject(PeopleStore);

  readonly options = input.required<DocAccessOption[]>();
  readonly access = model<string>('');
  readonly ownerUnitId = model('');
  readonly readers = model<string[]>([]);
  /** Units a department document may belong to. */
  readonly ownerOptions = input<DsSelectOption[]>([]);
  /** Off where the host has its own owner field (the admin's editor). */
  readonly showOwner = input(true);
  /** An <op-who-sees> source (shared/access.ts); none hides the list. */
  readonly audience = input<string | null>(null);
  readonly readonly = input(false);
  readonly disabled = input(false);
  readonly noteKey = input('');

  constructor() {
    this.people.ensureLoaded().subscribe({ error: () => undefined });
  }

  protected readonly readerRefs = computed<DsPersonRef[]>(() => {
    const byEmail = new Map(this.people.options().map((p) => [p.email.toLowerCase(), p.name] as const));
    return this.readers().map((email) => ({ email, name: byEmail.get(email) ?? email }));
  });

  /** A department document starts with the first unit offered when it has
   *  none yet. */
  protected setAccess(value: string): void {
    this.access.set(value);
    if (value === 'department' && !this.ownerUnitId() && this.showOwner()) {
      this.ownerUnitId.set(this.ownerOptions()[0]?.value ?? '');
    }
  }

  protected setReaders(refs: DsPersonRef[]): void {
    this.readers.set(refs.map((r) => r.email.toLowerCase()));
  }
}
