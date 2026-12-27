import { WorkstationStatus } from '../../state/workstations.store';
import { bytesParts, flagText, runSeconds, shortDay, sortStatuses } from './workstation-view';

function pc(computer: string, active: boolean, flagged: boolean): WorkstationStatus {
  return {
    computer, active, expectedMode: 'Clean', firstSeenAt: '', lastByTrigger: {}, runs30d: 0, errors30d: 0,
    flags: flagged ? [{ code: 'dry_run' }] : [],
  };
}

describe('workstation view', () => {
  it('words the flags', () => {
    expect(flagText({ code: 'silent', workdays: 3 })).toEqual({ key: 'security.flags.silent', params: { n: 3 } });
    expect(flagText({ code: 'missed_scheduled', days: ['2026-12-07', '2026-12-08'] }).params['days']).toBe('07.12, 08.12');
    expect(flagText({ code: 'errors', errors: 4 }).params['n']).toBe(4);
    expect(shortDay('bad')).toBe('bad');
  });

  it('formats sizes and durations', () => {
    expect(bytesParts(512)).toEqual({ value: '512', unit: 'b' });
    expect(bytesParts(24218645710)).toEqual({ value: '22.6', unit: 'gb' });
    expect(runSeconds({ startedAt: '2026-12-04T12:25:55.2215392Z', finishedAt: '2026-12-04T12:25:56.9987099Z' })).toBe(2);
    expect(runSeconds({ startedAt: 'x', finishedAt: 'y' })).toBe(0);
  });

  it('puts flagged PCs first and retired ones last', () => {
    const order = sortStatuses([pc('B', true, false), pc('A', false, true), pc('C', true, true)]).map((p) => p.computer);
    expect(order).toEqual(['C', 'B', 'A']);
  });
});
