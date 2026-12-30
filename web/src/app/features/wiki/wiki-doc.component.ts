import { Component, computed, inject } from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule, TranslateService } from '@ngx-translate/core';
import { map } from 'rxjs';

import { WikiStore } from '../../state/wiki.store';
import { copyText } from '../../shared/clipboard';

import { ButtonComponent } from '../../../ui/primitives/button.component';
import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { PageComponent } from '../../../ui/primitives/page.component';
import { ToastService } from '../../../ui/primitives/toast.service';
import { WikiSectionsComponent } from './wiki-sections.component';

@Component({
  selector: 'op-wiki-doc',
  standalone: true,
  imports: [TranslateModule, ButtonComponent, CardComponent, IconComponent, PageComponent, WikiSectionsComponent],
  template: `
    <ds-page [heading]="doc()?.title ?? ''" [back]="{ label: 'wiki.title' | translate, link: '/wiki' }">
      @if (doc(); as d) {
        <ds-button ngProjectAs="[ds-page-actions]" variant="ghost" size="toolbar" (click)="copyLink(d.slug)"
                   [ariaLabel]="'materials.copyLink' | translate" [title]="'materials.copyLink' | translate">
          <ds-icon ds-button-leading name="link" [size]="18" />
          <span class="ds-label-wide">{{ 'materials.copyLink' | translate }}</span>
        </ds-button>
      }
      @if (store.loading() && !store.docs().length) {
        <p class="wd__loading">{{ 'common.loading' | translate }}</p>
      }
      @if (doc(); as d) {
        <div class="wd__text">
          <header class="wd__head">
            <p class="wd__subtitle">{{ d.subtitle }}</p>
            <p class="wd__summary">{{ d.summary }}</p>
            @if (d.audience) {
              <p class="wd__audience">
                <ds-icon name="group" [size]="14" />
                <span>{{ d.audience }}</span>
              </p>
            }
          </header>
          <op-wiki-sections [sections]="d.sections" />
        </div>
      } @else if (store.error() && !store.docs().length) {
        <ds-card padding="md">
          <p class="wd__missing" role="alert">
            <ds-icon name="error" [size]="20" />
            {{ 'wiki.errors.load_failed' | translate }}
          </p>
        </ds-card>
      } @else if (!store.loading() && store.docs().length) {
        <ds-card padding="md">
          <p class="wd__missing">
            <ds-icon name="search_off" [size]="20" />
            {{ 'wiki.errors.not_found' | translate }}
          </p>
        </ds-card>
      }
    </ds-page>
  `,
  styles: [`
    /* A readable line; the page itself keeps the full width. */
    .wd__text { display: flex; flex-direction: column; gap: 1.25rem; max-width: 48rem; }
    .wd__loading { color: var(--text-muted); margin: 0; }
    .wd__missing {
      display: inline-flex;
      align-items: center;
      gap: 0.5rem;
      color: var(--text-muted);
      margin: 0;
    }

    .wd__head {
      display: flex;
      flex-direction: column;
      gap: 0.375rem;
      padding-bottom: 1rem;
      border-bottom: 1px solid var(--border-subtle);
    }
    .wd__subtitle {
      margin: 0;
      color: var(--text-secondary);
      font-size: 1rem;
    }
    .wd__summary {
      margin: 0.5rem 0 0;
      color: var(--text-secondary);
      font-size: 0.9375rem;
      line-height: 1.6;
    }
    .wd__audience {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      margin: 0.5rem 0 0;
      color: var(--text-muted);
      font-size: 0.75rem;
    }

  `]
})
export class WikiDocComponent {
  protected readonly store = inject(WikiStore);
  private readonly route = inject(ActivatedRoute);

  private readonly slug = toSignal(
    this.route.paramMap.pipe(map((p) => p.get('slug') ?? '')),
    { initialValue: '' }
  );

  protected readonly doc = computed(() => {
    const s = this.slug();
    return s ? this.store.bySlug(s) : undefined;
  });

  private readonly toast = inject(ToastService);
  private readonly translate = inject(TranslateService);

  protected copyLink(slug: string): void {
    copyText(`${location.origin}/wiki/${slug}`).then((ok) => ok
      ? this.toast.success(this.translate.instant('materials.linkCopied'))
      : this.toast.danger(this.translate.instant('common.error')));
  }
}
