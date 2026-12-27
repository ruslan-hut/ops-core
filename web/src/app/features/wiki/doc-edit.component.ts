import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { Location } from '@angular/common';
import { ActivatedRoute, Router } from '@angular/router';
import { TranslateModule, TranslateService } from '@ngx-translate/core';

import { ApiService } from '../../core/api.service';
import { DocumentsStore, PortalDocument } from '../../state/documents.store';
import { DocDraft, buildCommitPayload, draftFromDocument, importErrorKey, importWarningKey } from './doc-import.logic';

import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { DocEditorComponent } from './doc-editor.component';

/**
 * Editing one document (/wiki/doc/:id/edit), on a page of its own: reading is
 * /wiki/doc/:id. Saving or leaving goes back to where the editor was opened
 * from — the document, the catalog — and only falls back to the document when
 * the editor was the first page of the visit.
 */
@Component({
  selector: 'op-doc-edit',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [TranslateModule, CardComponent, IconComponent, ButtonComponent, DocEditorComponent],
  template: `
    <div class="dep">
      <button type="button" class="dep__back" (click)="cancel()">
        <ds-icon name="arrow_back" [size]="16" />
        <span>{{ 'common.back' | translate }}</span>
      </button>

      <header class="dep__head">
        <h1 class="ds-h1">{{ 'wiki.editor.editTitle' | translate }}</h1>
      </header>

      @if (draft(); as d) {
        <op-doc-editor
          [draft]="d"
          [docId]="id"
          (draftChange)="draft.set($event)"
          [busy]="busy()"
          [cancelLabel]="'common.cancel' | translate"
          (save)="save()"
          (cancel)="cancel()" />
      } @else if (failed()) {
        <ds-card padding="md">
          <p class="dep__missing" role="alert">
            <ds-icon name="error" [size]="20" />
            {{ 'wiki.errors.load_failed' | translate }}
            <ds-button variant="secondary" size="sm" (click)="load()">{{ 'common.retry' | translate }}</ds-button>
          </p>
        </ds-card>
      } @else {
        <p class="dep__muted">{{ 'common.loading' | translate }}</p>
      }
    </div>
  `,
  styles: [`
    /* The size container the editor's commit bar measures the FAB gutter
       against — the full-width host, not the capped page. */
    :host { display: block; container-type: inline-size; }
    .dep {
      max-width: 1100px;
      margin: 0 auto;
      padding: 1.75rem 1.25rem 4rem;
      display: flex;
      flex-direction: column;
      gap: 1rem;
    }
    @media (max-width: 767.98px) {
      .dep { padding: 1rem 1rem 3rem; }
    }
    .dep__back {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      align-self: flex-start;
      min-height: 32px;
      padding: 0;
      border: none;
      background: none;
      color: var(--text-secondary);
      font: inherit;
      font-size: 0.8125rem;
      font-weight: 500;
      cursor: pointer;
    }
    .dep__back:hover { color: var(--accent); }
    .dep__head h1 { margin: 0; }
    .dep__muted { margin: 0; color: var(--text-muted); }
    .dep__missing { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin: 0; }
  `]
})
export class DocEditComponent {
  private readonly api = inject(ApiService);
  private readonly store = inject(DocumentsStore);
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly location = inject(Location);
  private readonly toast = inject(ToastService);
  private readonly dialogs = inject(ConfirmService);
  private readonly translate = inject(TranslateService);

  protected readonly id = this.route.snapshot.paramMap.get('id') ?? '';
  protected readonly draft = signal<DocDraft | null>(null);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  /** The draft as loaded — leaving with anything else asks first. */
  private readonly loaded = signal('');
  private readonly dirty = computed(() => {
    const d = this.draft();
    return !!d && JSON.stringify(d) !== this.loaded();
  });

  constructor() {
    this.load();
  }

  protected load(): void {
    this.failed.set(false);
    this.store.loadDoc(this.id).subscribe({
      next: (doc) => {
        const d = draftFromDocument(doc);
        this.loaded.set(JSON.stringify(d));
        this.draft.set(d);
      },
      error: () => this.failed.set(true)
    });
  }

  protected save(): void {
    const d = this.draft();
    if (!d || !d.title.trim() || this.busy()) return;
    this.busy.set(true);
    this.api.patch<{ document: PortalDocument; warnings: string[] }>(`/documents/${this.id}`, buildCommitPayload(d))
      .subscribe({
        next: (res) => {
          this.busy.set(false);
          this.store.applyUpdated(res.document);
          this.toast.success(this.translate.instant('wiki.import.committed'));
          for (const w of res.warnings ?? []) {
            const key = importWarningKey(w);
            this.toast.warning(key ? this.translate.instant(key) : w);
          }
          this.loaded.set(JSON.stringify(d));
          this.leave();
        },
        error: (e) => {
          this.busy.set(false);
          this.toast.danger(this.translate.instant(importErrorKey(e?.error?.code)));
        }
      });
  }

  protected async cancel(): Promise<void> {
    if (this.dirty()) {
      const ok = await this.dialogs.ask({
        message: this.translate.instant('wiki.editor.discardConfirm'),
        confirmLabel: this.translate.instant('wiki.editor.discard'),
        danger: true,
      });
      if (!ok) return;
    }
    this.leave();
  }

  private leave(): void {
    if (this.router.lastSuccessfulNavigation?.previousNavigation) {
      this.location.back();
      return;
    }
    this.router.navigate(['/wiki/doc', this.id], { replaceUrl: true });
  }
}
