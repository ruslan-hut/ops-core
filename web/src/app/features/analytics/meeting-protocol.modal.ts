import { Component, EventEmitter, Input, Output, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ApiService } from '../../core/api.service';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { ModalComponent } from '../../../ui/primitives/modal.component';
import { ToastService } from '../../../ui/primitives/toast.service';

/**
 * Date-range picker that POSTs `/reports/meeting-protocol` and triggers a
 * browser download of the returned PDF blob. Keeps its own request state so
 * the parent component just toggles the open flag.
 */
@Component({
  selector: 'op-meeting-protocol-modal',
  standalone: true,
  imports: [
    FormsModule, TranslateModule,
    ButtonComponent, InputComponent, ModalComponent
  ],
  template: `
    <ds-modal [open]="open" size="sm"
              [ariaLabel]="'analytics.meetingProtocol.title' | translate"
              (closed)="cancel()">
      <header class="ds-modal__header">
        <h2 class="ds-h3" style="margin:0;">
          {{ 'analytics.meetingProtocol.title' | translate }}
        </h2>
      </header>
      <div class="ds-modal__body mp-body">
        <p class="ds-body-sm mp-hint">
          {{ 'analytics.meetingProtocol.hint' | translate }}
        </p>
        <div class="mp-row">
          <ds-input type="date"
                    [label]="'analytics.meetingProtocol.from' | translate"
                    [help]="'fieldHelp.meetingProtocol.from' | translate"
                    [(ngModel)]="from"
                    [invalid]="!!error()"
                    size="md" />
          <ds-input type="date"
                    [label]="'analytics.meetingProtocol.to' | translate"
                    [help]="'fieldHelp.meetingProtocol.to' | translate"
                    [(ngModel)]="to"
                    [invalid]="!!error()"
                    size="md" />
        </div>
        @if (error(); as e) {
          <p class="mp-error">{{ e }}</p>
        }
      </div>
      <footer class="ds-modal__footer">
        <ds-button variant="ghost" (click)="cancel()" [disabled]="loading()">
          {{ 'common.cancel' | translate }}
        </ds-button>
        <ds-button variant="primary" (click)="download()" [loading]="loading()">
          {{ 'analytics.meetingProtocol.download' | translate }}
        </ds-button>
      </footer>
    </ds-modal>
  `,
  styles: [`
    .mp-body { display: flex; flex-direction: column; gap: 0.875rem; }
    .mp-hint { color: var(--text-muted); margin: 0; }
    /* Two date inputs side by side don't fit a phone-width modal. */
    .mp-row {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      gap: 0.625rem;
    }
    @media (min-width: 480px) {
      .mp-row { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
    }
    .mp-error {
      color: var(--status-blocked-fg);
      font-size: 0.8125rem;
      margin: 0;
    }
  `]
})
export class MeetingProtocolModalComponent {
  private readonly api = inject(ApiService);
  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  /** Driven by the parent — set to true to show, the modal emits `closed`
   * when the user cancels or the download finishes so the parent can flip
   * it back. */
  @Input() open = false;

  /** Defaults: last 7 days, ISO date strings. */
  protected from = isoDate(addDays(today(), -7));
  protected to   = isoDate(today());

  protected readonly loading = signal(false);
  protected readonly error   = signal<string | null>(null);

  @Output() readonly closed = new EventEmitter<void>();

  protected cancel(): void {
    if (this.loading()) return;
    this.error.set(null);
    this.closed.emit();
  }

  protected download(): void {
    this.error.set(null);
    if (!this.from || !this.to) {
      this.error.set(this.translate.instant('analytics.meetingProtocol.errors.missing'));
      return;
    }
    if (this.from > this.to) {
      this.error.set(this.translate.instant('analytics.meetingProtocol.errors.range'));
      return;
    }
    this.loading.set(true);
    this.api.postBlob('/reports/meeting-protocol', { from: this.from, to: this.to })
      .subscribe({
        next: (blob) => {
          this.loading.set(false);
          triggerDownload(blob, `opscore-meeting-${this.from}_${this.to}.pdf`);
          this.toast.success(this.translate.instant('analytics.meetingProtocol.success'));
          this.closed.emit();
        },
        error: (err) => {
          this.loading.set(false);
          // The backend returns JSON errors but the client requested a blob —
          // parse the blob body for the message when present.
          parseBlobError(err?.error).then((msg) => {
            const fallback = this.translate.instant('analytics.meetingProtocol.errors.failed');
            this.error.set(msg || fallback);
          });
        }
      });
  }
}

function today(): Date {
  const d = new Date();
  d.setHours(0, 0, 0, 0);
  return d;
}

function addDays(d: Date, days: number): Date {
  const out = new Date(d);
  out.setDate(out.getDate() + days);
  return out;
}

function isoDate(d: Date): string {
  // Local-date YYYY-MM-DD — matches the server's tz-aware parser, which
  // interprets bare dates in OPSCORE_TZ.
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
}

function triggerDownload(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  // Revoke after the download has had a chance to start.
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function parseBlobError(body: unknown): Promise<string | null> {
  if (!(body instanceof Blob)) return null;
  try {
    const text = await body.text();
    const parsed = JSON.parse(text) as { error?: string };
    return parsed?.error ?? null;
  } catch {
    return null;
  }
}
