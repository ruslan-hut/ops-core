import { ChangeDetectionStrategy, Component, computed, effect, inject, signal } from '@angular/core';
import { Location } from '@angular/common';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { TranslationService } from '../../core/i18n/translation.service';
import { PermissionService } from '../../core/permissions.service';
import { DOC_CATEGORIES, DocAccess, DocCategory, DocSection, DocumentsStore } from '../../state/documents.store';
import { ProjectsStore } from '../../state/projects.store';
import { OrgStore } from '../../state/org.store';
import { WikiRubricsStore } from '../../state/wiki-rubrics.store';
import { rubricOptions } from '../../shared/wiki-rubrics';
import { docAccessOptions, documentDraftAudience } from '../../shared/access';
import { DocAccessComponent } from '../wiki/doc-access.component';
import { importErrorKey, importWarningKey } from '../wiki/doc-import.logic';
import { WikiSectionsComponent } from '../wiki/wiki-sections.component';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { AutoGrowDirective } from '../../../ui/primitives/auto-grow.directive';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';

type Mode = 'edit' | 'preview';

interface MaterialDraft {
  title: string;
  category: DocCategory;
  summary: string;
  markdown: string;
  /** A wiki document's place and readers; unused for a project material. */
  rubricId: string;
  access: DocAccess;
  ownerUnitId: string;
  readers: string[];
}

/**
 * A document written in Markdown. A project material: /projects/materials/new
 * (?project= names the project it is written into) and
 * /projects/materials/:id/edit. A wiki document — one outside projects:
 * /wiki/new (?rubric= names the section it is written into) and
 * /wiki/doc/:id/write; it is filed in a wiki section and read by the company
 * or a department. Preview is the server's own parse of the text, rendered the
 * way the reader shows it. Saving or leaving goes back where the editor was
 * opened from.
 */
