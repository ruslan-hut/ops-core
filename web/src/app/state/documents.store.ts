import type { HttpContext } from '@angular/common/http';
import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, from, switchMap, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { normalizeDocUrl } from './doc-url';

/** Section union — the static wiki's types plus the document-portal
 *  extensions (image / video / table / link / diagram). Field names mirror
 *  the server's documents.Section. */
export type DocSectionType =
  | 'h1' | 'h2' | 'h3' | 'p' | 'list' | 'note' | 'callout' | 'example' | 'quote'
  | 'image' | 'video' | 'table' | 'link' | 'diagram' | 'code';

export interface DocSection {
  type: DocSectionType;
  text?: string;
  items?: string[];
  /** parallel to items — marks the list as a checklist. */
  checked?: boolean[];
  /** numbered list — renders 1./2./3.; checked takes precedence. */
  ordered?: boolean;
  /** first number of an ordered list when it isn't 1 — a step list
   *  resuming after an interleaved screenshot keeps its numbering. */
  start?: number;
  /** fully-bold paragraph (FAQ question, checklist group label) —
   *  renders with lead-in weight. */
  strong?: boolean;
  icon?: string;
  title?: string;
  body?: string;
  tone?: 'info' | 'danger' | 'warning';
  /** image / video + diagram preview: stored file reference. */
  fileId?: string;
  alt?: string;
  /** transient — preview/commit payloads only (remote URL or data-URI). */
  src?: string;
  rows?: string[][];
  header?: boolean;
  url?: string;
  label?: string;
  format?: 'miro' | 'mermaid';
  /** code: the listing's language, lower case (bsl, go, sql, …). */
  lang?: string;
  source?: string;
}

/** A document whose content matches a search (api documents.SearchHit):
 *  the passage that shows it, and the [start, end) ranges of the matched
 *  words in it — string offsets, ready to slice. */
export interface DocSearchHit {
  id: string;
  snippet: string;
  marks: [number, number][];
}

export type DocStatus = 'imported' | 'manual' | 'link_only';
export type DocKind = 'document' | 'diagram';

/** What a document is for (api documents.Category*); '' = not set. */
export type DocCategory = '' | 'brief' | 'spec' | 'instruction' | 'plan' | 'notes' | 'review' | 'other';
export const DOC_CATEGORIES: readonly Exclude<DocCategory, ''>[] =
  ['brief', 'spec', 'instruction', 'plan', 'notes', 'review', 'other'];

/** Who reads a document outside the restricted sections (api
 *  documents.Access*); '' = the whole company. A section overrides it.
 *  Outside projects its author reads it whatever this says. */
export type DocAccess = '' | 'chiefs' | 'department' | 'people' | 'project';

/** The knowledge-graph card fields the portal reads (api documents.GraphCard). */
export interface DocGraphCard {
  /** reg · instr · flow · form · tool · train · tmpl · tracker · registry ·
   *  report · checklist · folder · container · other. */
  docType?: string;
  aliases?: string[];
  /** Position in the training-materials register. */
  catalog?: { pos: number; section?: string; title?: string };
}

export interface DocSource {
  url: string;
  provider: string;
  normKey: string;
  fetchedAt?: string;
}

export interface DocumentMeta {
  id: string;
  title: string;
  icon?: string;
  summary?: string;
  kind: DocKind;
  /** Content language, one of DOC_LANGS. */
  lang: string;
  /** The other language versions of the material that the reader has. Only
   *  GET /documents answers it. */
  versionIds?: string[];
  /** Since when the Ukrainian version has text this translation has not caught
   *  up with. Only for a reader of both; only GET /documents answers it. */
  translationStaleSince?: string;
  status: DocStatus;
  source?: DocSource;
  category?: DocCategory;
  /** Restricted section the document is closed to; absent = open to all. */
  section?: string;
  /** Projects the document is a material of. */
  projectIds?: string[];
  /** 1C unit that keeps the document — its managers edit it. */
  ownerUnitId?: string;
  access?: DocAccess;
  /** Lower-case emails a 'people' document is open to. */
  readers?: string[];
  /** The wiki section it is filed under (WikiRubric id); absent files it by
   *  register section or type. */
  rubricId?: string;
  /** The free-text shelf from before wiki sections — read only, gone once
   *  the server's rubric migration ran. */
  rubric?: string;
  /** Its author: outside projects, they and the admins edit it. */
  createdBy?: string;
  /** Knowledge-graph card. Every document is in the graph; a closed one with
   *  its card only — its content still goes to its readers alone. */
  graph?: DocGraphCard;
  /** Served as a card without its content: the caller sees the document's
   *  title, access and links, not what it says (G107). */
  contentRestricted?: boolean;
  createdAt: string;
  updatedAt: string;
}

