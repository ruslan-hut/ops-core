/**
 * Gives keyboard focus back after a list row's control was disabled or
 * removed by its own action, which drops focus to <body>: to the control when
 * it is still there, else to the row (`[data-row-open]` inside
 * `[data-task-row]`, or the focusable row itself). Does nothing when focus is
 * somewhere real, or outside a list (the task panel, whose own shortcuts
 * need it free). Call once the change is on its way to the DOM.
 */
export function restoreRowFocus(host: HTMLElement, control = 'select'): void {
  const row = host.closest<HTMLElement>('[data-task-row], tr[tabindex]');
  if (!row) return;
  setTimeout(() => {
    const active = document.activeElement;
    if (active && active !== document.body) return;
    const own = host.isConnected ? host.querySelector<HTMLElement>(control + ':not(:disabled)') : null;
    (own ?? row.querySelector<HTMLElement>('[data-row-open]') ?? row)?.focus({ preventScroll: true });
  });
}
