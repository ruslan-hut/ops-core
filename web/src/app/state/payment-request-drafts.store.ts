import { HttpErrorResponse } from '@angular/common/http';
import { Injectable, inject, signal } from '@angular/core';
import { Observable, catchError, map, of, tap } from 'rxjs';

import { ApiService } from '../core/api.service';
import { ownOneCState } from '../core/api-error.interceptor';
import { DsFileMeta } from '../../ui/primitives/file-drop.component';
import { ParseResult } from '../shared/payment-request-parse';
import { ArchiveView } from '../shared/payment-request-archive';
import { environment } from '../../environments/environment';
import {
  ChoiceItem, ChoiceKind, Draft, DraftFields, DuplicateQuery, DuplicateRequests, FormContext, IbanCheck, SimilarRequests, SupplierCheck,
} from '../shared/payment-request-draft';

/** Files scope the server keeps a draft's attachments under. */
export const DRAFT_FILE_SCOPE = 'payment_request_draft';

/** What the drafts call says about the caller: can write, or why not. */
export type DraftAccess = 'write' | 'noEmployee' | 'none';

/**
 * Payment requests the caller prepares here and sends to 1C.
 *
 * Like the mirror's store, nothing of a person's drafts is kept between
 * screens: only whether they may write, for the list's "New request".
 */
@Injectable({ providedIn: 'root' })
export class PaymentRequestDraftsStore {
  private readonly api = inject(ApiService);

  private readonly _access = signal<DraftAccess>('none');
  readonly access = this._access.asReadonly();

  /**
   * The caller's open drafts, newest first. The section's
   * access call answers only "may open"; writing is the payment-request
   * right, and this list is the call that checks exactly that, so its 403
   * also tells the list whether to offer "New request".
   */
  list(after?: Draft): Observable<{ items: Draft[]; hasMore: boolean }> {
    return this.api.get<{ items: Draft[]; hasMore?: boolean }>('/payment-request-drafts',
      { open: '1', afterId: after?.id, afterAt: after?.updatedAt }, ownOneCState()).pipe(
      map(r => ({ items: r.items ?? [], hasMore: !!r.hasMore })),
      tap(() => this._access.set('write')),
      catchError((err: HttpErrorResponse) => {
        if (err.status !== 403) throw err;
        this._access.set(err.error?.code === 'no_employee' ? 'noEmployee' : 'none');
        return of({ items: [], hasMore: false });
      }),
    );
  }

  get(id: string): Observable<Draft> {
    return this.api.get<Draft>(`/payment-request-drafts/${encodeURIComponent(id)}`, undefined, ownOneCState());
  }

  create(fields: DraftFields): Observable<Draft> {
    return this.api.post<Draft>('/payment-request-drafts', fields, ownOneCState());
  }

  save(id: string, fields: DraftFields): Observable<Draft> {
    return this.api.put<Draft>(`/payment-request-drafts/${encodeURIComponent(id)}`, fields, ownOneCState());
  }

  remove(id: string): Observable<void> {
    return this.api.delete<void>(`/payment-request-drafts/${encodeURIComponent(id)}`, ownOneCState());
  }

  /** 200 sent or refused (back to draft with errors), 202 queued; both carry the draft. */
  send(id: string): Observable<Draft> {
    return this.api.post<Draft>(`/payment-request-drafts/${encodeURIComponent(id)}/send`, {}, ownOneCState());
  }

  /** Takes a queued draft back to editing; 409 once the sender has it. */
  cancel(id: string): Observable<Draft> {
    return this.api.post<Draft>(`/payment-request-drafts/${encodeURIComponent(id)}/cancel`, {}, ownOneCState());
  }

  context(): Observable<FormContext> {
    return this.api.get<FormContext>('/payment-request-form/context', undefined, ownOneCState());
  }

  choices(kind: ChoiceKind, params: { q?: string; owner?: string; ownerType?: string; limit?: string } = {}): Observable<ChoiceItem[]> {
    return this.api.get<{ items: ChoiceItem[] }>(`/payment-request-form/choices/${kind}`, params, ownOneCState()).pipe(
      map((r) => r.items ?? []),
    );
  }

  /** Where a typed supplier stands in 1C, by finance's rules. */
  supplierCheck(p: { code?: string; iban?: string; name?: string; phone?: string }): Observable<SupplierCheck> {
    return this.api.get<SupplierCheck>('/payment-request-form/supplier-check', {
      code: p.code || undefined, iban: p.iban || undefined, name: p.name || undefined, phone: p.phone || undefined,
    }, ownOneCState());
  }

  /** Where an IBAN typed for a counterparty from 1C stands. */
  ibanCheck(iban: string, counterparty: string): Observable<IbanCheck> {
    return this.api.get<IbanCheck>('/payment-request-form/iban-check', { iban, counterparty }, ownOneCState());
  }

  similar(recipient: string, amount: string, exclude?: string): Observable<SimilarRequests> {
    return this.api.get<SimilarRequests>('/payment-request-form/similar', { recipient, amount, exclude: exclude || undefined });
  }

  /** Reads the draft's attached document; nothing is saved. Up to ~2 minutes when the model reads it. */
  parse(id: string, fileIds?: string[]): Observable<ParseResult> {
    return this.api.post<ParseResult>(`/payment-request-drafts/${encodeURIComponent(id)}/parse`, fileIds?.length ? { fileIds } : {});
  }

  duplicates(q: DuplicateQuery): Observable<DuplicateRequests> {
    return this.api.get<DuplicateRequests>('/payment-request-form/duplicates', {
      number: q.number, date: q.date, code: q.code || undefined, counterparty: q.counterparty || undefined,
      name: q.name || undefined, draft: q.draft || undefined,
    });
  }

  /** What the draft's ZIP archives were laid out and read into; `currency` asks for the amount by them. */
  archive(id: string, currency?: string): Observable<ArchiveView> {
    return this.api.get<ArchiveView>(`/payment-request-drafts/${encodeURIComponent(id)}/archive`, { currency: currency || undefined });
  }

  /** Reads again the archive's files whose reading failed. */
  retryArchive(id: string): Observable<ArchiveView> {
    return this.api.post<ArchiveView>(`/payment-request-drafts/${encodeURIComponent(id)}/archive/retry`, {});
  }

  /** Where a laid-out file's bytes are read. */
  archiveFileUrl(id: string, sha: string): string {
    return `${environment.apiBase}/payment-request-drafts/${encodeURIComponent(id)}/archive/files/${sha}`;
  }

  files(id: string): Observable<DsFileMeta[]> {
    return this.api.get<DsFileMeta[]>('/files', { scope: DRAFT_FILE_SCOPE, scopeRef: id });
  }
}
