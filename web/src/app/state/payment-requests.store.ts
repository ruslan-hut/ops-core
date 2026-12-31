import { Injectable, inject, signal } from '@angular/core';
import { Observable, map, tap } from 'rxjs';

import { environment } from '../../environments/environment';
import { ApiService } from '../core/api.service';
import { ArchiveView } from '../shared/payment-request-archive';
import {
  PaymentRequestApplicant,
  PaymentRequestCard,
  PaymentRequestDetails,
  PaymentRequestFile,
  PaymentRequestFilter,
  PaymentRequestFilterOptions,
  PaymentRequestFlow,
  PaymentRequestHistory,
  PaymentRequestPage,
} from '../shared/models';

/**
 * The read-only mirror of 1C's payment requests.
 *
 * Only the answer to "does this person have the section" is kept here, for the
 * navigation. Requests stay in the component that asked for them, so nothing of
 * one person's list survives into the next sign-in on the same browser.
 */
@Injectable({ providedIn: 'root' })
export class PaymentRequestsStore {
  private readonly api = inject(ApiService);

  readonly rechecking = signal(false);
  private readonly _canOpen = signal(false);
  readonly canOpen = this._canOpen.asReadonly();

  loadAccess(): Observable<boolean> {
    return this.api.get<{ canOpen: boolean }>('/me/payment-request-access').pipe(
      map((r) => r.canOpen),
      tap((canOpen) => this._canOpen.set(canOpen)),
    );
  }

  /** For the shell: a failure leaves the menu entry out, the API still decides. */
  refreshAccess(): void {
    this._canOpen.set(false);
    this.loadAccess().subscribe({ error: () => this._canOpen.set(false) });
  }

  /**
   * The list's filter as query params, kept while the app is open so leaving a
   * request goes back to the list as it was left.
   */
  readonly listQuery = signal<Record<string, string>>({});

  list(offset: number, filter: PaymentRequestFilter = {}): Observable<PaymentRequestPage> {
    return this.api.get<PaymentRequestPage>('/payment-requests', {
      offset: String(offset),
      from: filter.from || undefined,
      to: filter.to || undefined,
      applicant: filter.applicant || undefined,
      cash: filter.cash || undefined,
      status: filter.status || undefined,
      q: filter.q?.trim() || undefined,
      deleted: filter.deleted ? '1' : undefined,
      mine: filter.mine ? '1' : undefined,
      remarks: filter.remarks ? '1' : undefined,
    });
  }

  /** Admin: runs the check of one request again, observing only. Answers its processing. */
  recheck(ref: string): Observable<PaymentRequestFlow> {
    return this.api.post<PaymentRequestFlow>(`/admin/payment-requests/${encodeURIComponent(ref)}/recheck`, {});
  }

  /** Admin: re-checks every request dated from `since` (YYYY-MM-DD) in the background. */
  recheckSince(since: string, through: string): Observable<{ requests: number }> {
    return this.api.post<{ requests: number }>('/admin/payment-requests/recheck', { since, through });
  }

  recheckStatus(): Observable<{ running: boolean }> {
    return this.api.get<{ running: boolean }>('/admin/payment-requests/recheck');
  }

  applicants(): Observable<PaymentRequestApplicant[]> {
    return this.api.get<{ rows: PaymentRequestApplicant[] }>('/payment-requests/applicants').pipe(map((r) => r.rows));
  }

  filterOptions(): Observable<PaymentRequestFilterOptions> {
    return this.api.get<PaymentRequestFilterOptions>('/payment-requests/filter-options');
  }

  get(ref: string): Observable<PaymentRequestCard> {
    return this.api.get<PaymentRequestCard>(`/payment-requests/${encodeURIComponent(ref)}`);
  }

  /** What happened to the request: 1C's statuses, the invoice check, returns, the bank. */
  history(ref: string): Observable<PaymentRequestHistory> {
    return this.api.get<PaymentRequestHistory>(`/payment-requests/${encodeURIComponent(ref)}/history`);
  }

  /** The invoice's files, from 1C on first look and kept until the request changes there. */
  files(ref: string): Observable<PaymentRequestFile[]> {
    return this.api.get<{ files: PaymentRequestFile[] }>(`/payment-requests/${encodeURIComponent(ref)}/files`)
      .pipe(map((r) => r.files ?? []));
  }

  /** Where one of them is read. */
  /** The request's archives as OpsCore laid them out and read them; 404 when it has none. */
  archive(ref: string): Observable<ArchiveView> {
    return this.api.get<ArchiveView>(`/payment-requests/${encodeURIComponent(ref)}/archive`);
  }

  archiveFileUrl(ref: string, sha: string): string {
    return `${environment.apiBase}/payment-requests/${encodeURIComponent(ref)}/archive/files/${sha}`;
  }

  fileUrl(ref: string, n: number): string {
    return `${environment.apiBase}/payment-requests/${encodeURIComponent(ref)}/files/${n}`;
  }

  /** The full numbers. Every call lands in the server's log, so it is made only when asked for. */
  paymentDetails(ref: string): Observable<PaymentRequestDetails> {
    return this.api.get<PaymentRequestDetails>(`/payment-requests/${encodeURIComponent(ref)}/payment-details`);
  }
}
