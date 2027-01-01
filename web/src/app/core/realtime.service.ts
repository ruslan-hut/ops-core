import { HttpClient } from '@angular/common/http';
import { Injectable, inject, signal } from '@angular/core';
import { environment } from '../../environments/environment';
import { SessionStore } from '../state/session.store';
import { TasksStore } from '../state/tasks.store';
import { BpStore } from '../state/bp.store';
import { RecurringStore } from '../state/recurring.store';
import { TemplatesStore } from '../state/templates.store';
import { PlaybooksStore } from '../state/playbooks.store';
import { ProjectsStore } from '../state/projects.store';
import { InboxNotification, NotificationsStore } from '../state/notifications.store';
import { ProcessCatalogStore } from '../state/process-catalog.store';
import { RespMatrixStore } from '../state/resp-matrix.store';
import { ResponsibilityStore } from '../state/responsibility.store';
import { DocumentMeta, DocumentsStore } from '../state/documents.store';
import { WikiRubricsStore } from '../state/wiki-rubrics.store';
import { WikiRubric } from '../shared/wiki-rubrics';
import { OneCAuditStore } from '../state/onec-audit.store';
import { GraphStore } from '../state/graph.store';
import { TelegramStore } from '../state/telegram.store';
import { BusinessProcess, Playbook, PlaybookRun, Project, Recurring, Task, Template } from '../shared/models';

/**
 * RealtimeService opens a single WebSocket to /api/v1/ws (JWT in the subprotocol
 * list, because a URL ends up in access logs),
 * dispatches incoming events to the right store, and reconnects with
 * exponential backoff if the socket drops.
 *
 * Lifecycle:
 *   AuthService.login()  → connect()
 *   AuthService.logout() → disconnect()
 *   App bootstrap w/ existing session → connect()
 */
@Injectable({ providedIn: 'root' })
export class RealtimeService {
  private readonly http         = inject(HttpClient);
  private readonly session      = inject(SessionStore);
  private readonly tasksStore   = inject(TasksStore);
  private readonly bpStore      = inject(BpStore);
  private readonly recurStore   = inject(RecurringStore);
  private readonly tplStore     = inject(TemplatesStore);
  private readonly pbStore      = inject(PlaybooksStore);
  private readonly projectsStore = inject(ProjectsStore);
  private readonly notifStore   = inject(NotificationsStore);
  private readonly catalogStore = inject(ProcessCatalogStore);
  private readonly matrixStore  = inject(RespMatrixStore);
  private readonly respStore    = inject(ResponsibilityStore);
  private readonly docsStore    = inject(DocumentsStore);
  private readonly rubricsStore = inject(WikiRubricsStore);
  private readonly tgStore      = inject(TelegramStore);
  private readonly graphStore   = inject(GraphStore);
  private readonly auditStore   = inject(OneCAuditStore);

  private ws: WebSocket | null = null;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private attempts = 0;
  private intentionallyClosed = false;
  private reconnected = false;

  readonly connected = signal(false);

  connect(): void {
    const token = this.session.token();
    if (!token) return;
    this.intentionallyClosed = false;
    this.open(token);
  }

  disconnect(): void {
    this.intentionallyClosed = true;
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    if (this.ws) {
      try { this.ws.close(); } catch { /* ignore */ }
      this.ws = null;
    }
    this.connected.set(false);
  }

  // ── internals ──────────────────────────────────────────

  private open(token: string): void {
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    const url = `${proto}://${location.host}${environment.apiBase}/ws`;

    try {
      this.ws = new WebSocket(url, ['opscore.jwt', token]);
    } catch (err) {
      // eslint-disable-next-line no-console
      console.warn('ws construct failed', err);
      this.scheduleReconnect();
      return;
    }

    this.ws.onopen = () => {
      // A reconnect may have missed events: refetch the (scoped) task list.
      if (this.reconnected) {
        this.pbStore.runChanged.next(null);
        this.tasksStore.load().subscribe({ error: () => undefined });
        this.projectsStore.refreshMap();
      }
      this.reconnected = false;
      this.attempts = 0;
      this.connected.set(true);
    };
    this.ws.onmessage = (ev) => {
      try {
        const event = JSON.parse(ev.data) as { type: string; payload: unknown };
        this.dispatch(event.type, event.payload);
      } catch (e) {
        // eslint-disable-next-line no-console
        console.warn('ws bad frame', e);
      }
    };
    this.ws.onerror = () => {
      // Real errors show up as close events; onerror is noise. Ignore.
    };
    this.ws.onclose = () => {
      this.connected.set(false);
      this.ws = null;
      if (!this.intentionallyClosed) this.scheduleReconnect();
    };
  }

