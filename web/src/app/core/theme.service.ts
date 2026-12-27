import { Injectable, computed, effect, signal } from '@angular/core';

export type ThemeMode = 'system' | 'light' | 'dark';
export type DensityMode = 'comfortable' | 'compact';
type EffectiveTheme = 'light' | 'dark';

const STORAGE_KEY = 'opscore.theme';
const DENSITY_KEY = 'opscore.density';

@Injectable({ providedIn: 'root' })
export class ThemeService {
  private readonly media = typeof window !== 'undefined' && window.matchMedia
    ? window.matchMedia('(prefers-color-scheme: dark)')
    : null;

  private readonly systemPrefers = signal<EffectiveTheme>(
    this.media?.matches ? 'dark' : 'light'
  );

  readonly mode = signal<ThemeMode>(this.readStored());

  /** Row-rhythm density. Same ownership rule as the theme: this service
   *  writes <html data-density>; components only consume the tokens. */
  readonly density = signal<DensityMode>(this.readStoredDensity());

  readonly effective = computed<EffectiveTheme>(() => {
    const m = this.mode();
    return m === 'system' ? this.systemPrefers() : m;
  });

  constructor() {
    this.media?.addEventListener('change', (e) => {
      this.systemPrefers.set(e.matches ? 'dark' : 'light');
    });

    effect(() => {
      const eff = this.effective();
      const root = document.documentElement;
      root.setAttribute('data-theme', eff);

      // Keep <meta name="theme-color"> in sync so PWA chrome / status bar
      // tints with the active theme.
      const colour = getComputedStyle(root).getPropertyValue('--surface-canvas').trim();
      const meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]');
      if (meta && colour) meta.setAttribute('content', colour);
    });

    effect(() => {
      try { localStorage.setItem(STORAGE_KEY, this.mode()); } catch { /* private mode */ }
    });

    effect(() => {
      document.documentElement.setAttribute('data-density', this.density());
      try { localStorage.setItem(DENSITY_KEY, this.density()); } catch { /* private mode */ }
    });
  }

  setMode(m: ThemeMode): void { this.mode.set(m); }
  setDensity(d: DensityMode): void { this.density.set(d); }

  private readStoredDensity(): DensityMode {
    try {
      const raw = localStorage.getItem(DENSITY_KEY);
      if (raw === 'compact' || raw === 'comfortable') return raw;
    } catch { /* private mode */ }
    return 'comfortable';
  }

  private readStored(): ThemeMode {
    try {
      const raw = localStorage.getItem(STORAGE_KEY);
      if (raw === 'light' || raw === 'dark' || raw === 'system') return raw;
    } catch { /* private mode */ }
    return 'system';
  }
}
