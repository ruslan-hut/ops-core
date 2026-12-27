import {
  ChangeDetectionStrategy, Component, ElementRef, Injector, afterNextRender,
  computed, inject, input, linkedSignal, model, output, signal
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { NgTemplateOutlet } from '@angular/common';
import { map } from 'rxjs';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { LANGUAGE_LABELS, SUPPORTED_LANGUAGES } from '../../core/i18n/language';
import { DOC_CATEGORIES, DocCategory } from '../../state/documents.store';
import { SectionsStore } from '../../state/sections.store';
import { OrgStore } from '../../state/org.store';
import {
  ADDABLE_SECTION_TYPES, AddableSectionType, DocDraft,
  importWarningKey, insertSection, moveSection, newSection, removeSection,
  sectionEditable, sectionOptions, sectionText, updateSection, withCategory, withOwner, withSectionText
} from './doc-import.logic';
import { rubricOptions } from '../../shared/wiki-rubrics';
import { copyText } from '../../shared/clipboard';
import { docAccessOptions, documentDraftAudience } from '../../shared/access';
import { DocAccessComponent } from './doc-access.component';
import { WikiRubricsStore } from '../../state/wiki-rubrics.store';
import { PermissionService } from '../../core/permissions.service';

import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { TooltipDirective } from '../../../ui/primitives/tooltip.directive';
import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { DsSelectOption, SelectComponent } from '../../../ui/primitives/select.component';
import { DsSegOption, SegComponent } from '../../../ui/primitives/seg.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { FieldHelpDirective, HelpTipComponent } from '../../../ui';
import { WikiSectionsComponent } from './wiki-sections.component';
import { AutoGrowDirective } from '../../../ui/primitives/auto-grow.directive';

type EditorMode = 'edit' | 'preview';

/**
 * The document editor: one column across the page, title and properties on
 * top, then the sections one under another, each as tall as its text, with a
 * place to add a section before any of them. Preview is a mode of its own —
 * the draft rendered the way a reader will see it, unsaved changes included.
 * Hosted by the edit page (/wiki/doc/:id/edit) and the import wizard's last
 * step; the host saves and decides where the reader goes afterwards.
 */
@Component({
  selector: 'op-doc-editor',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet, FormsModule, TranslateModule,
    CardComponent, IconComponent, ButtonComponent, TooltipDirective, BadgeComponent, InputComponent, SelectComponent,
    DocAccessComponent,
    SegComponent, WikiSectionsComponent, FieldHelpDirective, HelpTipComponent, AutoGrowDirective
  ],
  template: `
    @let d = draft();
    <div class="de">
      <div class="de__toolbar">
        <ds-seg [options]="modeOptions()" [value]="mode()" (change)="setMode($event)"
                [inline]="true" [ariaLabel]="'wiki.editor.modeLabel' | translate" />
        @if (mode() === 'preview' && d.raw) {
          <ds-seg [options]="previewOptions()" [value]="previewTab()" (change)="previewTab.set($event)"
                  [inline]="true" [ariaLabel]="'wiki.import.previewPane' | translate" />
        }
      </div>

      @if (warnings().length) {
        <aside class="de__warnings">
          <div class="de__warnings-title">
            <ds-icon name="warning" [size]="16" />
            <span>{{ 'wiki.import.warningsTitle' | translate }}</span>
          </div>
          <ul>
            @for (w of warnings(); track $index) {
              <li>{{ warningText(w) }}</li>
            }
          </ul>
        </aside>
      }

      @if (mode() === 'edit') {
        <div class="de__meta">
          <ds-input
            [label]="'wiki.import.metaTitle' | translate"
            [help]="'fieldHelp.docImport.title' | translate"
            [ngModel]="d.title"
            (ngModelChange)="patch({ title: $event })" />
          <div class="de__field" [dsFieldHelp]="'fieldHelp.docImport.summary' | translate">
            <label class="de__label" for="de-summary">{{ 'wiki.import.metaSummary' | translate }}<ds-help-tip /></label>
            <textarea id="de-summary" class="de__textarea" rows="1"
                      [dsAutoGrow]="d.summary"
                      [ngModel]="d.summary"
                      (ngModelChange)="patch({ summary: $event })"></textarea>
          </div>

          <button type="button" class="de__props-toggle" (click)="propsOpen.set(!propsOpen())"
                  [attr.aria-expanded]="propsOpen()" aria-controls="de-props">
            <ds-icon [name]="propsOpen() ? 'expand_more' : 'chevron_right'" [size]="18" />
            <span>{{ 'wiki.editor.properties' | translate }}</span>
          </button>
          @if (propsOpen()) {
            <div class="de__props" id="de-props">
              <ds-select [label]="'wiki.import.metaLang' | translate"
                [help]="'fieldHelp.docImport.lang' | translate"
                [options]="langOptions"
                [ngModel]="d.lang" (ngModelChange)="patch({ lang: $event })" />
              <ds-select [label]="'wiki.import.metaStatus' | translate"
                [help]="'fieldHelp.docImport.status' | translate"
                [options]="statusOptions()"
                [ngModel]="d.status" (ngModelChange)="patch({ status: $event })" />
              <ds-select [label]="'wiki.import.metaCategory' | translate"
                [help]="'fieldHelp.docImport.category' | translate"
                [options]="categoryOptions()"
                [ngModel]="d.category" (ngModelChange)="setCategory($event)" />
              <ds-select [label]="'wiki.import.metaRubric' | translate"
                [help]="'fieldHelp.docImport.rubric' | translate"
                [options]="rubricSelectOptions()"
                [ngModel]="d.rubricId" (ngModelChange)="patch({ rubricId: $event ?? '' })" />
              <ds-select [label]="'wiki.import.metaOwner' | translate"
                [help]="'fieldHelp.docImport.owner' | translate"
                [options]="ownerOptions()"
                [ngModel]="d.ownerUnitId" (ngModelChange)="setOwner($event)" />
              <ds-select [label]="'wiki.import.metaSection' | translate"
                [help]="'fieldHelp.docImport.section' | translate"
                [options]="sectionSelectOptions()"
                [ngModel]="d.section" (ngModelChange)="patch({ section: $event })" />
              <op-doc-access class="de__access"
                [options]="accessOptions()" [showOwner]="false" [audience]="audience()"
                [disabled]="!!d.section"
                [access]="d.access" (accessChange)="patch({ access: $any($event) })"
                [readers]="d.readers" (readersChange)="patch({ readers: $event })" />
              @if (d.section) {
                <p class="de__hint de__props-note">{{ 'wiki.import.accessBySection' | translate }}</p>
              }
            </div>
          }
        </div>

        <h2 class="ds-h3 de__sections-title">
          {{ 'wiki.import.sectionsPane' | translate }}
          <span class="de__count ds-tabular">{{ d.sections.length }}</span>
        </h2>

        <div class="de__sections">
          @for (s of d.sections; track $index; let i = $index) {
            <ng-container *ngTemplateOutlet="slot; context: { $implicit: i }" />
            <div class="de__section" [attr.data-sec]="i">
              <div class="de__section-head">
                <ds-badge variant="neutral">{{ ('wiki.import.sectionType.' + s.type) | translate }}</ds-badge>
                @if (s.type === 'code') {
                  <ds-input class="de__lang" size="sm"
                    [ariaLabel]="'wiki.editor.codeLang' | translate"
                    [placeholder]="'wiki.editor.codeLang' | translate"
                    [help]="'fieldHelp.docImport.codeLang' | translate"
                    [ngModel]="s.lang ?? ''"
                    (ngModelChange)="setLang(i, $event)" />
                }
                <span class="de__section-tools">
                  <button type="button" class="de__icon-btn" [attr.aria-label]="'wiki.import.moveUp' | translate"
                          (click)="move(i, -1)" [disabled]="i === 0"
                          [dsTooltip]="i === 0 ? ('disabledReason.alreadyFirst' | translate) : ('wiki.import.moveUp' | translate)">
                    <ds-icon name="arrow_upward" [size]="18" />
                  </button>
                  <button type="button" class="de__icon-btn" [attr.aria-label]="'wiki.import.moveDown' | translate"
                          (click)="move(i, 1)" [disabled]="i === d.sections.length - 1"
                          [dsTooltip]="i === d.sections.length - 1 ? ('disabledReason.alreadyLast' | translate) : ('wiki.import.moveDown' | translate)">
                    <ds-icon name="arrow_downward" [size]="18" />
                  </button>
                  <button type="button" class="de__icon-btn de__icon-btn--danger" [attr.aria-label]="'common.delete' | translate"
                          [dsTooltip]="'common.delete' | translate" (click)="drop(i)">
                    <ds-icon name="delete" [size]="18" />
                  </button>
                </span>
              </div>
              @if (editable(s)) {
                <textarea
                  [class]="'de__textarea de__textarea--' + s.type"
                  rows="1"
                  [attr.aria-label]="('wiki.import.sectionType.' + s.type) | translate"
                  [dsAutoGrow]="text(s)"
                  [ngModel]="text(s)"
                  (ngModelChange)="editText(i, $event)"></textarea>
                @if (s.type === 'list') {
                  <p class="de__hint">{{ 'wiki.editor.listHint' | translate }}</p>
                }
              } @else {
                <div class="de__readonly">
                  <op-wiki-sections [sections]="[s]" />
                </div>
              }
              @if (s.type === 'diagram' && !s.fileId && !s.src) {
                <label class="de__label de__diagram-upload" [dsFieldHelp]="'fieldHelp.docImport.diagramPreview' | translate">
                  <span>{{ 'wiki.import.uploadDiagramPreview' | translate }}<ds-help-tip /></span>
                  <input type="file" accept="image/png,image/jpeg,image/webp,image/gif" (change)="onDiagramPreview($event, i)" />
                </label>
              }
            </div>
          }

          @if (insertAt() === d.sections.length) {
            <ng-container *ngTemplateOutlet="picker; context: { $implicit: d.sections.length }" />
          } @else {
            <div class="de__add-end">
              @if (!d.sections.length) {
                <p class="de__hint">{{ 'wiki.editor.noSections' | translate }}</p>
              }
              <ds-button variant="secondary" size="sm" (click)="insertAt.set(d.sections.length)">
                <ds-icon ds-button-leading name="add" [size]="18" />
                {{ 'wiki.editor.addSection' | translate }}
              </ds-button>
            </div>
          }
        </div>

        <ng-template #slot let-i>
          @if (insertAt() === i) {
            <ng-container *ngTemplateOutlet="picker; context: { $implicit: i }" />
          } @else if (i > 0) {
            <div class="de__slot">
              <button type="button" class="de__slot-btn" (click)="insertAt.set(i)"
                      [attr.aria-label]="'wiki.editor.insertHere' | translate"
                      [dsTooltip]="'wiki.editor.insertHere' | translate">
                <ds-icon name="add" [size]="16" />
              </button>
            </div>
          } @else {
            <div class="de__slot de__slot--first">
              <button type="button" class="de__slot-btn" (click)="insertAt.set(0)"
                      [attr.aria-label]="'wiki.editor.insertFirst' | translate"
                      [dsTooltip]="'wiki.editor.insertFirst' | translate">
                <ds-icon name="add" [size]="16" />
              </button>
            </div>
          }
        </ng-template>

        <ng-template #picker let-i>
          <div class="de__picker" role="group" [attr.aria-label]="'wiki.editor.pickType' | translate">
            <span class="de__picker-label">{{ 'wiki.editor.pickType' | translate }}</span>
            <div class="de__picker-types">
              @for (t of addable; track t) {
                <button type="button" class="de__type" (click)="add(i, t)">
                  <ds-icon [name]="typeIcon(t)" [size]="16" />
                  <span>{{ ('wiki.import.sectionType.' + t) | translate }}</span>
                </button>
              }
            </div>
            <button type="button" class="de__icon-btn" [attr.aria-label]="'common.close' | translate"
                    [dsTooltip]="'common.close' | translate" (click)="insertAt.set(null)">
              <ds-icon name="close" [size]="18" />
            </button>
          </div>
        </ng-template>
      } @else {
        @if (previewTab() === 'raw' && d.raw) {
          <ds-card padding="md" stack="sm">
            <p class="de__hint">{{ 'wiki.import.rawHint' | translate }}</p>
            <ds-button class="de__raw-copy" variant="secondary" size="sm" (click)="copyRaw(d.raw)">
              <ds-icon ds-button-leading name="content_copy" [size]="16" />
              {{ 'wiki.import.copyRaw' | translate }}
            </ds-button>
            <pre class="de__raw">{{ d.raw }}</pre>
          </ds-card>
        } @else {
          <article class="de__preview">
            <h1 class="ds-h1 de__preview-title">{{ d.title || ('wiki.editor.untitled' | translate) }}</h1>
            @if (d.summary.trim()) {
              <p class="de__preview-summary">{{ d.summary }}</p>
            }
            <op-wiki-sections [sections]="d.sections" [collapsible]="true" />
          </article>
        }
      }

      <div class="de__commit-bar">
        <ds-button variant="ghost" (click)="cancel.emit()">{{ cancelLabel() }}</ds-button>
        <ds-button variant="primary" [disabled]="!d.title.trim()" [disabledReason]="('disabledReason.titleRequired' | translate)"
                   [loading]="busy()" (click)="save.emit()">
          {{ 'wiki.import.commit' | translate }}
        </ds-button>
      </div>
    </div>
  `,
  styles: [`
    /* The commit bar's 100cqw is the hosting page's: the host screen is the
       full-width size container (the page itself is capped at 1100px). */
    :host { display: block; }
    .de { display: flex; flex-direction: column; gap: 1rem; }

    .de__toolbar {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: 0.5rem;
    }

    .de__warnings {
      background: var(--priority-high-bg);
      border-radius: var(--radius-md);
      padding: 0.75rem 0.875rem;
      font-size: 0.875rem;
      color: var(--text-primary);
    }
    .de__warnings-title {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      font-weight: 600;
      margin-bottom: 0.25rem;
    }
    .de__warnings ul {
      margin: 0;
      padding-left: 1.25rem;
      display: flex;
      flex-direction: column;
      gap: 0.125rem;
    }

    .de__meta { display: flex; flex-direction: column; gap: 0.75rem; }
    .de__field { display: flex; flex-direction: column; gap: 0.375rem; }
    .de__label {
      color: var(--text-secondary);
      font-size: 0.8125rem;
      font-weight: 500;
    }
    .de__hint { margin: 0; color: var(--text-muted); font-size: 0.8125rem; }

    .de__props-toggle {
      display: inline-flex;
      align-items: center;
      gap: 0.25rem;
      align-self: flex-start;
      min-height: 32px;
      padding: 0 0.25rem;
      border: none;
      background: none;
      color: var(--text-secondary);
      font: inherit;
      font-family: var(--font-compact);
      font-size: 0.875rem;
      font-weight: 600;
      cursor: pointer;
    }
    .de__props-toggle:hover { color: var(--accent); }
    .de__props {
      display: grid;
      grid-template-columns: 1fr;
      gap: 0.75rem;
      padding: 0.875rem;
      border-radius: var(--radius-md);
      background: var(--surface-sunken);
    }
    @media (min-width: 768px) {
      .de__props { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    }
    @media (min-width: 1024px) {
      .de__props { grid-template-columns: repeat(3, minmax(0, 1fr)); }
    }
    .de__props-note { grid-column: 1 / -1; }
    /* Who sees is its own block across the grid, set apart from the fields. */
    .de__access { grid-column: 1 / -1; max-width: 40rem; }

    .de__sections-title {
      margin: 0.5rem 0 0;
      display: flex;
      align-items: baseline;
      gap: 0.5rem;
      color: var(--text-secondary);
    }
    .de__count { color: var(--text-muted); font-size: 0.875rem; font-weight: 500; }

    .de__sections { display: flex; flex-direction: column; }
    .de__section {
      display: flex;
      flex-direction: column;
      gap: 0.375rem;
      padding: 0.625rem 0.75rem 0.75rem;
      border-radius: var(--radius-md);
      background: var(--surface-raised);
      box-shadow: var(--shadow-card);
      min-width: 0;
    }
    .de__section-head {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      min-height: 32px;
    }
    .de__lang { width: 9rem; }
    .de__section-tools { display: inline-flex; gap: 0.125rem; margin-left: auto; }
    .de__icon-btn {
      border: none;
      background: none;
      color: var(--text-muted);
      cursor: pointer;
      min-width: 32px;
      min-height: 32px;
      border-radius: var(--radius-sm);
      display: inline-flex;
      align-items: center;
      justify-content: center;
    }
    .de__icon-btn:hover:not(:disabled) { background: var(--surface-sunken); color: var(--text-primary); }
    .de__icon-btn:disabled { opacity: 0.35; cursor: default; }
    .de__icon-btn--danger:hover:not(:disabled) { color: var(--status-blocked-fg); }

    .de__textarea {
      width: 100%;
      resize: none;
      overflow: hidden;
      padding: 0.5rem 0.625rem;
      background: var(--surface-canvas);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      color: var(--text-primary);
      font: inherit;
      font-size: 0.9375rem;
      line-height: 1.6;
    }
    .de__textarea:focus {
      outline: none;
      border-color: var(--accent);
      box-shadow: 0 0 0 3px var(--accent-soft);
    }
    /* Headings read as headings while they are typed. */
    .de__textarea--h1 { font-family: var(--font-display); font-size: 1.375rem; font-weight: 700; }
    .de__textarea--h2 { font-family: var(--font-display); font-size: 1.125rem; font-weight: 600; }
    .de__textarea--h3 { font-family: var(--font-display); font-size: 1rem; font-weight: 600; }
    .de__textarea--code { font-family: var(--font-mono); font-size: 0.8125rem; white-space: pre; overflow-x: auto; }
    .de__readonly { min-width: 0; opacity: 0.9; }
    .de__diagram-upload { display: flex; flex-direction: column; gap: 0.25rem; }

    /* The place between two sections: a thin line with an add button,
       quiet until the pointer comes near; always there for a finger. */
    .de__slot {
      position: relative;
      display: flex;
      justify-content: center;
      align-items: center;
      height: 1.75rem;
    }
    .de__slot::before {
      content: '';
      position: absolute;
      left: 0.75rem;
      right: 0.75rem;
      top: 50%;
      height: 1px;
      background: var(--accent);
      opacity: 0;
      transition: opacity var(--motion-fast) var(--motion-ease);
    }
    .de__slot--first { height: 1.25rem; }
    .de__slot-btn {
      position: relative;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      width: 24px;
      height: 24px;
      border: none;
      border-radius: var(--radius-pill);
      background: var(--surface-sunken);
      color: var(--text-muted);
      cursor: pointer;
      opacity: 0.45;
      transition: opacity var(--motion-fast) var(--motion-ease),
                  background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .de__slot:hover::before, .de__slot:focus-within::before { opacity: 0.5; }
    .de__slot:hover .de__slot-btn, .de__slot-btn:focus-visible {
      opacity: 1;
      background: var(--accent);
      color: var(--accent-fg);
    }
    @media (pointer: coarse) {
      .de__slot { height: 2.25rem; }
      .de__slot-btn { width: 32px; height: 32px; opacity: 0.8; }
    }

    .de__picker {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.5rem;
      margin: 0.375rem 0;
      padding: 0.5rem 0.625rem;
      border-radius: var(--radius-md);
      background: var(--accent-soft);
    }
    .de__picker-label {
      font-family: var(--font-compact);
      font-size: 0.8125rem;
      font-weight: 600;
      color: var(--text-secondary);
    }
    .de__picker-types { display: flex; flex-wrap: wrap; gap: 0.375rem; flex: 1 1 auto; }
    .de__type {
      display: inline-flex;
      align-items: center;
      gap: 0.25rem;
      min-height: 32px;
      padding: 0 0.625rem;
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-pill);
      background: var(--surface-raised);
      color: var(--text-primary);
      font-family: var(--font-compact);
      font-size: 0.8125rem;
      cursor: pointer;
    }
    .de__type:hover { border-color: var(--accent); color: var(--accent); }

    .de__add-end {
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 0.5rem;
      margin-top: 0.75rem;
    }

    .de__preview {
      display: flex;
      flex-direction: column;
      gap: 0.75rem;
      max-width: 52rem;
      min-width: 0;
    }
    .de__preview-title { margin: 0; }
    .de__preview-summary { margin: 0; color: var(--text-secondary); font-size: 1rem; line-height: 1.55; }
    .de__raw-copy { align-self: flex-start; }
    .de__raw {
      margin: 0;
      padding: 0.75rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
      color: var(--text-secondary);
      font-family: var(--font-mono);
      font-size: 0.75rem;
      line-height: 1.5;
      white-space: pre-wrap;
      word-break: break-word;
    }

    .de__commit-bar {
      display: flex;
      flex-wrap: wrap;
      justify-content: flex-end;
      gap: 0.5rem;
      position: sticky;
      /* Held inside the scroller's bottom padding (room for the FAB), a plain
         0.75rem left the bar floating ~5rem up the screen: take it back out. */
      bottom: calc(0.75rem + env(safe-area-inset-bottom, 0px) - var(--main-pad-bottom, 0px));
      /* Down at the edge the bar shares a band with the FAB (20px from the
         right, 52px wide): where the page reaches that far, end before it. */
      margin-right: max(0px, calc(60px - max(0px, (100cqw - 1100px) / 2)));
      background: var(--surface-raised);
      border-radius: var(--radius-md);
      padding: 0.625rem 0.875rem;
      box-shadow: var(--shadow-2);
      max-width: calc(100vw - 1.5rem);
    }
    /* A phone's bar spans the screen, so it sits just above the FAB (bottom
       nav 56px + 1rem lift + 52px) instead of beside it. */
    @media (max-width: 767.98px) {
      .de__commit-bar {
        bottom: calc(56px + 1rem + 52px + 0.5rem + env(safe-area-inset-bottom, 0px) - var(--main-pad-bottom, 0px));
        margin-right: 0;
      }
    }
  `]
})
export class DocEditorComponent {
  private readonly rubrics = inject(WikiRubricsStore);
  private readonly perms = inject(PermissionService);
  private readonly sections = inject(SectionsStore);
  private readonly org = inject(OrgStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);

