/** The pult's KINDS, in its order; the labels are `influence.adCard.kinds.*`. */
export const AD_KINDS = ['ad', 'ad_content', 'content', 'unboxing', 'presspack', 'live', 'stories'] as const;

const ADVERTS: readonly string[] = ['ad', 'ad_content', 'unboxing'];

/** Whether an integration is an advert — the pult's isAdKind, the mirror of
 *  the server's Ad.IsAd; an empty kind is one. */
export function isAdKind(kind: string | undefined): boolean {
  return !kind || ADVERTS.includes(kind);
}

/** The i18n key of the kind written beside what is not an advert; empty for
 *  an advert, and for a kind the pult has no name for. */
export function kindLabelKey(kind: string | undefined): string {
  return kind && !isAdKind(kind) && (AD_KINDS as readonly string[]).includes(kind)
    ? 'influence.adCard.kinds.' + kind : '';
}
