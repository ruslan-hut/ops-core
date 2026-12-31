import { ChangeDetectionStrategy, Component, TemplateRef, computed, inject, input, linkedSignal, output } from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { WikiSection } from '../../state/wiki.store';
import { DocSection, DocumentMeta, DocumentsStore } from '../../state/documents.store';

import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { FileSrcDirective } from '../../../ui/primitives/file-src.directive';
import { MermaidComponent } from './mermaid.component';
import { CodeToken, codeTokens } from '../../core/code-tokens';

/** One renderable section — the wiki union and the document-portal
 *  extensions share field names by design. */
export type AnySection = WikiSection | DocSection;

/**
 * The typed-section renderer shared by the static handbook reader
 * (wiki-doc), the document reader (document-view) and the import wizard's
 * live preview. Extracted from wiki-doc.component so the section
 * vocabulary has exactly one rendering.
 */
@Component({
  selector: 'op-wiki-sections',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgTemplateOutlet, RouterLink, TranslateModule, CardComponent, IconComponent, FileSrcDirective, MermaidComponent],
  template: `
    <article class="wd__body">
      @for (s of sections(); track $index; let i = $index) {
        @if (collapsible() && s.type === 'h2') {
          <div class="wd__heading">
            <h2 class="wd__group">
              <button class="wd__toggle" type="button"
                  (click)="toggle(groupAt(i))"
                  [attr.aria-expanded]="isOpen(groupAt(i))">
                <ds-icon [name]="isOpen(groupAt(i)) ? 'expand_more' : 'chevron_right'" [size]="18" />
                <span class="ds-h3 wd__toggle-title">{{ s.text }}</span>
              </button>
            </h2>
            @if (groupAt(i) === 0) {
              <button class="wd__expand-all" type="button" (click)="toggleAll()">
                <ds-icon [name]="allOpen() ? 'unfold_less' : 'unfold_more'" [size]="16" />
                <span>{{ (allOpen() ? 'wiki.docs.collapseAll' : 'wiki.docs.expandAll') | translate }}</span>
              </button>
            }
          </div>
        } @else if (visible(i)) {
        <div class="wd__section" [class.wd__section--grouped]="collapsible() && groupAt(i) >= 0"
             [attr.id]="anchors()?.get(i) ?? null">
        @switch (s.type) {
          @case ('h1') {
            <h2 class="ds-h2 wd__h1" [attr.tabindex]="anchors()?.has(i) ? -1 : null">{{ s.text }}</h2>
          }
          @case ('h2') {
            <h3 class="ds-h3 wd__h2" [attr.tabindex]="anchors()?.has(i) ? -1 : null">{{ s.text }}</h3>
          }
          @case ('h3') {
            <h4 class="wd__h3">{{ s.text }}</h4>
          }
          @case ('p') {
            <p class="wd__p" [class.wd__p--strong]="isStrong(s)">{{ s.text }}</p>
          }
          @case ('quote') {
            <blockquote class="wd__quote">{{ s.text }}</blockquote>
          }
          @case ('example') {
            <pre class="wd__example">{{ s.text }}</pre>
          }
          @case ('code') {
            <figure class="wd__code">
              <figcaption class="wd__code-lang">{{ s.lang }}</figcaption>
              <pre class="wd__example wd__example--code" tabindex="0"
                   [attr.aria-label]="('wiki.import.sectionType.code' | translate) + (s.lang ? ' ' + s.lang : '')"><code>@for (t of codeTokens(s); track $index) {<span [class]="'wd__tk wd__tk--' + t.kind">{{ t.text }}</span>}</code></pre>
            </figure>
          }
          @case ('list') {
            @if (checks(s); as ck) {
              <ul class="wd__list wd__list--checks">
                @for (item of s.items ?? []; track $index; let ii = $index) {
                  <li>
                    <ds-icon [name]="ck[ii] ? 'check_box' : 'check_box_outline_blank'" [size]="18" />
                    <span><span class="wd__check-state">{{ (ck[ii] ? 'wiki.reader.checked' : 'wiki.reader.unchecked') | translate }} </span>{{ item }}</span>
                  </li>
                }
              </ul>
            } @else if (isOrdered(s)) {
              <ol class="wd__list wd__list--ordered" [attr.start]="listStart(s)">
                @for (item of s.items ?? []; track $index) {
                  <li>{{ item }}</li>
                }
              </ol>
            } @else {
              <ul class="wd__list">
                @for (item of s.items ?? []; track $index) {
                  <li>{{ item }}</li>
                }
              </ul>
            }
          }
          @case ('callout') {
            <aside class="wd__callout"
                   [class.wd__callout--info]="(s.tone ?? 'info') === 'info'"
                   [class.wd__callout--warning]="s.tone === 'warning'"
                   [class.wd__callout--danger]="s.tone === 'danger'">
              <ds-icon
                [name]="s.tone === 'danger' ? 'report' : s.tone === 'warning' ? 'warning' : 'info'"
                [size]="18" />
              <p>{{ s.text }}</p>
            </aside>
          }
          @case ('note') {
            <ds-card padding="md" class="wd__note">
              <div class="wd__note-head">
                <div class="wd__note-icon" aria-hidden="true">
                  <ds-icon [name]="s.icon ?? 'lightbulb'" [size]="18" />
                </div>
                <div class="wd__note-title">{{ s.title }}</div>
              </div>
              <p class="wd__note-body">{{ s.body }}</p>
              @let link = noteLink(s);
              @if (restriction(s); as reason) {
                <p class="wd__note-body"><ds-icon name="lock" [size]="14" /> {{ reason | translate }}</p>
              } @else if (link) {
                <a class="wd__note-link" [routerLink]="link.route" [fragment]="link.fragment">
                  <span>{{ link.label }}</span>
                  <ds-icon name="arrow_forward" [size]="14" />
                </a>
              }
            </ds-card>
          }
          @case ('image') {
            <figure class="wd__figure">
              @if (fileId(s)) {
                <img [dsFileSrc]="fileId(s)" [alt]="alt(s)" loading="lazy" />
              } @else if (src(s)) {
                <img [src]="src(s)" [alt]="alt(s)" loading="lazy" />
              }
              @if (alt(s)) {
                <figcaption>{{ alt(s) }}</figcaption>
              }
            </figure>
          }
          @case ('video') {
            <figure class="wd__figure">
              @if (fileId(s)) {
                <video class="wd__video" [dsFileSrc]="fileId(s)" controls preload="metadata"></video>
              }
              @if (alt(s)) {
                <figcaption>{{ alt(s) }}</figcaption>
              }
            </figure>
          }
          @case ('table') {
            <div class="wd__table-wrap">
              <table class="wd__table" [class.wd__table--header]="isHeader(s)">
                <tbody>
                  @for (row of rows(s); track $index; let ri = $index) {
                    <tr>
                      @for (cell of row; track $index) {
                        @if (ri === 0 && isHeader(s)) {
                          <th>{{ cell }}</th>
                        } @else {
                          <td>{{ cell }}</td>
                        }
                      }
                    </tr>
                  }
                </tbody>
              </table>
            </div>
          }
          @case ('link') {
            @if (docFor(s); as doc) {
              <a class="wd__extlink" [routerLink]="['/wiki/doc', doc.id]">
                <ds-icon name="description" [size]="16" />
                <span>{{ label(s) || doc.title }}</span>
              </a>
            } @else {
              <a class="wd__extlink" [href]="url(s)" target="_blank" rel="noopener">
                <ds-icon name="open_in_new" [size]="16" />
                <span>{{ label(s) || url(s) }}</span>
              </a>
            }
          }
          @case ('diagram') {
            <ds-card padding="md" stack="md" class="wd__diagram">
              @if (fileId(s)) {
                <img class="wd__diagram-img" [dsFileSrc]="fileId(s)" [alt]="alt(s)" loading="lazy" />
              } @else if (src(s)) {
                <img class="wd__diagram-img" [src]="src(s)" [alt]="alt(s)" loading="lazy" />
              } @else if (diagramSource(s)) {
                <op-mermaid [source]="diagramSource(s)" />
              } @else {
                <div class="wd__diagram-empty">
                  <ds-icon name="account_tree" [size]="32" />
                  <span>{{ 'wiki.docs.noPreview' | translate }}</span>
                </div>
              }
              @if (url(s)) {
                <a class="wd__extlink wd__diagram-open" [href]="url(s)" target="_blank" rel="noopener">
                  <ds-icon name="open_in_new" [size]="16" />
                  <span>{{ 'wiki.docs.openBoard' | translate }}</span>
                </a>
              }
            </ds-card>
          }
        }
        @if (after(); as tpl) {
          <ng-container [ngTemplateOutlet]="tpl" [ngTemplateOutletContext]="{ $implicit: i }" />
        }
        </div>
        }
      }
    </article>
  `,
  styles: [`
    /* overflow-wrap: anywhere — pasted URLs are one unbreakable word and
       would otherwise push a 360px viewport sideways. */
    .wd__body {
      display: flex;
      flex-direction: column;
      gap: 0.75rem;
      line-height: 1.65;
      min-width: 0;
      overflow-wrap: anywhere;
    }
    .wd__h1 { margin: 1.25rem 0 0.25rem; }
    .wd__h2 { margin: 0.75rem 0 0; color: var(--text-secondary); }
    .wd__h3 {
      margin: 0.625rem 0 0;
      font-family: var(--font-display);
      font-weight: 600;
      font-size: 1rem;
      letter-spacing: 0.01em;
      color: var(--text-primary);
    }

    /* Toggle-group content is inset like Notion's toggle body so the
       hierarchy under a collapsed heading stays visible. */
    .wd__section { display: contents; }
    .wd__section--grouped {
      display: block;
      padding-left: 1rem;
    }
    @media (min-width: 768px) {
      .wd__section--grouped { padding-left: 1.625rem; }
    }
    .wd__p {
      margin: 0;
      color: var(--text-primary);
      font-size: 0.9375rem;
    }
    .wd__p--strong {
      margin-top: 0.375rem;
      font-weight: 600;
    }
    .wd__list {
      margin: 0;
      padding-left: 1.25rem;
      /* Tailwind's preflight resets list-style to none — restore the
         markers explicitly or bullets and numbers silently vanish. */
      list-style: disc outside;
      display: flex;
      flex-direction: column;
      gap: 0.5rem;
      font-size: 0.9375rem;
      line-height: 1.55;
    }
    .wd__p, .wd__list li { text-wrap: pretty; }
    .wd__list li::marker { color: var(--accent); }
    .wd__list--ordered {
      padding-left: 1.625rem;
      list-style: decimal outside;
    }
    .wd__list--ordered li::marker {
      font-family: var(--font-display);
      font-weight: 600;
    }
    .wd__list--checks {
      list-style: none;
      padding-left: 0.25rem;
    }
    .wd__list--checks li {
      display: flex;
      align-items: flex-start;
      gap: 0.5rem;
    }
    .wd__list--checks ds-icon {
      flex-shrink: 0;
      margin-top: 0.1875rem;
      color: var(--text-muted);
    }

    .wd__check-state { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
    .wd__heading { display: flex; align-items: center; gap: 0.5rem; border-bottom: 1px solid var(--border-subtle); }
    .wd__group { flex: 1; min-width: 0; margin: 0; font: inherit; }
    .wd__toggle {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      width: 100%;
      min-height: 40px;
      padding: 0.625rem 0.25rem;
      background: none;
      border: none;
      border-radius: 0;
      cursor: pointer;
      text-align: left;
      color: var(--text-secondary);
      transition: color var(--motion-fast) var(--motion-ease);
    }
    .wd__toggle:hover { color: var(--accent); }
    .wd__toggle-title { margin: 0; color: inherit; }

    .wd__expand-all {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      min-height: 40px; max-width: 46%;
      padding: 0.25rem 0.375rem;
      background: none;
      border: none;
      cursor: pointer;
      color: var(--text-secondary);
      font-size: 0.8125rem;
    }
    .wd__expand-all:hover { color: var(--accent); }

    .wd__quote {
      margin: 0;
      padding: 0.75rem 1rem;
      border-left: 3px solid var(--accent);
      color: var(--text-secondary);
      font-style: italic;
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
    }
    .wd__example {
      margin: 0;
      padding: 0.875rem 1rem;
      background: var(--surface-sunken);
      border-radius: var(--radius-sm);
      box-shadow: var(--edge-contrast);
      color: var(--text-secondary);
      font-family: var(--font-sans);
      font-size: 0.875rem;
      white-space: pre-wrap;
      line-height: 1.6;
    }

    .wd__code { margin: 0; display: flex; flex-direction: column; gap: 0.25rem; }
    .wd__code-lang {
      font-size: 0.75rem;
      color: var(--text-muted);
      text-transform: uppercase;
      letter-spacing: 0.04em;
    }
    .wd__example--code {
      font-family: var(--font-mono);
      font-size: 0.8125rem;
      color: var(--text-primary);
      white-space: pre;
      overflow-x: auto;
      tab-size: 4;
    }
    .wd__example--code:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }

    .wd__tk--keyword { font-weight: 600; }
    .wd__tk--string { color: var(--status-done-fg); }
    .wd__tk--comment { color: var(--text-secondary); font-style: italic; }
    .wd__tk--number { color: var(--priority-high-fg); }
    .wd__tk--meta { color: var(--status-blocked-fg); }

    .wd__callout {
      display: flex;
      gap: 0.625rem;
      padding: 0.75rem 0.875rem;
      border-radius: var(--radius-md);
      box-shadow: var(--edge-contrast);
      background: var(--surface-sunken);
      color: var(--text-secondary);
      font-size: 0.875rem;
      line-height: 1.55;
    }
    .wd__callout p { margin: 0; }
    .wd__callout--info {
      background: var(--accent-soft);
      color: var(--text-primary);
    }
    .wd__callout--warning {
      background: var(--priority-high-bg);
      color: var(--text-primary);
    }
    .wd__callout--danger {
      background: var(--status-blocked-bg);
      color: var(--text-primary);
    }

    .wd__note {
      border-left: 3px solid var(--accent);
      background: linear-gradient(180deg, var(--accent-soft), var(--surface-raised));
    }
    .wd__note-head {
      display: flex;
      align-items: center;
      gap: 0.5rem;
      margin-bottom: 0.375rem;
    }
    .wd__note-icon {
      width: 28px; height: 28px;
      border-radius: var(--radius-sm);
      background: var(--accent);
      color: var(--accent-fg);
      display: inline-flex;
      align-items: center;
      justify-content: center;
    }
    .wd__note-title {
      font-family: var(--font-display);
      font-weight: 600;
      font-size: 0.9375rem;
      letter-spacing: 0.01em;
      text-transform: uppercase;
      color: var(--text-primary);
    }
    .wd__note-body {
      margin: 0;
      color: var(--text-secondary);
      font-size: 0.875rem;
      line-height: 1.55;
    }
    .wd__note-link {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      margin-top: 0.5rem;
      color: var(--accent);
      font-size: 0.8125rem;
      font-weight: 600;
      text-decoration: none;
    }
    .wd__note-link:hover { text-decoration: underline; }

    .wd__figure {
      margin: 0;
      display: flex;
      flex-direction: column;
      gap: 0.375rem;
    }
    .wd__figure img,
    .wd__video,
    .wd__diagram-img {
      max-width: 100%;
      border-radius: var(--radius-md);
      border: 1px solid var(--border-subtle);
      background: var(--surface-sunken);
    }
    .wd__figure img.ds-file-loading,
    .wd__video.ds-file-loading,
    .wd__diagram-img.ds-file-loading { min-height: 6rem; }
    .wd__figure img.ds-file-failed,
    .wd__video.ds-file-failed,
    .wd__diagram-img.ds-file-failed { min-height: 3rem; opacity: 0.4; }
    .wd__figure figcaption {
      color: var(--text-muted);
      font-size: 0.8125rem;
    }

    .wd__table-wrap {
      overflow-x: auto;
      border: 1px solid var(--border-subtle);
      border-radius: var(--radius-md);
    }
    .wd__table {
      border-collapse: collapse;
      width: 100%;
      font-size: 0.875rem;
    }
    .wd__table th,
    .wd__table td {
      padding: 0.5rem 0.75rem;
      border-bottom: 1px solid var(--border-subtle);
      text-align: left;
      vertical-align: top;
      min-width: 6rem;
    }
    .wd__table th {
      background: var(--surface-sunken);
      border-bottom: none;
      color: var(--text-secondary);
      font-weight: 600;
      white-space: nowrap;
    }
    .wd__table tr:last-child td { border-bottom: none; }

    .wd__extlink {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      color: var(--accent);
      font-size: 0.875rem;
      font-weight: 500;
      text-decoration: none;
      align-self: flex-start;
      min-width: 0;
      max-width: 100%;
    }
    .wd__extlink:hover { text-decoration: underline; }
    .wd__extlink > span { min-width: 0; }
    .wd__extlink > ds-icon { flex-shrink: 0; }

    /* Rhythm comes from stack="md" on the card — see ds-card. */
    .wd__diagram-empty {
      display: flex;
      flex-direction: column;
      align-items: center;
      gap: 0.5rem;
      padding: 1.5rem;
      color: var(--text-muted);
      font-size: 0.875rem;
    }
    .wd__diagram-open { margin-top: 0.125rem; }
    /* An anchored section clears the fixed top bar when scrolled to. The
       wrapper is display: contents, so the margin sits on what it holds. */
    .wd__section[id] > * { scroll-margin-top: 4.5rem; }
  `]
})
export class WikiSectionsComponent {
  private readonly documents = inject(DocumentsStore);

