import { DestroyRef, Injectable, computed, inject, signal } from '@angular/core';

/**
 * What the open `<ds-page>` tells the shell around it: where its header has
 * room for the running timer, and how much of the right edge a docked record
 * takes, so the floating button stays clear of it.
 */
@Injectable({ providedIn: 'root' })
export class PageFrameService {
  private readonly slot = signal<HTMLElement | null>(null);
  private readonly _desktop = signal(false);
  /** From 768px: tables instead of card lists, the pinned header. */
  readonly desktop = this._desktop.asReadonly();
  private readonly _dock = signal(0);

  /** The header's timer slot; null on a phone and on a screen without a
   *  `<ds-page>`. */
  readonly headerSlot = computed(() => (this.desktop() ? this.slot() : null));
  /** Width of the docked record, px; 0 when nothing is docked. */
  readonly dock = this._dock.asReadonly();
  private readonly _head = signal(0);
  /** Height of the pinned header row, px; 0 on a phone, where it scrolls. */
  readonly head = computed(() => (this.desktop() ? this._head() : 0));

  constructor() {
    if (typeof matchMedia !== 'function') return;
    const mq = matchMedia('(min-width: 768px)');
    this._desktop.set(mq.matches);
    const on = (e: MediaQueryListEvent) => this._desktop.set(e.matches);
    mq.addEventListener('change', on);
    inject(DestroyRef).onDestroy(() => mq.removeEventListener('change', on));
  }

  setSlot(el: HTMLElement): void { this.slot.set(el); }
  setDock(px: number): void { this._dock.set(px); }
  setHead(px: number): void { this._head.set(px); }

  /** A page leaving: the next one may have announced itself already. */
  release(el: HTMLElement): void {
    if (this.slot() !== el) return;
    this.slot.set(null);
    this._dock.set(0);
    this._head.set(0);
  }
}
