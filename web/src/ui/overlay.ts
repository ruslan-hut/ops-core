/**
 * Esc ownership between stacked overlays.
 *
 * Drawers and dialogs all listen for Esc on `document`, so without a rule a
 * single keypress closed the confirm dialog *and* the task drawer under it.
 * The rule: only the overlay on top reacts. Answered from the DOM rather than
 * from a registry so it holds no matter which listener runs first — a dialog
 * that has just handled Esc is still mounted until change detection runs.
 *
 * The same question gates the global shortcuts (C, Ctrl/Cmd+K, ?): a key
 * pressed while a dialog is up belongs to that dialog, not to a screen
 * underneath it.
 */

const MODAL_SCRIM = '.ds-modal__scrim';
/** Every dialog-class layer that sits above a drawer (see --z-* in tokens.css). */
const DIALOG_LAYERS = `${MODAL_SCRIM}, .cmdk, .qc`;

/** True while any dialog-class overlay is open. A drawer checks this before
 *  treating Esc as "close me" — the dialog above it owns that key — and the
 *  global shortcuts check it before acting at all. */
export function dialogOpen(): boolean {
  return typeof document !== 'undefined' && document.querySelector(DIALOG_LAYERS) !== null;
}

/** The dialog-class layer that is visually on top: highest computed
 *  z-index, ties going to the later one in the document (a dialog raised
 *  from another dialog is mounted after it). Null when none is open. */
export function topLayer(): Element | null {
  if (typeof document === 'undefined') return null;
  let top: Element | null = null;
  let topZ = -Infinity;
  document.querySelectorAll(DIALOG_LAYERS).forEach((el) => {
    const z = parseInt(getComputedStyle(el).zIndex, 10);
    const zi = Number.isNaN(z) ? 0 : z;
    if (zi >= topZ) { top = el; topZ = zi; }
  });
  return top;
}

/** True when `layer` is the top-most dialog-class layer — the one that owns
 *  Esc. A layer that is not mounted at all is never on top. */
export function isTopLayer(layer: Element): boolean {
  const top = topLayer();
  return top === null || top === layer;
}

/** True when `scrim` is the top-most layer. Kept under its original name
 *  for ds-modal; modal scrims share one z-index, so between two of them the
 *  later-mounted one wins, exactly as before. */
export function isTopModal(scrim: Element): boolean {
  return isTopLayer(scrim);
}
