import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';

/** Trigger kinds — must match api/internal/notifications/model.go.
 *  Frontend renders a label + icon per kind via NOTIFICATION_KINDS. */
export type NotificationKind =
  | 'assigned'
  | 'mention'
  | 'changed'
  | 'comment'
  | 'deadline_soon'
  | 'deadline_passed'
  | 'payment_request_status'
  /** A deferred task's date came round: tasks.SnoozeSweeper woke it. The
   *  excerpt is the note of what to come back and do. */
  | 'snooze_due'
  /** «Аудит 1С»: a plan of checks waits for approval / conclusions wait to
   *  be accepted. The title is the object's metadata key. */
  | 'onec_audit_plan'
  | 'onec_audit_conclusions'
  /** A notice an external system (1C) raised for the people set for its type
   *  (/admin/notices). Title is its subject, excerpt its text; a batch of
   *  one type is one row — "<type>: N" and a line per event. */
  | 'notice';

export interface NotificationPayload {
  title?: string;
  taskId?: string;
  /** Opens the request's card; such a row has no task. */
  paymentRequestRef?: string;
  /** The author's own draft of a request (finance decided its appeal). */
  paymentRequestDraftId?: string;
  /** Opens an object of the «Аудит 1С» section. */
  auditObjectId?: string;
  /** `notice` only: the notice type code, the sender's key of the object (an
   *  SKU) and an http(s) link it gave — opened in a new tab. */
  noticeType?: string;
  objectKey?: string;
  link?: string;
  actorEmail?: string;
  actorName?: string;
  /** Real user text — a comment body, a mention excerpt. Rendered as-is.
   *  Rows written before `changeKey` existed also describe a change here,
   *  in English; `notificationChangeText` falls back to it for those. */
  excerpt?: string;
  /** What changed, as a key under `notifications.change.*` plus its
   *  interpolation args. The server stopped writing a pre-rendered
   *  sentence here precisely because it does not know the reader's
   *  language and "in_progress" is a code, not a label. */
  changeKey?: string;
  changeArgs?: Record<string, string>;
}

export interface InboxNotification {
  id: string;
  recipientEmail: string;
  kind: NotificationKind;
  payload: NotificationPayload;
  sourceId?: string;
  sourceType?: string;
  createdAt: string;
  readAt?: string;
}

interface InboxResponse {
  rows: InboxNotification[];
  unread: number;
}

/** Bell-badge + dropdown + /notifications page state, all in one
 *  store so realtime updates land in a single place. */
@Injectable({ providedIn: 'root' })
export class NotificationsStore {
  private readonly api = inject(ApiService);

  private readonly _rows = signal<InboxNotification[]>([]);
  private readonly _unread = signal<number>(0);
  private readonly _loading = signal<boolean>(false);
  private depth = 0;

  readonly rows = this._rows.asReadonly();
  readonly unread = this._unread.asReadonly();
  readonly loading = this._loading.asReadonly();

  /** Latest 10 rows for the bell dropdown (sorted server-side). */
  readonly recent = computed(() => this._rows().slice(0, 10));

  /** Fetches up to `limit` rows. unreadOnly=true used by the dropdown
   *  cold-load so a freshly opened tab doesn't show months of read
   *  noise; the /notifications page passes false to see history. */
  load(unreadOnly = false, limit = 50): Observable<InboxResponse> {
    this._loading.set(true);
    // One list for the bell and the page: the bell's shorter read must not cut
    // the page's.
    limit = this.depth = Math.max(this.depth, limit);
    const qp = new URLSearchParams();
    if (unreadOnly) qp.set('unreadOnly', '1');
    if (limit) qp.set('limit', String(limit));
    const q = qp.toString() ? `?${qp.toString()}` : '';
    return this.api.get<InboxResponse>(`/notifications${q}`).pipe(
      tap({
        next: (r) => {
          this._rows.set(Array.isArray(r?.rows) ? r.rows : []);
          this._unread.set(typeof r?.unread === 'number' ? r.unread : 0);
          this._loading.set(false);
        },
        error: () => this._loading.set(false),
      })
    );
  }

  /** Mark a single row read. Optimistic — flips read_at locally before
   *  the round-trip resolves; if the server rejects, we reload from
   *  scratch. */
  markRead(id: string): Observable<void> {
    const before = this._rows();
    this._rows.update((cur) =>
      cur.map((n) => (n.id === id && !n.readAt ? { ...n, readAt: new Date().toISOString() } : n))
    );
    this._unread.update((n) => {
      const wasUnread = before.some((x) => x.id === id && !x.readAt);
      return wasUnread ? Math.max(0, n - 1) : n;
    });
    return this.api.post<void>(`/notifications/${id}/read`, {}).pipe(
      tap({ error: () => this.load(false, 50).subscribe() })
    );
  }

  /** Mark every unread row read, or only the named ones. Same optimistic
   *  pattern. */
  markAllRead(ids?: readonly string[]): Observable<{ updated: number }> {
    const named = ids ? new Set(ids) : null;
    const hit = (n: InboxNotification) => !n.readAt && (!named || named.has(n.id));
    const count = this._rows().filter(hit).length;
    this._rows.update((cur) =>
      cur.map((n) => (hit(n) ? { ...n, readAt: new Date().toISOString() } : n))
    );
    this._unread.update((x) => (named ? Math.max(0, x - count) : 0));
    return this.api.post<{ updated: number }>('/notifications/read-all', ids ? { ids } : {}).pipe(
      tap({ error: () => this.load(false, 50).subscribe() })
    );
  }

  /** Drop every row about the given tasks. The server has already erased
   *  them (a delete cleans the inbox); this keeps the open bell and
   *  /notifications page from showing rows that no longer exist. */
  dropTasks(taskIds: string[]): void {
    const gone = new Set(taskIds);
    const removed = this._rows().filter((n) => n.payload?.taskId && gone.has(n.payload.taskId));
    if (removed.length === 0) return;
    this._rows.update((cur) => cur.filter((n) => !removed.includes(n)));
    const unreadRemoved = removed.filter((n) => !n.readAt).length;
    this._unread.update((x) => Math.max(0, x - unreadRemoved));
  }

  /** Realtime hook — called by RealtimeService when a per-recipient
   *  notification.created event lands. Inserts at the head and bumps
   *  the unread counter; the dropdown reacts via the recent computed. */
  applyCreated(n: InboxNotification): void {
    if (!n || !n.id) return;
    this._rows.update((cur) => {
      // Defend against duplicate dispatch (HTTP response + WS push for
      // the same row arriving in either order).
      if (cur.some((x) => x.id === n.id)) return cur;
      return [n, ...cur];
    });
    if (!n.readAt) this._unread.update((x) => x + 1);
  }
}
