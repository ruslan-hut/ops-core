/** What iOS may scroll the document for: a field that brings up the keyboard. */
const KEYBOARD_FIELD =
  'input:not([type=file]):not([type=checkbox]):not([type=radio]):not([type=button]):not([type=submit]):not([type=reset]),' +
  'textarea, select, [contenteditable="true"]';

/** Whether the focused element is one the keyboard is up for. */
export function keyboardField(el: Element | null): boolean {
  return !!el && el.matches(KEYBOARD_FIELD);
}

/**
 * Holds the document at its origin under the shell. The shell scrolls in its
 * own <main>; the document has `overflow: hidden` (styles.css) and no range,
 * yet iOS still scrolls it from code — focusing the hidden file input, a
 * dialog's button, a field. The whole screen then rides up under the fixed
 * top bar (the page header disappears), sticky bars sit too high, and taps on
 * fixed layers land off what is drawn: a confirm's button hit the scrim and
 * cancelled. While a field has the keyboard up the shift is left alone — it is
 * what keeps the field in view — and undone once the field lets go.
 * Returns the cleanup.
 */
export function pinDocumentScroll(win: Window = window): () => void {
  const reset = () => {
    if (win.scrollX !== 0 || win.scrollY !== 0) win.scrollTo(0, 0);
  };
  const onScroll = () => {
    if (!keyboardField(win.document.activeElement)) reset();
  };
  // focusout fires before focus lands on the next element: decide after it.
  const onFocusOut = () => setTimeout(onScroll, 0);
  win.addEventListener('scroll', onScroll, { passive: true });
  win.document.addEventListener('focusout', onFocusOut);
  return () => {
    win.removeEventListener('scroll', onScroll);
    win.document.removeEventListener('focusout', onFocusOut);
  };
}
