import { CreationReads } from '../tasks/task-creation';
import { ProjectReadsComponent } from './project-reads';
import { ChangeDetectionStrategy, Component, DestroyRef, ElementRef, Injector, afterNextRender, computed, effect, inject, signal } from '@angular/core';
import { Subscription } from 'rxjs';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ownFailure } from '../../core/api-error.interceptor';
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
import { EditorAudienceComponent } from '../wiki/editor-audience.component';
import { DocAccessComponent } from '../wiki/doc-access.component';
import { importErrorKey, importWarningKey } from '../wiki/doc-import.logic';
import { WikiSectionsComponent } from '../wiki/wiki-sections.component';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { PageComponent } from '../../../ui/primitives/page.component';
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
  section?: string;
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
  host: { '(window:beforeunload)': 'beforeUnload($event)' },
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ProjectReadsComponent,
    FormsModule, TranslateModule, WikiSectionsComponent, DocAccessComponent, EditorAudienceComponent,
    ButtonComponent, CardComponent, InputComponent, PageComponent, SelectComponent, SegComponent,
    AutoGrowDirective, FieldHelpDirective, HelpTipComponent,
  ],
  template: `
    <ds-page [heading]="titleKey() | translate">
      <ds-seg ds-page-views [options]="modeOptions()" [value]="mode()" (change)="setMode($event)"
              [inline]="true" [ariaLabel]="'wiki.editor.modeLabel' | translate" />

      <op-project-reads [reads]="reads" />
      @if (draft(); as d) {
        <div class="ds-form">
        <div class="ds-form__main">
        @if (mode() === 'edit') {
          <ds-input
            [label]="'wiki.import.metaTitle' | translate"
            [help]="'fieldHelp.docImport.title' | translate"
            [ngModel]="d.title" (ngModelChange)="patch({ title: $event })" />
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
          } @else if (previewFailed()) {
            <div role="alert">
              <p>{{ 'wiki.editor.previewFailed' | translate }}</p>
              <ds-button variant="secondary" (click)="setMode('preview')">{{ 'common.retry' | translate }}</ds-button>
            </div>
          } @else {
            @if (warnings().length) {
              <ul role="status" class="me__warnings">
                @for (warning of warnings(); track $index) { <li>{{ warning }}</li> }
              </ul>
            }
            <article class="me__preview">
              <h1 class="ds-h1 me__preview-title">{{ d.title || ('wiki.editor.untitled' | translate) }}</h1>
              @if (d.summary.trim()) {
                <p class="me__preview-summary">{{ d.summary }}</p>
              }
              @if (preview().length) {
                <op-wiki-sections [sections]="preview()" [collapsible]="true" initialGroups="all" />
              } @else {
                <p class="me__muted">{{ 'wiki.editor.noSections' | translate }}</p>
              }
            </article>
          }
        }

        </div>

        <div class="ds-form__side">
          @if (mode() === 'edit') {
            <div class="me__props">
              @if (!id() && !wiki()) {
                <ds-select
                  [label]="'materials.project' | translate"
                  [help]="'fieldHelp.materials.project' | translate"
                  [options]="projectOptions()" [disabled]="busy()"
                  [placeholder]="'materials.pickProject' | translate"
                  [ngModel]="projectId()" (ngModelChange)="projectId.set($event)" />
              }
              @if (wiki() && rubricChoices().length) {
                <ds-select class="me__rubric"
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
              @if (wiki() && (id() || (rubricState() === 'ready' && validRubric()))) {
                <op-doc-access [disabled]="!!d.section"
                  [options]="accessOptions()" [ownerOptions]="ownerOptions()" [audience]="audience()"
                  [access]="d.access" (accessChange)="setAccess($event)"
                  [ownerUnitId]="d.ownerUnitId" (ownerUnitIdChange)="touch({ ownerUnitId: $event })"
                  [readers]="d.readers" (readersChange)="touch({ readers: $event })" />
                @if (d.section) {
                  <p class="me__status">{{ 'wiki.import.accessBySection' | translate }}</p>
                }
              }
            </div>
          }
          <div class="ds-form__bar">
            @if (wiki()) {
              @if (rubricState() === 'failed') {
                <div role="alert" class="me__status">
                  {{ 'wiki.catalog.rubricsFailed' | translate }}
                  <button type="button" class="me__jump" (click)="loadRubrics()">{{ 'common.retry' | translate }}</button>
                </div>
              } @else if (!id() && rubricState() === 'pending') {
                <span class="me__status" role="status">{{ 'common.loading' | translate }}</span>
              } @else if (!id() && !validRubric()) {
                @if (rubricChoices().length) {
                  <button type="button" class="me__jump me__status" (click)="focusRubric()">{{ 'wiki.rubrics.required' | translate }}</button>
                } @else {
                  <span class="me__status" role="status">{{ 'wiki.rubrics.noOwnSections' | translate }}</span>
                }
              } @else {
                <op-editor-audience [section]="d.section ?? ''" [access]="d.access" [owner]="d.ownerUnitId" [readers]="d.readers" />
              }
            }
            <ds-button variant="ghost" [disabled]="busy()" (click)="cancel()">{{ 'common.cancel' | translate }}</ds-button>
            <ds-button variant="primary"
                       [disabled]="!canSave()" [disabledReason]="saveBlocker() | translate"
                       [loading]="busy()" (click)="save()">
              {{ 'common.save' | translate }}
            </ds-button>
          </div>
        </div>
        </div>
      } @else if (failed()) {
        <ds-card padding="md">
          <p class="me__muted" role="alert">{{ 'wiki.errors.load_failed' | translate }}</p>
          <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          <ds-button variant="ghost" size="sm" (click)="cancel()">{{ 'common.back' | translate }}</ds-button>
        </ds-card>
      } @else {
        <p class="me__muted">{{ 'common.loading' | translate }}</p>
      }
    </ds-page>
  `,
  styles: [`
    .me__status { flex-basis: 100%; font-size: 0.8125rem; }
    .me__jump { background: none; border: 0; color: var(--accent); text-decoration: underline; cursor: pointer; min-height: 40px; }
    .me__warnings { background: var(--priority-high-bg); padding: 0.75rem 1.75rem; border-radius: var(--radius-md); }
    .me__muted { margin: 0; color: var(--text-muted); }

    .me__props { display: flex; flex-direction: column; gap: 0.75rem; }
    .me__field { display: flex; flex-direction: column; gap: 0.375rem; }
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
  `]
})
export class MaterialEditComponent {
  protected readonly reads = new CreationReads();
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

