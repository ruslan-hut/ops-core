import { inject } from '@angular/core';
import { TranslateService } from '@ngx-translate/core';
import { ConfirmService } from '../../../ui';

export class AdminDraft {
  private readonly dialogs = inject(ConfirmService);
  private readonly translate = inject(TranslateService);

  constructor(private readonly dirty: () => boolean, private readonly busy: () => boolean) {}

  canLeave(): boolean | Promise<boolean> {
    if (this.busy()) return false;
    return !this.dirty() || this.dialogs.ask({
      message: this.translate.instant('ds.modal.discardBody'),
      confirmLabel: this.translate.instant('ds.modal.discard'),
      cancelLabel: this.translate.instant('ds.modal.keepEditing'),
      danger: true,
    });
  }

  beforeUnload(event: BeforeUnloadEvent): void {
    if (this.busy() || this.dirty()) event.preventDefault();
  }
}
