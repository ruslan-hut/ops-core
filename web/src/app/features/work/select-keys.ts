/**
 * A closed native select on Windows and Linux takes the next value on an arrow
 * or a letter and fires `change`, which in a list row would save it. Opens the
 * list instead, as macOS does, so a value is only ever picked from it. Left to
 * the browser where it can't say whether the list is open.
 */
export function openListOnKey(e: KeyboardEvent): void {
  const select = e.target;
  if (!(select instanceof HTMLSelectElement) || e.ctrlKey || e.metaKey || e.altKey) return;
  const changes = ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', 'Home', 'End', 'PageUp', 'PageDown'].includes(e.key)
    || (e.key.length === 1 && e.key !== ' ');
  if (!changes || typeof select.showPicker !== 'function' || !CSS.supports('selector(:open)') || select.matches(':open')) return;
  e.preventDefault();
  try { select.showPicker(); } catch { /* the press changes nothing, which is the point */ }
}
