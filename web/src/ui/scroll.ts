/**
 * Scrolling that respects the reader's motion setting. CSS can't reach the
 * `behavior` of a scroll asked for from script, so the query lives here and
 * every scrollIntoView / scrollTo in the app goes through it.
 */
function reduced(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
}

export function scrollBehavior(): ScrollBehavior {
  return reduced() ? 'auto' : 'smooth';
}

/** Bring an element into view — smoothly, unless motion is turned down. */
export function scrollIntoView(el: Element | null | undefined, block: ScrollLogicalPosition = 'nearest'): void {
  el?.scrollIntoView({ behavior: scrollBehavior(), block });
}