  private scheduleReconnect(): void {
    // Exponential backoff capped at 30s — pause while logged out.
    if (!this.session.token()) return;
    const delay = Math.min(30_000, 500 * 2 ** Math.min(this.attempts, 6));
    this.attempts++;
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      this.reconnected = true;
      // The server closes a socket when the token it opened with expires
      // (code 4001). Touch the API first so the auth interceptor refreshes
      // an expired access token; connect() then reads the fresh one, or
      // stops if the refresh failed and the session was cleared.
      this.http.get(`${environment.apiBase}/auth/me`).subscribe({
        next: () => this.connect(),
        error: () => this.connect(),
      });
    }, delay);
  }

  private dispatch(type: string, payload: unknown): void {
    switch (type) {
      case 'task.created':
        this.tasksStore.applyCreated(payload as Task); break;
      case 'task.updated':
        this.tasksStore.applyUpdated(payload as Task);
        // A soft delete arrives as an update stamped deletedAt; the server
        // has erased its inbox rows, so drop them here too.
        if ((payload as { deletedAt?: string }).deletedAt) {
          this.notifStore.dropTasks([(payload as Task).id]);
        }
        break;
      case 'task.escalated':
        // Same shape as task.updated but a separate channel so UIs can also
        // surface a toast / pulse when the system auto-creates an escalation.
        this.tasksStore.applyUpdated(payload as Task); break;
      case 'tasks.reload':
        this.pbStore.runChanged.next(null);
        this.tasksStore.load().subscribe(); break;
      case 'tasks.purged':
        this.pbStore.runChanged.next(null);
        // Admin hard delete: the tasks and their inbox rows are gone server-side.
        this.tasksStore.load().subscribe();
        this.notifStore.dropTasks((payload as { ids?: string[] }).ids ?? []);
        break;

      case 'bp.created':
        this.bpStore.applyCreated(payload as BusinessProcess); break;
      case 'bp.updated':
        this.bpStore.applyUpdated(payload as BusinessProcess); break;
      case 'bp.deleted':
        this.bpStore.applyDeleted((payload as { id: string }).id); break;
      case 'bp.reverted':
        // BP failed its 30-day review; server already broadcast bp.updated
        // alongside, so applyUpdated keeps the store consistent. The
        // separate event lets feature components show a specific toast.
        this.bpStore.applyUpdated(payload as BusinessProcess); break;

      case 'recurring.created':
        this.recurStore.applyCreated(payload as Recurring); break;
      case 'recurring.updated':
        this.recurStore.applyUpdated(payload as Recurring); break;
      case 'recurring.deleted':
        this.recurStore.applyDeleted((payload as { id: string }).id); break;

      case 'template.created':
        this.tplStore.applyCreated(payload as Template); break;
      case 'template.updated':
        this.tplStore.applyUpdated(payload as Template); break;
      case 'template.deleted':
        this.tplStore.applyDeleted((payload as { id: string }).id); break;

      case 'playbook.created':
        this.pbStore.applyCreated(payload as Playbook); break;
      case 'playbook.updated':
        this.pbStore.applyUpdated(payload as Playbook); break;
      case 'playbook.archived':
        this.pbStore.applyArchived((payload as { id: string }).id); break;
      case 'playbook.deleted':
        this.pbStore.applyDeleted((payload as { id: string }).id); break;

      case 'run.created':
        this.pbStore.applyRunCreated(payload as PlaybookRun); break;
      case 'run.rescheduled':
        this.pbStore.applyRunUpdated(payload as PlaybookRun); break;
      case 'run.cancelled':
        this.pbStore.applyRunCancelled((payload as { id: string }).id); break;
      case 'run.deleted':
        this.pbStore.applyRunDeleted((payload as { id: string }).id); break;
      case 'run.completed':
        this.pbStore.applyRunUpdated(payload as PlaybookRun); break;

      case 'project.created':
        this.projectsStore.applyCreated(payload as Project); break;
      case 'project.updated':
        this.projectsStore.applyUpdated(payload as Project); break;
      case 'project.deleted':
        this.projectsStore.applyDeleted((payload as { id: string }).id); break;
      case 'project.map':
        // No payload: relations or decisions changed, and what of them this
        // person may read only the server can say.
        this.projectsStore.refreshMap(); break;

      case 'document.created':
        this.docsStore.applyCreated(payload as DocumentMeta); break;
      case 'document.updated':
        this.docsStore.applyUpdated(payload as DocumentMeta); break;
      case 'document.versions':
        // A bare hint: which versions a reader has, only their list says.
        this.docsStore.reload(); break;
      case 'document.deleted':
        this.docsStore.applyDeleted((payload as { id: string }).id); break;

      case 'wiki_rubric.created':
      case 'wiki_rubric.updated':
        this.rubricsStore.apply(payload as WikiRubric); break;
      case 'wiki_rubric.deleted':
        this.rubricsStore.applyDeleted((payload as { id: string }).id); break;

      case 'onec_audit.changed':
        // An id only: the open «Аудит 1С» screen reads the object again.
        this.auditStore.applyChanged((payload as { id: string }).id); break;

      case 'graph.changed':
        // Edges, concepts, defects and imports change what every /graph
        // card shows; documents gain graph cards too. Refetch, don't patch.
        this.graphStore.invalidate();
        this.docsStore.reload();
        break;

      case 'responsibility.changed':
        // Catalog/matrix edits and imports can rewrite whole subtrees, so
        // refetch rather than patch. The legacy map view is computed from
        // the catalog server-side — refresh it too.
        this.catalogStore.reload();
        this.matrixStore.reload();
        this.respStore.load(true).subscribe({ error: () => {} });
        break;

      case 'notification.created':
        // Server-side BroadcastTo only ships this to the recipient's
        // own connected sockets, so no extra client-side filtering
        // is needed. Drives the bell-badge count and dropdown.
        this.notifStore.applyCreated(payload as InboxNotification); break;

      case 'telegram.link_pending':
      case 'telegram.linked':
        // Per-user push from the bot's linking flow: a code is waiting on
        // /me, or the chat just confirmed. Refetch — the code itself never
        // rides the socket.
        this.tgStore.refresh(); break;
    }
  }
}