  readonly sections = input.required<AnySection[]>();

  /** Each h2 controls the following sections until the next h1 or h2.
   *  The static handbook and import preview use ordinary headings. */
  readonly collapsible = input(false);

  /** Per section index: the id it carries, so a link can land on it (the
   *  review screen's findings and headings). */
  readonly anchors = input<ReadonlyMap<number, string> | null>(null);

  /** Rendered after every section, with its index as the implicit context —
   *  the host decides where it has something to add (a finding's tasks). */
  readonly after = input<TemplateRef<{ $implicit: number }> | null>(null);

  /** Per section index: the toggle group it belongs to. -1 = always
   *  visible (content before the first h2; h1 headings reset grouping so
   *  top-level parts stay visible). h2 headers carry their own group. */
  private readonly groupIndexes = computed<number[]>(() => {
    const out: number[] = [];
    let group = -1;
    let current = -1;
    for (const s of this.sections()) {
      if (s.type === 'h1') {
        current = -1;
        out.push(-1);
        continue;
      }
      if (s.type === 'h2') {
        current = ++group;
        out.push(current);
        continue;
      }
      out.push(current);
    }
    return out;
  });

  protected readonly groupCount = computed(() => {
    const idx = this.groupIndexes();
    return idx.length ? Math.max(...idx) + 1 : 0;
  });

