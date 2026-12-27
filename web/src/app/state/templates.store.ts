import { Injectable, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';
import { Priority, Template } from '../shared/models';

@Injectable({ providedIn: 'root' })
export class TemplatesStore {
  private readonly api = inject(ApiService);
  private readonly _list = signal<Template[]>([]);
  readonly list = this._list.asReadonly();

  load(): Observable<Template[]> {
    return this.api.get<Template[]>('/templates')
      .pipe(tap((ts) => this._list.set(Array.isArray(ts) ? ts.map(normalize) : [])));
  }

  create(payload: Omit<Template, 'id' | 'createdBy' | 'createdAt'>): Observable<Template> {
    return this.api.post<Template>('/templates', payload)
      // The realtime echo may have inserted it already — see applyCreated.
      .pipe(tap((t) => this._list.update((cur) =>
        cur.some((x) => x.id === t.id) ? cur : [normalize(t), ...cur])));
  }

  update(id: string, patch: PatchTemplatePayload): Observable<Template> {
    return this.api.patch<Template>(`/templates/${id}`, patch)
      .pipe(tap((t) => this._list.update((cur) =>
        cur.map((x) => (x.id === id ? normalize(t) : x)))));
  }

  delete(id: string): Observable<void> {
    return this.api.delete<void>(`/templates/${id}`)
      .pipe(tap(() => this._list.update((cur) => cur.filter((t) => t.id !== id))));
  }

  applyCreated(t: Template): void {
    this._list.update((cur) => {
      if (cur.some((x) => x.id === t.id)) return cur;
      return [normalize(t), ...cur];
    });
  }
  applyUpdated(t: Template): void {
    this._list.update((cur) => cur.map((x) => (x.id === t.id ? normalize(t) : x)));
  }
  applyDeleted(id: string): void {
    this._list.update((cur) => cur.filter((x) => x.id !== id));
  }
}

/** Rows saved without steps used to arrive as `"steps": null`, and a throw
 *  inside the Library table's render left the view half-built — it got worse
 *  on every visit. The server now sends `[]`; this guards older payloads. */
function normalize(t: Template): Template {
  return Array.isArray(t.steps) ? t : { ...t, steps: [] };
}

/** Patch payload — only fields the user can edit. Server uses
 *  pointer-semantics: omit = leave alone, present = write the new
 *  value. Empty strings clear (per backend's Patch handler). */
export interface PatchTemplatePayload {
  name?: string;
  processName?: string;
  processMacro?: string;
  ownerRole?: string;
  priority?: string;
  description?: string;
  steps?: string[];
}

/** What a template puts on a new task. The one mapping shared by the full
 *  form and the quick-create overlay, so "use this template" means the same
 *  thing wherever it is picked. A template has no why / success criteria —
 *  those stay the author's to write. */
export interface TemplateTaskFields {
  title: string;
  description: string;
  priority: Priority;
  processName: string;
  processMacro: string;
  steps: string[];
}

export function taskFieldsFromTemplate(t: Template): TemplateTaskFields {
  return {
    title: t.name,
    description: t.description ?? '',
    priority: t.priority,
    processName: t.processName ?? '',
    processMacro: t.processMacro ?? '',
    steps: (t.steps ?? []).filter((s) => s.trim().length > 0),
  };
}