/** A place in a material's set of language versions. */
export interface DocVersion {
  id: string;
  lang: string;
}

/** What POST / PATCH /documents answer with. */
export interface DocWriteResult {
  document: PortalDocument;
  warnings: string[];
}

export interface DocHistory {
  at: string;
  by: string;
  action: string;
}

export interface PortalDocument extends DocumentMeta {
  sections?: DocSection[];
  history?: DocHistory[];
  createdBy: string;
  updatedBy?: string;
}

/** True when an icon value is an emoji glyph (e.g. the Notion page icon)
 *  rather than a Material Symbols ligature name. Material names are ASCII
 *  snake_case — anything else renders as text, not through ds-icon. */
export function isEmojiIcon(icon: string | undefined): boolean {
  return !!icon && !/^[a-z0-9_]+$/.test(icon);
}

/** Default card icon per provider / kind when the document has none. */
export function docIcon(d: Pick<DocumentMeta, 'icon' | 'kind' | 'source'>): string {
  if (d.icon) return d.icon;
  if (d.kind === 'diagram') return 'account_tree';
  switch (d.source?.provider) {
    case 'notion': return 'article';
    case 'gdoc': return 'description';
    case 'gdrive': return 'folder_open';
    case 'gsheet': return 'table_chart';
    case 'gslide': return 'co_present';
    case 'miro': return 'account_tree';
    default: return 'menu_book';
  }
}

/** The list row of a full document: the list never holds content. */
function toMeta(d: PortalDocument): DocumentMeta {
  const { sections, history, updatedBy, ...meta } = d;
  return meta;
}

@Injectable({ providedIn: 'root' })
export class DocumentsStore {
  private readonly api = inject(ApiService);

  private readonly _list = signal<DocumentMeta[]>([]);
  private readonly _loading = signal(false);
  private readonly _error = signal<string | null>(null);
  private loaded = false;

  readonly list = this._list.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly error = this._error.asReadonly();

  /** Full documents cached per id — the reader's source. */
  private readonly _docs = signal<Map<string, PortalDocument>>(new Map());

  /** normKey → meta, drives the matrix link swap. Keys are recomputed
   *  from the source URL so documents saved before a normalizer upgrade
   *  still match (the stored normKey is only the fallback). */
  readonly byNormKey = computed<Map<string, DocumentMeta>>(() => {
    const m = new Map<string, DocumentMeta>();
    for (const d of this._list()) {
      if (!d.source) continue;
      const key = normalizeDocUrl(d.source.url)?.key ?? d.source.normKey;
      if (key) m.set(key, d);
    }
    return m;
  });

  readonly byId = computed(() => new Map(this._list().map((d) => [d.id, d] as const)));

  /** Documents whose content opens in-app (everything but link_only). */
  resolveUrl(url: string): DocumentMeta | undefined {
    const norm = normalizeDocUrl(url);
    if (!norm) return undefined;
    return this.byNormKey().get(norm.key);
  }

  load(force = false, context?: HttpContext): Observable<DocumentMeta[]> {
    if (this.loaded && !force) {
      return new Observable((sub) => {
        sub.next(this._list());
        sub.complete();
      });
    }
    this._loading.set(true);
    this._error.set(null);
    return this.api.get<DocumentMeta[]>('/documents', undefined, context).pipe(
      tap({
        next: (list) => {
          this._list.set(Array.isArray(list) ? list : []);
          this._loading.set(false);
          this.loaded = true;
        },
        error: (e) => {
          this._loading.set(false);
          this._error.set(String(e?.error?.code ?? 'load_failed'));
        }
      })
    );
  }

  /** Refetch the list when a server-side event changed documents outside
   *  the document.* events (a graph import sets graph cards). No-op until
   *  the list was loaded once. */
  reload(): void {
    if (!this.loaded) return;
    this.load(true).subscribe({ error: () => {} });
  }

