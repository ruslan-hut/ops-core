import { Person, Task } from './models';

/**
 * A task as a Markdown file — what the task says and who it is on, so it can
 * be pasted into a doc or handed to someone outside OpsCore.
 *
 * It carries the content, the properties, the parts, the files and the links
 * back into the app (the task itself and the tasks around it). Deliberately
 * not the conversation: comments, check-ins, escalations and history are the
 * activity feed, and an export of them is a transcript, not a brief.
 *
 * Pure: the caller resolves names, links and labels, so the file reads in the
 * interface language and the helper stays spec-able without Angular.
 */

export interface TaskExportFile {
  name: string;
  sizeBytes: number;
}

export interface TaskExportInput {
  task: Task;
  /** Absolute link to the task itself. */
  link: string;
  /** Short reference printed under the title (`shortTaskRef`). */
  ref: string;
  /** The parts this reader may open, and how many exist beyond them. */
  parts: Task[];
  hiddenParts: number;
  /** Attached files, already loaded by the panel. */
  files: TaskExportFile[];
  /** The task this one is a part of, when it is loaded. */
  parent?: Pick<Task, 'id' | 'title'>;
  /** Resolved dependencies; an id that isn't loaded comes as `{ id }`. */
  deps: { id: string; title?: string }[];
  project?: { name: string; link: string };
  /** Org unit of the task, already resolved to a readable path. */
  unit?: string;
  /** Absolute link for any task id — the same form as `link`. */
  linkFor: (id: string) => string;
  /** `TranslateService.instant`. */
  t: (key: string, params?: Record<string, unknown>) => string;
}

