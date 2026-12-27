import { formatElapsed, formatMinutes } from './duration';

describe('formatMinutes', () => {
  it('renders minutes under an hour', () => {
    expect(formatMinutes(45)).toBe('45m');
    expect(formatMinutes(1)).toBe('1m');
  });

  it('drops the minute part on a whole hour', () => {
    expect(formatMinutes(60)).toBe('1h');
    expect(formatMinutes(180)).toBe('3h');
  });

  it('renders hours and minutes together', () => {
    expect(formatMinutes(135)).toBe('2h 15m');
  });

  it('treats a missing total as zero', () => {
    expect(formatMinutes(undefined)).toBe('0m');
    expect(formatMinutes(0)).toBe('0m');
  });
});

describe('formatElapsed', () => {
  const start = '2026-03-01T09:00:00.000Z';
  const at = (secs: number) => Date.parse(start) + secs * 1000;

  it('shows mm:ss under an hour', () => {
    expect(formatElapsed(start, at(0))).toBe('00:00');
    expect(formatElapsed(start, at(65))).toBe('01:05');
  });

  it('shows h:mm:ss past an hour', () => {
    expect(formatElapsed(start, at(3661))).toBe('1:01:01');
  });

  it('clamps a clock that runs backwards', () => {
    // The server stamps startedAt; a browser clock behind it must not
    // render a negative stopwatch.
    expect(formatElapsed(start, at(-30))).toBe('00:00');
  });

  it('survives an unparseable timestamp', () => {
    expect(formatElapsed('not-a-date', Date.now())).toBe('00:00');
  });
});
