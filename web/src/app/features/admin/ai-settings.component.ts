import { DatePipe, DecimalPipe } from '@angular/common';
import { Component, OnInit, computed, inject, signal, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { AiStore } from '../../state/ai.store';
import { GuideSettingsComponent } from './guide-settings.component';

import { CardComponent } from '../../../ui/primitives/card.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { EyebrowComponent } from '../../../ui/primitives/eyebrow.component';
import { SectionComponent } from '../../../ui/primitives/section.component';
import { ChipComponent } from '../../../ui/primitives/chip.component';
import { StatusDotComponent } from '../../../ui/primitives/status-dot.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';

/**
 * AI assistant settings — the admin side of package `ai`.
 *
 *  1. Switch the module on or off. Off hides every AI button.
 *  2. Set the Anthropic API key. Write-only: the server reports only
 *     whether one is set and its last four characters.
 *  3. Pick the default model the AI buttons start with, and the per-person
 *     hourly request limit.
 *  4. See what it costs: 30-day totals per model, all-time totals and the
 *     latest calls, failures included.
 *  5. The bot-guide, which runs on this module's key and limit.
 */
@Component({
  selector: 'op-ai-settings',
  standalone: true,
  imports: [
    DatePipe, DecimalPipe, FormsModule, TranslateModule,
    CardComponent, ButtonComponent, IconComponent, ChipComponent,
    EyebrowComponent, SectionComponent, StatusDotComponent, GuideSettingsComponent,
  ],
  template: `
    <div class="ais">
      <header class="ais__head">
        <div>
          <ds-eyebrow domain="admin" scope="org" />
          <h1 class="ds-h1 ais__title">{{ 'aiSettings.title' | translate }}</h1>
        </div>
        <ds-button variant="secondary" size="sm" (click)="refresh()" [loading]="loading()" [disabled]="loading()">
          <ds-icon ds-button-leading name="refresh" [size]="18" />
          {{ 'aiSettings.refresh' | translate }}
        </ds-button>
      </header>
      <p class="ais__lede">{{ 'aiSettings.lede' | translate }}</p>

      @if (view(); as v) {
        <!-- ── Settings ─────────────────────────────────────── -->
        <ds-section [heading]="'aiSettings.settings.title' | translate">
          <div class="ds-table-wrap ais__state">
            <table class="ds-table">
              <tbody>
                <tr>
                  <th scope="row">
                    {{ 'aiSettings.settings.enabled' | translate }}
                    <span class="ds-table__sub">{{ 'aiSettings.settings.enabledHint' | translate }}</span>
                  </th>
                  <td>
                    <span class="ais__state-cell">
                      <ds-status-dot [state]="live() ? 'ok' : v.enabled ? 'warn' : 'off'" />
                      {{ (live() ? 'aiSettings.settings.on' : v.enabled ? 'aiSettings.settings.onNoKey' : 'aiSettings.settings.off') | translate }}
                    </span>
                  </td>
                  <td class="ds-table__mark ds-hide-phone">
                    <ds-button variant="secondary" size="sm" [disabled]="saving() || (!v.enabled && !v.keyConfigured)"
                               [title]="!v.enabled && !v.keyConfigured ? ('aiSettings.settings.needsKey' | translate) : ''"
                               (click)="setEnabled(!v.enabled)">
                      {{ (v.enabled ? 'integrations.settings.welcomeMail.turnOff' : 'integrations.settings.welcomeMail.turnOn') | translate }}
                    </ds-button>
                  </td>
                </tr>
                <tr>
                  <th scope="row">{{ 'aiSettings.key.title' | translate }}</th>
                  <td colspan="2">
                    @if (v.keyConfigured) {
                      {{ 'aiSettings.key.set' | translate:{ hint: v.keyHint || '', who: v.keySetBy || '—' } }}
                      @if (v.keySetAt) { <span class="ds-table__sub">{{ v.keySetAt | date:'dd.MM.yyyy HH:mm' }}</span> }
                    } @else {
                      <span class="ais__state-cell"><ds-status-dot state="off" />{{ 'aiSettings.key.missing' | translate }}</span>
                    }
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <ds-card padding="md">
            <form class="ais__key" (submit)="saveKey($event)">
              <input class="ais__input" type="password" name="apiKey" autocomplete="off"
                     [(ngModel)]="keyInput"
                     [placeholder]="(v.keyConfigured ? 'aiSettings.key.replacePlaceholder' : 'aiSettings.key.placeholder') | translate"
                     [attr.aria-label]="'aiSettings.key.title' | translate" />
              <ds-button type="submit" variant="primary" size="sm" [loading]="saving()" [disabled]="!keyInput.trim()">
                <ds-icon ds-button-leading name="key" [size]="16" />
                {{ 'aiSettings.key.save' | translate }}
              </ds-button>
            </form>
            <div class="ais__actions">
              <ds-button variant="secondary" size="sm" [disabled]="!v.keyConfigured" [loading]="testing()" (click)="test()">
                <ds-icon ds-button-leading name="network_check" [size]="16" />
                {{ 'aiSettings.key.test' | translate }}
              </ds-button>
              @if (v.keyConfigured) {
                <ds-button variant="ghost" size="sm" [disabled]="saving()" (click)="removeKey()">
                  <ds-icon ds-button-leading name="delete" [size]="16" />
                  {{ 'aiSettings.key.remove' | translate }}
                </ds-button>
              }
            </div>
            <p class="ais__note">{{ 'aiSettings.key.where' | translate }}</p>

            <div class="ais__divider"></div>

            <div class="ais__setting-label">{{ 'aiSettings.model.title' | translate }}</div>
            <p class="ais__setting-hint">{{ 'aiSettings.model.hint' | translate }}</p>
            <div class="ais__models" role="radiogroup" [attr.aria-label]="'aiSettings.model.title' | translate">
              @for (m of v.models; track m.id) {
                <button type="button" role="radio" class="ais__model"
                        [class.ais__model--active]="m.id === v.defaultModel"
                        [attr.aria-checked]="m.id === v.defaultModel"
                        (click)="setModel(m.id)">
                  <span class="ais__model-name">
                    @if (m.id === v.defaultModel) { <ds-icon name="check_circle" [size]="16" /> }
                    {{ m.label }}
                  </span>
                  <span class="ais__model-price ds-tabular">
                    {{ 'aiSettings.model.price' | translate:{ input: money(m.inputPerMTok, 2), output: money(m.outputPerMTok, 2) } }}
                  </span>
                  <span class="ais__model-note">{{ ('aiSettings.model.notes.' + modelKey(m.id)) | translate }}</span>
                </button>
              }
            </div>

            <div class="ais__divider"></div>

            <div class="ais__setting-label">{{ 'aiSettings.limit.title' | translate }}</div>
            <p class="ais__setting-hint">{{ 'aiSettings.limit.hint' | translate }}</p>
            <form class="ais__key" (submit)="saveLimit($event)">
              <input class="ais__input ais__input--num ds-tabular" type="number" name="hourlyLimit"
                     min="1" max="1000" step="1" inputmode="numeric"
                     [ngModel]="limitInput() ?? v.hourlyLimit" (ngModelChange)="limitInput.set($event)"
                     [attr.aria-label]="'aiSettings.limit.title' | translate" />
              <ds-button type="submit" variant="primary" size="sm" [loading]="saving()"
                         [disabled]="!limitValid() || limitInput() === null || +limitInput()! === v.hourlyLimit">
                <ds-icon ds-button-leading name="save" [size]="16" />
                {{ 'aiSettings.limit.save' | translate }}
              </ds-button>
            </form>
            <p class="ais__note">{{ 'aiSettings.model.limit' | translate:{ n: v.hourlyLimit } }}</p>
          </ds-card>
        </ds-section>

        <!-- ── Bot-guide: runs on this module's key ──────────── -->
        <op-guide-settings [aiReady]="live()" />

        <!-- ── Usage ───────────────────────────────────────── -->
        <ds-section [heading]="'aiSettings.usage.title' | translate">
          <div class="ais__tiles">
            <ds-card padding="md">
              <div class="ais__tile-label">{{ 'aiSettings.usage.calls30' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ v.stats.window.calls }}</div>
              <div class="ais__tile-sub">
                {{ 'aiSettings.usage.errors' | translate:{ n: v.stats.window.errors } }}
              </div>
            </ds-card>
            <ds-card padding="md">
              <div class="ais__tile-label">{{ 'aiSettings.usage.cost30' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ money(v.stats.window.costUsd, 2) }}</div>
              <div class="ais__tile-sub">{{ 'aiSettings.usage.estimate' | translate }}</div>
            </ds-card>
            <ds-card padding="md">
              <div class="ais__tile-label">{{ 'aiSettings.usage.tokens30' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ v.stats.window.inputTokens + v.stats.window.outputTokens | number }}</div>
              <div class="ais__tile-sub ds-tabular">
                {{ 'aiSettings.usage.inOut' | translate:{ input: (v.stats.window.inputTokens | number) ?? '0', output: (v.stats.window.outputTokens | number) ?? '0' } }}
              </div>
            </ds-card>
            <ds-card padding="md">
              <div class="ais__tile-label">{{ 'aiSettings.usage.allTime' | translate }}</div>
              <div class="ds-metric ds-tabular">{{ money(v.stats.allTime.costUsd, 2) }}</div>
              <div class="ais__tile-sub ds-tabular">
                {{ 'aiSettings.usage.allTimeCalls' | translate:{ n: v.stats.allTime.calls } }}
              </div>
            </ds-card>
          </div>

          @if (v.stats.byModel.length > 0) {
            <div class="ds-table-wrap ais__desktop">
              <table class="ds-table">
                <thead>
                  <tr>
                    <th>{{ 'aiSettings.usage.col.model' | translate }}</th>
                    <th class="ds-table__num">{{ 'aiSettings.usage.col.calls' | translate }}</th>
                    <th class="ds-table__num">{{ 'aiSettings.usage.col.errors' | translate }}</th>
                    <th class="ds-table__num">{{ 'aiSettings.usage.col.tokens' | translate }}</th>
                    <th class="ds-table__num">{{ 'aiSettings.usage.col.cost' | translate }}</th>
                  </tr>
                </thead>
                <tbody>
                  @for (m of v.stats.byModel; track m.model) {
                    <tr>
                      <td>{{ modelLabel(m.model) }}</td>
                      <td class="ds-table__num">{{ m.calls }}</td>
                      <td class="ds-table__num">{{ m.errors }}</td>
                      <td class="ds-table__num">{{ m.inputTokens + m.outputTokens | number }}</td>
                      <td class="ds-table__num">{{ money(m.costUsd, 3) }}</td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>
            <div class="ais__mobile">
              @for (m of v.stats.byModel; track m.model) {
                <ds-card padding="md">
                  <div class="ais__card-title">{{ modelLabel(m.model) }}</div>
                  <dl class="ais__dl">
                    <dt>{{ 'aiSettings.usage.col.calls' | translate }}</dt><dd class="ds-tabular">{{ m.calls }}</dd>
                    <dt>{{ 'aiSettings.usage.col.errors' | translate }}</dt><dd class="ds-tabular">{{ m.errors }}</dd>
                    <dt>{{ 'aiSettings.usage.col.tokens' | translate }}</dt><dd class="ds-tabular">{{ m.inputTokens + m.outputTokens | number }}</dd>
                    <dt>{{ 'aiSettings.usage.col.cost' | translate }}</dt><dd class="ds-tabular">{{ money(m.costUsd, 3) }}</dd>
                  </dl>
                </ds-card>
              }
            </div>
          }
        </ds-section>

        <ds-section [heading]="'aiSettings.recent.title' | translate">
          @if (v.stats.recent.length === 0) {
            <ds-card padding="md">
              <div class="ais__empty">
                <ds-icon name="auto_awesome" [size]="32" />
                <span>{{ 'aiSettings.recent.empty' | translate }}</span>
              </div>
            </ds-card>
          } @else {
            <div class="ds-table-wrap ais__desktop">
              <table class="ds-table">
                <thead>
                  <tr>
                    <th>{{ 'aiSettings.recent.col.when' | translate }}</th>
                    <th>{{ 'aiSettings.recent.col.who' | translate }}</th>
                    <th>{{ 'aiSettings.recent.col.feature' | translate }}</th>
                    <th>{{ 'aiSettings.usage.col.model' | translate }}</th>
                    <th class="ds-table__num">{{ 'aiSettings.usage.col.cost' | translate }}</th>
                    <th>{{ 'aiSettings.recent.col.result' | translate }}</th>
                  </tr>
                </thead>
                <tbody>
                  @for (e of v.stats.recent; track e.at + e.actor) {
                    <tr>
                      <td class="ds-tabular">{{ e.at | date:'d MMM, HH:mm' }}</td>
                      <td>{{ e.actor }}</td>
                      <td>{{ featureLabel(e.feature) }}</td>
                      <td>{{ modelLabel(e.model) }}</td>
                      <td class="ds-table__num">{{ money(e.costUsd, 4) }}</td>
                      <td>
                        @if (e.error) {
                          <ds-chip variant="status" token="blocked" size="sm">{{ errorLabel(e.error) }}</ds-chip>
                        } @else {
                          <span class="ais__dim ds-tabular">{{ 'aiSettings.recent.ok' | translate:{ s: (e.durationMs / 1000 | number:'1.1-1') ?? '0' } }}</span>
                        }
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>
            <div class="ais__mobile">
              @for (e of v.stats.recent; track e.at + e.actor) {
                <ds-card padding="md">
                  <div class="ais__card-head">
                    <span class="ais__card-title">{{ featureLabel(e.feature) }}</span>
                    @if (e.error) {
                      <ds-chip variant="status" token="blocked" size="sm">{{ errorLabel(e.error) }}</ds-chip>
                    }
                  </div>
                  <dl class="ais__dl">
                    <dt>{{ 'aiSettings.recent.col.when' | translate }}</dt><dd class="ds-tabular">{{ e.at | date:'d MMM, HH:mm' }}</dd>
                    <dt>{{ 'aiSettings.recent.col.who' | translate }}</dt><dd>{{ e.actor }}</dd>
                    <dt>{{ 'aiSettings.usage.col.model' | translate }}</dt><dd>{{ modelLabel(e.model) }}</dd>
                    <dt>{{ 'aiSettings.usage.col.cost' | translate }}</dt><dd class="ds-tabular">{{ money(e.costUsd, 4) }}</dd>
                  </dl>
                </ds-card>
              }
            </div>
          }
        </ds-section>
      } @else if (loading()) {
        <ds-card padding="lg"><div class="ais__empty">{{ 'common.loading' | translate }}</div></ds-card>
      } @else {
        <ds-card padding="lg">
          <div class="ais__empty">
            <ds-icon name="cloud_off" [size]="32" />
            <span>{{ 'aiSettings.unavailable' | translate }}</span>
          </div>
        </ds-card>
      }
    </div>
  `,
  styles: [`
    .ais { padding: 1.25rem; display: flex; flex-direction: column; gap: 1.5rem; max-width: 1100px; width: 100%; margin-inline: auto; }
    @media (min-width: 768px) { .ais { padding: 2rem; } }
    .ais__head { display: flex; align-items: flex-end; justify-content: space-between; gap: 1rem; flex-wrap: wrap; }
    .ais__title { margin: 0.125rem 0 0; }
    .ais__lede { margin: -0.75rem 0 0; color: var(--text-secondary); font-size: 0.875rem; max-width: 60ch; }
    .ais__note { margin: 0.5rem 0 0; color: var(--text-muted); font-size: 0.75rem; max-width: 70ch; }

    .ais__setting-label {
      display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap;
      font-family: var(--font-display);
      font-weight: 600; font-size: 0.9375rem; color: var(--text-primary);
    }
    .ais__setting-hint { margin: 0.25rem 0 0; color: var(--text-secondary); font-size: 0.8125rem; max-width: 60ch; }
    .ais__divider { height: 1px; background: var(--border-subtle); margin: 1rem 0; }

    .ais__key { display: flex; flex-wrap: wrap; gap: 0.5rem; margin-top: 0.75rem; }
    .ais__input {
      flex: 1 1 16rem; min-width: 0; height: 32px; padding: 0 0.625rem;
      border: 1px solid var(--border-strong); border-radius: var(--radius-sm);
      background: var(--surface-raised); color: var(--text-primary);
      font: inherit; font-size: 0.875rem;
    }
    .ais__input:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
    .ais__actions { display: flex; flex-wrap: wrap; gap: 0.5rem; margin-top: 0.5rem; }

    .ais__models { display: grid; grid-template-columns: 1fr; gap: 0.5rem; margin-top: 0.75rem; }
    @media (min-width: 768px) { .ais__models { grid-template-columns: repeat(3, 1fr); } }
    .ais__model {
      display: flex; flex-direction: column; align-items: flex-start; gap: 0.25rem;
      padding: 0.75rem; text-align: left; cursor: pointer; font: inherit;
      background: var(--surface-raised);
      border: 1px solid var(--border-default); border-radius: var(--radius-md);
      transition: border-color var(--motion-fast) var(--motion-ease), background var(--motion-fast) var(--motion-ease);
    }
    .ais__model:hover { border-color: var(--border-strong); }
    .ais__model--active { border-color: var(--accent); background: var(--surface-sunken); }
    .ais__model-name {
      display: inline-flex; align-items: center; gap: 0.375rem;
      font-family: var(--font-display); font-weight: 600; color: var(--text-primary);
    }
    .ais__model--active .ais__model-name { color: var(--accent); }
    .ais__model-price { font-size: 0.75rem; color: var(--text-secondary); }
    .ais__model-note { font-size: 0.75rem; color: var(--text-muted); }

    .ais__tiles { display: grid; grid-template-columns: repeat(2, 1fr); gap: 0.75rem; margin-bottom: 0.75rem; }
    @media (min-width: 768px) { .ais__tiles { grid-template-columns: repeat(4, 1fr); } }
    .ais__tile-label {
      font-family: var(--font-compact-narrow);
      font-size: 0.6875rem; letter-spacing: 0.06em; text-transform: uppercase;
      color: var(--text-muted);
    }
    .ais__tile-sub { color: var(--text-secondary); font-size: 0.75rem; }

    .ais__dim { color: var(--text-muted); font-size: 0.8125rem; }

    .ais__desktop { display: none; }
    .ais__mobile { display: flex; flex-direction: column; gap: 0.625rem; }
    @media (min-width: 768px) {
      .ais__desktop { display: block; }
      .ais__mobile { display: none; }
    }
    .ais__card-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 0.75rem; margin-bottom: 0.5rem; }
    .ais__card-title { min-width: 0; overflow-wrap: anywhere; font-family: var(--font-display); font-weight: 600; font-size: 0.9375rem; }
    .ais__dl { display: grid; grid-template-columns: auto 1fr; gap: 0.25rem 0.75rem; margin: 0.5rem 0 0; font-size: 0.8125rem; }
    .ais__dl dt { color: var(--text-muted); }
    .ais__dl dd { margin: 0; color: var(--text-secondary); word-break: break-word; }

    .ais__input--num { flex: 0 0 7rem; }
    .ais__state { margin-bottom: 0.75rem; }
    .ais__state-cell { display: inline-flex; align-items: center; gap: 0.375rem; }
    .ais__empty { text-align: center; padding: 1.5rem 1rem; color: var(--text-muted); font-size: 0.8125rem; }
    .ais__empty ds-icon { display: block; margin: 0 auto 0.5rem; }
  `]
})
export class AiSettingsComponent implements OnInit {
  private readonly store = inject(AiStore);
  private readonly toast = inject(ToastService);
  private readonly confirm = inject(ConfirmService);
  private readonly translate = inject(TranslateService);

  readonly view = this.store.admin;
  readonly loading = signal(false);
  readonly saving = signal(false);
  readonly testing = signal(false);
  keyInput = '';
  /** The hourly limit being typed; null = showing the stored one. */
  readonly limitInput = signal<number | null>(null);
  readonly limitValid = computed(() => {
    const n = this.limitInput();
    return n === null || (Number.isInteger(+n) && +n >= 1 && +n <= 1000);
  });

  readonly live = computed(() => {
    const v = this.view();
    return !!v && v.enabled && v.keyConfigured;
  });

  ngOnInit(): void { this.refresh(); }

  private readonly guideSettings = viewChild(GuideSettingsComponent);

  refresh(): void {
    this.loading.set(true);
    this.guideSettings()?.refresh();
    this.store.loadAdmin().subscribe({
      next: () => this.loading.set(false),
      error: () => this.loading.set(false),
    });
  }

  setEnabled(on: boolean): void {
    this.store.patchAdmin({ enabled: on }).subscribe({
      next: () => this.toast.success(this.translate.instant(on ? 'aiSettings.toast.enabled' : 'aiSettings.toast.disabled')),
      error: (e) => this.fail(e),
    });
  }

  setModel(id: string): void {
    if (this.view()?.defaultModel === id) return;
    this.store.patchAdmin({ defaultModel: id }).subscribe({
      next: () => this.toast.success(this.translate.instant('aiSettings.toast.modelSaved', { model: this.modelLabel(id) })),
      error: (e) => this.fail(e),
    });
  }

  saveLimit(ev: Event): void {
    ev.preventDefault();
    const raw = this.limitInput();
    if (raw === null || !this.limitValid()) return;
    const n = +raw;
    this.saving.set(true);
    this.store.patchAdmin({ hourlyLimit: n }).subscribe({
      next: () => {
        this.saving.set(false);
        this.limitInput.set(null);
        this.toast.success(this.translate.instant('aiSettings.toast.limitSaved', { n }));
      },
      error: (e) => { this.saving.set(false); this.fail(e); },
    });
  }

  saveKey(ev: Event): void {
    ev.preventDefault();
    const key = this.keyInput.trim();
    if (!key) return;
    this.saving.set(true);
    this.store.setKey(key).subscribe({
      next: () => {
        this.saving.set(false);
        this.keyInput = '';
        this.toast.success(this.translate.instant('aiSettings.toast.keySaved'));
      },
      error: (e) => { this.saving.set(false); this.fail(e); },
    });
  }

  async removeKey(): Promise<void> {
    const ok = await this.confirm.ask({
      title: this.translate.instant('aiSettings.key.removeTitle'),
      message: this.translate.instant('aiSettings.key.removeConfirm'),
      confirmLabel: this.translate.instant('aiSettings.key.remove'),
      danger: true,
    });
    if (!ok) return;
    this.saving.set(true);
    this.store.setKey('').subscribe({
      next: () => { this.saving.set(false); this.toast.success(this.translate.instant('aiSettings.toast.keyRemoved')); },
      error: (e) => { this.saving.set(false); this.fail(e); },
    });
  }

  test(): void {
    this.testing.set(true);
    this.store.testKey().subscribe({
      next: (r) => {
        this.testing.set(false);
        this.toast.success(this.translate.instant('aiSettings.toast.testOk', {
          model: this.modelLabel(r.model), s: (r.latencyMs / 1000).toFixed(1),
        }));
        this.store.loadAdmin().subscribe({ error: () => {} });
      },
      error: (e) => { this.testing.set(false); this.fail(e); this.store.loadAdmin().subscribe({ error: () => {} }); },
    });
  }

  money(v: number, digits: number): string {
    return '$' + (v ?? 0).toFixed(digits);
  }

  modelLabel(id: string): string {
    return this.view()?.models.find((m) => m.id === id)?.label ?? id;
  }

  /** i18n sub-key for a model's one-line description. */
  modelKey(id: string): string {
    return id.includes('haiku') ? 'haiku' : id.includes('sonnet') ? 'sonnet' : 'opus';
  }

  featureLabel(f: string): string {
    const key = 'aiSettings.features.' + f;
    const msg = this.translate.instant(key);
    return msg !== key ? msg : f;
  }

  errorLabel(code: string): string {
    const key = 'aiSettings.errors.' + code;
    const msg = this.translate.instant(key);
    return msg !== key ? msg : code;
  }

  private fail(e: unknown): void {
    const code = (e as { error?: { code?: string } })?.error?.code ?? '';
    const key = 'aiSettings.apiErrors.' + code;
    const msg = code ? this.translate.instant(key) : key;
    this.toast.danger(msg !== key ? msg : this.translate.instant('common.error'));
  }
}
