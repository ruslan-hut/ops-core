/**
 * The one decision behind the two creation paths.
 *
 * Quick-create asks for a purpose and a definition of done only when the task
 * is for someone else. Writing down your own work, you already hold both; the
 * person you hand work to does not, and the server will demand them at unpack
 * either way — so the cheapest moment to capture them is while the person who
 * knows the answers is still typing.
 *
 * Extracted from the component so the edge cases can be tested without a
 * DOM: an address that differs only in case is still you, and a list you are
 * not on at all is a delegation even though nobody was removed.
 */
export function isDelegating(me: string, responsible: readonly { email: string }[]): boolean {
  const mine = me.trim().toLowerCase();
  // No assignee yet is not a hand-off — the overlay opens with you on it, and
  // an empty list only happens mid-edit. Prompting then would flash the block
  // in and out while someone swaps one name for another.
  if (responsible.length === 0) return false;
  // No identity to compare against: treat every task as a hand-off rather
  // than silently skipping the prompt. Fails toward asking.
  if (mine === '') return true;
  return responsible.some((r) => r.email.trim().toLowerCase() !== mine);
}

/** What the phone sheet needs to stay inside the part of the screen the user
 *  can see: how far up from the layout viewport's bottom it must sit (the
 *  keyboard, or anything else covering the bottom) and how tall that visible
 *  part is.
 *
 *  A fixed box is placed from the layout viewport, which the iOS keyboard does
 *  not shrink, so `bottom: 0` put the sheet — and its Save button — under the
 *  keyboard. `vv` is the visual viewport (what is actually on screen).
 *  Pinch-zoom also shrinks the visual viewport; that is not an obstruction, so
 *  a zoomed page reports none and the sheet keeps its CSS defaults. */
export function visibleArea(
  layoutHeight: number,
  vv: { height: number; offsetTop: number; scale: number } | null,
): { bottomInset: number; height: number } | null {
  if (!vv || Math.abs(vv.scale - 1) > 0.01 || vv.height <= 0) return null;
  const bottomInset = Math.max(0, Math.round(layoutHeight - (vv.offsetTop + vv.height)));
  return { bottomInset, height: Math.round(vv.height) };
}
