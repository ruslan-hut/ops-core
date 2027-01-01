import { DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { TranslateService } from '@ngx-translate/core';
import { Observable } from 'rxjs';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { Person } from '../../shared/models';
import { TemplateTaskFields } from '../../state/templates.store';

/** Passed only in NavigationExtras.info, never in the URL or history state. */
export interface CreationDraft extends TemplateTaskFields {
  templateId: string;
  linkedProjectId: string;
  wikiLinks: string[];
  why: string;
  successCriteria: string;
  responsible: Person[];
  participants: Person[];
  reviewer: Person[];
  deadline: string;
  startDate: string;
}

export class CreationReads {
  private readonly destroyRef = inject(DestroyRef);
  private readonly pending = new Set<string>();
  private readonly retries = new Map<string, () => void>();
  readonly failed = signal<string[]>([]);

  load(key: string, read: () => Observable<unknown>, ready?: () => void): void {
    if (this.pending.has(key)) return;
    this.pending.add(key);
    this.retries.delete(key);
    this.failed.set([...this.retries.keys()]);
    read().pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: () => ready?.(),
      complete: () => this.pending.delete(key),
      error: () => {
        this.pending.delete(key);
        this.retries.set(key, () => this.load(key, read, ready));
        this.failed.set([...this.retries.keys()]);
      },
    });
  }

  retry(): void {
    for (const retry of [...this.retries.values()]) retry();
  }
}

export function confirmDiscard() {
  const confirm = inject(ConfirmService);
  const translate = inject(TranslateService);
  return (files = false) => confirm.ask({
    title: translate.instant(files ? 'createTask.filesPending' : 'ds.pane.discardTitle'),
    message: translate.instant(files ? 'createTask.leaveFiles' : 'ds.pane.discardBody'),
    confirmLabel: translate.instant('ds.pane.leave'),
    cancelLabel: translate.instant('ds.pane.stay'),
    danger: true,
  });
}