@Component({
  selector: 'op-material-edit',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    FormsModule, TranslateModule, WikiSectionsComponent, DocAccessComponent,
    ButtonComponent, CardComponent, IconComponent, InputComponent, SelectComponent, SegComponent,
    AutoGrowDirective, FieldHelpDirective, HelpTipComponent,
  ],
  template: `
    <div class="me">
      <button type="button" class="me__back" (click)="cancel()">
        <ds-icon name="arrow_back" [size]="16" />
        <span>{{ 'common.back' | translate }}</span>
      </button>

      <header class="me__head">
        <h1 class="ds-h1">{{ titleKey() | translate }}</h1>
        <ds-seg [options]="modeOptions()" [value]="mode()" (change)="setMode($event)"
                [inline]="true" [ariaLabel]="'wiki.editor.modeLabel' | translate" />
      </header>

      @if (draft(); as d) {
        @if (mode() === 'edit') {
          <div class="me__fields">
            <ds-input class="me__title"
              [label]="'wiki.import.metaTitle' | translate"
              [help]="'fieldHelp.docImport.title' | translate"
              [ngModel]="d.title" (ngModelChange)="patch({ title: $event })" />
            @if (!id && !wiki()) {
              <ds-select
                [label]="'materials.project' | translate"
                [help]="'fieldHelp.materials.project' | translate"
                [options]="projectOptions()"
                [placeholder]="'materials.pickProject' | translate"
                [ngModel]="projectId()" (ngModelChange)="projectId.set($event)" />
            }
            @if (wiki() && rubricChoices().length) {
              <ds-select
                [label]="'wiki.import.metaRubric' | translate"
                [help]="'fieldHelp.wikiDoc.rubric' | translate"
                [options]="rubricChoices()"
                [placeholder]="'wiki.rubrics.pick' | translate"
                [ngModel]="d.rubricId" (ngModelChange)="patch({ rubricId: $event ?? '' })" />
            }
            <ds-select
              [label]="'wiki.import.metaCategory' | translate"
              [help]="'fieldHelp.docImport.category' | translate"
              [options]="categoryOptions()"
              [ngModel]="d.category" (ngModelChange)="patch({ category: $event })" />
          </div>
          @if (wiki()) {
            <op-doc-access class="me__access"
              [options]="accessOptions()" [ownerOptions]="ownerOptions()" [audience]="audience()"
              [access]="d.access" (accessChange)="setAccess($event)"
              [ownerUnitId]="d.ownerUnitId" (ownerUnitIdChange)="touch({ ownerUnitId: $event })"
              [readers]="d.readers" (readersChange)="touch({ readers: $event })" />
          }
          <div class="me__field" [dsFieldHelp]="'fieldHelp.docImport.summary' | translate">
            <label class="me__label" for="me-summary">{{ 'wiki.import.metaSummary' | translate }}<ds-help-tip /></label>
            <textarea id="me-summary" class="me__textarea" rows="1"
                      [dsAutoGrow]="d.summary" [ngModel]="d.summary"
                      (ngModelChange)="patch({ summary: $event })"></textarea>
          </div>
          <div class="me__field" [dsFieldHelp]="'fieldHelp.materials.markdown' | translate">
            <label class="me__label" for="me-md">{{ 'materials.markdown' | translate }}<ds-help-tip /></label>
            <textarea id="me-md" class="me__textarea me__textarea--md" rows="12"
                      [placeholder]="'materials.markdownPlaceholder' | translate"
                      [dsAutoGrow]="d.markdown" [ngModel]="d.markdown"
                      (ngModelChange)="patch({ markdown: $event })"></textarea>
          </div>
        } @else {
          @if (previewing()) {
            <p class="me__muted">{{ 'common.loading' | translate }}</p>
          } @else {
            <article class="me__preview">
              <h1 class="ds-h1 me__preview-title">{{ d.title || ('wiki.editor.untitled' | translate) }}</h1>
              @if (d.summary.trim()) {
                <p class="me__preview-summary">{{ d.summary }}</p>
              }
              @if (preview().length) {
                <op-wiki-sections [sections]="preview()" [collapsible]="true" />
              } @else {
                <p class="me__muted">{{ 'wiki.editor.noSections' | translate }}</p>
              }
            </article>
          }
        }

        <div class="me__commit-bar">
          <ds-button variant="ghost" (click)="cancel()">{{ 'common.cancel' | translate }}</ds-button>
          <ds-button variant="primary"
                     [disabled]="!canSave()" [disabledReason]="saveBlocker() | translate"
                     [loading]="busy()" (click)="save()">
            {{ 'common.save' | translate }}
          </ds-button>
        </div>
      } @else if (failed()) {
        <ds-card padding="md">
          <p class="me__muted" role="alert">{{ 'wiki.errors.load_failed' | translate }}</p>
        </ds-card>
      } @else {
        <p class="me__muted">{{ 'common.loading' | translate }}</p>
      }
    </div>
  `,
  styles: [`
    /* The size container the commit bar measures the FAB gutter against. */
    :host { display: block; container-type: inline-size; }
    .me {
      max-width: 1100px;
      margin: 0 auto;
      padding: 1.75rem 1.25rem 4rem;
      display: flex;
      flex-direction: column;
      gap: 1rem;
    }
    @media (max-width: 767.98px) { .me { padding: 1rem 1rem 3rem; } }
    .me__back {
      display: inline-flex; align-items: center; gap: 0.375rem; align-self: flex-start;
      min-height: 32px; padding: 0; border: none; background: none; cursor: pointer;
      color: var(--text-secondary); font: inherit; font-size: 0.8125rem; font-weight: 500;
    }
    .me__back:hover { color: var(--accent); }
    .me__head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.75rem; }
    .me__head h1 { margin: 0; }
    .me__muted { margin: 0; color: var(--text-muted); }

    .me__fields { display: grid; grid-template-columns: 1fr; gap: 0.75rem; }
    @media (min-width: 768px) {
      .me__fields { grid-template-columns: minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1fr); align-items: start; }
    }
    .me__field { display: flex; flex-direction: column; gap: 0.375rem; }
    .me__access { max-width: 40rem; }
    .me__label { color: var(--text-secondary); font-size: 0.8125rem; font-weight: 500; }
    .me__textarea {
      width: 100%;
      resize: none;
      overflow: hidden;
      padding: 0.5rem 0.625rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      color: var(--text-primary);
      font: inherit;
      font-size: 0.9375rem;
      line-height: 1.6;
    }
    .me__textarea:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
    .me__textarea--md { font-family: var(--font-mono); font-size: 0.875rem; min-height: 16rem; }

    .me__preview { display: flex; flex-direction: column; gap: 0.75rem; max-width: 52rem; min-width: 0; }
    .me__preview-title { margin: 0; }
    .me__preview-summary { margin: 0; color: var(--text-secondary); font-size: 1rem; line-height: 1.55; }

    .me__commit-bar {
      display: flex;
      flex-wrap: wrap;
      justify-content: flex-end;
      gap: 0.5rem;
      position: sticky;
      bottom: calc(0.75rem + env(safe-area-inset-bottom, 0px) - var(--main-pad-bottom, 0px));
      margin-right: max(0px, calc(60px - max(0px, (100cqw - 1100px) / 2)));
      background: var(--surface-raised);
      border-radius: var(--radius-md);
      padding: 0.625rem 0.875rem;
      box-shadow: var(--shadow-2);
      max-width: calc(100vw - 1.5rem);
    }
    @media (max-width: 767.98px) {
      .me__commit-bar {
        bottom: calc(56px + 1rem + 52px + 0.5rem + env(safe-area-inset-bottom, 0px) - var(--main-pad-bottom, 0px));
        margin-right: 0;
      }
    }
  `]
})
export class MaterialEditComponent {
  private readonly docs = inject(DocumentsStore);
  private readonly projects = inject(ProjectsStore);
  private readonly rubrics = inject(WikiRubricsStore);
  private readonly org = inject(OrgStore);
  private readonly perms = inject(PermissionService);
  private readonly i18n = inject(TranslationService);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly location = inject(Location);
  private readonly toast = inject(ToastService);
  private readonly dialogs = inject(ConfirmService);

