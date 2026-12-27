import { ChangeDetectionStrategy, Component, DestroyRef, computed, effect, inject, input, signal } from '@angular/core';

import { externalHref, renderMarkdown } from '../file-view';

/**
 * Markdown as reading text: raw HTML in it shows as text and pictures become
 * links (renderMarkdown), and Angular's sanitiser has the last word. Use it
 * for text written by someone else — an agent's report, a file.
 * `decorate` may rewrite the rendered HTML (names for references) and must
 * escape whatever it inserts. A link leaves for a new tab when it points
 * outside, and goes nowhere otherwise: the text is not the app's to navigate.
 */
@Component({
  selector: 'ds-markdown',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<div class="ds-md" [class.ds-md--flush]="flush()" [innerHTML]="html()" (click)="onClick($event)"></div>`,
})
export class MarkdownComponent {
  readonly source = input.required<string>();
  readonly decorate = input<((html: string) => string) | null>(null);
  /** Inside a card: no padding or width of its own. */
  readonly flush = input(false);

  /** The rendered source, before decoration: parsed only when the text changes. */
  private readonly rendered = signal('');
  protected readonly html = computed(() => {
    const out = this.rendered();
    const decorate = this.decorate();
    return decorate && out ? decorate(out) : out;
  });
  private seq = 0;
  private alive = true;

  constructor() {
    inject(DestroyRef).onDestroy(() => { this.alive = false; });
    effect(() => {
      const source = this.source();
      const n = ++this.seq;
      renderMarkdown(source).then(
        (out) => { if (this.alive && n === this.seq) this.rendered.set(out); },
        () => { if (this.alive && n === this.seq) this.rendered.set(''); },
      );
    });
  }

  protected onClick(e: MouseEvent): void {
    const a = (e.target as Element | null)?.closest?.('a');
    if (!a) return;
    e.preventDefault();
    const href = externalHref(a.getAttribute('href'));
    if (href) window.open(href, '_blank', 'noopener,noreferrer');
  }
}
