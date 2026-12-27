import { Component } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ChipComponent } from './chip.component';

/**
 * ChipComponent resolves variant + token into the --chip-* CSS custom
 * properties that paint status / priority chips. This is the single
 * choke-point through which every status colour in the app flows, so a
 * regression here silently de-colours kanban / Gantt / dashboard chips.
 * We assert against the rendered inline style rather than the protected
 * getter so the test exercises the real template binding.
 */
@Component({
  standalone: true,
  imports: [ChipComponent],
  template: `<ds-chip [variant]="variant" [token]="token">x</ds-chip>`,
})
class HostComponent {
  variant: 'neutral' | 'status' | 'priority' | 'accent' = 'status';
  token?: string;
}

describe('ChipComponent token resolution', () => {
  let fixture: ComponentFixture<HostComponent>;
  let host: HostComponent;

  const styleOf = (): string => {
    const span = fixture.nativeElement.querySelector('span.ds-chip') as HTMLElement;
    return span.getAttribute('style') ?? '';
  };

  beforeEach(() => {
    TestBed.configureTestingModule({ imports: [HostComponent] });
    fixture = TestBed.createComponent(HostComponent);
    host = fixture.componentInstance;
  });

  it('maps a status token to the matching --status-*-bg/fg/border vars', () => {
    host.variant = 'status';
    host.token = 'awaiting_start';
    fixture.detectChanges();
    const style = styleOf();
    // Underscores normalise to hyphens for the CSS-var lookup.
    expect(style).toContain('--chip-bg: var(--status-awaiting-start-bg)');
    expect(style).toContain('--chip-fg: var(--status-awaiting-start-fg)');
    expect(style).toContain('--chip-border: var(--status-awaiting-start-border)');
  });

  it('maps a priority token to --priority-* vars with transparent border', () => {
    host.variant = 'priority';
    host.token = 'critical';
    fixture.detectChanges();
    const style = styleOf();
    expect(style).toContain('--chip-bg: var(--priority-critical-bg)');
    expect(style).toContain('--chip-fg: var(--priority-critical-fg)');
    expect(style).toContain('--chip-border: transparent');
  });

  it('emits no token vars when token is absent (falls back to neutral defaults)', () => {
    host.variant = 'neutral';
    host.token = undefined;
    fixture.detectChanges();
    expect(styleOf()).not.toContain('--chip-bg');
  });
});
