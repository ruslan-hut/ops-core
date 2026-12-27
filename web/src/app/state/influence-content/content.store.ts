import { DestroyRef, Injectable, computed, inject, signal } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { ApiService } from '../../core/api.service';
import { Channel, Choice, ContentRow, List, Status, today } from './content.model';

interface FileInfo { name: string; date: string; count: number; ready: number }
export interface Preview { info: FileInfo; rows: { name: string; ready: boolean; exists: boolean }[]; added: number; upgraded: number }
type ContentState = Record<List, ContentRow[]> & { file?: FileInfo };
const path = '/influence/content';
// Both entry points share period and status choices for the lifetime of the page.
@Injectable({ providedIn: 'root' })
class ContentPeriod {
  readonly months = signal([today().slice(0, 7)]);
  readonly filters = signal<Record<Channel, Status[]>>({ contentOrders: [], contentTiktok: [] });
}
@Injectable()
export class ContentStore {
  private api = inject(ApiService);
  readonly state = signal<ContentState>({ contentNew: [], contentOrders: [], contentTiktok: [] });
  readonly catalog = signal<Choice[]>([]);
  readonly error = signal(false);
  readonly busy = signal(false);
  readonly ready = signal(false);
  readonly period = inject(ContentPeriod);
  readonly months = computed(() => this.period.months().length ? this.period.months() : [today().slice(0, 7)]);
  readonly filters = this.period.filters;
  readonly moved = computed(() => new Set(this.state().contentOrders.map(o => o.newId)));
  readonly choices = computed(() => [...this.catalog(), ...this.state().contentNew
    .filter(n => n.sample === 'ready' && !this.moved().has(n.id)).map(n => ({ ref: 'new:' + n.id, name: n.name }))]);
  private revision = 0;
  private refreshing = false;
  constructor() {
    void this.load();
    // Other managers can change the same orders through either screen.
    const refresh = () => void this.refreshVisible();
    const timer = window.setInterval(refresh, 15000);
    window.addEventListener('focus', refresh);
    inject(DestroyRef).onDestroy(() => {
      window.clearInterval(timer);
      window.removeEventListener('focus', refresh);
    });
  }

  private async refreshVisible() {
    if (document.hidden || !this.ready() || this.busy() || this.refreshing) return;
    if (document.activeElement?.matches('input, select, textarea') || document.querySelector(':popover-open')) return;
    this.refreshing = true;
    const revision = this.revision;
    try {
      const state = await firstValueFrom(this.api.get<ContentState>(path));
      if (revision === this.revision) this.state.set(state);
    } catch { /* Keep the last snapshot. The next interval retries. */ }
    finally { this.refreshing = false; }
  }

  async load() {
    this.revision++;
    this.ready.set(false);
    this.error.set(false);
    try {
      const [state, catalog] = await Promise.all([
        firstValueFrom(this.api.get<ContentState>(path)),
        firstValueFrom(this.api.get<Choice[]>(path + '/catalog')),
      ]);
      this.state.set(state);
      this.catalog.set(catalog.map(p => ({ ...p, retired: p.retired || p.status === 'phasing_out' || p.status === 'excluded' })));
      this.ready.set(true);
    } catch { this.error.set(true); }
  }
  async save(list: List, fields: Partial<ContentRow>, id?: string, move = false) {
    return this.run(async () => {
      const url = path + '/' + list;
      const row = await firstValueFrom(id ? this.api.patch<ContentRow>(url + '/' + encodeURIComponent(id), fields)
        : this.api.post<ContentRow>(url + (move ? '?move=1' : ''), fields));
      this.state.update(s => ({ ...s, [list]: id ? s[list].map(r => r.id === id ? row : r) : [...s[list], row] }));
    });
  }
  async remove(list: List, id: string) {
    return this.run(async () => {
      await firstValueFrom(this.api.delete(path + '/' + list + '/' + encodeURIComponent(id)));
      this.state.update(s => ({ ...s, [list]: s[list].filter(r => r.id !== id) }));
    });
  }
  async file(file: File, commit: boolean) {
    let result: Preview | undefined;
    await this.run(async () => {
      const form = new FormData();
      form.append('file', file);
      form.append('commit', commit ? '1' : '0');
      form.append('date', today());
      result = await firstValueFrom(this.api.postForm<Preview>(path + '/new-file', form));
      if (commit) await this.load();
    });
    return result;
  }
  private async run(action: () => Promise<void>) {
    if (this.busy()) return false;
    this.revision++;
    this.busy.set(true);
    this.error.set(false);
    try {
      await action();
      return true;
    } catch {
      this.error.set(true);
      await this.refreshAfterFailure();
      return false;
    }
    finally { this.busy.set(false); }
  }
  private async refreshAfterFailure() {
    try { this.state.set(await firstValueFrom(this.api.get<ContentState>(path))); } catch { /* Retry remains available. */ }
  }
}
