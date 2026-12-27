import { formatDate } from '@angular/common';
import { TranslateService } from '@ngx-translate/core';

import { NotificationPayload } from '../state/notifications.store';
import { formatMinutes } from './duration';

/**
 * Renders a notification's "what happened" line.
 *
 * The server used to hand the inbox a finished English sentence
 * ("status → in_progress", "title, deadline"), which meant the reader saw
 * an untranslated line with a raw enum code in it. It now sends a key plus
 * arguments, and the phrasing is decided here, in the language the reader
 * actually picked.
 *
 * Shared by the bell dropdown and the /notifications page so the two can
 * never drift into describing the same row differently.
 */

/**
 * Argument names whose *value* is itself a code rather than a label, mapped
 * to the dictionary namespace that names it. Anything not listed here is
 * interpolated verbatim, because it is already user text (a reason, a title).
 */
const CODE_ARGS: Record<string, string> = {
  status: 'task.status.',
  role: 'notifications.role.',
  paymentStatus: 'paymentRequests.status.',
};

/** Code args that only some change keys carry as a code — elsewhere the same
 *  name is free text (a deadline request's `reason` is the asker's words). */
const KEY_CODE_ARGS: Record<string, Record<string, string>> = {
  acceptanceReturned: { reason: 'acceptance.reason.' },
};

/** Args holding an ISO timestamp, formatted like every other date in the UI. */
const DATE_ARGS = new Set(['date', 'from', 'to']);

export function notificationChangeText(
  payload: NotificationPayload | undefined,
  translate: TranslateService,
): string {
  if (!payload) return '';
  const key = payload.changeKey;
  // Legacy rows (written before the change was structured) still carry a
  // pre-rendered line — better a stale English string than a blank row.
  if (!key) return payload.excerpt ?? '';

  const args: Record<string, string> = {};
  for (const [name, value] of Object.entries(payload.changeArgs ?? {})) {
    args[name] = resolveArg(name, value, translate, KEY_CODE_ARGS[key]?.[name]);
  }
  return translate.instant('notifications.change.' + key, args);
}

function resolveArg(name: string, value: string, translate: TranslateService, codeNs?: string): string {
  if (!value) return '';

  // `fields` is a comma-separated list of field codes — each one is named
  // separately, then re-joined with the locale's own list separator.
  if (name === 'fields') {
    return value
      .split(',')
      .filter((f) => f)
      .map((f) => translate.instant('notifications.field.' + f))
      .join(translate.instant('common.listSeparator'));
  }

  // A recorded amount, in minutes: read back like every other amount.
  if (name === 'minutes') {
    const n = Number(value);
    return Number.isFinite(n) ? formatMinutes(n) : value;
  }

  if (DATE_ARGS.has(name)) {
    const ms = Date.parse(value);
    return Number.isNaN(ms) ? value : formatDate(ms, 'd MMM y', translate.currentLang || 'en-US');
  }

  const ns = codeNs ?? CODE_ARGS[name];
  if (!ns) return value;
  // A code the dictionary does not know yet still names itself: 1C can add a
  // status before this client is updated.
  const key = ns + value;
  const label = translate.instant(key);
  return label === key ? value : label;
}
