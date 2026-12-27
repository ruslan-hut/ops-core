/**
 * TaskSummary references: a task id or its leading part, the way a task is passed
 * around in chat and comments ("Tc32d41b2"). Ids are "T" + a lowercase UUID;
 * `/task/:ref` resolves a reference server-side (GET /tasks/resolve/{ref},
 * api/internal/tasks/ref.go) and opens the task panel.
 */

/** "T" + 8 hex: the short form links and chat use. */
const SHORT_REF_LEN = 9;

/** A task reference inside free text: the short form or a full id. Lowercase
 *  hex only, as ids are written — keeps ordinary words from matching. */
const TASK_REF_IN_TEXT =
  /\bT[0-9a-f]{8}(?:-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})?\b/g;

/** The short form of a task id. */
export function shortTaskRef(id: string): string {
  return id.slice(0, SHORT_REF_LEN);
}

/** In-app path that opens the task a reference names. */
export function taskRefPath(ref: string): string {
  return `/task/${encodeURIComponent(ref)}`;
}

/** Fewer hex digits than this are an ordinary search word. */
const MIN_REF_HEX = 6;

/** A task link: `/task/REF` (or its `/t/REF` alias), or a board address with `?open=ID`. */
const TASK_LINK = /(?:\/(?:task|t)\/|[?&]open=)([^/?&#\s]+)/i;

/**
 * The id prefix a search query names ("T" + lowercase hex and dashes), or ''
 * when it is not a task reference: a number as `TaskRefPrefix` reads it on the
 * server (api/internal/tasks/ref.go — keep the two in step), or a pasted link.
 */
export function taskRefFromQuery(query: string): string {
  let ref = query;
  const link = TASK_LINK.exec(query);
  if (link) {
    try {
      ref = decodeURIComponent(link[1]);
    } catch {
      return '';
    }
  }
  const s = ref.trim().toLowerCase().replace(/[.…]+$/, '').replace(/^t/, '');
  if (!/^[0-9a-f][0-9a-f-]{0,35}$/.test(s)) return '';
  return s.replace(/-/g, '').length >= MIN_REF_HEX ? 'T' + s : '';
}

export interface TextPart {
  kind: 'text' | 'task' | 'url';
  value: string;
}

/** A bare web address inside free text. */
const URL_IN_TEXT = /\bhttps?:\/\/[^\s<>"'«»]+/g;

/** Sentence punctuation the address regex swallows at the end of a URL. A
 *  closing bracket stays when the URL itself opened it (wiki-style paths). */
function trimUrl(url: string): string {
  let end = url.length;
  for (;;) {
    const ch = url[end - 1];
    if ('.,;:!?'.includes(ch)) {
      end--;
      continue;
    }
    const open = ch === ')' ? '(' : ch === ']' ? '[' : '';
    if (open) {
      const s = url.slice(0, end);
      if (s.split(open).length < s.split(ch).length) {
        end--;
        continue;
      }
    }
    return url.slice(0, end);
  }
}

/** Splits plain text into text, web-address and task-reference segments. */
export function splitLinks(text: string): TextPart[] {
  const out: TextPart[] = [];
  let last = 0;
  for (const m of text.matchAll(URL_IN_TEXT)) {
    const at = m.index ?? 0;
    const url = trimUrl(m[0]);
    if (at > last) out.push(...splitTaskRefs(text.slice(last, at)));
    out.push({ kind: 'url', value: url });
    last = at + url.length;
  }
  if (last < text.length) out.push(...splitTaskRefs(text.slice(last)));
  return out;
}

/** Splits plain text into text and task-reference segments. */
export function splitTaskRefs(text: string): TextPart[] {
  const out: TextPart[] = [];
  let last = 0;
  for (const m of text.matchAll(TASK_REF_IN_TEXT)) {
    const at = m.index ?? 0;
    if (at > last) out.push({ kind: 'text', value: text.slice(last, at) });
    out.push({ kind: 'task', value: m[0] });
    last = at + m[0].length;
  }
  if (last < text.length) out.push({ kind: 'text', value: text.slice(last) });
  return out;
}

/**
 * Wraps the task references in an HTML fragment's text into links to
 * `/task/:ref`, and bare web addresses into links opening in a new tab.
 * Text already inside a link is left alone. The result still goes through
 * Angular's sanitiser at the [innerHTML] binding.
 */
export function linkRefsHtml(html: string): string {
  if (!html || !(html.match(TASK_REF_IN_TEXT) || html.match(URL_IN_TEXT))) return html;
  const doc = new DOMParser().parseFromString(`<body>${html}</body>`, 'text/html');
  const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT);
  const nodes: Text[] = [];
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    if (!n.parentElement?.closest('a')) nodes.push(n as Text);
  }
  for (const node of nodes) {
    const parts = splitLinks(node.data);
    if (!parts.some((p) => p.kind !== 'text')) continue;
    const frag = doc.createDocumentFragment();
    for (const p of parts) {
      if (p.kind === 'text') {
        frag.append(p.value);
        continue;
      }
      const a = doc.createElement('a');
      a.textContent = p.value;
      if (p.kind === 'task') {
        a.setAttribute('href', taskRefPath(p.value));
      } else {
        a.setAttribute('href', p.value);
        a.setAttribute('target', '_blank');
        a.setAttribute('rel', 'noopener noreferrer');
      }
      frag.append(a);
    }
    node.replaceWith(frag);
  }
  return doc.body.innerHTML;
}

/**
 * The in-app path of a task link clicked inside rendered HTML, or null —
 * for hosts of [innerHTML] that route such clicks instead of reloading.
 */
export function taskRefLinkTarget(event: Event): string | null {
  const a = (event.target as Element | null)?.closest?.('a');
  const href = a?.getAttribute('href') ?? '';
  return href.startsWith('/task/') ? href : null;
}
