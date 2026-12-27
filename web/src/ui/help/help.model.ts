/**
 * Contextual help model. A HelpTopic is the "how does this screen work"
 * explainer revealed by a <ds-help> trigger — distinct from the dynamic,
 * per-task "your next move" stage strip and from the long-form /wiki.
 *
 * Structure (icons, order, optional wiki deep-link) lives in the registry;
 * the prose lives in i18n under `help.topics.<id>.*` so language toggles
 * instantly. Keys are derived, never spelled out per step:
 *   help.topics.<id>.title
 *   help.topics.<id>.intro
 *   help.topics.<id>.steps.<stepId>.title
 *   help.topics.<id>.steps.<stepId>.body
 */
export interface HelpStep {
  /** Stable id; forms the i18n key segment. Kebab-case. */
  id: string;
  /** Material Symbols Outlined ligature name. */
  icon: string;
}

export interface HelpTopic {
  /** Stable id; the `topic` input of <ds-help> and the i18n key root. */
  id: string;
  /** Header icon — Material Symbols Outlined name. */
  icon: string;
  /** Ordered action sequence. Rendered as a numbered list. */
  steps: HelpStep[];
  /** Optional slug into /wiki for the full reference article. */
  wikiSlug?: string;
}
