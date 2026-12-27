import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { catchError, concatMap, from, map, Observable, of, takeWhile } from 'rxjs';

import { ButtonComponent, ToastService } from '../../../ui';
import { InfluenceDirectoryStore, TransferEntity, TransferPlan } from '../../state/influence.store';
import { parseBundle, TRANSFER_BEFORE, TRANSFER_LABEL, transferReasonKey } from './transfer-bundle';

type State = 'waiting' | 'ready' | 'empty' | 'done' | 'failed';

interface Section {
  entity: TransferEntity;
  csv: string;
  state: State;
  plan?: TransferPlan;
  error?: string;
}

/**
 * Marketing · moving the whole export in at once. The file is taken apart
 * here and its sections go to the import one after another, so each is a
 * short request of its own and a failure leaves a clear "stopped here".
 * Running the same file again is safe: the import is repeatable.
 */
@Component({
  selector: 'op-influence-transfer-bundle',
  standalone: true,
  imports: [TranslateModule, ButtonComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="tb">
      <p class="inf-sub inf-onpage tb__hint">{{ 'influence.transfer.bundle.hint' | translate }}</p>

      <div class="inf-filters">
        <label class="tb__file" [class.tb__file--off]="busy()">
          <input type="file" accept=".json,application/json" [disabled]="busy()" (change)="pick($event)" />
          <span>{{ name() || ('influence.transfer.bundle.choose' | translate) }}</span>
        </label>
        @if (hasSettings()) {
          <label class="tb__check">
            <input type="checkbox" [checked]="withSettings()" [disabled]="busy()" (change)="toggleSettings($event)" />
            <span>{{ 'influence.transfer.bundle.settings' | translate }}</span>
          </label>
        }
        <ds-button size="sm" variant="primary" [disabled]="!canCommit()" (click)="commit()">
          {{ 'influence.transfer.bundle.commit' | translate }}
        </ds-button>
      </div>

      @if (fileError(); as e) {
        <p class="inf-bad" role="alert">{{ 'influence.transfer.errors.' + e | translate }}</p>
      }

      @if (sections().length) {
        <section class="inf-band">
          <div class="inf-wrap">
            <table class="inf-tbl inf-tbl--top">
              <thead>
                <tr>
                  <th>{{ 'influence.transfer.bundle.section' | translate }}</th>
                  <th class="inf-num">{{ 'influence.transfer.bundle.create' | translate }}</th>
                  <th class="inf-num">{{ 'influence.transfer.bundle.update' | translate }}</th>
                  <th class="inf-num">{{ 'influence.transfer.bundle.unchanged' | translate }}</th>
                  <th class="inf-num">{{ 'influence.transfer.bundle.skipped' | translate }}</th>
                  <th class="inf-num">{{ 'influence.transfer.bundle.delete' | translate }}</th>
                  <th>{{ 'influence.transfer.bundle.state' | translate }}</th>
                </tr>
              </thead>
              <tbody>
                @for (s of sections(); track s.entity) {
                  <tr>
                    <td>{{ label[s.entity] | translate }}</td>
                    <td class="inf-num">{{ s.plan?.create }}</td>
                    <td class="inf-num">{{ s.plan?.update }}</td>
                    <td class="inf-num">{{ s.plan?.unchanged }}</td>
                    <td class="inf-num" [class.inf-bad]="s.plan?.skipped">{{ s.plan?.skipped }}</td>
                    <td class="inf-num" [class.inf-bad]="s.plan?.delete">{{ s.plan && (s.plan.delete ?? 0) }}</td>
                    <td>
                      @if (s.error) {
                        <span class="inf-bad">{{ s.error }}</span>
                      } @else if (s.entity === 'settings' && !withSettings() && s.state !== 'done') {
                        <span class="inf-na">{{ 'influence.transfer.bundle.off' | translate }}</span>
                      } @else {
                        <span [class.inf-ok]="s.state === 'done'">{{ 'influence.transfer.bundle.is.' + s.state | translate }}</span>
                      }
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        </section>
      }

      @if (deleted().length) {
        <details class="tb__skipped" open>
          <summary>{{ 'influence.transfer.bundle.deleted' | translate }}</summary>
          <ul>
            @for (r of deleted(); track $index) {
              <li><b>{{ label[r.entity] | translate }}</b> · {{ r.key }}</li>
            }
          </ul>
          @if (deletedFacts()) {
            <p class="inf-bad">{{ 'influence.transfer.deletedFacts' | translate: { n: deletedFacts() } }}</p>
          }
        </details>
      }

      @if (skipped().length) {
        <details class="tb__skipped">
          <summary>{{ 'influence.transfer.bundle.why' | translate }}</summary>
          <ul>
            @for (r of skipped(); track $index) {
              <li><b>{{ label[r.entity] | translate }}</b> · {{ r.key || r.line }}: {{ reasonKey(r.entity, r.reason) | translate }}</li>
            }
          </ul>
        </details>
      }
    </div>
  `,
  styles: [`
    .tb { display: flex; flex-direction: column; gap: 16px; }
    .tb__hint { max-width: 60rem; }
    .tb__file {
      display: inline-flex; align-items: center; cursor: pointer;
      padding: 4px 12px; min-height: 32px;
      border: 1px solid var(--border-strong); border-radius: var(--radius-pill);
      background: var(--surface-sunken); color: var(--text-secondary); font-size: 13px;
    }
    .tb__file:focus-within { outline: 2px solid var(--accent); outline-offset: 2px; }
    .tb__file--off { opacity: .6; cursor: default; }
    .tb__file input { position: absolute; width: 1px; height: 1px; opacity: 0; }
    .tb__check { display: inline-flex; align-items: center; gap: 8px; font-size: 13px; }
    .tb__skipped { font-size: 13px; }
    .tb__skipped summary { cursor: pointer; }
    .tb__skipped ul { margin: 8px 0 0; padding-left: 20px; }
  `],
})
export class InfluenceTransferBundleComponent {
  private readonly store = inject(InfluenceDirectoryStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly label = TRANSFER_LABEL;
  protected readonly reasonKey = transferReasonKey;
  protected readonly name = signal('');
  protected readonly fileError = signal('');
  protected readonly sections = signal<Section[]>([]);
  protected readonly withSettings = signal(false);
  protected readonly busy = signal(false);

  protected readonly hasSettings = computed(() => this.sections().some((s) => s.entity === 'settings'));
  /** What a commit would send: everything with rows, settings if ticked. */
  private readonly chosen = computed(() => this.sections().filter((s) =>
    s.state !== 'empty' && (s.entity !== 'settings' || this.withSettings())));
  /** A section without a plan never got through its preview. */
  protected readonly canCommit = computed(() =>
    !this.busy() && this.chosen().length > 0 && this.chosen().every((s) => !!s.plan));
  protected readonly skipped = computed(() => this.sections().flatMap((s) =>
    (s.plan?.rows ?? []).filter((r) => r.action === 'skip')
      .map((r) => ({ entity: s.entity, key: r.key, line: r.line, reason: r.reason ?? '' }))));
  protected readonly deleted = computed(() => this.sections().flatMap((s) =>
    (s.plan?.rows ?? []).filter((r) => r.action === 'delete').map((r) => ({ entity: s.entity, key: r.key }))));
  protected readonly deletedFacts = computed(() =>
    this.sections().reduce((n, s) => n + (s.plan?.deletedFacts ?? 0), 0));

  protected toggleSettings(event: Event): void {
    this.withSettings.set((event.target as HTMLInputElement).checked);
  }

  protected async pick(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    // Cleared so that the same file, saved again, can be chosen again.
    input.value = '';
    if (!file) return;
    this.busy.set(true);
    this.name.set(file.name);
    this.fileError.set('');
    this.sections.set([]);
    this.withSettings.set(false);
    const bundle = parseBundle(await file.text());
    if (typeof bundle === 'string') {
      this.fileError.set(bundle);
      this.busy.set(false);
      return;
    }
    this.sections.set(bundle.sections.map((s) => ({ ...s, state: 'waiting' })));
    from(bundle.sections).pipe(
      concatMap((s) => this.send(s.entity, false)),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe({ complete: () => this.busy.set(false) });
  }

  protected commit(): void {
    const order = this.chosen().map((s) => s.entity);
    this.busy.set(true);
    this.sections.update((all) => all.map((s) =>
      order.includes(s.entity) ? { ...s, state: 'waiting', error: undefined } : s));
    let applied = 0;
    let stopped = false;
    from(order).pipe(
      concatMap((e) => this.send(e, true)),
      // The ads need the bloggers in: past a failure nothing else is sent.
      takeWhile((plan) => plan !== null, true),
      takeUntilDestroyed(this.destroyRef),
    ).subscribe({
      next: (plan) => {
        if (plan) applied += plan.applied ?? 0;
        else stopped = true;
      },
      complete: () => {
        this.busy.set(false);
        if (stopped) this.toast.danger(this.translate.instant('influence.transfer.bundle.stopped'));
        else this.toast.success(this.translate.instant('influence.transfer.done', { n: applied }));
      },
    });
  }

  /** Sends one section and notes the outcome; null when it failed. */
  private send(entity: TransferEntity, commit: boolean): Observable<TransferPlan | null> {
    const before = commit ? undefined : TRANSFER_BEFORE[entity];
    const csv = (e: TransferEntity) => this.sections().find((s) => s.entity === e)?.csv;
    const beforeCsv = before && csv(before);
    return this.store.transfer(entity, this.asFile(entity, csv(entity) ?? ''), commit,
      before && beforeCsv ? { entity: before, file: this.asFile(before, beforeCsv) } : undefined).pipe(
      map((plan) => {
        this.patch(entity, { plan, state: commit ? 'done' : 'ready', error: undefined });
        return plan;
      }),
      catchError((e: unknown) => {
        const code = (e as { error?: { code?: string } })?.error?.code;
        if (code === 'empty_file') {
          this.patch(entity, { state: 'empty' });
          return of({ entity, rows: [], create: 0, update: 0, unchanged: 0, skipped: 0 });
        }
        const key = 'influence.transfer.errors.' + code;
        const text = this.translate.instant(key, { entity: '' });
        this.patch(entity, { state: 'failed', error: code && text !== key ? text : this.translate.instant('common.error') });
        return of(null);
      }),
    );
  }

  private asFile(entity: TransferEntity, csv: string): File {
    return new File([csv], entity + '.csv', { type: 'text/csv' });
  }

  private patch(entity: TransferEntity, change: Partial<Section>): void {
    this.sections.update((all) => all.map((s) => (s.entity === entity ? { ...s, ...change } : s)));
  }
}
