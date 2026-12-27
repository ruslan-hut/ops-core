import { TransferEntity } from '../../state/influence.store';

/** Every entity the import knows, in the order a whole export goes in: the
 *  ads look their blogger up, the partners their country. */
export const TRANSFER_ORDER: readonly TransferEntity[] = [
  'bloggers', 'countries', 'plans', 'ads', 'countryPartners', 'quarters', 'countryNotes',
  'contentNew', 'contentOrders', 'contentTiktok', 'styleExamples', 'settings',
];

/** i18n keys of the entities' names. */
export const TRANSFER_LABEL: Record<TransferEntity, string> = {
  bloggers: 'influence.views.bloggers',
  countries: 'influence.views.countries',
  plans: 'influence.transfer.plans',
  ads: 'influence.views.ads',
  countryPartners: 'influence.countryPartners.title',
  quarters: 'influence.period.transfer',
  countryNotes: 'influence.notes.transfer',
  contentNew: 'influence.content.contentNew',
  contentOrders: 'influence.content.contentOrders',
  contentTiktok: 'influence.content.contentTiktok',
  styleExamples: 'influenceRules.styleTitle',
  settings: 'influenceRules.set.title',
};

/** Which section a preview has to be told about, as it isn't stored yet. */
export const TRANSFER_BEFORE: Partial<Record<TransferEntity, TransferEntity>> = {
  ads: 'bloggers',
  countryPartners: 'countries',
};

/** Some files give their reasons as codes; the rest come as text, which
 *  translate hands back as it is. */
export function transferReasonKey(entity: string, reason: string): string {
  if (entity === 'countryPartners') return 'influence.countryPartners.' + reason;
  if (reason === 'noBlogger') return 'influence.transfer.noBlogger';
  if (entity === 'settings' || entity === 'styleExamples') return 'influenceRules.importErrors.' + reason;
  return reason;
}

export const BUNDLE_FORMAT = 'dark-opscore-transfer';
const BUNDLE_VERSION = 1;

export type BundleError = 'not_bundle' | 'newer_bundle' | 'empty_bundle';

export interface TransferBundle {
  exportedAt: string;
  sections: { entity: TransferEntity; csv: string }[];
}

/** Reads the pult's one-file export: JSON with a CSV per entity. A section
 *  this version doesn't know makes the file a newer one, so that nothing is
 *  left behind silently. */
export function parseBundle(text: string): TransferBundle | BundleError {
  let raw: unknown;
  try {
    raw = JSON.parse(text.replace(/^﻿/, ''));
  } catch {
    return 'not_bundle';
  }
  const b = raw as { format?: unknown; version?: unknown; exportedAt?: unknown; sections?: unknown } | null;
  if (b?.format !== BUNDLE_FORMAT || typeof b.sections !== 'object' || !b.sections) return 'not_bundle';
  const given = b.sections as Record<string, unknown>;
  const names = Object.keys(given);
  if (b.version !== BUNDLE_VERSION || names.some((n) => !TRANSFER_ORDER.includes(n as TransferEntity))) return 'newer_bundle';
  if (names.some((n) => typeof given[n] !== 'string')) return 'not_bundle';
  if (!names.length) return 'empty_bundle';
  return {
    exportedAt: typeof b.exportedAt === 'string' ? b.exportedAt : '',
    sections: TRANSFER_ORDER.filter((e) => e in given).map((entity) => ({ entity, csv: given[entity] as string })),
  };
}
