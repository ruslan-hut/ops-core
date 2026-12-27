import { Injectable, computed, inject, signal } from '@angular/core';
import { Observable, tap } from 'rxjs';
import { ApiService } from '../core/api.service';

/** A link code the bot is waiting for, delivered to the portal instead of
 *  email. `requester` names the Telegram account that asked, so a user who
 *  did not start the linking can recognise and ignore it. */
export interface TelegramPendingCode {
  code: string;
  requester?: string;
  expiresAt: string;
}

/** The caller's own Telegram connection (`GET /telegram`). */
export interface TelegramConnection {
  /** False when no bot is configured — hide every Telegram affordance. */
  enabled: boolean;
  /** Bot handle without "@", from the bot's getMe at API startup. */
  username?: string;
  /** t.me deep link that opens the chat with Start ready. */
  link?: string;
  linked: boolean;
  paused: boolean;
  pending: TelegramPendingCode[];
}

@Injectable({ providedIn: 'root' })
export class TelegramStore {
  private readonly api = inject(ApiService);
  private readonly _data = signal<TelegramConnection | null>(null);
  private readonly _loading = signal(false);
  private inflight = false;

  readonly data = this._data.asReadonly();
  readonly loading = this._loading.asReadonly();
  /** Bot is configured and the caller has no chat linked yet. */
  readonly needsLinking = computed(() => {
    const d = this._data();
    return !!d && d.enabled && !d.linked;
  });

  load(): Observable<TelegramConnection> {
    this._loading.set(true);
    return this.api.get<TelegramConnection>('/telegram').pipe(
      tap({
        next: (d) => { this._data.set(d); this._loading.set(false); },
        error: () => this._loading.set(false),
      })
    );
  }

  /** Fire-and-forget load for realtime events and first paint; collapses
   *  overlapping calls. */
  refresh(): void {
    if (this.inflight) return;
    this.inflight = true;
    this.load().subscribe({
      next: () => { this.inflight = false; },
      error: () => { this.inflight = false; },
    });
  }

  /** Load once per session unless something already did. */
  ensureLoaded(): void {
    if (!this._data()) this.refresh();
  }

  setPaused(paused: boolean): Observable<TelegramConnection> {
    return this.api.post<TelegramConnection>('/telegram/pause', { paused }).pipe(
      tap((d) => this._data.set(d))
    );
  }

  unlink(): Observable<TelegramConnection> {
    return this.api.delete<TelegramConnection>('/telegram').pipe(
      tap((d) => this._data.set(d))
    );
  }
}
