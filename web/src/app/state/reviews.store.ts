import { Injectable, inject } from '@angular/core';
import { EMPTY, Observable, expand, map, reduce } from 'rxjs';

import { ApiService } from '../core/api.service';
import { Task } from '../shared/models';
import { DocumentMeta, PortalDocument } from './documents.store';

/** A heading's mark in a review report (api documents.Mark*): the first three
 *  grade the findings beneath them. */
export type ReviewMark = 'bug' | 'risk' | 'quality' | 'metadata' | 'clean' | 'check';

/** One entry of a report's table of contents (api documents.OutlineItem). */
export interface ReviewOutlineItem {
  /** Index of the section it points at. */
  index: number;
  anchor: string;
  kind: 'heading' | 'finding';
  /** 1–3 for a heading. */
  level?: number;
  /** Without the glyph the heading opens with. */
  text: string;
  /** A heading's own mark; on a finding, the severity it sits under. */
  mark?: ReviewMark;
}

export interface FindingCounts {
  bug: number;
  risk: number;
  quality: number;
  other: number;
}

export interface ReviewOutline {
  items: ReviewOutlineItem[];
  counts: FindingCounts;
}

export interface ReviewSummary extends DocumentMeta {
  counts: FindingCounts;
  updatedBy?: string;
}

export interface ReviewView {
  document: PortalDocument;
  outline: ReviewOutline;
}

/**
 * The review screen's data: review reports (documents of the review section)
 * with their tables of contents, and the tasks that link to them. Everything
 * is read per screen — the reports are few and read rarely.
 */
@Injectable({ providedIn: 'root' })
export class ReviewsStore {
  private readonly api = inject(ApiService);

  list(filter: { projectId?: string; search?: string } = {}): Observable<ReviewSummary[]> {
    return this.api.get<ReviewSummary[]>('/reviews', {
      projectId: filter.projectId || undefined,
      search: filter.search?.trim() || undefined,
    }).pipe(map((rows) => (Array.isArray(rows) ? rows : [])));
  }

  get(id: string): Observable<ReviewView> {
    return this.api.get<ReviewView>(`/reviews/${encodeURIComponent(id)}`);
  }

  /** Tasks that link to the report or a section of it, as far as the caller
   *  may see them (GET /tasks is scoped server-side). */
  tasksOf(docId: string): Observable<Task[]> {
    const limit = 500;
    const page = (offset: number) => this.api.getWithTotal<Task[]>('/tasks', {
      wiki_doc: docId, limit: String(limit), offset: String(offset),
    }).pipe(map(({ items, total }) => {
      const rows = items ?? [];
      const next = offset + rows.length;
      const more = total == null ? rows.length === limit : next < total;
      if (more && !rows.length) throw new Error('incomplete task list');
      return { rows, next, more, total };
    }));
    return page(0).pipe(
      expand(({ next, more }) => more ? page(next) : EMPTY),
      reduce((tasks, { rows, more, total }) => {
        for (const task of rows) tasks.set(task.id, task);
        if (!more && total != null && tasks.size < total) throw new Error('incomplete task list');
        return tasks;
      }, new Map<string, Task>()),
      map((tasks) => [...tasks.values()]),
    );
  }
}
