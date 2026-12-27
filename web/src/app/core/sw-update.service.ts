import { Injectable, inject } from '@angular/core';
import { SwUpdate, VersionReadyEvent } from '@angular/service-worker';
import { filter } from 'rxjs/operators';
import { ToastService } from '../../ui/primitives/toast.service';
import { TranslationService } from './i18n/translation.service';

/**
 * Subscribes to SwUpdate.versionUpdates and surfaces a "Update available · Reload"
 * toast when a fresh build is ready.
 */
@Injectable({ providedIn: 'root' })
export class SwUpdateService {
  private readonly sw = inject(SwUpdate);
  private readonly toasts = inject(ToastService);
  private readonly i18n = inject(TranslationService);

  init(): void {
    if (!this.sw.isEnabled) return;

    this.sw.versionUpdates
      .pipe(filter((e): e is VersionReadyEvent => e.type === 'VERSION_READY'))
      .subscribe(() => {
        this.toasts.show(this.i18n.t('pwa.updateAvailable'), {
          variant: 'info',
          duration: 0,
          actionLabel: this.i18n.t('pwa.reload'),
          onAction: () => document.location.reload()
        });
      });
  }
}
