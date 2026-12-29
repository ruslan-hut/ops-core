import { ChangeDetectionStrategy, Component, computed, effect, inject, input, output, signal, untracked } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { map } from 'rxjs';

import { DocVersion, DocumentMeta, DocumentsStore } from '../../state/documents.store';
import { ProjectsStore } from '../../state/projects.store';
import { PermissionService } from '../../core/permissions.service';
import { cleanTitle } from '../../shared/doc-catalog';
import { DOC_LANGS, versionsOf } from '../../shared/doc-langs';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { ToastService } from '../../../ui/primitives/toast.service';

const ERROR_CODES = new Set(['lang_taken', 'already_linked', 'versions_forbidden', 'unknown_version']);

/**
 * The language versions of a document's material, for whoever edits it: which
 * documents are one material and what language each is in. Linking changes no
 * text, title or access. It offers only documents the caller edits; the
 * server judges the whole set (PUT /documents/:id/versions).
 */
@Component({
  selector: 'op-doc-versions-editor',
  imports: [FormsModule, TranslateModule, ButtonComponent, IconComponent, SelectComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <p class="dve__note">{{ 'wiki.versions.note' | translate }}</p>
    <ul class="dve__list" role="list">
      @for (v of draft(); track v.id) {
        <li class="dve__row">
          <ds-select class="dve__lang" [options]="langOptions()"
                     [ariaLabel]="('wiki.versions.langOf' | translate: { title: titleOf(v.id) })"
                     [ngModel]="v.lang" (ngModelChange)="setLang(v.id, $event)" />
          <span class="dve__title">{{ titleOf(v.id) }}</span>
          @if (v.id !== doc().id) {
            <ds-button variant="ghost" size="icon"
                       [ariaLabel]="'wiki.versions.remove' | translate: { title: titleOf(v.id) }"
                       [title]="'wiki.versions.remove' | translate: { title: titleOf(v.id) }"
                       (click)="remove(v.id)">
              <ds-icon name="link_off" [size]="18" />
            </ds-button>
          }
        </li>
      }
    </ul>
    @if (draft().length < maxVersions) {
      <ds-select [label]="'wiki.versions.add' | translate"
                 [placeholder]="'wiki.versions.addPlaceholder' | translate"
                 [options]="candidates()"
                 [ngModel]="picked()" (ngModelChange)="add($event)" />
    }
    @if (clash()) {
      <p class="dve__error" role="alert">{{ 'wiki.versions.errors.lang_taken' | translate }}</p>
    }
    <div class="dve__actions">
      <ds-button variant="primary" size="sm" [loading]="busy()" [disabled]="!dirty() || clash() || busy()" (click)="save()">
        {{ 'common.save' | translate }}
      </ds-button>
      <ds-button variant="ghost" size="sm" (click)="closed.emit()">{{ 'common.cancel' | translate }}</ds-button>
    </div>
  `,
  styles: [`
    :host { display: flex; flex-direction: column; gap: 0.75rem; padding: 0.5rem 0; }
    .dve__note, .dve__error { margin: 0; font-size: 0.8125rem; line-height: 1.45; }
    .dve__note { color: var(--text-secondary); }
    .dve__error { color: var(--status-blocked-fg); }
    .dve__list { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 0.5rem; }
    .dve__row { display: flex; align-items: center; gap: 0.625rem; min-height: 2.5rem; }
    .dve__lang { flex: 0 0 9.5rem; }
    .dve__title { flex: 1 1 auto; min-width: 0; overflow-wrap: anywhere; font-size: 0.875rem; }
    .dve__actions { display: flex; flex-wrap: wrap; gap: 0.5rem; }
  `],
})
export class DocVersionsEditorComponent {
  /** The document as the list has it. */
  readonly doc = input.required<DocumentMeta>();
  readonly closed = output<void>();

  private readonly store = inject(DocumentsStore);
  private readonly projects = inject(ProjectsStore);
  private readonly perms = inject(PermissionService);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly uiLang = toSignal(this.translate.onLangChange.pipe(map((e) => e.lang)),
    { initialValue: this.translate.currentLang });

  protected readonly maxVersions = DOC_LANGS.length;
  protected readonly draft = signal<DocVersion[]>([]);
  protected readonly picked = signal<string | null>(null);
  protected readonly busy = signal(false);

  private readonly stored = computed<DocVersion[]>(() => {
    const d = this.doc();
    const set = versionsOf(d, this.store.byId());
    return (set.length ? set : [d]).map((v) => ({ id: v.id, lang: v.lang }));
    // By value: a reload of the list must not throw away an unsaved draft.
  }, { equal: (a, b) => a.map((v) => v.id + v.lang).join() === b.map((v) => v.id + v.lang).join() });
  /** One document per language. */
  protected readonly clash = computed(() => new Set(this.draft().map((v) => v.lang)).size < this.draft().length);
  protected readonly dirty = computed(() => {
    const key = (list: DocVersion[]) => list.map((v) => `${v.id}:${v.lang}`).sort().join();
    // A document on its own has no set to save: its language is a property.
    if (this.draft().length < 2 && this.stored().length < 2) return false;
    return key(this.draft()) !== key(this.stored());
  });

  protected readonly langOptions = computed<DsSelectOption[]>(() => {
    this.uiLang();
    return DOC_LANGS.map((l) => ({ value: l.code, label: this.translate.instant(`docLangs.${l.code}`) }));
  });

  protected readonly candidates = computed<DsSelectOption[]>(() => {
    const taken = new Set(this.draft().map((v) => v.id));
    const project = (id: string) => this.projects.byId(id);
    return this.store.list()
      .filter((d) => !taken.has(d.id) && !d.contentRestricted && !d.versionIds?.length && this.perms.canEditDocument(d, project))
      .map((d) => ({ value: d.id, label: cleanTitle(d.title) }));
  });

  constructor() {
    effect(() => {
      const stored = this.stored();
      untracked(() => this.draft.set(stored));
    });
  }

  protected titleOf(id: string): string {
    return cleanTitle(this.store.byId().get(id)?.title ?? '');
  }

  protected setLang(id: string, lang: string): void {
    this.draft.update((list) => list.map((v) => (v.id === id ? { ...v, lang } : v)));
  }

  protected remove(id: string): void {
    this.draft.update((list) => list.filter((v) => v.id !== id));
  }

  /** A document comes in with its own language, or the first free one when
   *  that is taken — most were stored as Ukrainian whatever they are in. */
  protected add(id: string | null): void {
    const d = id ? this.store.byId().get(id) : undefined;
    if (!d) return;
    const used = new Set(this.draft().map((v) => v.lang));
    const lang = used.has(d.lang) ? DOC_LANGS.find((l) => !used.has(l.code))?.code ?? d.lang : d.lang;
    this.draft.update((list) => [...list, { id: d.id, lang }]);
    // The select keeps what was picked; a round trip through the value clears it.
    this.picked.set(d.id);
    queueMicrotask(() => this.picked.set(null));
  }

  protected save(): void {
    if (this.busy()) return;
    this.busy.set(true);
    const set = this.draft();
    this.store.setVersions(this.doc().id, set.length > 1 ? set : []).subscribe({
      next: () => {
        this.busy.set(false);
        this.toast.success(this.translate.instant('wiki.versions.saved'));
        this.closed.emit();
      },
      error: (e) => {
        this.busy.set(false);
        const code = String(e?.error?.code ?? '');
        this.toast.danger(this.translate.instant(ERROR_CODES.has(code) ? `wiki.versions.errors.${code}` : 'common.error'));
      },
    });
  }
}
