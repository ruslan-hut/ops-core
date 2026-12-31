import type { HttpContext } from '@angular/common/http';
import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { WikiRubric, bySibling } from '../shared/wiki-rubrics';

/**
 * The wiki's section tree (GET /wiki/rubrics). Every reader of the wiki loads
 * all of it; writes go through the server, which decides who may (an admin,
 * or a holder of the wiki_editor grant on their own sections), and land here
 * from the answer or the `wiki_rubric.*` realtime events.
 */
@Injectable({ providedIn: 'root' })
export class WikiRubricsStore {
  private readonly api = inject(ApiService);

  private readonly _list = signal<WikiRubric[]>([]);
  private loaded = false;

  readonly list = this._list.asReadonly();

  load(force = false, context?: HttpContext): Observable<WikiRubric[]> {
    if (this.loaded && !force) {
      return new Observable((sub) => {
        sub.next(this._list());
        sub.complete();
      });
    }
    return this.api.get<WikiRubric[]>('/wiki/rubrics', undefined, context).pipe(
      tap((list) => {
        this._list.set(Array.isArray(list) ? [...list].sort(bySibling) : []);
        this.loaded = true;
      }),
    );
  }

  byId(id: string | undefined): WikiRubric | undefined {
    return id ? this._list().find((r) => r.id === id) : undefined;
  }

  create(title: string, parentId = ''): Observable<WikiRubric> {
    return this.api.post<WikiRubric>('/wiki/rubrics', { title, parentId }).pipe(tap((r) => this.apply(r)));
  }

  patch(id: string, body: {
    title?: string; order?: number; parentId?: string; access?: string; ownerUnitId?: string; readers?: string[];
  }): Observable<WikiRubric> {
    return this.api.patch<WikiRubric>(`/wiki/rubrics/${id}`, body).pipe(tap((r) => this.apply(r)));
  }

  remove(id: string): Observable<void> {
    return this.api.delete<void>(`/wiki/rubrics/${id}`).pipe(tap(() => this.applyDeleted(id)));
  }

  /** A created or changed rubric, from an answer or an event. */
  apply(r: WikiRubric): void {
    this._list.update((cur) => [...cur.filter((x) => x.id !== r.id), r].sort(bySibling));
  }

  applyDeleted(id: string): void {
    this._list.update((cur) => cur.filter((x) => x.id !== id));
  }
}
