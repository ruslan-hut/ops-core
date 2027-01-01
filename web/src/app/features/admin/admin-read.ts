import { ChangeDetectionStrategy, Component, DestroyRef, inject, input, signal } from '@angular/core';
import { TranslateModule } from '@ngx-translate/core';
import { Observable, Subscription } from 'rxjs';
import { ButtonComponent } from '../../../ui';

export class AdminRead {
  private request?: Subscription;
  private repeat?: () => void;
  readonly state = signal<'idle' | 'loading' | 'ready' | 'failed'>('idle');

  constructor() {
    inject(DestroyRef).onDestroy(() => this.clear());
  }

  clear(): void {
    this.request?.unsubscribe();
    this.repeat = undefined;
    this.state.set('idle');
  }

  load<T>(read: () => Observable<T>, apply: (value: T) => void): void {
    this.request?.unsubscribe();
    this.state.set('loading');
    this.request = read().subscribe({
      next: (value) => {
        apply(value);
        this.state.set('ready');
      },
      error: () => {
        this.repeat = () => this.load(read, apply);
        this.state.set('failed');
      },
    });
  }

  retry(): void {
    if (this.state() === 'failed') this.repeat?.();
  }
}

@Component({
  selector: 'op-admin-read',
  imports: [ButtonComponent, TranslateModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[hidden]': "read().state() !== 'failed' && read().state() !== 'loading'" },
  template: `
    @if (read().state() === 'failed') {
      <div role="alert" class="ds-body-sm">
        {{ 'adminRead.failed' | translate: { source: (source() | translate) } }}
        <ds-button type="button" size="sm" variant="secondary" [ariaLabel]="('common.retry' | translate) + ' ' + (source() | translate)"
                   (click)="read().retry()">{{ 'common.retry' | translate }}</ds-button>
      </div>
    } @else if (read().state() === 'loading') {
      <span role="status" class="ds-hint">{{ 'common.loading' | translate }}</span>
    }
  `,
})
export class AdminReadComponent {
  readonly read = input.required<AdminRead>();
  readonly source = input.required<string>();
}
