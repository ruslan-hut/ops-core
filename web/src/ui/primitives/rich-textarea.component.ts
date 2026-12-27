import {
  AfterViewInit, ChangeDetectionStrategy, Component, ElementRef, SecurityContext,
  ViewChild, ViewEncapsulation, forwardRef, inject, input, output, signal,
} from '@angular/core';
import { DomSanitizer } from '@angular/platform-browser';
import { CommonModule } from '@angular/common';
import { ControlValueAccessor, NG_VALUE_ACCESSOR } from '@angular/forms';
import { TranslateService } from '@ngx-translate/core';

import { ConfirmService } from './confirm.service';
import { IconComponent } from './icon.component';

/**
 * Lightweight rich-text editor — Bold / Italic / Unordered list /
 * Ordered list / Link. Stores plain HTML as a string.
 *
 * The editor writes to the DOM directly (innerHTML, insertHTML), which
 * bypasses Angular's template sanitiser — and the value is not always the
 * caller's own: a template description written by someone else is copied
 * straight into a new task. So every HTML string that enters the editor
 * (writeValue, paste) goes through DomSanitizer.sanitize(HTML) first,
 * which strips scripts, event handlers and javascript: URLs.
 *
 * Why not Tiptap / Quill: an external editor library is ~150-300KB
 * of bundle for what amounts to four toolbar buttons. document.exec-
 * Command is the legacy path the spec says to avoid, but every
 * browser still implements it including Firefox + Safari + Chrome
 * 2025 builds. The deprecation is "we may remove it in the future",
 * not "we removed it" — for an internal tool with this surface
 * area, the trade-off is clearly in favour of native.
 *
 * Implements ControlValueAccessor so it slots into ngModel / reactive
 * forms identically to <ds-input>.
 */
/** What `filesPasted` hands the host: the files, and a way to put a link to
 *  each where the caret was once the host has stored it. */
export interface DsPastedFiles {
  files: File[];
  insertLink(href: string, text: string): void;
}

