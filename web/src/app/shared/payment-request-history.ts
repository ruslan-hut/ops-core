import { PaymentRequestEvent, PaymentRequestFlow } from './models';

/** One line of a request's history as the page draws it. */
export interface HistoryRow {
  at: string;
  icon: string;
  tone: 'ok' | 'warn' | 'bad' | 'neutral';
  /** i18n key of the line and its params. */
  key: string;
  params: Record<string, string | number>;
  /** A person's name, or the i18n key of a system actor. */
  actorName?: string;
  actorKey?: string;
  /** Status chips of a status change. */
  from?: string;
  to?: string;
  comment?: string;
  /** The check ran in observation mode. */
  observed?: boolean;
  /**
   * The latest check's line: what it found is listed in the check block,
   * which this line points to rather than repeating it.
   */
  latestCheck?: boolean;
}

const P = 'paymentRequests.history';

const ICONS: Record<string, [string, HistoryRow['tone']]> = {
  created: ['note_add', 'neutral'],
  status: ['swap_horiz', 'neutral'],
  deleted: ['delete', 'bad'],
  resubmitted: ['replay', 'neutral'],
  wait: ['schedule', 'warn'],
  returned: ['undo', 'warn'],
  return_stale: ['sync_problem', 'warn'],
  return_error: ['error', 'bad'],
  bank_sent: ['account_balance', 'ok'],
  bank_handed: ['account_balance', 'ok'],
  bank_manual: ['back_hand', 'warn'],
  bank_error: ['error', 'bad'],
  bank_state: ['account_balance', 'neutral'],
};

/**
 * Turns the server's events into the page's lines. A check is one line with
 * its count: the remarks themselves are the check block's.
 */
export function historyRows(events: PaymentRequestEvent[]): HistoryRow[] {
  const rows = events.map((e) => {
    const [icon, tone] = ICONS[e.kind] ?? ['info', 'neutral'];
    const row: HistoryRow = {
      at: e.at,
      icon,
      tone,
      key: `${P}.kind.${e.kind}`,
      params: { version: e.version ?? 1, code: e.code ?? '' },
      actorName: e.actorName || undefined,
      actorKey: e.actorName ? undefined : `${P}.actor.${e.actor === 'opscore' ? 'opscore' : 'onec'}`,
      comment: e.comment || undefined,
      observed: e.observed || undefined,
    };
    switch (e.kind) {
      case 'status':
        row.from = e.from || undefined;
        row.to = e.to;
        break;
      case 'check': {
        const doc = (e.discrepancies ?? []).find((d) => d.field === 'document');
        if (e.code) {
          row.key = `${P}.kind.checkError`;
          row.tone = 'bad';
          row.icon = 'error';
        } else if (e.manual) {
          row.key = 'paymentRequests.check.manual';
          row.icon = 'back_hand';
        } else if (doc) {
          row.key = `${P}.kind.checkNoInvoice`;
          row.params['reason'] = `${P}.document.${doc.document}`;
          row.tone = 'bad';
          row.icon = 'description';
        } else if (e.passed) {
          row.key = `${P}.kind.checkPassed`;
          row.tone = 'ok';
          row.icon = 'fact_check';
        } else {
          // The invoice's discrepancies and the remarks beyond it (the cash desk).
          row.key = `${P}.kind.checkFailed`;
          row.params['count'] = (e.discrepancies?.length ?? 0) + (e.remarks?.length ?? 0);
          row.tone = 'bad';
          row.icon = 'rule';
        }
        break;
      }
      case 'wait':
        row.params['reason'] = `${P}.wait.${e.code}`;
        break;
      case 'bank_manual':
        row.params['reason'] = `${P}.manual.${e.code}`;
        break;
      case 'bank_state':
      case 'bank_sent':
      case 'bank_handed':
        row.params['state'] = `${P}.bankState.${e.bankStatus || e.bankState || 'DRAFT'}`;
        if (e.bankStatus === 'DONE') row.tone = 'ok';
        if (e.bankStatus === 'DECLINED' || e.bankState === 'DECLINED') row.tone = 'bad';
        break;
      case 'returned':
        // The comment repeats the discrepancies the check line already lists.
        row.comment = undefined;
        break;
    }
    return row;
  });
  for (let i = events.length - 1; i >= 0; i--) {
    if (events[i].kind === 'check' && !events[i].code) {
      rows[i].latestCheck = true;
      break;
    }
  }
  return rows;
}

/** The i18n key of where the automatic processing stands, or null before it started. */
export function flowStateKey(flow: PaymentRequestFlow | undefined): string | null {
  if (!flow) return null;
  if (flow.stage === 'idle') return flow.outcome ? `${P}.outcome.${flow.outcome}` : null;
  return `${P}.stage.${flow.stage}`;
}
