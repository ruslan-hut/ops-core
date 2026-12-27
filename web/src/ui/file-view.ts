/**
 * What the file viewer can show, and the pure work behind it: telling the
 * kinds apart, decoding text, reading delimited tables, rendering Markdown,
 * reading the sections a Word document arrives as.
 * Picture viewing stays with `ds-image-viewer`.
 */

export type FileViewKind = 'text' | 'markdown' | 'table' | 'workbook' | 'document' | 'pdf';

/** Enough of a stored file to decide how to show it. */
export interface FileViewTarget {
  id: string;
  name: string;
  mimeType: string;
  sizeBytes: number;
  /** Where the bytes are read, when a module serves its files itself behind
   *  its own access check (a payment request's invoice); else GET /files/{id}. */
  url?: string;
}

/** Past these the viewer offers the download instead of loading the file into
 *  the tab. `workbook` and `document` mirror files.PreviewMaxBytes on the
 *  server, which stays the authority. */
export const FILE_VIEW_MAX_BYTES: Record<FileViewKind, number> = {
  text: 5 * 1024 * 1024,
  markdown: 5 * 1024 * 1024,
  table: 10 * 1024 * 1024,
  workbook: 25 * 1024 * 1024,
  document: 25 * 1024 * 1024,
  pdf: 50 * 1024 * 1024,
};

/** Rows a delimited file shows, the same as a workbook sheet on the server. */
export const TABLE_MAX_ROWS = 2000;

/** The `accept` of every attachment picker. */
export const FILE_ACCEPT =
  'image/*,video/*,application/pdf,.txt,.log,.md,.markdown,.csv,.tsv,.json,.yml,.yaml,.xlsx,.xlsm,.docx';

const WORKBOOK_MIMES = new Set([
  'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  'application/vnd.ms-excel.sheet.macroenabled.12',
]);

const DOCUMENT_MIME = 'application/vnd.openxmlformats-officedocument.wordprocessingml.document';

function extensionOf(name: string): string {
  const dot = (name ?? '').lastIndexOf('.');
  return dot < 0 ? '' : name.slice(dot + 1).toLowerCase();
}

/** How a stored file is shown, or null when it has no view of its own. Every
 *  plain-text format is stored as text/plain, so the extension tells them
 *  apart; the stored type still decides that it is text at all. */
export function fileViewKind(f: Pick<FileViewTarget, 'name' | 'mimeType'>): FileViewKind | null {
  const mime = (f.mimeType ?? '').toLowerCase();
  if (mime === 'application/pdf') return 'pdf';
  if (WORKBOOK_MIMES.has(mime)) return 'workbook';
  if (mime === DOCUMENT_MIME) return 'document';
  if (mime !== 'text/plain') return null;
  switch (extensionOf(f.name)) {
    case 'md':
    case 'markdown':
      return 'markdown';
    case 'csv':
    case 'tsv':
      return 'table';
    default:
      return 'text';
  }
}

/** A browser's own PDF view is the only one we have, and phones either have
 *  none (Android Chrome) or show just the first page in a frame (iOS Safari). */
export function pdfViewable(): boolean {
  return navigator.pdfViewerEnabled !== false && window.matchMedia('(min-width: 768px)').matches;
}

/** Whether opening this file shows it here, rather than downloading it. */
export function opensInViewer(f: Pick<FileViewTarget, 'name' | 'mimeType'>): boolean {
  const kind = fileViewKind(f);
  return kind !== null && (kind !== 'pdf' || pdfViewable());
}

/** Material Symbols name for a file row. */
export function fileIcon(mime: string, name = ''): string {
  const m = mime || '';
  if (m.startsWith('image/')) return 'image';
  if (m.startsWith('video/')) return 'movie';
  if (m === 'application/pdf') return 'picture_as_pdf';
  if (WORKBOOK_MIMES.has(m.toLowerCase())) return 'table_chart';
  if (m.toLowerCase() === DOCUMENT_MIME) return 'article';
  if (m.startsWith('text/')) return fileViewKind({ name, mimeType: m }) === 'table' ? 'table_chart' : 'description';
  return 'attach_file';
}

/** Text as its bytes mean it. A byte-order mark decides when there is one;
 *  otherwise UTF-8 when it is valid, and Windows-1251 when it isn't: what
 *  1C and a Ukrainian-locale Excel write to CSV. */
export function decodeText(bytes: Uint8Array): string {
  if (bytes[0] === 0xff && bytes[1] === 0xfe) return new TextDecoder('utf-16le').decode(bytes);
  if (bytes[0] === 0xfe && bytes[1] === 0xff) return new TextDecoder('utf-16be').decode(bytes);
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes);
  } catch {
    return new TextDecoder('windows-1251').decode(bytes);
  }
}

/** The delimiter of a line: whichever of the usual ones occurs most outside
 *  quotes. Comma when there is none, the one-column case included. */
