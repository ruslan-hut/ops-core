import { HttpClient } from '@angular/common/http';
import { Injectable, computed, effect, inject, signal } from '@angular/core';
import { Observable, catchError, forkJoin, map, tap } from 'rxjs';

import { TranslationService } from '../core/i18n/translation.service';
import { Language } from '../core/i18n/language';

export type WikiSectionType = 'h1' | 'h2' | 'p' | 'list' | 'note' | 'callout' | 'example' | 'quote' | 'image';

export interface WikiNoteLink { route: string; label: string; }

export interface WikiSection {
  type: WikiSectionType;
  text?: string;
  items?: string[];
  /** Note card */
  icon?: string;
  title?: string;
  body?: string;
  link?: WikiNoteLink;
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

@Injectable({ providedIn: 'root' })
export class WikiStore {
  private readonly http = inject(HttpClient);
  private readonly i18n = inject(TranslationService);

  private readonly _docs = signal<WikiDoc[]>([]);
  private readonly _loading = signal(false);
  private readonly _error = signal<string | null>(null);
  private readonly _loadedLang = signal<Language | null>(null);

  readonly docs = this._docs.asReadonly();
  readonly loading = this._loading.asReadonly();
  readonly error = this._error.asReadonly();

  readonly index = computed<WikiIndexEntry[]>(() =>
    [...this._docs()]
      .sort((a, b) => a.order - b.order)
      .map((d) => ({
        slug: d.slug, order: d.order, icon: d.icon,
        title: d.title, subtitle: d.subtitle, summary: d.summary
      }))
  );

  constructor() {
    // Reload when language changes.
    effect(() => {
      const lang = this.i18n.lang();
      if (this._loadedLang() !== lang) this.loadAll(lang).subscribe();
    });
  }

  bySlug(slug: string): WikiDoc | undefined {
    return this._docs().find((d) => d.slug === slug);
  }

  private loadAll(lang: Language): Observable<WikiDoc[]> {
    this._loading.set(true);
    this._error.set(null);
    const requests = DOC_SLUGS.map((slug) =>
      this.http.get<WikiDoc>(`assets/wiki/${lang}/${slug}.json`).pipe(
        catchError(() =>
          // Fall back to UK if the localised file is missing.
          this.http.get<WikiDoc>(`assets/wiki/uk/${slug}.json`)
        )
      )
    );
    return forkJoin(requests).pipe(
      tap({
        next: (docs) => {
          this._docs.set(docs);
          this._loadedLang.set(lang);
          this._loading.set(false);
        },
        error: () => {
          this._loading.set(false);
          this._error.set('load_failed');
        }
      }),
      map((d) => d)
    );
  }
}
