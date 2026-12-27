import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { forkJoin } from 'rxjs';

import { ApiService } from '../../core/api.service';
import { UsersStore } from '../../state/users.store';
import { ButtonComponent, EyebrowComponent, IconComponent, SearchBoxComponent, ToastService } from '../../../ui';
import { DocRead, DocReadsTableComponent } from '../wiki/doc-reads-table.component';

/**
 * Who read the closed documents (G107): every time a document that is not
 * open to the whole company was read — in the portal, through MCP or the
 * bot-guide — newest first. Kept a year.
 */
@Component({
  selector: 'op-admin-document-reads',
  imports: [TranslateModule, ButtonComponent, EyebrowComponent, IconComponent, SearchBoxComponent, DocReadsTableComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="adr">
      <header class="adr__head">
        <div>
          <ds-eyebrow class="ds-hide-phone" domain="admin" scope="org" />
          <h1 class="ds-h1 adr__title">{{ 'docReads.title' | translate }}</h1>
        </div>
        <ds-button variant="secondary" size="sm" (click)="load()" [loading]="loading()" [disabled]="loading()">
          <ds-icon ds-button-leading name="refresh" [size]="18" />
          <span class="ds-label-wide">{{ 'adminOverview.refresh' | translate }}</span>
        </ds-button>
      </header>

      <div class="adr__toolbar">
        <ds-search-box class="adr__search" [value]="q()" (valueChange)="q.set($event)"
                       [placeholder]="'docReads.search' | translate" />
        <span class="adr__total ds-tabular">{{ 'docReads.shown' | translate: { n: visible().length, total: rows().length } }}</span>
      </div>

      <op-doc-reads-table [rows]="visible()" [names]="names()" [showDoc]="true" />
    </div>
  `,
  styles: [`
    .adr { display: flex; flex-direction: column; gap: 1rem; }
    .adr__head { display: flex; align-items: center; justify-content: space-between; gap: 1rem; }
    @media (min-width: 768px) { .adr__head { align-items: flex-end; } }
    .adr__title { margin: 0.125rem 0 0; }
    .adr__toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; }
    .adr__search { flex: 1 1 16rem; max-width: 28rem; }
    .adr__total { color: var(--text-muted); font-size: 0.8125rem; }
  `],
})
export class DocumentReadsComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly users = inject(UsersStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  protected readonly rows = signal<DocRead[]>([]);
  protected readonly loading = signal(false);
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

  ngOnInit(): void { this.load(); }

  load(): void {
    this.loading.set(true);
    forkJoin({ rows: this.api.get<DocRead[]>('/admin/document-reads', { limit: '1000' }), users: this.users.load() }).subscribe({
      next: ({ rows }) => {
        this.rows.set(rows);
        this.loading.set(false);
      },
      error: () => {
        this.loading.set(false);
        this.toast.danger(this.translate.instant('common.error'));
      }
    });
  }
}
