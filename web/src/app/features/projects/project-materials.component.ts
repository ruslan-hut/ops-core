import { ButtonComponent } from '../../../ui/primitives/button.component';
import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { FormsModule } from '@angular/forms';
import { toSignal } from '@angular/core/rxjs-interop';
import { docOriginState } from '../wiki/doc-origin';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { TranslationService } from '../../core/i18n/translation.service';
import { PermissionService } from '../../core/permissions.service';
import { DocumentMeta, DocumentsStore, docIcon, isEmojiIcon } from '../../state/documents.store';
import { linkCandidates, projectMaterials } from '../../shared/materials';
import { importErrorKey } from '../wiki/doc-import.logic';

import { BadgeComponent } from '../../../ui/primitives/badge.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { InputComponent } from '../../../ui/primitives/input.component';
import { TooltipDirective } from '../../../ui/primitives/tooltip.directive';
import { ToastService } from '../../../ui/primitives/toast.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';

/**
 * A project's materials on its card: the documents it is built from, each
 * opening in the reader. Whoever edits the project writes a new one, imports
 * one (admins — the import wizard is theirs), binds a document that already
 * exists, or unbinds one; the document itself stays.
 */
@Component({
  selector: 'op-project-materials',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ButtonComponent,
    LiveDatePipe, FormsModule, RouterLink, TranslateModule,
    BadgeComponent, CardComponent, IconComponent, InputComponent, TooltipDirective,
  ],
  template: `
    <ds-card padding="none">
      <header class="pm__head">
        <span class="ds-caption">{{ 'materials.title' | translate }}</span>
        @if (!docs.loading() && !docs.error()) {
          <span class="ds-caption ds-tabular">{{ rows().length }}</span>
        }
        @if (canEdit()) {
          <span class="pm__actions">
            <button type="button" class="pm__action" [disabled]="docs.loading() || !!docs.error()" [attr.aria-expanded]="linking() && !docs.loading() && !docs.error()" (click)="toggleLinking()">
              <ds-icon name="add_link" [size]="14" />
              <span class="ds-label-wide">{{ 'materials.link' | translate }}</span>
            </button>
            @if (isAdmin()) {
              <a class="pm__action" routerLink="/wiki/import" [queryParams]="{ project: projectId() }">
                <ds-icon name="download" [size]="14" />
                <span class="ds-label-wide">{{ 'materials.import' | translate }}</span>
              </a>
            }
            <a class="pm__action pm__action--primary" routerLink="/projects/materials/new" [queryParams]="{ project: projectId() }">
              <ds-icon name="add" [size]="14" />
              {{ 'materials.new' | translate }}
            </a>
          </span>
        }
      </header>

      @if (docs.error()) {
        <div role="alert">
          {{ 'materials.loadFailed' | translate }}
          <ds-button size="sm" variant="secondary" (click)="retryDocuments()">{{ 'common.retry' | translate }}</ds-button>
        </div>
      }
      @if (linking() && !docs.loading() && !docs.error()) {
        <div class="pm__link">
          <ds-input size="sm"
            [ariaLabel]="'materials.linkSearch' | translate"
            [placeholder]="'materials.linkSearch' | translate"
            [autofocus]="true"
            [ngModel]="linkQuery()" (ngModelChange)="linkQuery.set($event)">
            <ds-icon ds-input-leading name="search" [size]="16" />
          </ds-input>
          @if (linkQuery().trim()) {
            @if (candidates().length) {
              <ul class="pm__candidates">
                @for (c of candidates(); track c.id) {
                  <li>
                    <button type="button" class="pm__candidate" [disabled]="busyId() === c.id" (click)="link(c)">
                      <ds-icon [name]="icon(c)" [size]="16" />
                      <span class="pm__candidate-title">{{ c.title }}</span>
                      <ds-icon class="pm__candidate-add" name="add" [size]="16" />
                    </button>
                  </li>
                }
              </ul>
            } @else {
              <p class="pm__hint">{{ 'materials.linkNone' | translate }}</p>
            }
          }
        </div>
      }

      @if (docs.loading() && !rows().length) {
        <p class="pm__empty">{{ 'common.loading' | translate }}</p>
      } @else if (!rows().length && !docs.error()) {
        <p class="pm__empty">{{ 'materials.projectEmpty' | translate }}</p>
      } @else if (rows().length) {
        <ul class="pm__list">
          @for (d of rows(); track d.id) {
            <li class="pm__row">
              <a class="pm__doc" [routerLink]="['/wiki/doc', d.id]" [state]="origin()">
                <ds-icon [name]="icon(d)" [size]="18" />
                <span class="pm__title">{{ d.title }}</span>
              </a>
              @if (d.category) {
                <ds-badge variant="neutral">{{ ('wiki.docs.categories.' + d.category) | translate }}</ds-badge>
              }
              <span class="pm__date ds-tabular">{{ d.updatedAt | date: 'd MMM' }}</span>
              @if (canEdit()) {
                <button type="button" class="pm__unlink"
                        [attr.aria-label]="'materials.unlink' | translate"
                        [dsTooltip]="'materials.unlink' | translate"
                        [disabled]="busyId() === d.id" (click)="unlink(d)">
                  <ds-icon name="link_off" [size]="16" />
                </button>
              }
            </li>
          }
        </ul>
      }
    </ds-card>
  `,
  styles: [`
    .pm__head {
      display: flex; align-items: center; gap: 0.625rem;
      padding: 0.625rem 0.875rem;
      background: var(--surface-sunken);
      text-transform: uppercase; letter-spacing: 0.06em;
      color: var(--text-muted);
    }
    .pm__actions { margin-left: auto; display: inline-flex; flex-wrap: wrap; justify-content: flex-end; gap: 0.375rem; }
    .pm__action {
      display: inline-flex; align-items: center; gap: 0.25rem;
      min-height: 28px;
      padding: 0 0.5rem;
      border: none;
      border-radius: var(--radius-sm);
      background: none;
      color: var(--text-secondary);
      font-family: var(--font-compact);
      font-size: 0.6875rem; font-weight: 600; letter-spacing: 0.04em; text-transform: uppercase;
      text-decoration: none;
      cursor: pointer;
    }
    .pm__action:hover { background: var(--surface-raised); color: var(--text-primary); }
    .pm__action[aria-expanded="true"] { background: var(--surface-raised); color: var(--text-primary); }
    .pm__action--primary { background: var(--accent-soft); color: var(--accent); }
    .pm__action--primary:hover { background: var(--accent); color: var(--accent-fg); }
    @media (pointer: coarse) { .pm__action { min-height: 32px; } }

    .pm__link {
      display: flex; flex-direction: column; gap: 0.5rem;
      padding: 0.75rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .pm__candidates { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
    .pm__candidate {
      display: flex; align-items: center; gap: 0.5rem; width: 100%;
      min-height: 36px;
      padding: 0.375rem 0.5rem;
      border: none; border-radius: var(--radius-sm);
      background: none; color: var(--text-primary);
      font: inherit; font-size: 0.875rem; text-align: left;
      cursor: pointer;
    }
    .pm__candidate:hover:not(:disabled) { background: var(--surface-sunken); }
    .pm__candidate:disabled { opacity: 0.5; cursor: default; }
    .pm__candidate > ds-icon { flex-shrink: 0; color: var(--text-muted); }
    .pm__candidate-title { flex: 1 1 auto; min-width: 0; overflow-wrap: anywhere; }
    .pm__candidate:hover .pm__candidate-add { color: var(--accent); }
    .pm__hint { margin: 0; color: var(--text-muted); font-size: 0.8125rem; }

    .pm__empty { padding: 1.5rem 0.875rem; text-align: center; color: var(--text-muted); margin: 0; }
    .pm__list { list-style: none; margin: 0; padding: 0; }
    .pm__row {
      display: flex; align-items: center; gap: 0.625rem;
      padding: 0.4375rem 0.5rem 0.4375rem 0.875rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .pm__row:last-child { border-bottom: none; }
    .pm__doc {
      flex: 1 1 auto; min-width: 0;
      display: inline-flex; align-items: center; gap: 0.5rem;
      min-height: 32px;
      color: var(--text-primary); text-decoration: none; font-size: 0.875rem;
    }
    .pm__doc > ds-icon { flex-shrink: 0; color: var(--text-secondary); }
    .pm__doc:hover .pm__title { color: var(--accent); }
    .pm__title { min-width: 0; overflow-wrap: anywhere; }
    .pm__date { color: var(--text-muted); font-size: 0.8125rem; white-space: nowrap; }
    .pm__unlink {
      display: inline-flex; align-items: center; justify-content: center;
      min-width: 32px; min-height: 32px;
      border: none; border-radius: var(--radius-sm);
      background: none; color: var(--text-muted); cursor: pointer;
    }
    .pm__unlink:hover:not(:disabled) { background: var(--surface-sunken); color: var(--status-blocked-fg); }
    .pm__unlink:disabled { opacity: 0.4; cursor: default; }
    @media (max-width: 479.98px) {
      .pm__row ds-badge { display: none; }
    }
  `]
})
export class ProjectMaterialsComponent {
  protected readonly docs = inject(DocumentsStore);
  private readonly perms = inject(PermissionService);
  private readonly i18n = inject(TranslationService);
  private readonly toast = inject(ToastService);
  private readonly dialogs = inject(ConfirmService);

