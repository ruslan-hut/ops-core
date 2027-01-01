import { AdminRead, AdminReadComponent } from './admin-read';
import { AdminDraft } from './admin-draft';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, signal } from '@angular/core';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { IntegrationsStore, OrgProblem, SyncRun } from '../../state/integrations.store';
import {
  ButtonComponent, ChipComponent, PageComponent, IconComponent, ModalComponent, PreviewPipe,
  SectionComponent, ShowMoreComponent, StatusDotComponent, ToastService,
} from '../../../ui';
import { DsHealth } from '../../../ui/primitives/status-dot.component';
import { problemSeverity } from './org-problems';
import { copyText } from '../../shared/clipboard';

/**
 * The 1C feed — the org structure 1C pushes in. Three things, densely:
 *
 *  1. Whether the feed works: per entity, how many rows and how old the last
 *     write is. Writes arrive one by one, so "nothing changed" and "it broke"
 *     look the same; age is the only signal.
 *  2. Every broken reference the tree build found. Writes accept whatever 1C
 *     sends, so this is where data problems surface.
 *  3. The two switches: the welcome mail (off while rehearsing an import) and
 *     the push key, shown exactly once.
 */
@Component({
  host: { '(window:beforeunload)': 'guard.beforeUnload($event)' },
  selector: 'op-admin-onec',
  imports: [
    AdminReadComponent, DatePipe, TranslateModule, PreviewPipe,
    ButtonComponent, ChipComponent, PageComponent, IconComponent, ModalComponent,
    SectionComponent, ShowMoreComponent, StatusDotComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-page [heading]="'integrations.onecTitle' | translate">
      <ds-button ds-page-actions variant="secondary" size="sm" (click)="refresh()" [loading]="store.loading()" [disabled]="saving() || store.loading() || settingsRead.state() === 'loading' || logRead.state() === 'loading'">
        <ds-icon ds-button-leading name="refresh" [size]="18" />
        <span class="ds-label-wide">{{ 'integrations.actions.refresh' | translate }}</span>
      </ds-button>

      <ds-section [heading]="'integrations.feed.title' | translate">
        <op-admin-read [read]="healthRead" source="integrations.feed.title" />
        @if (health(); as h) {
          <div class="ds-table-wrap">
            <table class="ds-table">
              <thead>
                <tr>
                  <th>{{ 'integrations.log.col.entity' | translate }}</th>
                  <th class="ds-table__num">{{ 'integrations.feed.rows' | translate }}</th>
                  <th>{{ 'integrations.feed.lastWriteCol' | translate }}</th>
                  <th>{{ 'integrations.feed.stateCol' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (row of entityRows(); track row.key) {
                  <tr>
                    <td>{{ 'integrations.entity.' + row.key | translate }}</td>
                    <td class="ds-table__num">{{ row.count }}</td>
                    <td>
                      @if (row.lastWrite) {
                        <span class="ds-tabular">{{ row.lastWrite | date: 'dd.MM.yyyy HH:mm' }}</span>
                        <span class="ds-table__sub">{{ ageLabel(row.ageHours) }}</span>
                      } @else {
                        <span class="oc__muted">{{ 'integrations.feed.neverHint' | translate }}</span>
                      }
                    </td>
                    <td>
                      <span class="oc__state">
                        <ds-status-dot [state]="feedState(row)" />
                        {{ 'integrations.feed.' + (row.lastWrite ? (row.stale ? 'stale' : 'fresh') : 'never') | translate }}
                      </span>
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
          <p class="oc__note ds-hide-phone">{{ 'integrations.feed.driftNote' | translate }}</p>
        }
      </ds-section>

      <op-admin-read [read]="settingsRead" source="integrations.settings.title" />
      @if (settingsRead.state() === 'ready') {
        <ds-section [heading]="'integrations.settings.title' | translate">
          <div class="ds-table-wrap">
            <table class="ds-table">
              <tbody>
                <tr>
                  <td class="oc__setting">
                    {{ 'integrations.settings.welcomeMail.label' | translate }}
                    <span class="ds-table__sub ds-hide-phone">{{ 'integrations.settings.welcomeMail.hint' | translate }}</span>
                  </td>
                  <td>
                    <span class="oc__state">
                      <ds-status-dot [state]="welcomeMail() ? 'ok' : 'off'" />
                      {{ 'integrations.settings.welcomeMail.' + (welcomeMail() ? 'on' : 'off') | translate }}
                    </span>
                  </td>
                  <td class="ds-table__mark ds-hide-phone">
                    <ds-button variant="secondary" size="sm" [disabled]="saving()" (click)="toggleWelcomeMail()">
                      {{ 'integrations.settings.welcomeMail.' + (welcomeMail() ? 'turnOff' : 'turnOn') | translate }}
                    </ds-button>
                  </td>
                </tr>
                <tr>
                  <td class="oc__setting">
                    {{ 'integrations.settings.apiKey.label' | translate }}
                    <span class="ds-table__sub ds-hide-phone">{{ 'fieldHelp.integrations.apiKey' | translate }}</span>
                  </td>
                  <td>
                    <span class="oc__state">
                      <ds-status-dot [state]="keyConfigured() ? 'ok' : 'fail'" />
                      {{ (keyConfigured() ? 'integrations.settings.apiKey.set' : 'integrations.settings.apiKey.missing') | translate }}
                    </span>
                    @if (store.settings()?.onecKeyRotatedBy) {
                      <span class="ds-table__sub">
                        {{ store.settings()?.onecKeyRotatedBy }}
                        @if (store.settings()?.onecKeyRotatedAt) { · {{ store.settings()?.onecKeyRotatedAt | date: 'dd.MM.yyyy HH:mm' }} }
                      </span>
                    }
                  </td>
                  <td class="ds-table__mark ds-hide-phone">
                    <ds-button variant="secondary" size="sm" [disabled]="saving()" (click)="confirmRotate.set(true)">
                      <ds-icon ds-button-leading name="key" [size]="16" />
                      {{ (keyConfigured() ? 'integrations.settings.apiKey.rotate' : 'integrations.settings.apiKey.generate') | translate }}
                    </ds-button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </ds-section>
      }
      <ds-section [heading]="('integrations.problems.title' | translate) + (health() ? ' · ' + problems().length : '')">
        @if (!health()) {
          <p class="oc__muted">{{ (store.loading() ? 'common.loading' : 'integrations.feed.unavailable') | translate }}</p>
        } @else if (problems().length === 0) {
          <p class="oc__ok"><ds-icon name="check_circle" [size]="18" /> {{ 'integrations.problems.none' | translate }}</p>
        } @else {
          <div class="ds-table-wrap">
            <table class="ds-table">
              <thead>
                <tr>
                  <th>{{ 'integrations.problems.col.kind' | translate }}</th>
                  <th>{{ 'integrations.problems.col.ref' | translate }}</th>
                  <th>{{ 'integrations.problems.col.detail' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (p of problems() | preview: problemsExpanded(); track p.kind + p.ref) {
                  <tr>
                    <td>
                      <ds-chip variant="priority" [token]="severity(p)" size="sm">{{ 'integrations.problems.kind.' + p.kind | translate }}</ds-chip>
                    </td>
                    <td>
                      {{ p.refName || ('integrations.problems.unnamedRef' | translate) }}
                      <span class="ds-table__sub ds-mono">{{ p.ref }}</span>
                    </td>
                    <td class="oc__detail">{{ detail(p) }}</td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
          <ds-show-more [total]="problems().length" [(expanded)]="problemsExpanded" />
          <p class="oc__note ds-hide-phone">{{ 'integrations.problems.hint' | translate }}</p>
        }
      </ds-section>

      <ds-section [heading]="'integrations.log.title' | translate">
        <op-admin-read [read]="logRead" source="integrations.log.title" />
        @if (logRead.state() === 'ready' && store.runs().length === 0) {
          <p class="oc__muted">{{ 'integrations.log.empty' | translate }}</p>
        } @else if (logRead.state() === 'ready') {
          <div class="ds-table-wrap">
            <table class="ds-table">
              <thead>
                <tr>
                  <th>{{ 'integrations.log.col.at' | translate }}</th>
                  <th>{{ 'integrations.log.col.entity' | translate }}</th>
                  <th>{{ 'integrations.log.col.op' | translate }}</th>
                  <th>{{ 'integrations.log.col.outcome' | translate }}</th>
                  <th>{{ 'integrations.log.col.source' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (run of store.runs() | preview: runsExpanded(); track run.id) {
                  <tr>
                    <td class="ds-tabular">{{ run.at | date: 'dd.MM.yyyy HH:mm' }}</td>
                    <td>{{ 'integrations.entity.' + run.entity | translate }}</td>
                    <td>
                      {{ 'integrations.log.op.' + run.op | translate }}
                      @if (run.dryRun) { <ds-chip variant="neutral" size="sm">{{ 'integrations.log.dryRun' | translate }}</ds-chip> }
                    </td>
                    <td>
                      @if (run.error) {
                        <span class="oc__error">{{ run.error }}</span>
                      } @else {
                        <span class="ds-tabular">{{ outcome(run) }}</span>
                      }
                    </td>
                    <td class="ds-mono oc__muted">{{ run.sourceIp }}</td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
          <ds-show-more [total]="store.runs().length" [(expanded)]="runsExpanded" />
        }
      </ds-section>
    </ds-page>

    <!-- Rotation confirm: the old key dies immediately, so this needs a
         deliberate second step rather than a one-click surprise. -->
    <ds-modal [open]="confirmRotate()" size="sm" [ariaLabel]="'integrations.settings.apiKey.rotate' | translate"
              (closed)="!saving() && confirmRotate.set(false)">
      <div class="oc__modal">
        <h2 class="ds-h3 oc__modal-title">{{ 'integrations.settings.apiKey.confirmTitle' | translate }}</h2>
        <p class="oc__modal-body">
          {{ (keyConfigured() ? 'integrations.settings.apiKey.confirmRotate' : 'integrations.settings.apiKey.confirmGenerate') | translate }}
        </p>
        <div class="oc__modal-actions">
          <ds-button variant="ghost" size="sm" [disabled]="saving()" (click)="confirmRotate.set(false)">{{ 'common.cancel' | translate }}</ds-button>
          <ds-button variant="danger" size="sm" [disabled]="saving()" (click)="rotate()">
            {{ 'integrations.settings.apiKey.confirmAction' | translate }}
          </ds-button>
        </div>
      </div>
    </ds-modal>

    <!-- Show-once key. There is no way to retrieve it later, so the copy
         says so and the dismiss button is the only way out. -->
    <ds-modal [open]="issuedKey() !== null" size="md" [closeOnScrim]="false"
              [ariaLabel]="'integrations.settings.apiKey.issuedTitle' | translate">
      <div class="oc__modal">
        <h2 class="ds-h3 oc__modal-title">{{ 'integrations.settings.apiKey.issuedTitle' | translate }}</h2>
        <p class="oc__modal-body">{{ 'integrations.settings.apiKey.issuedBody' | translate }}</p>
        <div class="oc__key ds-mono">{{ issuedKey() }}</div>
        <div class="oc__modal-actions">
          <ds-button variant="secondary" size="sm" (click)="copyKey()">
            <ds-icon ds-button-leading name="content_copy" [size]="18" />
            {{ 'integrations.settings.apiKey.copy' | translate }}
          </ds-button>
          <ds-button variant="primary" size="sm" (click)="issuedKey.set(null)">
            {{ 'integrations.settings.apiKey.stored' | translate }}
          </ds-button>
        </div>
      </div>
    </ds-modal>
  `,
  styles: [`
    .oc__note { margin: 0.5rem 0 0; color: var(--text-muted); font-size: 0.75rem; max-width: 90ch; }
    .oc__muted { margin: 0; color: var(--text-muted); }
    .oc__ok { display: flex; align-items: center; gap: 0.5rem; margin: 0; color: var(--status-done-fg); font-size: 0.875rem; }
    .oc__state { display: inline-flex; align-items: center; gap: 0.375rem; white-space: nowrap; }
    .oc__setting { font-weight: 600; }
    .oc__setting .ds-table__sub { font-weight: 400; max-width: 70ch; }
    .oc__detail { color: var(--text-secondary); min-width: 20rem; }
    .oc__error { color: var(--status-blocked-fg); }

    .oc__modal { padding: 1.25rem; }
    .oc__modal-title { margin: 0 0 0.5rem; }
    .oc__modal-body { margin: 0 0 1rem; color: var(--text-secondary); font-size: 0.875rem; }
    .oc__modal-actions { display: flex; justify-content: flex-end; gap: 0.5rem; flex-wrap: wrap; }
    .oc__key {
      background: var(--surface-sunken); border-radius: var(--radius-md);
      padding: 0.75rem; margin-bottom: 1rem;
      font-size: 0.9375rem; word-break: break-all; user-select: all;
    }
  `]
})
export class OnecComponent implements OnInit {
  readonly store = inject(IntegrationsStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  readonly confirmRotate = signal(false);
  readonly issuedKey = signal<string | null>(null);
  readonly saving = signal(false);
  readonly problemsExpanded = signal(false);
  readonly runsExpanded = signal(false);

  readonly health = computed(() => this.healthRead.state() === 'ready' ? this.store.health() : null);
  /** Tree problems, then the people whose name 1C sent incomplete — both are
   *  data to fix in 1C, so they share the list. */
  readonly problems = computed<OrgProblem[]>(() => {
    const h = this.store.health();
    if (!h) return [];
    const unnamed = (h.unnamedEmployees ?? []).map((e): OrgProblem => ({
      kind: 'employee_unnamed', ref: e.ref, refName: e.name || e.email,
    }));
    return [...(h.problems ?? []), ...unnamed];
  });
  readonly welcomeMail = computed(() => this.store.settings()?.onecWelcomeMail ?? false);
  readonly keyConfigured = computed(() => this.store.settings()?.onecKeyConfigured ?? false);

  /** The three per-entity health blocks as rows. */
  readonly entityRows = computed(() => {
    const h = this.store.health();
    if (!h) return [];
    return [
      { key: 'units', ...h.units },
      { key: 'employees', ...h.employees },
      { key: 'assignments', ...h.assignments },
    ];
  });

  canLeave(): boolean | Promise<boolean> { return this.guard.canLeave(); }

  readonly healthRead = new AdminRead();
  readonly logRead = new AdminRead();
  readonly settingsRead = new AdminRead();
  protected readonly guard = new AdminDraft(
    () => false,
    () => this.saving() || this.issuedKey() !== null,
  );

  ngOnInit(): void { this.refresh(); }

  refresh(): void {
    if (this.saving()) return;
    this.settingsRead.load(() => this.store.loadSettings(), () => {});
    this.healthRead.load(() => this.store.loadHealth(), () => {});
    this.logRead.load(() => this.store.loadLog(), () => {});
  }

  feedState(row: { lastWrite?: string; stale: boolean }): DsHealth {
    if (!row.lastWrite) return 'off';
    return row.stale ? 'warn' : 'ok';
  }

  toggleWelcomeMail(): void {
    const next = !this.welcomeMail();
    this.saving.set(true);
    this.store.setWelcomeMail(next).subscribe({
      next: () => {
        this.saving.set(false);
        this.toast.success(this.translate.instant(next ? 'integrations.toast.mailOn' : 'integrations.toast.mailOff'));
      },
      error: () => { this.saving.set(false); this.failed(); }
    });
  }

  rotate(): void {
    if (this.settingsRead.state() !== 'ready' || this.saving() || this.issuedKey() !== null) return;
    this.saving.set(true);
    this.store.rotateOnecKey().subscribe({
      next: (r) => {
        this.saving.set(false);
        this.confirmRotate.set(false);
        this.issuedKey.set(r.apiKey);
      },
      error: () => { this.saving.set(false); this.failed(); }
    });
  }

  copyKey(): void {
    const key = this.issuedKey();
    if (!key) return;
    copyText(key).then((ok) => ok
      ? this.toast.success(this.translate.instant('integrations.toast.copied'))
      : this.toast.warning(this.translate.instant('integrations.toast.copyFailed')));
  }

  /** The row's explanation, phrased from `kind` in the reader's language.
   *  The server's `detail` is English prose for the log and is used only as
   *  a fallback for a kind this build doesn't have a phrasing for yet. */
  detail(p: OrgProblem): string {
    const key = 'integrations.problems.detail.' + p.kind;
    const text = this.translate.instant(key, { related: p.relatedRefName || p.relatedRef || '' });
    return text === key ? (p.detail ?? '') : text;
  }

  severity(p: OrgProblem): string { return problemSeverity(p.kind); }

  /** Compact run summary. ASCII only — the emoji lint guard bans decorative
   *  glyphs. */
  outcome(run: SyncRun): string {
    const parts: string[] = [];
    if (run.created) parts.push(`+${run.created}`);
    if (run.updated) parts.push(`~${run.updated}`);
    if (run.retired) parts.push(`-${run.retired}`);
    if (run.skipped) parts.push(`!${run.skipped}`);
    if (run.mailed) parts.push(this.translate.instant('integrations.log.mailed', { n: run.mailed }));
    return parts.length ? parts.join(' ') : '0';
  }

  ageLabel(hours?: number): string {
    if (hours === undefined) return '—';
    if (hours < 1) return this.translate.instant('integrations.age.minutes');
    if (hours < 48) return this.translate.instant('integrations.age.hours', { n: Math.round(hours) });
    return this.translate.instant('integrations.age.days', { n: Math.round(hours / 24) });
  }

  private failed(): void {
    this.toast.danger(this.translate.instant('integrations.toast.saveFailed'));
  }
}
