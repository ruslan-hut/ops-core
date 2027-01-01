import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { AdminRead, AdminReadComponent } from './admin-read';

import { bindQueryParams } from '../../core/list-query';
import { ApiService } from '../../core/api.service';
import { UsersStore } from '../../state/users.store';
import { ButtonComponent, PageComponent, IconComponent, SearchBoxComponent } from '../../../ui';
import { DocRead, DocReadsTableComponent } from '../wiki/doc-reads-table.component';

/**
 * Who read the closed documents (G107): every time a document that is not
 * open to the whole company was read — in the portal, through MCP or the
 * bot-guide — newest first. Kept a year.
 */
@Component({
  selector: 'op-admin-document-reads',
  imports: [AdminReadComponent, TranslateModule, ButtonComponent, PageComponent, IconComponent, SearchBoxComponent, DocReadsTableComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'docReads.title' | translate">
      <ds-button ds-page-actions variant="secondary" size="sm" (click)="load()" [loading]="loading()" [disabled]="loading()">
        <ds-icon ds-button-leading name="refresh" [size]="18" />
        <span class="ds-label-wide">{{ 'adminOverview.refresh' | translate }}</span>
      </ds-button>

      <div class="adr__toolbar">
        <ds-search-box class="adr__search" [value]="q()" (valueChange)="q.set($event)"
                       [placeholder]="'docReads.search' | translate" />
        @if (read.state() === 'ready') {
          <span class="adr__total ds-tabular">{{ 'docReads.shown' | translate: { n: visible().length, total: rows().length } }}</span>
        }
      </div>

      <op-admin-read [read]="read" source="docReads.title" />
      <op-admin-read [read]="peopleRead" source="users.title" />
      @if (read.state() === 'ready') {
        @if (rows().length === limit) {
          <p class="ds-hint">{{ 'docReads.window' | translate: { limit: limit } }}</p>
        }
        @if (q().trim() && !visible().length) {
          @if (peopleRead.state() !== 'loading') {
            <p class="ds-hint" role="status">{{ 'adminRead.noMatches' | translate }}</p>
          }
        } @else {
          <op-doc-reads-table [rows]="visible()" [names]="names()" [showDoc]="true" />
        }
      }
    </ds-page>
  `,
  styles: [`
    .adr__toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; }
    .adr__search { flex: 1 1 16rem; max-width: 28rem; }
    .adr__total { color: var(--text-muted); font-size: 0.8125rem; }
  `],
})
export class DocumentReadsComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly users = inject(UsersStore);
  protected readonly read = new AdminRead();
  protected readonly peopleRead = new AdminRead();

  protected readonly rows = signal<DocRead[]>([]);
  protected readonly loading = computed(() => this.read.state() === 'loading');
  protected readonly q = signal('');
  protected readonly names = computed(() => new Map(this.users.users().map((u) => [u.email.toLowerCase(), u.name || u.email])));
  /** The search matches a document's title or a reader's name or email. */
  protected readonly visible = computed(() => {
    const q = this.q().trim().toLowerCase();
    if (!q) return this.rows();
    const names = this.names();
    return this.rows().filter((r) =>
      r.title.toLowerCase().includes(q) || r.by.includes(q) || (names.get(r.by) ?? '').toLowerCase().includes(q));
  });

  protected readonly limit = 1000;

  constructor() {
    bindQueryParams([{ key: 'q', get: () => this.q(), set: (v) => this.q.set(v) }]);
  }

  ngOnInit(): void { this.load(); }

  load(): void {
    this.read.load(() => this.api.get<DocRead[]>('/admin/document-reads', { limit: String(this.limit) }),
      (rows) => this.rows.set(rows));
    this.peopleRead.load(() => this.users.load(), () => {});
  }
}
