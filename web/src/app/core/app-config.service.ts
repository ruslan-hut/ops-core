import { Injectable, inject, signal } from '@angular/core';

import { ApiService } from './api.service';

interface AppConfig {
  /** Origin of the short-link domain (s.example.com); '' when not configured. */
  shortUrl: string;
  /** The brand's Instagram pages, without the @ (Marketing section). */
  brandPages?: BrandPages;
}

export interface BrandPages {
  main: string;
  world: string;
}

/**
 * Server-side app config the web app needs — the short-link
 * domain and the brand's pages. Fetched once, when the first screen that
 * needs either injects this service; until it arrives (or when the server has none
 * configured) short links fall back to this origin, which works just as
 * well, only longer.
 */
@Injectable({ providedIn: 'root' })
export class AppConfigService {
  private readonly api = inject(ApiService);

  private readonly shortUrl = signal('');

  private readonly pages = signal<BrandPages>({ main: 'brand', world: 'brand.world' });
  readonly brandPages = this.pages.asReadonly();

  constructor() {
    this.api.get<AppConfig>('/app-config').subscribe({
      next: (c) => {
        this.shortUrl.set((c?.shortUrl ?? '').replace(/\/+$/, ''));
        if (c?.brandPages) this.pages.set(c.brandPages);
      },
      error: () => { /* keep this origin */ },
    });
  }

  /** Absolute link for a path like `/p/pick`, on the short domain when there is one. */
  link(path: string): string {
    return `${this.shortUrl() || location.origin}${path}`;
  }
}
