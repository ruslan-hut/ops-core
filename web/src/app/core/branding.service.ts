import { Injectable, inject, signal } from '@angular/core';

import { ApiService } from './api.service';

/**
 * The company name shown under the OpsCore name, from the server config
 * (`company_name`). Public, because the sign-in page shows it. `null` until
 * the answer arrives, so the neutral tagline doesn't flash first; '' when
 * none is configured.
 */
@Injectable({ providedIn: 'root' })
export class BrandingService {
  private readonly name = signal<string | null>(null);
  readonly companyName = this.name.asReadonly();

  constructor() {
    inject(ApiService).get<{ companyName: string }>('/branding').subscribe({
      next: (b) => this.name.set(b?.companyName ?? ''),
      error: () => this.name.set(''),
    });
  }
}