  readonly draft = model.required<DocDraft>();
  readonly warnings = input<string[]>([]);
  readonly busy = input(false);
  /** Label of the way out — "back to the list" in the wizard, "cancel" on
   *  the edit page. */
  readonly cancelLabel = input.required<string>();
  /** A fresh import opens with its properties showing: they have never been
   *  set. An existing document opens straight at its text. */
  readonly propertiesOpen = input(false);
  readonly save = output<void>();
  readonly cancel = output<void>();

  protected readonly mode = signal<EditorMode>('edit');
  protected readonly previewTab = signal<'parsed' | 'raw'>('parsed');
  protected readonly propsOpen = linkedSignal(() => this.propertiesOpen());
  /** Where the type picker is open: the index the new section will take. */
  protected readonly insertAt = signal<number | null>(null);
  protected readonly addable = ADDABLE_SECTION_TYPES;

  constructor() {
    this.org.ensureLoaded().subscribe({ error: () => undefined });
    this.rubrics.load().subscribe({ error: () => undefined });
  }

  /** Bumps on a language switch so the translated option lists follow it. */
  private readonly uiLang = toSignal(this.translate.onLangChange.pipe(map((e) => e.lang)),
    { initialValue: this.translate.currentLang });
  private tr(key: string): string {
    this.uiLang();
    return this.translate.instant(key);
  }

