/** copyText puts text on the clipboard and says whether it got there.
 *
 *  `navigator.clipboard.writeText` first; when it is missing or refused,
 *  a hidden textarea and `document.execCommand('copy')`. Safari refuses
 *  writeText (NotAllowedError) when it decides the call isn't a user gesture
 *  or the document isn't focused, and execCommand only works while the
 *  gesture is still live — so without the Clipboard API the fallback runs
 *  synchronously inside the caller's click handler, and after a refusal it
 *  runs in the rejection handler, where Safari usually still counts the
 *  gesture. Call it straight from the click, before any await. */
export async function copyText(text: string): Promise<boolean> {
  const clipboard = typeof navigator !== 'undefined' ? navigator.clipboard : undefined;
  if (!clipboard?.writeText) return copyByCommand(text);
  try {
    await clipboard.writeText(text);
    return true;
  } catch (err) {
    warn(err);
    return copyByCommand(text);
  }
}

function copyByCommand(text: string): boolean {
  const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  const area = document.createElement('textarea');
  area.value = text;
  area.readOnly = true;
  area.setAttribute('aria-hidden', 'true');
  area.style.position = 'fixed';
  area.style.top = '0';
  area.style.left = '-9999px';
  area.style.opacity = '0';
  area.style.fontSize = '16px';
  document.body.appendChild(area);
  let ok = false;
  try {
    area.focus({ preventScroll: true });
    area.select();
    area.setSelectionRange(0, text.length);
    ok = document.execCommand('copy');
    if (!ok) console.warn('[clipboard]', 'execCommand', 'copy returned false');
  } catch (err) {
    warn(err);
  } finally {
    area.remove();
    previous?.focus({ preventScroll: true });
  }
  return ok;
}

function warn(err: unknown): void {
  const e = err as { name?: string; message?: string } | null;
  console.warn('[clipboard]', e?.name ?? 'Error', e?.message ?? String(err));
}
