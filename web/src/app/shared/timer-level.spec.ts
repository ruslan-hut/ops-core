import { timerLevel, timerTabText } from './timer-level';

describe('timer level', () => {
  const start = '2026-12-01T08:00:00Z';
  const at = (h: number, m = 0) => Date.parse(start) + (h * 60 + m) * 60000;

  it('warns past 2 hours and alarms past 8', () => {
    expect(timerLevel(start, at(1, 59))).toBe('normal');
    expect(timerLevel(start, at(2))).toBe('warn');
    expect(timerLevel(start, at(7, 59))).toBe('warn');
    expect(timerLevel(start, at(8))).toBe('alarm');
    expect(timerLevel('nonsense', at(9))).toBe('normal');
  });

  it('shows the tab time as h:mm', () => {
    expect(timerTabText(start, at(0, 5))).toBe('0:05');
    expect(timerTabText(start, at(1, 45))).toBe('1:45');
    expect(timerTabText(start, at(146, 21))).toBe('146:21');
    expect(timerTabText(start, at(0) - 60000)).toBe('0:00');
  });
});
