import { CdkTrapFocus } from '@angular/cdk/a11y';
import {
  ChangeDetectionStrategy, Component, DestroyRef, ElementRef, computed, effect, inject, input, output, signal, viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { BadgeComponent, ButtonComponent, IconComponent } from '../../../ui';
import { dialogOpen } from '../../../ui/overlay';
import { ownFailure } from '../../core/api-error.interceptor';
import { LiveDatePipe } from '../../core/i18n/date.pipe';
import { DocumentsStore } from '../../state/documents.store';
import { DocContent } from '../wiki/doc-content.component';
import { docOriginState } from '../wiki/doc-origin';

/** A material read beside or over the list it was opened from. Its versions,
 *  access and editing are on its page. */
@Component({
  selector: 'op-material-panel',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [CdkTrapFocus, RouterLink, TranslateModule, LiveDatePipe, BadgeComponent, ButtonComponent, IconComponent, DocContent],
  host: {
    '(document:keydown.escape)': 'onEscape($event)',
    '[class.docked]': 'docked()',
  },
  styleUrl: './project-panel.css',
  template: `
    @if (!docked()) { <div class="scrim" role="presentation" (click)="closed.emit()"></div> }
    <aside #dialog tabindex="-1" [cdkTrapFocus]="!docked()" aria-labelledby="material-panel-title"
           [attr.role]="docked() ? null : 'dialog'" [attr.aria-modal]="docked() ? null : 'true'">
      <header>
        <div class="chips">
          @if (shown()?.category; as c) {
            <ds-badge variant="neutral">{{ ('wiki.docs.categories.' + c) | translate }}</ds-badge>
          }
          @if (shown()?.updatedAt; as at) { <time class="ds-tabular">{{ at | date: 'd MMM y' }}</time> }
        </div>
        <a class="page" [routerLink]="['/wiki/doc', docId()]" [state]="state()">
          <ds-icon name="open_in_full" [size]="18" />{{ 'materials.open' | translate }}
        </a>
        <ds-button size="icon" variant="ghost" [ariaLabel]="'common.close' | translate" (click)="closed.emit()">
          <ds-icon name="close" [size]="20" />
        </ds-button>
        <h2 id="material-panel-title" class="ds-h2">{{ shown()?.title || ('materials.colTitle' | translate) }}</h2>
      </header>
      <div class="body" tabindex="0" role="group" aria-labelledby="material-panel-title">
        @if (doc(); as d) {
          @if (d.summary) { <p>{{ d.summary }}</p> }
          <op-doc-content [doc]="d" />
        } @else if (failed()) {
          <p role="alert">{{ ('wiki.errors.' + failed()) | translate }}
            @if (failed() === 'load_failed') {
              <ds-button size="sm" variant="secondary" (click)="retry.set(retry() + 1)">{{ 'common.retry' | translate }}</ds-button>
            }
          </p>
        } @else {
          <p class="ds-hint" role="status">{{ 'common.loading' | translate }}</p>
        }
      </div>
    </aside>
  `,
})
export class MaterialPanel {
  readonly docId = input.required<string>();
  /** Beside the screen instead of over it. */
  readonly docked = input(false);
  readonly closed = output<void>();

  private readonly store = inject(DocumentsStore);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly dialog = viewChild.required<ElementRef<HTMLElement>>('dialog');
  private readonly query = toSignal(inject(ActivatedRoute).queryParams, { initialValue: {} });

  protected readonly doc = computed(() => this.store.doc(this.docId()));
  protected readonly shown = computed(() => this.doc() ?? this.store.byId().get(this.docId()));
  protected readonly failed = signal<'' | 'not_found' | 'load_failed'>('');
  protected readonly retry = signal(0);
  /** Back from the page is this list with the material still open. */
  protected readonly state = computed(() => docOriginState({ query: this.query() }));

  constructor() {
    const opener = document.activeElement as HTMLElement | null;
    inject(DestroyRef).onDestroy(() => {
      // Docked, the page around it looks after the focus (ds-page).
      if (!this.docked() && opener?.isConnected && opener !== document.body) opener.focus({ preventScroll: true });
    });
    effect((onCleanup) => {
      const id = this.docId();
      this.retry();
      // A change made elsewhere drops the cached text: it is read again.
      if (this.doc()) return;
      this.failed.set('');
      const request = this.store.loadDoc(id, ownFailure()).subscribe({
        error: (e) => this.failed.set(e?.status === 404 ? 'not_found' : 'load_failed'),
      });
      onCleanup(() => request.unsubscribe());
    });
    effect(() => {
      if (this.docked()) return;
      const dialog = this.dialog().nativeElement;
      setTimeout(() => { if (!dialog.contains(document.activeElement)) dialog.focus({ preventScroll: true }); });
    });
  }

  protected onEscape(e: Event): void {
    if (dialogOpen()) return;
    const at = e.target instanceof HTMLElement ? e.target : null;
    // Beside the screen, Esc in one of the screen's fields belongs to the field.
    if (this.docked() && at?.matches('input, textarea, select') && !this.host.contains(at)) return;
    this.closed.emit();
  }
}