  doc(id: string): PortalDocument | undefined {
    return this._docs().get(id);
  }

  /** Full-text search over the documents' content (GET /documents/search):
   *  only documents the caller reads, best first. */
  search(q: string, context?: HttpContext): Observable<DocSearchHit[]> {
    return this.api.get<DocSearchHit[]>('/documents/search', { q }, context);
  }

  loadDoc(id: string, context?: HttpContext): Observable<PortalDocument> {
    return this.api.get<PortalDocument>(`/documents/${id}`, undefined, context).pipe(
      tap((d) => this._docs.update((m) => new Map(m).set(id, d)))
    );
  }

  applyCreated(meta: DocumentMeta): void {
    this._list.update((cur) => {
      if (cur.some((x) => x.id === meta.id)) return cur.map((x) => (x.id === meta.id ? meta : x));
      return [...cur, meta].sort((a, b) => a.title.localeCompare(b.title));
    });
  }

  applyUpdated(meta: DocumentMeta): void {
    this._list.update((cur) => {
      if (!cur.some((x) => x.id === meta.id)) return [...cur, meta];
      // Neither an event nor a write's answer names the versions: only the
      // list does, and a change of them reloads it.
      return cur.map((x) => (x.id === meta.id
        ? { ...meta, versionIds: x.versionIds, translationStaleSince: x.translationStaleSince } : x));
    });
    // The cached body is stale now — drop it so the reader refetches.
    this._docs.update((m) => {
      if (!m.has(meta.id)) return m;
      const next = new Map(m);
      next.delete(meta.id);
      return next;
    });
  }

  /** A document's content as Markdown (GET /documents/:id?format=markdown). */
  markdown(id: string, context?: HttpContext): Observable<string> {
    return this.api.getBlob(`/documents/${id}?format=markdown`, context).pipe(switchMap((b) => from(b.text())));
  }

  /** The sections a Markdown text would be saved as — the material editor's preview. */
  previewMarkdown(markdown: string, context?: HttpContext): Observable<{ sections: DocSection[]; warnings: string[] }> {
    return this.api.post<{ sections: DocSection[]; warnings: string[] }>('/documents/markdown-preview', { markdown }, context);
  }

  create(body: Record<string, unknown>): Observable<DocWriteResult> {
    return this.api.post<DocWriteResult>('/documents', body).pipe(tap((r) => this.applyCreated(toMeta(r.document))));
  }

  patch(id: string, body: Record<string, unknown>): Observable<DocWriteResult> {
    return this.api.patch<DocWriteResult>(`/documents/${id}`, body).pipe(tap((r) => this.applyUpdated(toMeta(r.document))));
  }

  /** Sets the material's language versions: the complete set, the document
   *  itself included; an empty one leaves every document on its own. */
  setVersions(id: string, versions: readonly DocVersion[]): Observable<DocumentMeta[]> {
    return this.api.put<unknown>(`/documents/${id}/versions`, { versions }).pipe(switchMap(() => this.load(true)));
  }

  /** An editor's word that a translation is up to date with the Ukrainian text. */
  confirmTranslation(id: string, context?: HttpContext): Observable<DocumentMeta[]> {
    return this.api.post<unknown>(`/documents/${id}/translation-confirmed`, {}, context).pipe(switchMap(() => this.load(true, context)));
  }

  /** Binds a document to a project. */
  link(id: string, projectId: string): Observable<{ document: PortalDocument }> {
    return this.api.post<{ document: PortalDocument }>(`/documents/${id}/projects`, { projectId })
      .pipe(tap((r) => this.applyUpdated(toMeta(r.document))));
  }

  /** Unbinds a document from a project; the document stays. */
  unlink(id: string, projectId: string): Observable<{ document: PortalDocument }> {
    return this.api.delete<{ document: PortalDocument }>(`/documents/${id}/projects/${projectId}`)
      .pipe(tap((r) => this.applyUpdated(toMeta(r.document))));
  }

  applyDeleted(id: string): void {
    this._list.update((cur) => cur.filter((x) => x.id !== id));
    this._docs.update((m) => {
      if (!m.has(id)) return m;
      const next = new Map(m);
      next.delete(id);
      return next;
    });
  }
}