  readonly projectId = input.required<string>();
  /** Whether the caller edits the project (projects.CanEdit) — it is who
   *  writes its materials. */
  readonly canEdit = input(false);

  private readonly query = toSignal(inject(ActivatedRoute).queryParams, { initialValue: {} });
  /** Back from the reader is this card. */
  protected readonly origin = computed(() => docOriginState({ project: this.projectId(), query: this.query() }));

  protected readonly linking = signal(false);
  protected readonly linkQuery = signal('');
  protected readonly busyId = signal<string | null>(null);

  protected retryDocuments(): void {
    this.docs.load(true).subscribe({ error: () => undefined });
  }

  constructor() {
    this.docs.load().subscribe({ error: () => undefined });
  }

  protected readonly isAdmin = computed(() => this.perms.isSystemAdmin());
  protected readonly rows = computed(() => projectMaterials(this.docs.list(), this.projectId()));
  protected readonly candidates = computed(() =>
    linkCandidates(this.docs.list(), this.projectId(), this.linkQuery()));

  protected toggleLinking(): void {
    this.linking.update((v) => !v);
    this.linkQuery.set('');
  }

  protected link(d: DocumentMeta): void {
    if (this.busyId()) return;
    this.busyId.set(d.id);
    this.docs.link(d.id, this.projectId()).subscribe({
      next: () => {
        this.busyId.set(null);
        this.linkQuery.set('');
        this.toast.success(this.i18n.t('materials.linked', { title: d.title }));
      },
      error: (e) => {
        this.busyId.set(null);
        this.toast.danger(this.i18n.t(this.errorKey(e?.error?.code)));
      },
    });
  }

  protected async unlink(d: DocumentMeta): Promise<void> {
    const ok = await this.dialogs.ask({
      message: this.i18n.t('materials.unlinkConfirm', { title: d.title }),
      confirmLabel: this.i18n.t('materials.unlink'),
    });
    if (!ok || this.busyId()) return;
    this.busyId.set(d.id);
    this.docs.unlink(d.id, this.projectId()).subscribe({
      next: () => this.busyId.set(null),
      error: (e) => {
        this.busyId.set(null);
        this.toast.danger(this.i18n.t(this.errorKey(e?.error?.code)));
      },
    });
  }

  /** A bind the server refuses is most often a document the caller has no
   *  claim on: say that rather than a generic failure. */
  private errorKey(code: unknown): string {
    if (code === 'forbidden') return 'materials.errors.forbidden';
    return importErrorKey(code);
  }

  /** The UI renders no emoji: a Notion page's emoji icon gives way to the
   *  provider's. */
  protected icon(d: DocumentMeta): string {
    return isEmojiIcon(d.icon) ? docIcon({ ...d, icon: undefined }) : docIcon(d);
  }
}