  protected readonly id = this.route.snapshot.paramMap.get('id') ?? '';
  protected readonly draft = signal<MaterialDraft | null>(null);
  protected readonly projectId = signal(this.route.snapshot.queryParamMap.get('project') ?? '');
  /** A wiki document rather than a project material: the /wiki routes say so
   *  for a new one; an existing one is when it serves no project. */
  protected readonly wiki = signal(this.route.snapshot.data['wiki'] === true);
  protected readonly titleKey = computed(() =>
    this.wiki() ? (this.id ? 'wiki.editor.editTitle' : 'wiki.rubrics.newDocument') : (this.id ? 'materials.editTitle' : 'materials.newTitle'));
  protected readonly mode = signal<Mode>('edit');
  protected readonly preview = signal<DocSection[]>([]);
  protected readonly previewing = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  private readonly loaded = signal('');

  constructor() {
    this.projects.load().subscribe({ error: () => undefined });
    this.rubrics.load().subscribe({ error: () => undefined });
    this.org.ensureLoaded().subscribe({ error: () => undefined });
    if (this.id) this.load();
    else this.start({
      title: '', category: '', summary: '', markdown: '',
      rubricId: this.wiki() ? this.route.snapshot.queryParamMap.get('rubric') ?? '' : '', access: '', ownerUnitId: '', readers: [],
    });
    // A new document takes its section's access until its author picks one.
    effect(() => {
      const d = this.draft();
      const rb = this.rubrics.byId(d?.rubricId);
      if (this.id || !this.wiki() || !d || this.accessTouched() || !rb) return;
      const next = { ...d, access: (rb.access ?? '') as DocAccess, ownerUnitId: rb.ownerUnitId ?? '', readers: rb.readers ?? [] };
      if (JSON.stringify(next) === JSON.stringify(d)) return;
      this.loaded.set(JSON.stringify(next));
      this.draft.set(next);
    });
  }

