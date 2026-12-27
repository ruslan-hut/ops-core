import { DestroyRef, Directive, ElementRef, afterRenderEffect, inject, input } from '@angular/core';

/** A textarea as tall as its text, so what is typed never scrolls inside the page. */
@Directive({
  selector: 'textarea[dsAutoGrow]',
  host: { '(input)': 'fit()' }
})
export class AutoGrowDirective {
  /** The bound text — a change from outside (a move, an insert) refits too. */
  readonly dsAutoGrow = input<string>('');
  private readonly el = inject<ElementRef<HTMLTextAreaElement>>(ElementRef);

  constructor() {
    // ngModel writes the value a microtask after render: fit again a frame on.
    afterRenderEffect(() => {
      this.dsAutoGrow();
      this.fit();
      requestAnimationFrame(() => this.fit());
    });
    // A narrower page rewraps the text.
    let width = 0;
    const ro = new ResizeObserver(([e]) => {
      if (Math.abs(e.contentRect.width - width) < 1) return;
      width = e.contentRect.width;
      this.fit();
    });
    ro.observe(this.el.nativeElement);
    inject(DestroyRef).onDestroy(() => ro.disconnect());
  }

  protected fit(): void {
    const t = this.el.nativeElement;
    t.style.height = 'auto';
    t.style.height = `${t.scrollHeight + 2}px`;
  }
}
