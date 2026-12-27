/**
 * Free-text deadline parser — Todoist's killer feature, ported. Accepts
 * UK / RU / EN expressions like "завтра 15:00", "пт", "через 3 дні",
 * "15.06.26", or a raw ISO/datetime-local string, and returns a
 * concrete Date in the caller's local time zone.
 *
 * Pure function, no DOM / locale-API dependencies — tested directly
 * against fixtures. Lives in core/ because the parser's word lists are
 * inherently multilingual (Cyrillic literals), which the features/
 * lint guard rejects.
 *
 * Conventions:
 *   - No explicit time → 18:00 (EOD, same as the chip presets).
 *   - Weekday names → soonest occurrence >= now; today only if the
 *     chosen time hasn't passed yet, else next week (Todoist rule).
 *   - DD.MM without a year → current year; if that lands in the past,
 *     roll to next year (typing "01.02" in May is February next year).
 *   - Times alone ("15:00") → today; if past, tomorrow.
 *   - A fully-resolved date in the past is rejected with `past`.
 */

export interface ParsedDate { ok: true; date: Date; }
export interface ParseError { ok: false; reason: 'empty' | 'unrecognized' | 'past'; }
export type ParseResult = ParsedDate | ParseError;

const TODAY = new Set(['сегодня', 'сьогодні', 'today']);
const TOMORROW = new Set(['завтра', 'tomorrow']);
const DAY_AFTER = new Set(['послезавтра', 'післязавтра', 'pislyazavtra']);

// JS getDay: 0=Sun..6=Sat
const WEEKDAYS: Record<string, number> = {
  'monday': 1, 'mon': 1, 'пн': 1, 'понедельник': 1, 'понеділок': 1,
  'tuesday': 2, 'tue': 2, 'вт': 2, 'вторник': 2, 'вівторок': 2,
  'wednesday': 3, 'wed': 3, 'ср': 3, 'среда': 3, 'середа': 3,
  'thursday': 4, 'thu': 4, 'чт': 4, 'четверг': 4, 'четвер': 4,
  'friday': 5, 'fri': 5, 'пт': 5, 'пятница': 5, 'пʼятниця': 5, "п'ятниця": 5,
  'saturday': 6, 'sat': 6, 'сб': 6, 'суббота': 6, 'субота': 6,
  'sunday': 0, 'sun': 0, 'вс': 0, 'нд': 0, 'воскресенье': 0, 'неділя': 0,
};

// "через N <unit>" — count → days multiplier per unit.
const UNIT_DAYS: Record<string, number> = {
  'д': 1, 'дн': 1, 'день': 1, 'дня': 1, 'дней': 1, 'дні': 1, 'днів': 1,
  'day': 1, 'days': 1,
  'нед': 7, 'неделю': 7, 'недели': 7, 'недель': 7,
  'тиждень': 7, 'тижня': 7, 'тижні': 7, 'тижнів': 7,
  'week': 7, 'weeks': 7,
  'мес': 30, 'месяц': 30, 'месяца': 30, 'месяцев': 30,
  'місяць': 30, 'місяця': 30, 'місяців': 30,
  'month': 30, 'months': 30,
};

// Bare phrases that imply n=1.
const SHORTCUTS: Record<string, number> = {
  'через тиждень': 7, 'через неделю': 7, 'next week': 7, 'in a week': 7, 'наступного тижня': 7,
  'через місяць': 30, 'через месяц': 30, 'next month': 30, 'in a month': 30,
  'через рік': 365, 'через год': 365, 'next year': 365, 'in a year': 365,
};

/** Default time when the user didn't specify HH:MM — matches the
 *  18:00 EOD that the preset chips use, so "завтра" and the
 *  "Tomorrow" chip resolve to the same moment. */
const DEFAULT_HOUR = 18;