  // The reader starts searchable. Previews keep their compact default.
  readonly initialGroups = input<ReadonlySet<number> | 'all'>();
  readonly groupsChanged = output<ReadonlySet<number>>();
  private readonly open = linkedSignal<ReadonlySet<number>>(() => {
    this.sections();
    const initial = this.initialGroups();
    return initial === 'all' ? this.everyGroup() : initial ?? new Set<number>();
  });

  private everyGroup(): Set<number> {
    return new Set(Array.from({ length: this.groupCount() }, (_, g) => g));
  }

  private updateGroups(groups: ReadonlySet<number>): void {
    this.open.set(groups);
    this.groupsChanged.emit(groups);
  }

  protected readonly allOpen = computed(
    () => this.groupCount() > 0 && this.open().size === this.groupCount()
  );

  protected groupAt(i: number): number {
    return this.groupIndexes()[i] ?? -1;
  }

  protected isOpen(group: number): boolean {
    return group < 0 || this.open().has(group);
  }

  protected visible(i: number): boolean {
    if (!this.collapsible()) return true;
    return this.isOpen(this.groupAt(i));
  }

  protected toggle(group: number): void {
    if (group < 0) return;
    const next = new Set(this.open());
    if (next.has(group)) next.delete(group);
    else next.add(group);
    this.updateGroups(next);
  }