@Component({
  selector: 'ds-rich-textarea',
  standalone: true,
  imports: [CommonModule, IconComponent],
  encapsulation: ViewEncapsulation.None,
  providers: [
    { provide: NG_VALUE_ACCESSOR, useExisting: forwardRef(() => RichTextareaComponent), multi: true },
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="ds-rta" [class.ds-rta--invalid]="invalid()" [class.ds-rta--disabled]="disabled()">
      <div class="ds-rta__toolbar" role="toolbar" [attr.aria-label]="ariaLabel() || null">
        <button type="button" class="ds-rta__btn"
                [class.ds-rta__btn--active]="active().bold"
                [attr.aria-pressed]="active().bold"
                [disabled]="disabled()"
                (mousedown)="$event.preventDefault()"
                (click)="exec('bold')"
                [title]="t('ds.richTextarea.bold')"
                [attr.aria-label]="t('ds.richTextarea.bold')">
          <ds-icon name="format_bold" [size]="18" />
        </button>
        <button type="button" class="ds-rta__btn"
                [class.ds-rta__btn--active]="active().italic"
                [attr.aria-pressed]="active().italic"
                [disabled]="disabled()"
                (mousedown)="$event.preventDefault()"
                (click)="exec('italic')"
                [title]="t('ds.richTextarea.italic')"
                [attr.aria-label]="t('ds.richTextarea.italic')">
          <ds-icon name="format_italic" [size]="18" />
        </button>
        <span class="ds-rta__divider"></span>
        <button type="button" class="ds-rta__btn"
                [class.ds-rta__btn--active]="active().ul"
                [attr.aria-pressed]="active().ul"
                [disabled]="disabled()"
                (mousedown)="$event.preventDefault()"
                (click)="exec('insertUnorderedList')"
                [title]="t('ds.richTextarea.bulletList')"
                [attr.aria-label]="t('ds.richTextarea.bulletList')">
          <ds-icon name="format_list_bulleted" [size]="18" />
        </button>
        <button type="button" class="ds-rta__btn"
                [class.ds-rta__btn--active]="active().ol"
                [attr.aria-pressed]="active().ol"
                [disabled]="disabled()"
                (mousedown)="$event.preventDefault()"
                (click)="exec('insertOrderedList')"
                [title]="t('ds.richTextarea.numberedList')"
                [attr.aria-label]="t('ds.richTextarea.numberedList')">
          <ds-icon name="format_list_numbered" [size]="18" />
        </button>
        <span class="ds-rta__divider"></span>
        <button type="button" class="ds-rta__btn"
                [disabled]="disabled()"
                (mousedown)="$event.preventDefault()"
                (click)="insertLink()"
                [title]="t('ds.richTextarea.link')"
                [attr.aria-label]="t('ds.richTextarea.link')">
          <ds-icon name="link" [size]="18" />
        </button>
      </div>
      <div #editor
           class="ds-rta__editor"
           contenteditable="true"
           role="textbox"
           aria-multiline="true"
           [attr.aria-label]="ariaLabel() || placeholder() || null"
           [attr.aria-invalid]="invalid() || null"
           [attr.aria-disabled]="disabled() || null"
           [attr.data-placeholder]="placeholder()"
           [class.ds-rta__editor--empty]="isEmpty()"
           (input)="onInput()"
           (paste)="onPaste($event)"
           (dragover)="onDragOver($event)"
           (drop)="onDrop($event)"
           (blur)="onBlur()"
           (focus)="updateActive()"
           (keyup)="updateActive()"
           (mouseup)="updateActive()">
      </div>
    </div>
  `,
  styles: [`
    ds-rich-textarea { display: block; min-width: 0; }
    .ds-rta {
      display: flex; flex-direction: column;
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      background: var(--surface-raised);
      transition: border-color var(--motion-fast) var(--motion-ease),
                  box-shadow var(--motion-fast) var(--motion-ease);
    }
    .ds-rta:focus-within {
      border-color: var(--accent);
      box-shadow: 0 0 0 3px var(--accent-soft);
    }
    .ds-rta--invalid { border-color: var(--status-blocked-fg); }
    .ds-rta--invalid:focus-within { box-shadow: 0 0 0 3px var(--status-blocked-bg); }
    .ds-rta--disabled { background: var(--surface-sunken); }
    .ds-rta--disabled .ds-rta__editor { color: var(--text-muted); cursor: not-allowed; }

    .ds-rta__toolbar {
      display: flex; flex-wrap: wrap; align-items: center; gap: 0.125rem;
      padding: 0.25rem;
      border-bottom: 1px solid var(--border-subtle);
      background: var(--surface-sunken);
      border-top-left-radius: var(--radius-md);
      border-top-right-radius: var(--radius-md);
    }
    .ds-rta__btn {
      width: 28px; height: 28px;
      display: inline-flex; align-items: center; justify-content: center;
      background: transparent; border: none; cursor: pointer;
      color: var(--text-secondary);
      border-radius: var(--radius-sm);
      font: inherit; font-size: 0.875rem;
      transition: background var(--motion-fast) var(--motion-ease),
                  color var(--motion-fast) var(--motion-ease);
    }
    .ds-rta__btn:hover:not(:disabled) { background: var(--surface-raised); color: var(--text-primary); }
    .ds-rta__btn:disabled { cursor: not-allowed; opacity: 0.5; }
    .ds-rta__btn--active {
      background: var(--accent-soft); color: var(--accent);
    }
    .ds-rta__divider {
      width: 1px; height: 16px;
      margin: 0 0.25rem;
      background: var(--border-subtle);
    }

    /* position: relative anchors the absolute placeholder below. Without it
       the placeholder's containing block was the page root, outside the
       shell's scroll container — it stayed pinned on screen over other UI
       while the form scrolled. */
    .ds-rta__editor {
      position: relative;
      min-height: 96px;
      max-height: 320px;
      overflow-y: auto;
      padding: 0.5rem 0.625rem;
      font: inherit; font-size: 0.875rem; line-height: 1.5;
      color: var(--text-primary);
      outline: none;
    }
    .ds-rta__editor::before {
      content: attr(data-placeholder);
      color: var(--text-muted);
      pointer-events: none;
      position: absolute;
      display: none;
    }
    .ds-rta__editor--empty::before { display: inline; }
    .ds-rta__editor p { margin: 0 0 0.5em; }
    .ds-rta__editor p:last-child { margin-bottom: 0; }
    .ds-rta__editor ul,
    .ds-rta__editor ol { margin: 0 0 0.5em 1.25em; padding: 0; }
    .ds-rta__editor a {
      color: var(--accent);
      text-decoration: underline;
    }
    .ds-rta__editor strong { font-weight: 600; }
  `],
})
export class RichTextareaComponent implements ControlValueAccessor, AfterViewInit {
  private readonly translate = inject(TranslateService);
  private readonly dialogs = inject(ConfirmService);
  private readonly sanitizer = inject(DomSanitizer);

  readonly placeholder = input('');
  readonly invalid = input(false);
  /** Accessible name when no visible <label> points at the editor.
   *  Falls back to the placeholder. */
  readonly ariaLabel = input('');
  readonly valueChange = output<string>();
  /** Files pasted or dropped into the editor — a screenshot, an image, a
   *  document. They never go into the text (a pasted picture would land as a
   *  data: URI inside the stored HTML); the host attaches them instead and
   *  may put a link to each where the caret was (`insertLink`). */
  readonly filesPasted = output<DsPastedFiles>();

  @ViewChild('editor', { static: true }) private editor!: ElementRef<HTMLDivElement>;

  /** Active-state of toggle buttons — recomputed on every selection
   *  change so the toolbar reflects what's currently selected. */
  protected readonly active = signal({ bold: false, italic: false, ul: false, ol: false });
  protected readonly isEmpty = signal(true);
  protected readonly disabled = signal(false);

  private onChange: (v: unknown) => void = () => {};
  private onTouched: () => void = () => {};

  ngAfterViewInit(): void {
    // First paint: show placeholder when there's no content.
    this.recomputeEmpty();
  }

  writeValue(value: unknown): void {
    const html = typeof value === 'string' ? value : '';
    if (this.editor) {
      this.editor.nativeElement.innerHTML = this.clean(html);
      this.recomputeEmpty();
    }
  }
  registerOnChange(fn: (v: unknown) => void): void { this.onChange = fn; }
  registerOnTouched(fn: () => void): void { this.onTouched = fn; }
  setDisabledState(isDisabled: boolean): void {
    this.disabled.set(isDisabled);
    if (this.editor) this.editor.nativeElement.contentEditable = String(!isDisabled);
  }

  /** Strip anything executable before an HTML string touches the editor
   *  DOM. See the class comment for why this can't be skipped. */
  private clean(html: string): string {
    return html ? (this.sanitizer.sanitize(SecurityContext.HTML, html) ?? '') : '';
  }

  /** Paste goes through the same sanitiser as writeValue: browsers insert
   *  clipboard HTML into a contenteditable with its attributes intact.
   *  Files on the clipboard go to the host (filesPasted), and pictures are
   *  cut out of pasted HTML — the editor holds text, attachments hold files. */
  protected onPaste(e: ClipboardEvent): void {
    const files = Array.from(e.clipboardData?.files ?? []);
    if (files.length > 0) {
      e.preventDefault();
      this.emitFiles(files, this.caretRange());
      return;
    }
    const html = e.clipboardData?.getData('text/html');
    if (!html) return; // plain text — the browser default is already safe
    e.preventDefault();
    document.execCommand('insertHTML', false, this.withoutImages(this.clean(html)));
    this.onInput();
  }

  protected onDragOver(e: DragEvent): void {
    if (e.dataTransfer?.types.includes('Files')) e.preventDefault();
  }

  /** A file dropped onto the text is an attachment too, not an inline image. */
  protected onDrop(e: DragEvent): void {
    const files = Array.from(e.dataTransfer?.files ?? []);
    if (files.length === 0) return;
    e.preventDefault();
    const at = document.caretRangeFromPoint?.(e.clientX, e.clientY) ?? null;
    this.emitFiles(files, at && this.inEditor(at) ? at : this.caretRange());
  }

  /** The caret inside the editor, or null when the selection is elsewhere. */
  private caretRange(): Range | null {
    const sel = window.getSelection();
    if (!sel || sel.rangeCount === 0) return null;
    const r = sel.getRangeAt(0);
    return this.inEditor(r) ? r.cloneRange() : null;
  }

  private inEditor(r: Range): boolean {
    return this.editor.nativeElement.contains(r.startContainer);
  }

  /** Hands the files to the host with a way back into the text: the range is
   *  live, so a link inserted after an upload still lands where the caret
   *  was, even if text was typed elsewhere meanwhile. Links for several files
   *  follow one another; without a caret they go at the end. */
  private emitFiles(files: File[], at: Range | null): void {
    const range = at ?? null;
    range?.collapse(false);
    const root = this.editor.nativeElement;
    this.filesPasted.emit({
      files,
      insertLink: (href, text) => {
        const a = document.createElement('a');
        a.setAttribute('href', href);
        a.textContent = text;
        const space = document.createTextNode('\u00a0');
        if (range && root.contains(range.startContainer)) {
          range.insertNode(space);
          range.insertNode(a);
          range.setStartAfter(space);
          range.collapse(true);
        } else {
          root.append(a, space);
        }
        this.onInput();
      },
    });
  }

  private withoutImages(html: string): string {
    if (!html.includes('<img')) return html;
    const doc = new DOMParser().parseFromString(`<body>${html}</body>`, 'text/html');
    doc.querySelectorAll('img, picture, video').forEach((el) => el.remove());
    return doc.body.innerHTML;
  }

  /** Translate via the injected service so the template stays terse
   *  and we don't have to plumb TranslateModule into every consumer. */
  protected t(key: string): string {
    return this.translate.instant(key);
  }

  /** Toolbar button → execCommand. Wrapped so we can recompute
   *  toolbar state after the command lands. preventDefault on
   *  (mousedown) elsewhere keeps focus in the editor. */
  protected exec(cmd: string, value?: string): void {
    document.execCommand(cmd, false, value);
    this.editor.nativeElement.focus();
    this.onInput();
    this.updateActive();
  }

  /** Link insertion — ask for the URL, normalise a bare domain to https,
   *  then wrap the selection. Empty / cancelled is a no-op, so the existing
   *  selection stays intact.
   *
   *  The range is captured *before* the dialog opens and restored after.
   *  The native prompt() this replaced was browser chrome and left the
   *  document selection alone; a dialog is DOM, and focusing its input
   *  collapses the selection in the editor — which would make
   *  execCommand('createLink') apply to nothing. */
  protected async insertLink(): Promise<void> {
    const saved = this.captureRange();
    const raw = (await this.dialogs.prompt({
      label: this.t('ds.richTextarea.linkPrompt'),
      placeholder: 'https://',
      confirmLabel: this.t('common.add'),
    }) ?? '').trim();
    if (!raw) return;
    this.restoreRange(saved);
    const url = /^https?:\/\//i.test(raw) ? raw : 'https://' + raw;
    this.exec('createLink', url);
  }

  /** The current selection, but only when it is inside this editor. */
  private captureRange(): Range | null {
    const sel = document.getSelection();
    if (!sel || sel.rangeCount === 0) return null;
    const range = sel.getRangeAt(0);
    return this.editor.nativeElement.contains(range.commonAncestorContainer)
      ? range.cloneRange()
      : null;
  }

  private restoreRange(range: Range | null): void {
    this.editor.nativeElement.focus();
    if (!range) return;
    const sel = document.getSelection();
    if (!sel) return;
    sel.removeAllRanges();
    sel.addRange(range);
  }

  /** Bound to (input) on the editor div. Updates the model and
   *  recomputes the placeholder visibility. */
  protected onInput(): void {
    const html = this.editor.nativeElement.innerHTML;
    // Treat just <br> / empty <p> as truly empty so the placeholder
    // re-appears when the user deletes everything.
    const cleaned = html.replace(/<(p|br|div)( [^>]*)?>(\s|&nbsp;)*<\/(p|div)>|<br( [^>]*)?\/?>/gi, '').trim();
    const out = cleaned === '' ? '' : html;
    this.onChange(out);
    this.valueChange.emit(out);
    this.recomputeEmpty();
  }

  protected onBlur(): void { this.onTouched(); }

  /** Recompute which toolbar buttons should look active by querying
   *  the document command state. Browsers vary slightly here; the
   *  rough mapping below works on Chromium / WebKit / Gecko 2025. */
  protected updateActive(): void {
    try {
      this.active.set({
        bold:   document.queryCommandState('bold'),
        italic: document.queryCommandState('italic'),
        ul:     document.queryCommandState('insertUnorderedList'),
        ol:     document.queryCommandState('insertOrderedList'),
      });
    } catch {
      // Some sandboxes (jsdom in tests) don't implement queryCommandState.
      this.active.set({ bold: false, italic: false, ul: false, ol: false });
    }
  }

  private recomputeEmpty(): void {
    if (!this.editor) return;
    const text = (this.editor.nativeElement.textContent || '').trim();
    this.isEmpty.set(text === '');
  }
}
