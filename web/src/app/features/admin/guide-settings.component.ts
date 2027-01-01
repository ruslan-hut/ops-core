import { AdminDraft } from './admin-draft';
import { TranslationService } from '../../core/i18n/translation.service';
import { AdminRead, AdminReadComponent } from './admin-read';
import { DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, OnInit, computed, inject, input, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { GuidePatch, GuidePrompt, IntegrationSettings, IntegrationsStore, PromptVersion } from '../../state/integrations.store';
import {
  ButtonComponent, CardComponent, ChipComponent, HelpTipComponent, IconComponent,
  InputComponent, ModalComponent, SectionComponent, SelectComponent, StatusDotComponent, ToastService,
} from '../../../ui';
import { DsSelectOption } from '../../../ui/primitives/select.component';

/**
 * The bot-guide block of the AI page: its switch, model and limits,
 * and the instruction editor with its history. The guide has no key of its
 * own — it runs on the AI module's — so whether it can answer is the AI
 * page's state, handed in as `aiReady`.
 */
@Component({
  selector: 'op-guide-settings',
  imports: [
    AdminReadComponent, DatePipe, FormsModule, TranslateModule,
    ButtonComponent, CardComponent, ChipComponent, HelpTipComponent, IconComponent,
    InputComponent, ModalComponent, SectionComponent, SelectComponent, StatusDotComponent,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ds-section [heading]="'integrations.guide.title' | translate">
      <op-admin-read [read]="settingsRead" source="integrations.guide.title" />
      @if (settingsRead.state() === 'ready' && guide(); as g) {
        <div class="ds-table-wrap gs__state">
          <table class="ds-table">
            <tbody>
              <tr>
                <th scope="row">
                  {{ 'integrations.guide.enabled.label' | translate }}
                  <span class="ds-table__sub">{{ 'integrations.guide.enabled.hint' | translate }}</span>
                </th>
                <td>
                  <span class="gs__state-cell">
                    <ds-status-dot [state]="!g.enabled ? 'off' : aiReady() ? 'ok' : 'fail'" />
                    {{ (!g.enabled ? 'integrations.guide.enabled.off' : aiReady() ? 'integrations.guide.enabled.on' : 'integrations.guide.enabled.noAi') | translate }}
                  </span>
                </td>
                <td class="ds-table__mark ds-hide-phone">
                  <ds-button variant="secondary" size="sm" [disabled]="saving()" (click)="toggleGuide()">
                    {{ (g.enabled ? 'integrations.settings.welcomeMail.turnOff' : 'integrations.settings.welcomeMail.turnOn') | translate }}
                  </ds-button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <ds-card padding="md">
          <div class="gs__setting">
            <div class="gs__setting-copy">
              <div class="gs__setting-label">
                {{ 'integrations.guide.prompt.label' | translate }}<ds-help-tip [text]="'fieldHelp.integrations.guidePrompt' | translate" />
              </div>
              <div class="gs__setting-hint">
                @if (g.promptCustom) {
                  {{ 'integrations.guide.prompt.custom' | translate:{
                    by: g.promptSetBy ?? '—',
                    at: (g.promptSetAt | date:'dd.MM.yyyy HH:mm') ?? '—'
                  } }}
                } @else {
                  {{ 'integrations.guide.prompt.file' | translate }}
                }
              </div>
            </div>
            <ds-button class="ds-hide-phone" variant="secondary" size="sm" [disabled]="promptLoading() || saving()" [loading]="promptLoading()" (click)="openPrompt()">
              <ds-icon ds-button-leading name="edit_note" [size]="18" />
              {{ 'integrations.guide.prompt.edit' | translate }}
            </ds-button>
          </div>
          <div class="gs__divider"></div>
          <dl class="ds-props gs__phone">
            <dt>{{ 'integrations.guide.model.label' | translate }}</dt><dd>{{ g.model || ('integrations.guide.model.aiDefault' | translate) }}</dd>
            <dt>{{ 'integrations.guide.maxTurns.label' | translate }}</dt><dd>{{ g.maxTurns }}</dd>
            <dt>{{ 'integrations.guide.maxIterations.label' | translate }}</dt><dd>{{ g.maxIterations }}</dd>
            <dt>{{ 'integrations.guide.timeoutSec.label' | translate }}</dt><dd>{{ g.timeoutSec }}</dd>
          </dl>
          <div class="gs__grid ds-hide-phone" [attr.inert]="saving() ? '' : null">
            <ds-select
              [label]="'integrations.guide.model.label' | translate"
              [help]="'fieldHelp.integrations.guideModel' | translate"
              [options]="modelOptions()"
              [ngModel]="form.model"
              (valueChange)="form.model = $event" />
            <ds-input
              type="number"
              [label]="'integrations.guide.maxTurns.label' | translate"
              [help]="'fieldHelp.integrations.guideMaxTurns' | translate"
              [ngModel]="form.maxTurns"
              (valueChange)="form.maxTurns = toInt($event)" />
            <ds-input
              type="number"
              [label]="'integrations.guide.maxIterations.label' | translate"
              [help]="'fieldHelp.integrations.guideMaxIterations' | translate"
              [ngModel]="form.maxIterations"
              (valueChange)="form.maxIterations = toInt($event)" />
            <ds-input
              type="number"
              [label]="'integrations.guide.timeoutSec.label' | translate"
              [help]="'fieldHelp.integrations.guideTimeout' | translate"
              [ngModel]="form.timeoutSec"
              (valueChange)="form.timeoutSec = toInt($event)" />
          </div>
          <div class="gs__actions ds-hide-phone">
            <ds-button variant="primary" size="sm" [disabled]="saving() || !guideDirty()" (click)="saveGuide()">
              {{ 'integrations.guide.save' | translate }}
            </ds-button>
          </div>
        </ds-card>
      }
      <p class="gs__note">{{ 'integrations.guide.note' | translate }}</p>
    </ds-section>

    <!-- Instruction editor. Plain Markdown, the way the shipped instruction file is
         written; the guard keeps an unsaved edit from being lost on Esc. -->
    <ds-modal #editor
      [open]="promptDoc() !== null"
      size="xl"
      [confirmClose]="hasPromptEdits() && !saving()"
      [ariaLabel]="'integrations.guide.prompt.title' | translate"
      (closed)="!saving() && closePrompt()">
      @if (promptDoc(); as p) {
        <div class="gs__modal gs__prompt">
          <h2 class="ds-h3 gs__modal-title">{{ 'integrations.guide.prompt.title' | translate }}</h2>
          <p class="gs__modal-body">
            {{ ('integrations.guide.prompt.source.' + p.source) | translate:{
              by: p.setBy ?? '—',
              at: (p.setAt | date:'dd.MM.yyyy HH:mm') ?? '—'
            } }}
          </p>
          <textarea
            class="gs__textarea ds-mono"
            [readonly]="saving() || versionLoading() || promptLoading()"
            spellcheck="false"
            [attr.aria-label]="'integrations.guide.prompt.title' | translate"
            [ngModel]="promptDraft()"
            (ngModelChange)="promptDraft.set($event)"></textarea>
          <div class="gs__prompt-meta ds-tabular" [class.gs__prompt-meta--bad]="promptTooLarge()">
            @if (restoringFrom(); as rid) {
              <span class="gs__prompt-restoring">{{ 'integrations.guide.prompt.restoring' | translate:{ id: rid } }}</span>
            }
            {{ 'integrations.guide.prompt.size' | translate:{ kb: promptKb(), max: maxKb(p) } }}
          </div>
          <ds-input
            [label]="'integrations.guide.prompt.note' | translate"
            [placeholder]="'integrations.guide.prompt.notePlaceholder' | translate"
            [help]="'fieldHelp.integrations.guidePromptNote' | translate"
            [disabled]="saving() || promptLoading() || versionLoading()" [ngModel]="promptNote()"
            (valueChange)="promptNote.set($event)" />

          @if (versionRead.state() === 'failed') {
            <p role="alert">{{ 'integrations.toast.loadFailed' | translate }}</p>
          }
          <div class="gs__history">
            <ds-button variant="ghost" size="sm" (click)="toggleHistory()">
              <ds-icon ds-button-leading [name]="historyOpen() ? 'expand_less' : 'history'" [size]="18" />
              {{ 'integrations.guide.prompt.history.toggle' | translate:{ n: historyRead.state() === 'ready' ? versionsTotal() : '—' } }}
            </ds-button>
            @if (historyOpen()) {
              <op-admin-read [read]="historyRead" source="integrations.guide.prompt.title" />
              @if (historyRead.state() === 'ready' && !versions().length) {
                <p class="gs__note">{{ 'integrations.guide.prompt.history.empty' | translate }}</p>
              } @else if (versions().length) {
                <ul class="gs__versions">
                  @for (v of versions(); track v.id) {
                    <li class="gs__version" [class.gs__version--current]="$first && p.source === 'custom' && v.action === 'saved'">
                      <div class="gs__version-main">
                        <span class="ds-tabular">{{ v.at | date:'dd.MM.yyyy HH:mm' }}</span>
                        <span class="gs__version-by">{{ v.by }}</span>
                        <ds-chip [variant]="v.action === 'saved' ? 'neutral' : 'status'" [token]="v.action === 'saved' ? '' : 'blocked'" size="sm">
                          {{ ('integrations.guide.prompt.history.action.' + v.action) | translate }}
                        </ds-chip>
                        @if (v.action === 'saved') {
                          <span class="ds-tabular gs__version-size">{{ 'integrations.guide.prompt.history.kb' | translate:{ kb: kb(v.bytes) } }}</span>
                        }
                        @if ($first && p.source === 'custom' && v.action === 'saved') {
                          <ds-chip variant="status" token="done" size="sm">{{ 'integrations.guide.prompt.history.current' | translate }}</ds-chip>
                        }
                      </div>
                      @if (v.note || v.restoredFrom) {
                        <div class="gs__version-note">
                          @if (v.restoredFrom) {
                            {{ 'integrations.guide.prompt.history.restoredFrom' | translate:{ id: v.restoredFrom } }}
                          }
                          {{ v.note }}
                        </div>
                      }
                      <div class="gs__version-foot">
                        <span class="ds-mono gs__ref">{{ v.id }}</span>
                        @if (v.action === 'saved') {
                          <ds-button variant="link" size="sm" [disabled]="saving() || promptLoading() || versionLoading()" (click)="openVersion(v)">
                            {{ 'integrations.guide.prompt.history.open' | translate }}
                          </ds-button>
                        }
                      </div>
                    </li>
                  }
                </ul>
                @if (historyRead.state() === 'ready' && versions().length < versionsTotal()) {
                  <ds-button variant="ghost" size="sm" (click)="moreVersions()">
                    {{ 'integrations.guide.prompt.history.more' | translate }}
                  </ds-button>
                }
              }
            }
          </div>
          <div class="gs__modal-actions gs__prompt-actions">
            @if (p.fileText && promptDraft() !== p.fileText) {
              <ds-button variant="ghost" size="sm" [disabled]="saving() || versionLoading() || promptLoading()" (click)="loadFile(p.fileText)">
                <ds-icon ds-button-leading name="restore_page" [size]="18" />
                {{ 'integrations.guide.prompt.loadFile' | translate }}
              </ds-button>
            }
            @if (p.source === 'custom') {
              <ds-button variant="danger" size="sm" [disabled]="saving() || versionLoading() || promptLoading() || !p.fileText" (click)="revertPrompt()">
                {{ 'integrations.guide.prompt.revert' | translate }}
              </ds-button>
            }
            <span class="gs__spacer"></span>
            <ds-button variant="ghost" size="sm" [disabled]="saving() || promptLoading()" (click)="editor.requestClose()">
              {{ 'common.cancel' | translate }}
            </ds-button>
            <ds-button variant="primary" size="sm"
              [disabled]="saving() || versionLoading() || promptLoading() || !promptDirty() || !promptDraft().trim() || promptTooLarge()"
              (click)="savePrompt()">
              {{ 'integrations.guide.prompt.save' | translate }}
            </ds-button>
          </div>
        </div>
      }
    </ds-modal>
  `,
  styles: [`
    @media (min-width: 768px) { .gs__phone { display: none; } }
    :host { display: block; }
    .gs__note { margin: 0.5rem 0 0; color: var(--text-muted); font-size: 0.75rem; max-width: 70ch; }
    .gs__setting { display: flex; align-items: flex-start; justify-content: space-between; gap: 1rem; flex-wrap: wrap; }
    .gs__setting-copy { flex: 1 1 20rem; }
    .gs__setting-label {
      font-family: var(--font-display);
      font-weight: 600; font-size: 0.9375rem; color: var(--text-primary);
    }
    .gs__setting-hint { margin-top: 0.25rem; color: var(--text-secondary); font-size: 0.8125rem; max-width: 60ch; }
    .gs__state { margin-bottom: 0.75rem; }
    .gs__state-cell { display: inline-flex; align-items: center; gap: 0.375rem; }
    .gs__divider { height: 1px; background: var(--border-subtle); margin: 1rem 0; }
    .gs__grid { display: grid; grid-template-columns: 1fr; gap: 0.75rem; }
    @media (min-width: 768px) { .gs__grid { grid-template-columns: 2fr 1fr 1fr 1fr; } }
    .gs__actions { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 0.5rem; margin-top: 1rem; }
    .gs__empty { text-align: center; padding: 1.5rem 1rem; color: var(--text-muted); font-size: 0.8125rem; }
    .gs__ref { color: var(--text-muted); font-size: 0.6875rem; word-break: break-all; }

    .gs__modal { padding: 1.25rem; }
    .gs__modal-title { margin: 0 0 0.5rem; }
    .gs__modal-body { margin: 0 0 1rem; color: var(--text-secondary); font-size: 0.875rem; }
    .gs__modal-actions { display: flex; justify-content: flex-end; gap: 0.5rem; flex-wrap: wrap; }
    .gs__prompt { display: flex; flex-direction: column; }
    .gs__textarea {
      width: 100%;
      min-height: 50vh;
      resize: vertical;
      padding: 0.625rem 0.75rem;
      background: var(--surface-raised);
      border: 1px solid var(--border-strong);
      border-radius: var(--radius-md);
      color: var(--text-primary);
      font-size: 0.8125rem;
      line-height: 1.5;
      tab-size: 2;
    }
    .gs__textarea:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
    .gs__prompt-meta { margin: 0.375rem 0 0.75rem; font-size: 0.75rem; color: var(--text-muted); text-align: right; }
    .gs__prompt-meta--bad { color: var(--priority-critical-fg); }
    .gs__prompt-actions { align-items: center; }
    .gs__spacer { flex: 1 1 auto; }
    .gs__prompt-restoring { margin-right: 0.75rem; color: var(--accent); }
    .gs__history { margin-top: 0.75rem; }
    .gs__versions { list-style: none; margin: 0.5rem 0 0; padding: 0; display: flex; flex-direction: column; gap: 0.375rem; max-height: 40vh; overflow-y: auto; }
    .gs__version { padding: 0.5rem 0.625rem; border: 1px solid var(--border-subtle); border-radius: var(--radius-md); background: var(--surface-sunken); font-size: 0.8125rem; }
    .gs__version--current { border-color: var(--accent); }
    .gs__version-main { display: flex; flex-wrap: wrap; align-items: center; gap: 0.375rem 0.625rem; }
    .gs__version-by { color: var(--text-secondary); overflow-wrap: anywhere; }
    .gs__version-size { color: var(--text-muted); }
    .gs__version-note { margin-top: 0.25rem; color: var(--text-secondary); overflow-wrap: anywhere; }
    .gs__version-foot { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; margin-top: 0.25rem; }
  `]
})
export class GuideSettingsComponent implements OnInit {
  private readonly store = inject(IntegrationsStore);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  /** The AI module is on with a key — without it the guide cannot answer. */
  readonly aiReady = input(false);

  /** The instruction as loaded into the editor; null = editor closed. */
  readonly promptDoc = signal<GuidePrompt | null>(null);
  readonly promptDraft = signal('');
  readonly promptLoading = signal(false);
  readonly promptNote = signal('');
  /** Id of the history version currently loaded into the editor, while the
   *  draft still equals it — saving then records a restore. */
  readonly restoringFrom = signal<string | null>(null);
  private restoringText = '';
  readonly historyOpen = signal(false);
  readonly versions = signal<PromptVersion[]>([]);
  readonly versionsTotal = signal(0);
  private readonly i18n = inject(TranslationService);
  readonly settingsRead = new AdminRead();
  readonly historyRead = new AdminRead();
  readonly versionRead = new AdminRead();
  readonly versionLoading = computed(() => this.versionRead.state() === 'loading');
  readonly hasPromptEdits = computed(() => this.promptDirty() || !!this.promptNote().trim());
  private readonly discard = new AdminDraft(this.hasPromptEdits, () => this.saving() || this.versionLoading());
  readonly promptDirty = computed(() => {
    const p = this.promptDoc();
    return !!p && this.promptDraft() !== p.text;
  });
  /** UTF-8 size — the server limit is in bytes and Cyrillic is 2 bytes. */
  private readonly promptBytes = computed(() => new TextEncoder().encode(this.promptDraft()).length);
  readonly promptKb = computed(() => Math.ceil(this.promptBytes() / 1024));
  readonly promptTooLarge = computed(() => {
    const p = this.promptDoc();
    return !!p && this.promptBytes() > p.maxBytes;
  });
  private initialized = false;
  form = { model: '', maxTurns: 0, maxIterations: 0, timeoutSec: 0 };
  readonly saving = signal(false);

  readonly guide = computed(() => this.store.settings()?.guide ?? null);
  /** The AI allow-list, with "" meaning "follow the AI module's default". */
  readonly modelOptions = computed<DsSelectOption[]>(() => {
    this.i18n.lang();
    return [
      { value: '', label: this.translate.instant('integrations.guide.model.aiDefault') },
      ...(this.guide()?.models ?? []).map((m) => ({ value: m.id, label: m.label, hint: m.id })),
    ];
  });

  ngOnInit(): void { this.refresh(); }

  refresh(): void {
    if (this.saving()) return;
    const edits = this.guideDiff();
    this.settingsRead.load(() => this.store.loadSettings(), (s) => {
      this.resetForm(s);
      Object.assign(this.form, edits);
    });
  }

  private resetForm(s: IntegrationSettings): void {
    const g = s.guide;
    if (!g) return;
    this.initialized = true;
    this.form = { model: g.model, maxTurns: g.maxTurns, maxIterations: g.maxIterations, timeoutSec: g.timeoutSec };
  }

  toInt(v: string): number {
    const n = Math.trunc(Number(v));
    return Number.isFinite(n) ? n : 0;
  }

  /** Only the fields that differ from the server are sent. */
  private guideDiff(): GuidePatch {
    const g = this.guide();
    if (!this.initialized || !g) return {};
    const p: GuidePatch = {};
    if (this.form.model.trim() !== g.model) p.model = this.form.model.trim();
    if (this.form.maxTurns !== g.maxTurns) p.maxTurns = this.form.maxTurns;
    if (this.form.maxIterations !== g.maxIterations) p.maxIterations = this.form.maxIterations;
    if (this.form.timeoutSec !== g.timeoutSec) p.timeoutSec = this.form.timeoutSec;
    return p;
  }

  guideDirty(): boolean { return Object.keys(this.guideDiff()).length > 0; }

  toggleGuide(): void {
    const next = !(this.guide()?.enabled ?? false);
    this.saving.set(true);
    this.store.patchGuide({ enabled: next }).subscribe({
      next: () => {
        this.saving.set(false);
        this.toast.success(this.translate.instant(next ? 'integrations.toast.guideOn' : 'integrations.toast.guideOff'));
      },
      error: () => { this.saving.set(false); this.failed(); }
    });
  }

  saveGuide(): void {
    const patch = this.guideDiff();
    if (!Object.keys(patch).length) return;
    this.saving.set(true);
    this.store.patchGuide(patch).subscribe({
      next: (s) => {
        this.saving.set(false);
        this.resetForm(s);
        this.toast.success(this.translate.instant('integrations.toast.guideSaved'));
      },
      error: (e) => {
        this.saving.set(false);
        const field = e?.error?.details?.field;
        this.toast.danger(this.translate.instant(
          field ? 'integrations.toast.guideInvalid' : 'integrations.toast.saveFailed',
          { field: field ? this.translate.instant('integrations.guide.' + field + '.label') : '' }
        ));
      }
    });
  }

  maxKb(p: GuidePrompt): number { return Math.floor(p.maxBytes / 1024); }

  kb(bytes: number): number { return Math.max(1, Math.ceil(bytes / 1024)); }

  openPrompt(): void {
    this.promptLoading.set(true);
    this.store.loadGuidePrompt().subscribe({
      next: (p) => {
        this.promptLoading.set(false);
        this.promptDoc.set(p);
        this.setDraft(p.text);
        this.loadVersions(true);
      },
      error: () => { this.promptLoading.set(false); this.failed(); }
    });
  }

  closePrompt(): void {
    if (this.saving() || this.promptLoading()) return;
    this.historyRead.clear();
    this.versionsTotal.set(0);
    this.promptDoc.set(null);
    this.setDraft('');
    this.historyOpen.set(false);
    this.versions.set([]);
  }

  /** Replaces the draft and forgets any pending restore. */
  setDraft(text: string): void {
    this.versionRead.clear();
    this.promptDraft.set(text);
    this.promptNote.set('');
    this.restoringFrom.set(null);
    this.restoringText = '';
  }

  toggleHistory(): void { this.historyOpen.update((v) => !v); }

  private loadVersions(reset: boolean): void {
    const offset = reset ? 0 : this.versions().length;
    if (reset) {
      this.versions.set([]);
      this.versionsTotal.set(0);
    }
    this.historyRead.load(() => this.store.loadPromptVersions(offset), (r) => {
      this.versions.set(reset ? r.versions : [...this.versions(), ...r.versions]);
      this.versionsTotal.set(r.total);
    });
  }

  moreVersions(): void { this.loadVersions(false); }

  /** Loads an older version into the editor. Nothing changes until Save;
   *  saving it unedited records a restore of that version. */
  async openVersion(v: PromptVersion): Promise<void> {
    if (!await this.discard.canLeave() || !this.promptDoc()) return;
    this.versionRead.load(() => this.store.loadPromptVersion(v.id), (full) => {
      this.setDraft(full.text ?? '');
      this.restoringFrom.set(full.id);
      this.restoringText = full.text ?? '';
      this.toast.show(this.translate.instant('integrations.toast.versionLoaded', { id: full.id }));
    });
  }

  async loadFile(text: string): Promise<void> {
    if (await this.discard.canLeave()) this.setDraft(text);
  }

  savePrompt(): void {
    const draft = this.promptDraft();
    const restored = this.restoringFrom() && draft === this.restoringText ? this.restoringFrom()! : '';
    this.saving.set(true);
    this.store.saveGuidePrompt(draft, this.promptNote().trim(), restored).subscribe({
      next: (p) => {
        this.saving.set(false);
        this.promptDoc.set(p);
        this.setDraft(p.text);
        this.refresh();
        this.loadVersions(true);
        this.toast.success(this.translate.instant('integrations.toast.promptSaved'));
      },
      error: (e) => this.promptSaveFailed(e)
    });
  }

  async revertPrompt(): Promise<void> {
    if (!await this.discard.canLeave() || !this.promptDoc()) return;
    this.saving.set(true);
    this.store.revertGuidePrompt().subscribe({
      next: (p) => {
        this.saving.set(false);
        this.promptDoc.set(p);
        this.setDraft(p.text);
        this.refresh();
        this.loadVersions(true);
        this.toast.success(this.translate.instant('integrations.toast.promptReverted'));
      },
      error: (e) => this.promptSaveFailed(e)
    });
  }

  private promptSaveFailed(e: any): void {
    this.saving.set(false);
    const code = e?.error?.code;
    if (code === 'history_failed') {
      // The instruction did change; only its history entry is missing.
      this.toast.warning(this.translate.instant('integrations.toast.historyFailed'));
      this.openPrompt();
      return;
    }
    this.toast.danger(this.translate.instant(
      code === 'prompt_too_large' ? 'integrations.toast.promptTooLarge'
        : code === 'note_too_long' ? 'integrations.toast.noteTooLong'
        : 'integrations.toast.saveFailed'
    ));
  }

  private failed(): void {
    this.toast.danger(this.translate.instant('integrations.toast.loadFailed'));
  }
}
