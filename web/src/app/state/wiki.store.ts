import { HttpClient } from '@angular/common/http';
import { Injectable, computed, effect, inject, signal } from '@angular/core';
import { Observable, catchError, map, of, shareReplay } from 'rxjs';

import { ownFailure } from '../core/api-error.interceptor';
import { TranslationService } from '../core/i18n/translation.service';
import { Language } from '../core/i18n/language';

export type WikiSectionType = 'h1' | 'h2' | 'p' | 'list' | 'note' | 'callout' | 'example' | 'quote' | 'image';

export interface WikiNoteLink { route: string; label: string; fragment?: string; }

export interface WikiSection {
  type: WikiSectionType;
  text?: string;
  items?: string[];
  /** Note card */
  icon?: string;
  title?: string;
  body?: string;
  link?: WikiNoteLink;
  restriction?: string;
  /** Callout tone */
  tone?: 'info' | 'danger' | 'warning';
  /** Image: a static asset under assets/wiki/img, with its caption */
  src?: string;
  alt?: string;
}

export interface WikiDoc {
  slug: string;
  order: number;
  icon: string;
  eyebrow: string;
  title: string;
  subtitle: string;
  summary: string;
  audience: string;
  sections: WikiSection[];
}

export interface WikiIndexEntry {
  slug: string;
  order: number;
  icon: string;
  title: string;
  subtitle: string;
  summary: string;
}

const DOC_SLUGS = ['ops-guide', 'people-management', 'task-standard', 'three-layers', 'working-bp', 'recurring', 'task-stages', 'graph', 'wiki-editor'];

export interface ArticleResult {
  doc?: WikiDoc;
  language: Language;
  failed?: boolean;
}

/** A direct article route does not need the catalogue. Both consumers share
 * successful requests, including a Ukrainian original used as a fallback. */
@Injectable({ providedIn: 'root' })
export class WikiArticles {
  private readonly http = inject(HttpClient);
  private readonly files = new Map<string, Observable<WikiDoc>>();

  read(slug: string, language: Language): Observable<ArticleResult> {
    if (!DOC_SLUGS.includes(slug)) return of({ language });
    const load = (lang: Language) => this.file(slug, lang).pipe(map(doc => ({ doc, language: lang })));
    const requested = load(language);
    const localized = language === 'uk' ? requested : requested.pipe(catchError(() => load('uk')));
    return localized.pipe(catchError(() => of({ language, failed: true })));
  }

  private file(slug: string, lang: Language): Observable<WikiDoc> {
    const path = `assets/wiki/${lang}/${slug}.json`;
    let request = this.files.get(path);
    if (!request) {
      // shareReplay resets after errors and aborts unfinished requests when
      // the last consumer switches language or leaves the article.
      request = this.http.get<WikiDoc>(path, { context: ownFailure() }).pipe(
        shareReplay({ bufferSize: 1, refCount: true }),
      );
      this.files.set(path, request);
    }
    return request;
  }
}

@Injectable({ providedIn: 'root' })
export class WikiStore {
  private readonly articles = inject(WikiArticles);
  private readonly i18n = inject(TranslationService);
  private readonly version = signal(0);
  private readonly results = signal<ArticleResult[]>([]);

  readonly loading = computed(() => this.results().length < DOC_SLUGS.length);
  readonly error = computed(() => this.results().some(r => r.failed || r.language !== this.i18n.lang()));
  readonly index = computed<WikiIndexEntry[]>(() => this.results()
    .flatMap(r => r.doc ? [r.doc] : [])
    .sort((a, b) => a.order - b.order)
    .map(({ slug, order, icon, title, subtitle, summary }) => ({ slug, order, icon, title, subtitle, summary })));

  constructor() {
    effect(onCleanup => {
      const language = this.i18n.lang();
      this.version();
      this.results.set([]);
      const requests = DOC_SLUGS.map(slug => this.articles.read(slug, language).subscribe(result => {
        this.results.update(current => [...current, result]);
      }));
      onCleanup(() => requests.forEach(request => request.unsubscribe()));
    });
  }

  retry(): void {
    this.version.update(v => v + 1);
  }
}
