/**
 * Static grey-zone rules for the create-task form. Each rule fires when ANY
 * of its `keywords` appears (case-insensitive) in the title or in the picked
 * macro process. Lives in code, not the DB — TZ §4.4 spec is short, the
 * checks are nuance-y, and centralising them makes them auditable in PRs.
 *
 * Each rule's `messageKey` is an ngx-translate dot-key under `createTask.greyZone.*`.
 */
export interface GreyZoneRule {
  id: string;
  keywords: string[];
  messageKey: string;
}

export const GREY_ZONE_RULES: readonly GreyZoneRule[] = [
  {
    id: 'complaints',
    keywords: ['рекламац', 'reclam', 'complaint', 'дефект', 'повернення браку'],
    messageKey: 'createTask.greyZone.complaints'
  },
  {
    id: 'payments',
    keywords: ['оплат', 'payment', 'платеж', 'invoice', 'рахунок-фактур'],
    messageKey: 'createTask.greyZone.payments'
  },
  {
    id: 'supplierTerms',
    keywords: ['умови з постачальник', 'договір з постачальник', 'supplier terms'],
    messageKey: 'createTask.greyZone.supplierTerms'
  },
  {
    id: 'clientTraining',
    keywords: ['навчан', 'обучен', 'training', 'воркшоп', 'майстер-клас'],
    messageKey: 'createTask.greyZone.clientTraining'
  },
  {
    id: 'tips',
    keywords: ['типс', 'tips'],
    messageKey: 'createTask.greyZone.tips'
  },
  {
    id: 'marketingProduction',
    keywords: ['маркетингов', 'друк матеріал', 'production of marketing'],
    messageKey: 'createTask.greyZone.marketingProduction'
  },
  {
    id: 'euExport',
    keywords: ['eu', 'європ', 'export', 'експорт'],
    messageKey: 'createTask.greyZone.euExport'
  }
];