  protected readonly modeOptions = computed<DsSegOption<EditorMode>[]>(() => [
    { value: 'edit', label: this.tr('wiki.editor.modeEdit'), icon: 'edit' },
    { value: 'preview', label: this.tr('wiki.editor.modePreview'), icon: 'visibility' },
  ]);
  protected readonly previewOptions = computed<DsSegOption<'parsed' | 'raw'>[]>(() => [
    { value: 'parsed', label: this.tr('wiki.import.parsedTab') },
    { value: 'raw', label: this.tr('wiki.import.rawTab') },
  ]);

  /** Units a document can be kept by — departments and their sub-units, the
   *  current owner kept even when 1C has retired it. */
  private readonly ownerChoices = computed(() => {
    const owner = this.draft().ownerUnitId;
    return this.org.departments()
      .filter((u) => u.active || u.id === owner)
      .slice()
      .sort((a, b) => a.path.localeCompare(b.path));
  });
  /** The wiki sections a document may be filed into: all of them for an
   *  admin, an editor's own — plus wherever the document already is. */
  protected readonly rubricSelectOptions = computed<DsSelectOption[]>(() => [
    { value: '', label: this.tr('wiki.import.rubricAuto') },
    ...rubricOptions(this.rubrics.list(), (r) => this.perms.canEditRubric(r), this.draft().rubricId),
  ]);
  private readonly sectionChoices = computed(() =>
    sectionOptions(this.sections.mine(), this.draft().section));

