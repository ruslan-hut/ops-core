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

const CHROME = {
  uk: {
    eyebrow: 'OpsCore · Довідник',
    title: 'Як працюють етапи задачі',
    subtitle: 'Від чернетки до архіву',
    summary: 'Знайдіть поточний етап задачі й перевірте, хто може зробити наступний крок.',
    noActions: 'Далі дій немає.',
    gates: {
      manage: 'Хто керує задачею', unpack: 'Хто керує задачею',
      accept: 'Виконавець, від якого чекають відповіді',
      start: 'Хто веде або виконує задачу', progress: 'Хто веде або виконує задачу',
      returnToPrep: 'Адміністратор або керівник підрозділу в межах своїх прав',
      finalClose: 'Перевіряючий або адміністратор, а без перевіряючого — хто керує задачею',
      recall: 'Виконавець, власник або автор задачі агента',
    },
    conditions: {
      hasReviewer: 'є перевіряючий', noReviewer: 'немає перевіряючого',
      notUnpacked: 'задача ще не розпакована',
      needsAcceptance: 'потрібне прийняття виконавцями', noAcceptance: 'прийняття не потрібне',
    },
    accepted: 'коли всі виконавці приймуть задачу',
    reviewReturn: 'Хто веде чи виконує задачу або має право закрити її після перевірки',
  },
  en: {
    eyebrow: 'OpsCore · Reference',
    title: 'How task stages work',
    subtitle: 'From draft to archive',
    summary: 'Find the current stage of a task and check who can take the next step.',
    noActions: 'No further actions.',
    gates: {
      manage: 'Task manager', unpack: 'Task manager',
      accept: 'Assignee whose response is pending',
      start: 'Person managing or doing the work', progress: 'Person managing or doing the work',
      returnToPrep: 'Administrator or department head with permission',
      finalClose: 'Reviewer or administrator, or the task manager if no reviewer is assigned',
      recall: 'Assignee, owner or author of an agent task',
    },
    conditions: {
      hasReviewer: 'reviewer assigned', noReviewer: 'no reviewer assigned',
      notUnpacked: 'task has not been unpacked',
      needsAcceptance: 'assignee acceptance required', noAcceptance: 'no acceptance required',
    },
    accepted: 'once all assignees have accepted',
    reviewReturn: 'Person doing, managing or signing off the work',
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

  const sections = [];
  for (const [status, stage] of Object.entries(spec.stages)) {
    sections.push({ type: 'h1', text: t(`task.status.${status}`) });
    sections.push({ type: 'p', text: t(stage.meaningKey) });
    if (stage.actions.length > 0) {
      sections.push({
        type: 'list',
        items: stage.actions.map((a) => {
          const label = t(a.labelKey);
          const role = status === 'awaiting_review' && a.to === 'awaiting_start'
            ? chrome.reviewReturn : chrome.gates[a.gate];
          const condition = chrome.conditions[a.when];
          if (!role || (a.when && !condition)) throw new Error(`Unknown rule: ${a.gate}/${a.when}`);
          const to = a.to ?? ({ accept: 'awaiting_start', return: 'draft' })[a.kind];
          const target = to ? ' → ' + t('task.status.' + to) : '';
          const timing = a.kind === 'accept' ? ' (' + chrome.accepted + ')' : '';
          const action = lang === 'uk' ? '«' + label + '»' : '“' + label + '”';
          return [role, condition].filter(Boolean).join(' · ') + ' — ' + action + target + timing;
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