export function parseNaturalDate(text: string, now: Date): ParseResult {
  const raw = text.trim().toLowerCase();
  if (!raw) return { ok: false, reason: 'empty' };

  // ISO / datetime-local escape hatch — accepts what a date picker
  // would emit so users who paste an explicit timestamp aren't punished.
  if (/^\d{4}-\d{2}-\d{2}([t ]\d{2}:\d{2}(:\d{2})?)?$/.test(raw)) {
    const d = new Date(raw.replace(' ', 'T'));
    if (!Number.isNaN(d.getTime())) return finalize(d, now);
  }

  // Pull HH:MM out — date and time are orthogonal, parsed separately
  // so "завтра 15:00", "15:00 завтра", "пт 9:00" all reach the same
  // branch with hour/minute filled in.
  let hour = DEFAULT_HOUR;
  let minute = 0;
  let timeSeen = false;
  let datePart = raw;
  const timeMatch = raw.match(/\b(\d{1,2}):(\d{2})\b/);
  if (timeMatch) {
    const h = Number(timeMatch[1]);
    const m = Number(timeMatch[2]);
    if (h < 0 || h > 23 || m < 0 || m > 59) {
      return { ok: false, reason: 'unrecognized' };
    }
    hour = h; minute = m; timeSeen = true;
    datePart = raw.replace(timeMatch[0], ' ').replace(/\s+/g, ' ').trim();
  }

  // Drop filler particles wherever they appear ("завтра о 10:00",
  // "tomorrow at 9", "в пʼятницю"). Token-level filter — JS's `\b`
  // is ASCII-only and silently no-ops around Cyrillic, so we split
  // on whitespace instead. Standalone "в"/"о"/"at"/"to" are dropped;
  // tokens containing them (вівторок) survive untouched.
  const FILLERS = new Set(['в', 'о', 'at', 'to']);
  datePart = datePart
    .split(/\s+/)
    .filter((w) => w && !FILLERS.has(w))
    .join(' ')
    .replace(/[,.]+$/, '')
    .trim();

  // Time-only ("15:00") → today; if that's already past, tomorrow.
  if (!datePart && timeSeen) {
    const d = atTimeToday(now, hour, minute);
    if (d.getTime() <= now.getTime()) {
      d.setDate(d.getDate() + 1);
    }
    return { ok: true, date: d };
  }

  // Shortcuts first — must match before the "через N unit" regex
  // would try to parse "тиждень" as a unit without a count.
  for (const [phrase, days] of Object.entries(SHORTCUTS)) {
    if (datePart === phrase) {
      const d = atTimeToday(now, hour, minute);
      d.setDate(d.getDate() + days);
      return finalize(d, now);
    }
  }

  // Relative day words.
  let date: Date | null = null;
  if (TODAY.has(datePart)) {
    date = atTimeToday(now, hour, minute);
  } else if (TOMORROW.has(datePart)) {
    date = atTimeToday(now, hour, minute);
    date.setDate(date.getDate() + 1);
  } else if (DAY_AFTER.has(datePart)) {
    date = atTimeToday(now, hour, minute);
    date.setDate(date.getDate() + 2);
  }

  // Weekday name (with optional "next" prefix — same semantics).
  if (!date) {
    const wkKey = datePart.replace(/^(next|наступний|наступна|наступного)\s+/, '');
    if (Object.prototype.hasOwnProperty.call(WEEKDAYS, wkKey)) {
      date = nextWeekday(now, WEEKDAYS[wkKey], hour, minute, timeSeen);
    }
  }

  // "через N <unit>" / "in N <unit>".
  if (!date) {
    const m = datePart.match(/^(?:через|in)\s+(\d+)\s+(\S+)$/);
    if (m) {
      const n = Number(m[1]);
      const unit = m[2];
      if (Number.isFinite(n) && n > 0 && Object.prototype.hasOwnProperty.call(UNIT_DAYS, unit)) {
        date = atTimeToday(now, hour, minute);
        date.setDate(date.getDate() + n * UNIT_DAYS[unit]);
      }
    }
  }

  // DD.MM[.YY|.YYYY] — Ukrainian-style numeric date. No month names yet
  // (their declensions across languages are an iceberg; ship later if
  // demanded).
  if (!date) {
    const dm = datePart.match(/^(\d{1,2})[./-](\d{1,2})(?:[./-](\d{2,4}))?$/);
    if (dm) {
      const day = Number(dm[1]);
      const month = Number(dm[2]);
      let year = now.getFullYear();
      let explicitYear = false;
      if (dm[3]) {
        year = Number(dm[3]);
        if (year < 100) year += 2000;
        explicitYear = true;
      }
      if (day < 1 || day > 31 || month < 1 || month > 12) {
        return { ok: false, reason: 'unrecognized' };
      }
      const d = new Date(year, month - 1, day, hour, minute, 0, 0);
      // Validate (e.g. 31.02 rolls into March).
      if (d.getMonth() !== month - 1 || d.getDate() !== day) {
        return { ok: false, reason: 'unrecognized' };
      }
      // No explicit year and the date is in the past → next year.
      if (!explicitYear && d.getTime() < now.getTime()) {
        d.setFullYear(year + 1);
      }
      date = d;
    }
  }

  if (!date) return { ok: false, reason: 'unrecognized' };
  return finalize(date, now);
}

function atTimeToday(now: Date, hour: number, minute: number): Date {
  const d = new Date(now);
  d.setHours(hour, minute, 0, 0);
  return d;
}

/** First future occurrence of `targetDow`. If today matches and the
 *  caller specified a time still in the future, use today; otherwise
 *  skip a week. */
function nextWeekday(now: Date, targetDow: number, hour: number, minute: number, timeSeen: boolean): Date {
  const d = atTimeToday(now, hour, minute);
  const cur = d.getDay();
  let delta = targetDow - cur;
  if (delta < 0) delta += 7;
  if (delta === 0) {
    const sameDayFuture = timeSeen ? d.getTime() > now.getTime()
                                   : DEFAULT_HOUR * 60 > now.getHours() * 60 + now.getMinutes();
    if (!sameDayFuture) delta = 7;
  }
  d.setDate(d.getDate() + delta);
  return d;
}

function finalize(date: Date, now: Date): ParseResult {
  if (date.getTime() < now.getTime()) {
    return { ok: false, reason: 'past' };
  }
  return { ok: true, date };
}