  protected readonly langOptions: DsSelectOption[] = SUPPORTED_LANGUAGES.map((l) => ({ value: l, label: LANGUAGE_LABELS[l] }));
  protected readonly statusOptions = computed<DsSelectOption[]>(() =>
    (['imported', 'manual', 'link_only'] as const).map((v) => ({ value: v, label: this.tr(`wiki.docs.statuses.${v}`) })));
  protected readonly categoryOptions = computed<DsSelectOption[]>(() => [
    { value: '', label: this.tr('wiki.docs.categories.none') },
    ...DOC_CATEGORIES.map((c) => ({ value: c, label: this.tr(`wiki.docs.categories.${c}`) })),
  ]);
  protected readonly sectionSelectOptions = computed<DsSelectOption[]>(() => [
    { value: '', label: this.tr('wiki.docs.sectionOpen') },
    ...this.sectionChoices().map((k) => ({ value: k, label: this.tr(`accessSections.names.${k}`) })),
  ]);
  protected readonly ownerOptions = computed<DsSelectOption[]>(() => [
    { value: '', label: this.tr('wiki.import.ownerNone') },
    ...this.ownerChoices().map((u) => ({ value: u.id, label: u.path })),
  ]);
  /** Department access needs an owner; project access only shows when the
   *  document is linked to a project (or already set to it). */
  protected readonly accessOptions = computed(() => {
    const d = this.draft();
    return docAccessOptions(!!d.projectCount || d.access === 'project')
      .filter((o) => o.value !== 'department' || !!d.ownerUnitId || d.access === 'department');
  });

