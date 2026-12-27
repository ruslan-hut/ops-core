import { isDelegating, visibleArea } from './quick-create.logic';

describe('isDelegating', () => {
  const me = 'taras@opscore.local';
  const other = { email: 'marina@opscore.local' };

  it('is false for a task you kept for yourself', () => {
    expect(isDelegating(me, [{ email: me }])).toBe(false);
  });

  it('is true the moment someone else is on it', () => {
    expect(isDelegating(me, [other])).toBe(true);
  });

  it('is true when you share it with someone', () => {
    // Co-assigning still hands work over — the other person needs the
    // context as much as a sole assignee would.
    expect(isDelegating(me, [{ email: me }, other])).toBe(true);
  });

  it('treats a differently-cased address as still you', () => {
    expect(isDelegating(me, [{ email: 'Taras@OpsCore.local' }])).toBe(false);
    expect(isDelegating('Taras@OpsCore.local', [{ email: me }])).toBe(false);
  });

  it('ignores surrounding whitespace on either side', () => {
    expect(isDelegating('  ' + me + ' ', [{ email: ' ' + me }])).toBe(false);
  });

  it('is false while the list is empty', () => {
    // Only happens mid-edit, between removing one name and picking the next.
    // Prompting then would flash the block in and out.
    expect(isDelegating(me, [])).toBe(false);
  });

  it('asks when there is no identity to compare against', () => {
    // Session not loaded. Fail toward asking rather than silently skipping
    // the prompt on what may well be a hand-off.
    expect(isDelegating('', [other])).toBe(true);
    expect(isDelegating('   ', [{ email: me }])).toBe(true);
  });
});

describe('visibleArea', () => {
  it('reports nothing covering the bottom when the whole viewport is visible', () => {
    expect(visibleArea(800, { height: 800, offsetTop: 0, scale: 1 })).toEqual({ bottomInset: 0, height: 800 });
  });

  it('lifts the sheet by the keyboard height', () => {
    expect(visibleArea(800, { height: 460, offsetTop: 0, scale: 1 })).toEqual({ bottomInset: 340, height: 460 });
  });

  it('accounts for iOS scrolling the visual viewport down to the focused field', () => {
    // Keyboard 340px, visual viewport scrolled 60px into the layout viewport:
    // the visible part ends 280px above the layout bottom.
    expect(visibleArea(800, { height: 460, offsetTop: 60, scale: 1 })).toEqual({ bottomInset: 280, height: 460 });
  });

  it('never reports a negative inset', () => {
    expect(visibleArea(800, { height: 820, offsetTop: 0, scale: 1 })?.bottomInset).toBe(0);
  });

  it('ignores pinch-zoom and a missing visual viewport', () => {
    expect(visibleArea(800, { height: 400, offsetTop: 100, scale: 2 })).toBeNull();
    expect(visibleArea(800, null)).toBeNull();
  });
});