  private start(d: MaterialDraft): void {
    this.loaded.set(JSON.stringify(d));
    this.draft.set(d);
  }

  private load(): void {
    this.docs.loadDoc(this.id).subscribe({
      next: (doc) => {
        this.wiki.set(!doc.projectIds?.length);
        this.docs.markdown(this.id).subscribe({
          next: (markdown) => this.start({
            title: doc.title, category: doc.category ?? '', summary: doc.summary ?? '', markdown,
            rubricId: doc.rubricId ?? '', access: doc.access ?? '', ownerUnitId: doc.ownerUnitId ?? '',
            readers: doc.readers ?? [],
          }),
          error: () => this.failed.set(true),
        });
      },
      error: () => this.failed.set(true),
    });
  }

  protected readonly modeOptions = computed<DsSegOption<Mode>[]>(() => {
    this.i18n.lang();
    return [
      { value: 'edit', label: this.i18n.t('wiki.editor.modeEdit'), icon: 'edit' },
      { value: 'preview', label: this.i18n.t('wiki.editor.modePreview'), icon: 'visibility' },
    ];
  });

  /** Projects the caller writes into. */
  protected readonly projectOptions = computed<DsSelectOption[]>(() =>
    this.projects.projects()
      .filter((p) => this.perms.canEditProject(p))
      .map((p) => ({ value: p.id, label: p.name }))
      .sort((a, b) => a.label.localeCompare(b.label, 'uk')));

