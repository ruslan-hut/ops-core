import { ChangeDetectorRef, OnDestroy, Pipe, PipeTransform, inject } from '@angular/core';
import { TranslateService, LangChangeEvent } from '@ngx-translate/core';
import { Subscription } from 'rxjs';

/**
 * Tiny alias over `translate` so templates read `{{ 'nav.work' | t }}`
 * instead of `{{ 'nav.work' | translate }}`. Re-evaluates when the active
 * language changes.
 */
@Pipe({ name: 't', standalone: true, pure: false })
export class TPipe implements PipeTransform, OnDestroy {
  private readonly translate = inject(TranslateService);
  private readonly cdr = inject(ChangeDetectorRef);
  private lastKey?: string;
  private lastParams?: Record<string, unknown>;
  private lastValue: string = '';
  private langSub?: Subscription;

  constructor() {
    this.langSub = this.translate.onLangChange.subscribe((_: LangChangeEvent) => {
      if (this.lastKey != null) {
        this.lastValue = this.translate.instant(this.lastKey, this.lastParams);
        this.cdr.markForCheck();
      }
    });
  }

  transform(key: string, params?: Record<string, unknown>): string {
    if (!key) return '';
    if (key !== this.lastKey || params !== this.lastParams) {
      this.lastKey = key;
      this.lastParams = params;
      this.lastValue = this.translate.instant(key, params);
    }
    return this.lastValue;
  }

  ngOnDestroy(): void {
    this.langSub?.unsubscribe();
  }
}
