import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

/** One row of the read journal of closed documents (GET /documents/{id}/reads,
 *  GET /admin/document-reads). */
export interface DocRead {
  id: string;
  docId: string;
  title: string;
  access?: string;
  section?: string;
  /** The reader's lower-case email. */
  by: string;
  /** web | mcp | guide */
  via: string;
  at: string;
}

/**
 * The read journal as a dense table: when, who, through which channel and —
 * unless it is one document's own list — which document. `names` maps a
 * reader's email to their name.
 */
@Component({
  selector: 'op-doc-reads-table',
  imports: [DatePipe, RouterLink, TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (rows().length === 0) {
      <p class="drt__muted">{{ 'docReads.empty' | translate }}</p>
    } @else {
      <div class="ds-table-wrap">
        <table class="ds-table">
          <thead>
            <tr>
              <th scope="col">{{ 'docReads.col.at' | translate }}</th>
              <th scope="col">{{ 'docReads.col.who' | translate }}</th>
              @if (showDoc()) {
                <th scope="col">{{ 'docReads.col.doc' | translate }}</th>
              }
              <th scope="col" class="ds-hide-phone">{{ 'docReads.col.via' | translate }}</th>
            </tr>
          </thead>
          <tbody>
            @for (r of rows(); track r.id) {
              <tr>
                <td class="ds-tabular drt__nowrap">{{ r.at | date: 'dd.MM.yy HH:mm' }}</td>
                <td>
                  {{ names().get(r.by) || r.by }}
                  <span class="drt__via ds-table__sub">{{ 'docReads.via.' + r.via | translate }}</span>
                </td>
                @if (showDoc()) {
                  <td><a [routerLink]="['/wiki/doc', r.docId]">{{ r.title }}</a></td>
                }
                <td class="ds-hide-phone">{{ 'docReads.via.' + r.via | translate }}</td>
              </tr>
            }
          </tbody>
        </table>
      </div>
    }
  `,
  styles: [`
    .drt__muted { margin: 0; color: var(--text-muted); }
    @media (min-width: 768px) { .drt__via.ds-table__sub { display: none; } }
    .drt__nowrap { white-space: nowrap; }
  `],
})
export class DocReadsTableComponent {
  readonly rows = input.required<DocRead[]>();
  readonly names = input<ReadonlyMap<string, string>>(new Map());
  /** Show the document column (the admin journal); off on a document's own list. */
  readonly showDoc = input(false);
}