  /** The saved document being edited, for "who sees"; absent while importing. */
  readonly docId = input('');

  protected readonly audience = computed(() => {
    const d = this.draft();
    return documentDraftAudience({
      id: this.docId(), access: d.access, ownerUnitId: d.ownerUnitId, readers: d.readers, section: d.section,
    });
  });

  protected readonly editable = sectionEditable;
  protected readonly text = sectionText;

  protected setMode(m: EditorMode): void {
    this.mode.set(m);
    this.insertAt.set(null);
  }

  protected patch(p: Partial<DocDraft>): void {
    this.draft.update((d) => ({ ...d, ...p }));
  }

  protected setOwner(unitId: string): void {
    this.draft.update((d) => withOwner(d, unitId));
  }

  protected setCategory(category: DocCategory): void {
    this.draft.update((d) => withCategory(d, category, this.sections.mine()));
  }

  protected move(i: number, delta: -1 | 1): void {
    this.draft.update((d) => ({ ...d, sections: moveSection(d.sections, i, delta) }));
  }

  protected drop(i: number): void {
    this.insertAt.set(null);
    this.draft.update((d) => ({ ...d, sections: removeSection(d.sections, i) }));
  }

  protected editText(i: number, text: string): void {
    this.draft.update((d) => ({ ...d, sections: updateSection(d.sections, i, withSectionText(d.sections[i], text)) }));
  }