  protected readonly id = signal(this.route.snapshot.paramMap.get('id') ?? '');
  protected readonly draft = signal<MaterialDraft | null>(null);
  protected readonly projectId = signal(this.route.snapshot.queryParamMap.get('project') ?? '');
  /** A wiki document rather than a project material: the /wiki routes say so
   *  for a new one; an existing one is when it serves no project. */
  protected readonly wiki = signal(this.route.snapshot.data['wiki'] === true);
  protected readonly titleKey = computed(() =>
    this.wiki() ? (this.id() ? 'wiki.editor.editTitle' : 'wiki.rubrics.newDocument') : (this.id() ? 'materials.editTitle' : 'materials.newTitle'));
  protected readonly mode = signal<Mode>('edit');
  protected readonly preview = signal<DocSection[]>([]);
  private readonly destroyRef = inject(DestroyRef);
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private previewRequest?: Subscription;
  protected readonly previewFailed = signal(false);
  protected readonly warnings = signal<string[]>([]);
  protected readonly rubricState = signal<'pending' | 'ready' | 'failed'>('pending');
  protected readonly previewing = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  private readonly loaded = signal('');

  constructor() {
    if (!this.id() && !this.wiki()) this.reads.load('projects', () => this.projects.load());
    this.loadRubrics(false);
    this.reads.load('units', () => this.org.ensureLoaded());
    if (this.id()) this.load();
    else this.start({
      title: '', category: '', summary: '', markdown: '',
      rubricId: this.wiki() ? this.route.snapshot.queryParamMap.get('rubric') ?? '' : '', access: '', ownerUnitId: '', readers: [],
    });
    // A new document takes its section's access until its author picks one.
    effect(() => {
      const d = this.draft();
      const rb = this.rubrics.byId(d?.rubricId);
      if (this.id() || !this.wiki() || !d || this.accessTouched() || !rb) return;
      const next = { ...d, access: (rb.access ?? '') as DocAccess, ownerUnitId: rb.ownerUnitId ?? '', readers: rb.readers ?? [] };
      if (JSON.stringify(next) === JSON.stringify(d)) return;
      // Only the inherited access is pristine. Never accept text typed during loading.
      const original = JSON.parse(this.loaded()) as MaterialDraft;
      if (original.rubricId === d.rubricId) {
        this.loaded.set(JSON.stringify({ ...original, access: next.access, ownerUnitId: next.ownerUnitId, readers: next.readers }));
      }
      this.draft.set(next);
    });
  }

  protected loadRubrics(force = true): void {
    this.rubricState.set('pending');
    this.rubrics.load(force, ownFailure()).subscribe({
      next: () => this.rubricState.set('ready'),
      error: () => this.rubricState.set('failed'),
    });
  }

  protected focusRubric(): void {
    this.setMode('edit');
    afterNextRender(() => this.host.nativeElement.querySelector<HTMLInputElement>('.me__rubric input')?.focus(),
      { injector: this.injector });
  }

  private start(d: MaterialDraft): void {
    this.loaded.set(JSON.stringify(d));
    this.draft.set(d);
  }

