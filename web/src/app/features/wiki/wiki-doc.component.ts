import { Component, computed, inject } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { toSignal } from '@angular/core/rxjs-interop';
import { TranslateModule } from '@ngx-translate/core';
import { map } from 'rxjs';

import { WikiStore } from '../../state/wiki.store';

import { CardComponent } from '../../../ui/primitives/card.component';
import { IconComponent } from '../../../ui/primitives/icon.component';
import { WikiSectionsComponent } from './wiki-sections.component';
import { WikiTitleComponent } from './wiki-title.component';

@Component({
  selector: 'op-wiki-doc',
  standalone: true,
  imports: [RouterLink, TranslateModule, CardComponent, IconComponent, WikiSectionsComponent, WikiTitleComponent],
  template: `
    <div class="wd">
      <a class="wd__back" routerLink="/wiki">
        <ds-icon name="arrow_back" [size]="16" />
        <span>{{ 'wiki.backToIndex' | translate }}</span>
      </a>

      @if (store.loading() && !store.docs().length) {
        <p class="wd__loading">{{ 'common.loading' | translate }}</p>
      }
      @if (doc(); as d) {
        <header class="wd__head">
          <div class="ds-caption">{{ d.eyebrow }}</div>
          <op-wiki-title [title]="d.title" [path]="'/wiki/' + d.slug" />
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
    </div>
  `,
  styles: [`
    .wd {
      max-width: 760px;
      margin: 0 auto;
      padding: 1.75rem 1.25rem 4rem;
      display: flex;
      flex-direction: column;
      gap: 1.25rem;
    }
    .wd__back {
      display: inline-flex;
      align-items: center;
      gap: 0.375rem;
      align-self: flex-start;
      padding: 0.25rem 0.5rem 0.25rem 0;
      color: var(--text-secondary);
      text-decoration: none;
      font-size: 0.8125rem;
      font-weight: 500;
      transition: color var(--motion-fast) var(--motion-ease);
    }
    .wd__back:hover { color: var(--accent); }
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
}
