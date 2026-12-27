import { Injectable, effect, signal } from '@angular/core';

const STORAGE_KEY = 'opscore.fieldHelp';

/**
 * Whether field help (`[dsFieldHelp]`, `<ds-help-tip />`) is shown. A display
 * preference like theme and density: per device, on by default so a
 * newcomer meets the explanations, and switched off from the shell settings
 * once someone knows the terms. Disabled-reason tooltips are not help and
 * ignore it.
 */
@Injectable({ providedIn: 'root' })
export class FieldHelpService {
  readonly enabled = signal<boolean>(this.readStored());

  constructor() {
    effect(() => {
      try { localStorage.setItem(STORAGE_KEY, this.enabled() ? 'on' : 'off'); } catch { /* private mode */ }
    });
  }

  setEnabled(on: boolean): void { this.enabled.set(on); }

  private readStored(): boolean {
    try {
      return localStorage.getItem(STORAGE_KEY) !== 'off';
    } catch { /* private mode */ }
    return true;
  }
}