  protected readonly categoryOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return [
      { value: '', label: this.i18n.t('wiki.docs.categories.none') },
      ...DOC_CATEGORIES.map((c) => ({ value: c, label: this.i18n.t(`wiki.docs.categories.${c}`) })),
    ];
  });

  /** The sections the document may go into: an editor's own, every one for
   *  an admin, and wherever it already is. */
  protected readonly rubricChoices = computed<DsSelectOption[]>(() =>
    rubricOptions(this.rubrics.list(), (r) => this.perms.canEditRubric(r), this.draft()?.rubricId ?? ''));

  /** Who reads a wiki document: the company, every chief, a department —
   *  one the author manages (any for an admin) — or named people. */
  protected readonly accessOptions = computed(() =>
    docAccessOptions(false).filter((o) => o.value !== 'department' || this.ownerOptions().length > 0));

  /** Set once the author picks an access, so the section's default stops
   *  following the section. */
  private readonly accessTouched = signal(false);

  protected readonly audience = computed(() => {
    const d = this.draft();
    return d ? documentDraftAudience({ id: this.id, access: d.access, ownerUnitId: d.ownerUnitId, readers: d.readers }) : null;
  });

  protected readonly ownerOptions = computed<DsSelectOption[]>(() => {
    const current = this.draft()?.ownerUnitId ?? '';
    return this.org.departments()
      .filter((u) => u.id === current || (u.active && (this.perms.isSystemAdmin() || this.perms.managesUnit(u.id))))
      .map((u) => ({ value: u.id, label: u.path }))
      .sort((a, b) => a.label.localeCompare(b.label, 'uk'));
  });

  /** What keeps Save off, as an i18n key; '' when nothing does. */
  protected readonly saveBlocker = computed(() => {
    const d = this.draft();
    if (!d?.title.trim()) return 'disabledReason.titleRequired';
    if (!this.id && !this.wiki() && !this.projectId()) return 'materials.projectRequired';
    if (!this.id && this.wiki() && !d.rubricId) {
      return this.rubricChoices().length ? 'wiki.rubrics.required' : 'wiki.rubrics.noOwnSections';
    }
    if (this.wiki() && d.access === 'department' && !d.ownerUnitId) return 'wiki.import.errors.owner_required';
    return '';
  });
  protected readonly canSave = computed(() => !this.saveBlocker());

  private readonly dirty = computed(() => {
    const d = this.draft();
    return !!d && JSON.stringify(d) !== this.loaded();
  });

  protected patch(p: Partial<MaterialDraft>): void {
    this.draft.update((d) => (d ? { ...d, ...p } : d));
  }

  protected setAccess(access: string): void {
    this.touch({ access: access as DocAccess });
  }

  protected touch(p: Partial<MaterialDraft>): void {
    this.accessTouched.set(true);
    this.patch(p);
  }

  protected setMode(m: Mode): void {
    this.mode.set(m);
    if (m !== 'preview') return;
    const md = this.draft()?.markdown ?? '';
    this.previewing.set(true);
    this.docs.previewMarkdown(md).subscribe({
      next: (res) => {
        this.preview.set(res.sections);
        this.previewing.set(false);
      },
      error: () => {
        this.previewing.set(false);
        this.toast.danger(this.i18n.t('common.error'));
      },
    });
  }

  protected save(): void {
    const d = this.draft();
    if (!d || !this.canSave() || this.busy()) return;
    const body: Record<string, unknown> = {
      title: d.title.trim(),
      category: d.category,
      summary: d.summary.trim(),
      markdown: d.markdown,
    };
    if (this.wiki()) {
      // Only what changed: the server checks every move of a section, unit or
      // audience against the author's rights.
      const was = JSON.parse(this.loaded() || '{}') as Partial<MaterialDraft>;
      if (!this.id || d.rubricId !== was.rubricId) body['rubricId'] = d.rubricId;
      if (!this.id || d.access !== was.access || d.ownerUnitId !== was.ownerUnitId ||
          JSON.stringify(d.readers) !== JSON.stringify(was.readers)) {
        body['access'] = d.access || 'company';
        body['ownerUnitId'] = d.access === 'department' ? d.ownerUnitId : (this.id ? was.ownerUnitId ?? '' : '');
        if (d.access === 'people') body['readers'] = d.readers;
      }
    } else if (!this.id) {
      body['projectIds'] = [this.projectId()];
    }
    this.busy.set(true);
    const req = this.id ? this.docs.patch(this.id, body) : this.docs.create(body);
    req.subscribe({
      next: (res) => {
        this.busy.set(false);
        this.toast.success(this.i18n.t('wiki.import.committed'));
        for (const w of res.warnings ?? []) {
          const key = importWarningKey(w);
          this.toast.warning(key ? this.i18n.t(key) : w);
        }
        this.loaded.set(JSON.stringify(d));
        this.leave(res.document.id);
      },
      error: (e) => {
        this.busy.set(false);
        this.toast.danger(this.i18n.t(importErrorKey(e?.error?.code)));
      },
    });
  }

  protected async cancel(): Promise<void> {
    if (this.dirty()) {
      const ok = await this.dialogs.ask({
        message: this.i18n.t('wiki.editor.discardConfirm'),
        confirmLabel: this.i18n.t('wiki.editor.discard'),
        danger: true,
      });
      if (!ok) return;
    }
    this.leave(this.id);
  }

  /** Back where the editor was opened from; with no page before it, to the
   *  document, or to the project a new material was meant for. */
  private leave(docId: string): void {
    if (this.router.lastSuccessfulNavigation?.previousNavigation) {
      this.location.back();
      return;
    }
    const rubric = this.draft()?.rubricId;
    if (!docId && this.wiki()) {
      void this.router.navigate(['/wiki'], { replaceUrl: true, queryParams: rubric ? { shelf: `w:${rubric}` } : {} });
      return;
    }
    const target = docId ? ['/wiki/doc', docId] : this.projectId() ? ['/projects', this.projectId()] : ['/projects/materials'];
    void this.router.navigate(target, { replaceUrl: true });
  }
}