  protected toggleAll(): void {
    this.updateGroups(this.allOpen() ? new Set() : this.everyGroup());
  }

  protected checks(s: AnySection): boolean[] | undefined {
    const ck = (s as DocSection).checked;
    return ck && ck.length ? ck : undefined;
  }

  protected isOrdered(s: AnySection): boolean {
    return (s as DocSection).ordered ?? false;
  }

  private readonly tokenCache = new WeakMap<AnySection, CodeToken[]>();

  /** Highlighting tokens of a code section, split once per section object. */
  protected codeTokens(s: AnySection): CodeToken[] {
    let tokens = this.tokenCache.get(s);
    if (!tokens) {
      tokens = codeTokens((s as DocSection).lang, s.text ?? '');
      this.tokenCache.set(s, tokens);
    }
    return tokens;
  }

  /** Non-1 start number of an ordered list, null otherwise (attr omitted). */
  protected listStart(s: AnySection): number | null {
    const start = (s as DocSection).start ?? 0;
    return start > 1 ? start : null;
  }

  protected isStrong(s: AnySection): boolean {
    return (s as DocSection).strong ?? false;
  }

  /** Link sections whose URL matches an imported document open in-portal
   *  instead of jumping out to the external source (same resolution the
   *  responsibility matrix uses). */
  protected docFor(s: AnySection): DocumentMeta | undefined {
    const u = (s as DocSection).url;
    if (!u) return undefined;
    const doc = this.documents.resolveUrl(u);
    return doc && doc.status !== 'link_only' ? doc : undefined;
  }

  // The template is typed against the union — these narrowing helpers keep
  // it free of `$any` casts for fields only one branch carries.
  protected restriction(s: AnySection): string | undefined {
    return (s as WikiSection).restriction;
  }
  protected noteLink(s: AnySection): WikiSection['link'] {
    return (s as WikiSection).link;
  }
  protected fileId(s: AnySection): string {
    return (s as DocSection).fileId ?? '';
  }
  protected src(s: AnySection): string {
    return (s as DocSection).src ?? '';
  }
  protected alt(s: AnySection): string {
    return (s as DocSection).alt ?? '';
  }
  protected rows(s: AnySection): string[][] {
    return (s as DocSection).rows ?? [];
  }
  protected isHeader(s: AnySection): boolean {
    return (s as DocSection).header ?? false;
  }
  protected url(s: AnySection): string {
    return (s as DocSection).url ?? '';
  }
  protected label(s: AnySection): string {
    return (s as DocSection).label ?? '';
  }
  protected diagramSource(s: AnySection): string {
    const d = s as DocSection;
    return d.format === 'mermaid' ? (d.source ?? '') : '';
  }
}
