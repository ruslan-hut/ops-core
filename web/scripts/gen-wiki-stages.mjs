#!/usr/bin/env node
/**
 * Generates the "How task stages work" wiki reference from the
 * stage-guidance spec — one source of truth, two consumers: the task
 * panel renders the spec live, this script renders it as a wiki page.
 *
 *   inputs:  web/public/assets/stages.json        (the spec)
 *            web/public/assets/i18n/{uk,en}.json  (the strings)
 *   outputs: web/public/assets/wiki/{uk,en}/task-stages.json
 *
 * Run from web/: `npm run gen:wiki-stages`. CI re-runs it and fails on
 * a non-empty diff, so editing the spec without regenerating the wiki
 * can't merge. The hand-written task-standard.json stays editorial —
 * this page is the mechanical reference next to it.
 */
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const spec = JSON.parse(readFileSync(join(root, 'public/assets/stages.json'), 'utf8'));

const STAGE_ORDER = ['draft', 'awaiting_start', 'in_progress', 'blocked', 'awaiting_review', 'closed', 'archived'];

// Per-language chrome strings. Content strings come from the i18n
// bundles; only the page scaffolding lives here.
const CHROME = {
  uk: {
    eyebrow: 'OPSCORE · Довідник',
    title: 'Як працюють етапи задачі',
    subtitle: 'Згенеровано зі специфікації етапів — завжди відповідає поведінці системи',
    summary: 'Сім етапів життя задачі: що означає кожен, хто і що може зробити далі.',
    intro:
      'Цю сторінку згенеровано автоматично з тієї самої специфікації, яка показує підказку «наступний хід» у картці задачі. Якщо поведінка системи зміниться — сторінка оновиться разом з нею.',
    actionsHeading: 'Доступні дії',
    noActions: 'Термінальний етап — дій немає.',
    flowNote: 'Підказка в картці задачі показує те саме, але відфільтроване під вашу роль у конкретній задачі.',
  },
  en: {
    eyebrow: 'OPSCORE · Reference',
    title: 'How task stages work',
    subtitle: 'Generated from the stage spec — always matches what the system does',
    summary: 'The seven stages of a task: what each means, and who can do what next.',
    intro:
      'This page is generated from the same specification that powers the "next move" hint in the task panel. When the behaviour changes, this page changes with it.',
    actionsHeading: 'Available actions',
    noActions: 'Terminal stage — no actions.',
    flowNote: 'The in-panel hint shows the same information, filtered to your role on the specific task.',
  },
};

const lookup = (dict, key) => key.split('.').reduce((cur, part) => cur?.[part], dict);

for (const lang of ['uk', 'en']) {
  const dict = JSON.parse(readFileSync(join(root, `public/assets/i18n/${lang}.json`), 'utf8'));
  const t = (key) => {
    const v = lookup(dict, key);
    if (typeof v !== 'string') throw new Error(`missing i18n key ${key} in ${lang}.json`);
    return v;
  };
  const chrome = CHROME[lang];

  const sections = [
    { type: 'p', text: chrome.intro },
    { type: 'callout', tone: 'info', text: chrome.flowNote },
  ];

  for (const status of STAGE_ORDER) {
    const stage = spec.stages[status];
    if (!stage) throw new Error(`stages.json missing stage ${status}`);
    sections.push({ type: 'h2', text: t(`task.status.${status}`) });
    sections.push({ type: 'p', text: t(stage.meaningKey) });
    if (stage.actions.length > 0) {
      sections.push({
        type: 'list',
        items: stage.actions.map((a) => {
          const label = t(a.labelKey);
          return a.kind === 'move' && a.to ? `${label} → ${t(`task.status.${a.to}`)}` : label;
        }),
      });
    } else {
      sections.push({ type: 'p', text: chrome.noActions });
    }
  }

  const doc = {
    slug: 'task-stages',
    order: 6,
    icon: 'conversion_path',
    eyebrow: chrome.eyebrow,
    title: chrome.title,
    subtitle: chrome.subtitle,
    summary: chrome.summary,
    sections,
  };

  const out = join(root, `public/assets/wiki/${lang}/task-stages.json`);
  writeFileSync(out, JSON.stringify(doc, null, 2) + '\n', 'utf8');
  console.log(`wrote ${out} (${sections.length} sections)`);
}