/** Local `YYYY-MM-DD`, with `HH:mm` appended when the time isn't midnight. */
function fmtDate(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const p = (n: number) => String(n).padStart(2, '0');
  const date = `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
  return d.getHours() || d.getMinutes() ? `${date} ${p(d.getHours())}:${p(d.getMinutes())}` : date;
}

const ENTITIES: Record<string, string> = {
  nbsp: ' ', amp: '&', lt: '<', gt: '>', quot: '"', apos: "'", '#39': "'", mdash: '—', ndash: '–',
};

/**
 * The content fields come out of `<ds-rich-textarea>` as HTML. A Markdown
 * file takes the text with its structure, not the markup — so the tags that
 * have a Markdown form keep it and the rest are dropped. Plain text (older
 * tasks, the Telegram path) passes through untouched.
 */
function htmlToMarkdown(src: string): string {
  const s = src.trim();
  if (!/<(br|p|div|ul|ol|li|h[1-6]|strong|b|em|i|a|blockquote|code|pre)\b[^>]*>/i.test(s)) return s;
  return s
    .replace(/<(script|style)\b[^>]*>[\s\S]*?<\/\1>/gi, '')
    .replace(/<br\s*\/?>/gi, '\n')
    .replace(/<\/(p|div|h[1-6]|blockquote|li|ul|ol|tr)>/gi, '\n')
    .replace(/<h([1-6])\b[^>]*>/gi, (_m, n: string) => `\n${'#'.repeat(Math.min(6, Number(n) + 1))} `)
    .replace(/<(ul|ol)\b[^>]*>/gi, '\n\n')
    .replace(/<li\b[^>]*>/gi, '- ')
    .replace(/<(strong|b)\b[^>]*>([\s\S]*?)<\/\1>/gi, (_m, _tag, body: string) => `**${body.trim()}**`)
    .replace(/<(em|i)\b[^>]*>([\s\S]*?)<\/\1>/gi, (_m, _tag, body: string) => `*${body.trim()}*`)
    .replace(/<code\b[^>]*>([\s\S]*?)<\/code>/gi, (_m, body: string) => `\`${body.trim()}\``)
    .replace(/<a\b[^>]*href=["']([^"']*)["'][^>]*>([\s\S]*?)<\/a>/gi,
      (_m, href: string, body: string) => link(body.replace(/<[^>]+>/g, '').trim(), href))
    .replace(/<[^>]+>/g, '')
    .replace(/&([a-z]+|#\d+);/gi, (m, name: string) => ENTITIES[name.toLowerCase()] ?? m)
    .split('\n')
    .map((line) => line.replace(/[ \t ]+/g, ' ').trim())
    .join('\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}

function fmtPerson(p: Person): string {
  if (!p.name) return p.email;
  return p.email && p.email !== p.name ? `${p.name} (${p.email})` : p.name;
}

function fmtSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB'];
  let v = bytes / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) { v /= 1024; i++; }
  return `${v < 10 ? v.toFixed(1) : Math.round(v)} ${units[i]}`;
}

/** Link text can't carry brackets — they would close the label early. */
function escLabel(s: string): string {
  return s.replace(/[[\]]/g, '\\$&').trim();
}

function link(label: string, url: string): string {
  return `[${escLabel(label) || url}](${url})`;
}

/** The task as a Markdown document. */
export function taskMarkdown(input: TaskExportInput): string {
  const { task: t, t: T } = input;
  const out: string[] = [];

  out.push(`# ${t.title.trim()}`, '');
  out.push(`${input.ref} · ${input.link}`, '');

  const content: string[] = [];
  const text = (v?: string) => htmlToMarkdown(v ?? '');
  const description = text(t.description);
  const why = text(t.why);
  const success = text(t.successCriteria);
  if (description) content.push(description);
  if (why) content.push(`### ${T('task.fields.why')}`, '', why);
  if (success) content.push(`### ${T('task.fields.successCriteria')}`, '', success);
  if (content.length) {
    out.push(`## ${T('task.fields.description')}`, '');
    for (const block of content) out.push(block, '');
  }

  const props: [string, string][] = [];
  const add = (key: string, value: string) => { if (value) props.push([T(key), value]); };
  add('task.fields.status', T(`task.status.${t.status}`));
  add('task.fields.priority', T(`task.priority.${t.priority}`));
  add('task.fields.deadline', fmtDate(t.deadline));
  add('task.fields.startDate', fmtDate(t.startDate));
  add('taskPanel.labels.responsible', t.responsible.map(fmtPerson).join(', '));
  add('taskPanel.labels.reviewer', t.reviewer ? fmtPerson(t.reviewer) : '');
  add('taskPanel.labels.participants', (t.participants ?? []).map(fmtPerson).join(', '));
  add('taskPanel.labels.owner', [input.unit, t.ownerEmail].filter(Boolean).join(' · '));
  if (input.project) {
    props.push([T('taskPanel.labels.partOfProject'), link(input.project.name, input.project.link)]);
  }
  add('tasksTable.col.tags', (t.tags ?? []).join(', '));
  add('task.fields.blockedReason', t.blockedReason?.trim() ?? '');
  if (props.length) {
    out.push(`## ${T('taskExport.properties')}`, '');
    for (const [label, value] of props) out.push(`- **${label}:** ${value}`);
    out.push('');
  }

  if (input.parts.length || input.hiddenParts) {
    out.push(`## ${T('taskParts.title')}`, '');
    for (const p of input.parts) {
      const meta = [
        p.responsible.map((r) => r.name || r.email).join(', '),
        fmtDate(p.deadline),
        T(`task.status.${p.status}`),
      ].filter(Boolean).join(' · ');
      const done = p.status === 'closed' || p.status === 'archived';
      out.push(`- [${done ? 'x' : ' '}] ${link(p.title, input.linkFor(p.id))}${meta ? ` — ${meta}` : ''}`);
    }
    if (input.hiddenParts) out.push(`- ${T('taskParts.hidden', { count: input.hiddenParts })}`);
    out.push('');
  }

  if (input.files.length) {
    out.push(`## ${T('taskPanel.labels.attachments')}`, '');
    for (const f of input.files) out.push(`- ${f.name} (${fmtSize(f.sizeBytes)})`);
    out.push('');
  }

  const related: string[] = [];
  if (input.parent) {
    related.push(`- ${T('taskPanel.labels.parentTask')}: ${link(input.parent.title, input.linkFor(input.parent.id))}`);
  }
  for (const d of input.deps) {
    related.push(`- ${T('taskPanel.labels.dependsOn')}: ${link(d.title ?? d.id, input.linkFor(d.id))}`);
  }
  if (related.length) {
    out.push(`## ${T('taskExport.related')}`, '', ...related, '');
  }

  return out.join('\n').replace(/\n{3,}/g, '\n\n').trimEnd() + '\n';
}

/** File name for the export: the reference keeps it unique, the title readable. */
export function taskExportFilename(ref: string, title: string): string {
  // Only letters, digits and the marks that belong to them survive: anything
  // else — path separators, punctuation, quotes, dots, emoji, control
  // characters, the right-to-left marks a pasted title carries — becomes a
  // single dash. A name is then safe on every filesystem and in a URL, and
  // the title still reads in its own script.
  const kept = Array.from(title.normalize('NFC').replace(/[^\p{L}\p{N}\p{M}]+/gu, '-'));
  const slug = kept
    .slice(0, 60)
    .join('')
    .replace(/^-+|-+$/g, '')
    .replace(/-{2,}/g, '-');
  return slug ? `${ref}-${slug}.md` : `${ref}.md`;
}