  protected load(): void {
    this.failed.set(false);
    this.docs.loadDoc(this.id()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (doc) => {
        this.wiki.set(!doc.projectIds?.length);
        this.docs.markdown(this.id()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
          next: (markdown) => this.start({
            title: doc.title, category: doc.category ?? '', summary: doc.summary ?? '', markdown,
            section: doc.section, rubricId: doc.rubricId ?? '', access: doc.access ?? '', ownerUnitId: doc.ownerUnitId ?? '',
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
    return d ? documentDraftAudience({ id: this.id(), section: d.section, access: d.access, ownerUnitId: d.ownerUnitId, readers: d.readers }) : null;
  });

  protected readonly ownerOptions = computed<DsSelectOption[]>(() => {
    const current = this.draft()?.ownerUnitId ?? '';
    return this.org.departments()
      .filter((u) => u.id === current || (u.active && (this.perms.isSystemAdmin() || this.perms.managesUnit(u.id))))
      .map((u) => ({ value: u.id, label: u.path }))
      .sort((a, b) => a.label.localeCompare(b.label, 'uk'));
  });

  /** What keeps Save off, as an i18n key; '' when nothing does. */
  protected readonly validRubric = computed(() => !!this.rubrics.byId(this.draft()?.rubricId));
  protected readonly saveBlocker = computed(() => {
    const d = this.draft();
    if (!this.id() && this.wiki()) {
      if (this.rubricState() === 'pending') return 'common.loading';
      if (this.rubricState() === 'failed') return 'wiki.catalog.rubricsFailed';
      if (d?.rubricId && !this.rubrics.byId(d.rubricId)) return 'wiki.rubrics.required';
    }
    if (!d?.title.trim()) return 'disabledReason.titleRequired';
    if (!this.id() && !this.wiki() && !this.projectOptions().some((p) => p.value === this.projectId())) return 'materials.projectRequired';
    if (!this.id() && this.wiki() && !d.rubricId) {
      return this.rubricChoices().length ? 'wiki.rubrics.required' : 'wiki.rubrics.noOwnSections';
    }
    if (this.wiki() && d.access === 'department' && !d.ownerUnitId) return 'wiki.import.errors.owner_required';
    return '';
  });
  protected readonly canSave = computed(() => !this.saveBlocker());

  private readonly dirty = computed(() => {
    const d = this.draft();
    return !!d && (JSON.stringify(d) !== this.loaded() ||
      (!this.id() && !this.wiki() && this.projectId() !== (this.route.snapshot.queryParamMap.get('project') ?? '')));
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
    this.previewRequest?.unsubscribe();
    this.preview.set([]);
    this.warnings.set([]);
    this.previewFailed.set(false);
    this.mode.set(m);
    this.previewing.set(m === 'preview');
    if (m !== 'preview') return;
    const md = this.draft()?.markdown ?? '';
    this.previewRequest = this.docs.previewMarkdown(md, ownFailure()).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (res) => {
        this.preview.set(res.sections ?? []);
        this.warnings.set((res.warnings ?? []).map(w => {
          const key = importWarningKey(w);
          return key ? this.i18n.t(key) : w;
        }));
        this.previewing.set(false);
      },
      error: () => {
        this.previewing.set(false);
        this.previewFailed.set(true);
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
      if (!this.id() || d.rubricId !== was.rubricId) body['rubricId'] = d.rubricId;
      // Omitting access on create lets the server apply the current rubric policy.
      const writeAccess = this.id()
        ? d.access !== was.access || d.ownerUnitId !== was.ownerUnitId || JSON.stringify(d.readers) !== JSON.stringify(was.readers)
        : this.accessTouched();
      if (writeAccess) {
        body['access'] = d.access || 'company';
        body['ownerUnitId'] = d.access === 'department' ? d.ownerUnitId : (this.id() ? was.ownerUnitId ?? '' : '');
        if (d.access === 'people') body['readers'] = d.readers;
      }
    } else if (!this.id()) {
      body['projectIds'] = [this.projectId()];
    }
    this.busy.set(true);
    const req = this.id() ? this.docs.patch(this.id(), body) : this.docs.create(body);
    req.subscribe({
      next: (res) => {
        this.busy.set(false);
        this.loaded.set(JSON.stringify(d));
        if (!this.id()) this.id.set(res.document.id);
        for (const w of res.warnings ?? []) {
          const key = importWarningKey(w);
          this.toast.warning(key ? this.i18n.t(key) : w);
        }
        if (this.dirty()) {
          this.toast.warning(this.i18n.t('wiki.editor.newerEdits'));
          return;
        }
        this.toast.success(this.i18n.t('wiki.import.committed'));
        this.leave(res.document.id);
      },
      error: (e) => {
        this.busy.set(false);
        this.toast.danger(this.i18n.t(importErrorKey(e?.error?.code)));
      },
    });
  }

  async canLeave(): Promise<boolean> {
    if (this.busy()) return false;
    if (this.dirty()) {
      const ok = await this.dialogs.ask({
        message: this.i18n.t('wiki.editor.discardConfirm'),
        confirmLabel: this.i18n.t('wiki.editor.discard'),
        danger: true,
      });
      return ok;
    }
    return true;
  }

  beforeUnload(event: BeforeUnloadEvent): void {
    if (this.busy() || this.dirty()) event.preventDefault();
  }

  protected cancel(): void {
    if (this.busy()) return;
    this.leave(this.id());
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