function detectDelimiter(line: string): string {
  const counts = new Map<string, number>();
  let quoted = false;
  for (const ch of line) {
    if (ch === '"') quoted = !quoted;
    else if (!quoted && (ch === ',' || ch === ';' || ch === '\t' || ch === '|')) {
      counts.set(ch, (counts.get(ch) ?? 0) + 1);
    }
  }
  let best = ',';
  let most = 0;
  for (const [ch, n] of counts) {
    if (n > most) { best = ch; most = n; }
  }
  return best;
}

export interface ParsedTable {
  rows: string[][];
  truncated: boolean;
}

/** Reads CSV/TSV as RFC 4180 has it: quoted fields may hold delimiters, line
 *  breaks and doubled quotes. Honours Excel's `sep=;` first line. */
export function parseDelimited(input: string, name = '', maxRows = TABLE_MAX_ROWS): ParsedTable {
  let text = input;
  let delimiter: string;
  const sep = /^sep=(.)\r?\n/i.exec(text);
  if (sep) {
    delimiter = sep[1];
    text = text.slice(sep[0].length);
  } else if (extensionOf(name) === 'tsv') {
    delimiter = '\t';
  } else {
    delimiter = detectDelimiter(text.split(/\r?\n/, 1)[0] ?? '');
  }

  const rows: string[][] = [];
  let row: string[] = [];
  let cell = '';
  let quoted = false;
  let i = 0;
  const endRow = () => {
    row.push(cell);
    rows.push(row);
    row = [];
    cell = '';
  };
  while (i < text.length) {
    const ch = text[i];
    if (quoted) {
      if (ch === '"' && text[i + 1] === '"') { cell += '"'; i += 2; continue; }
      if (ch === '"') quoted = false;
      else cell += ch;
      i++;
      continue;
    }
    if (ch === '"' && cell === '') {
      quoted = true;
    } else if (ch === delimiter) {
      row.push(cell);
      cell = '';
    } else if (ch === '\n' || ch === '\r') {
      if (rows.length === maxRows) return { rows, truncated: true };
      endRow();
      if (ch === '\r' && text[i + 1] === '\n') i++;
    } else {
      cell += ch;
    }
    i++;
  }
  if (cell !== '' || row.length > 0) {
    if (rows.length === maxRows) return { rows, truncated: true };
    endRow();
  }
  return { rows, truncated: false };
}

/** Excel's column name for a zero-based index: A, B, … Z, AA. */
export function columnLabel(index: number): string {
  let n = index;
  let out = '';
  do {
    out = String.fromCharCode(65 + (n % 26)) + out;
    n = Math.floor(n / 26) - 1;
  } while (n >= 0);
  return out;
}

/** A cell that reads as a number, which a table lines up to the right. */
export function isNumericCell(cell: string): boolean {
  return /^[-+]?\d[\d\s.,]*%?$/.test(cell);
}

function escapeHtml(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

/**
 * Markdown to HTML, for an `[innerHTML]` binding, whose sanitiser stays the
 * last word. A file comes from whoever attached it, so on top of that:
 * raw HTML in it shows as text, and pictures become links, since loading one
 * would tell a stranger's server who opened the file. Task-list boxes are
 * spans because the sanitiser removes inputs.
 */
export async function renderMarkdown(source: string): Promise<string> {
  const { Marked } = await import('marked');
  const marked = new Marked({
    gfm: true,
    renderer: {
      html: ({ text }) => escapeHtml(text),
      image: ({ href, text }) => `<a href="${escapeHtml(href)}">${escapeHtml(text || href)}</a>`,
      checkbox: ({ checked }) => `<span class="ds-md__check${checked ? ' ds-md__check--on' : ''}"></span> `,
    },
  });
  return marked.parse(source, { async: false });
}

/** One block of a Word document as GET /files/{id}/document reads it: the
 *  wiki's section shape, cut to what the server's reader produces. */
export interface DocSection {
  type: string;
  text?: string;
  items?: string[];
  ordered?: boolean;
  start?: number;
  rows?: string[][];
  header?: boolean;
  src?: string;
  alt?: string;
}

/** The sections a viewer draws. A picture shows only when it came inline in
 *  the answer, so opening a file never loads anything from elsewhere; a type
 *  the viewer doesn't know is left out rather than guessed at. */
export function viewableSections(sections: readonly DocSection[] | null | undefined): DocSection[] {
  return (sections ?? []).filter((s) => {
    switch (s.type) {
      case 'h1': case 'h2': case 'h3': case 'p': case 'quote':
        return !!s.text;
      case 'list':
        return (s.items?.length ?? 0) > 0;
      case 'table':
        return (s.rows?.length ?? 0) > 0;
      case 'image':
        return /^data:image\/(png|jpeg|gif|webp);base64,/i.test(s.src ?? '');
      default:
        return false;
    }
  });
}

/** Where a link inside a rendered file may lead, or null. Files can't link
 *  into the app, and the sanitiser has already defused anything scripted. */
export function externalHref(href: string | null | undefined): string | null {
  return href && /^(https?:|mailto:)/i.test(href) ? href : null;
}