  protected setLang(i: number, lang: string): void {
    this.draft.update((d) => ({ ...d, sections: updateSection(d.sections, i, { lang: lang.trim().toLowerCase() }) }));
  }

  protected add(i: number, type: AddableSectionType): void {
    this.insertAt.set(null);
    this.draft.update((d) => ({ ...d, sections: insertSection(d.sections, i, newSection(type)) }));
    afterNextRender(() => {
      this.host.nativeElement.querySelector<HTMLTextAreaElement>(`[data-sec="${i}"] textarea`)?.focus();
    }, { injector: this.injector });
  }

  protected typeIcon(t: AddableSectionType): string {
    switch (t) {
      case 'h1': return 'format_h1';
      case 'h2': return 'format_h2';
      case 'h3': return 'format_h3';
      case 'list': return 'format_list_bulleted';
      case 'quote': return 'format_quote';
      case 'callout': return 'info';
      case 'example': return 'article';
      case 'code': return 'code';
      default: return 'notes';
    }
  }

  protected onDiagramPreview(event: Event, i: number): void {
    const el = event.target as HTMLInputElement;
    const file = el.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      this.draft.update((d) => ({ ...d, sections: updateSection(d.sections, i, { src: String(reader.result) }) }));
    };
    reader.readAsDataURL(file);
    el.value = '';
  }

  protected copyRaw(raw: string): void {
    copyText(raw).then((ok) => {
      if (ok) this.toast.success(this.translate.instant('wiki.import.copied'));
    });
  }

  protected warningText(code: string): string {
    const key = importWarningKey(code);
    return key ? this.translate.instant(key) : code;
  }
}
