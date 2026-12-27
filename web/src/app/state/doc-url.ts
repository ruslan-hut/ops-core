/**
 * Canonical document-URL normalization — mirrors the server's
 * documents.NormalizeURL (api/internal/documents/norm.go). Keep the two in
 * sync: the client uses the same normKey to match matrix links onto
 * imported documents that the server uses for duplicate detection.
 */

export type DocProvider =
  | 'notion' | 'gdoc' | 'gdrive' | 'gsheet' | 'gslide' | 'miro' | 'other';

export interface NormalizedDocUrl {
  provider: DocProvider;
  key: string;
  fetchable: boolean;
}

const NOTION_HEX = /([0-9a-fA-F]{32})$/;
const NOTION_UUID = /([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})$/;

export function normalizeDocUrl(raw: string): NormalizedDocUrl | null {
  let u: URL;
  try {
    u = new URL(raw.trim());
  } catch {
    return null;
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:' || !u.hostname) return null;
  const host = u.hostname.toLowerCase();
  const path = u.pathname;

  const isNotion = host === 'notion.so' || host === 'www.notion.so'
    || host === 'notion.com' || host.endsWith('.notion.com') || host.endsWith('.notion.site');
  if (isNotion) {
    const id = notionPageId(path)
      || notionPageId(u.searchParams.get('p') ?? '')
      || notionPageId(u.searchParams.get('page_id') ?? '');
    if (id) return { provider: 'notion', key: `notion:${id}`, fetchable: true };
  } else if (host === 'docs.google.com') {
    let id = googlePathId(path, '/document/d/');
    if (id) return { provider: 'gdoc', key: `gdoc:${id}`, fetchable: true };
    id = googlePathId(path, '/spreadsheets/d/');
    if (id) return { provider: 'gsheet', key: `gsheet:${id}`, fetchable: false };
    id = googlePathId(path, '/presentation/d/');
    if (id) return { provider: 'gslide', key: `gslide:${id}`, fetchable: false };
  } else if (host === 'drive.google.com') {
    const id = googlePathId(path, '/file/d/') || u.searchParams.get('id') || '';
    if (id) return { provider: 'gdrive', key: `gdrive:${id}`, fetchable: true };
  } else if (host === 'miro.com' || host === 'www.miro.com') {
    const id = miroBoardId(path);
    if (id) return { provider: 'miro', key: `miro:${id}`, fetchable: true };
  }
  return { provider: 'other', key: `other:${genericKey(u)}`, fetchable: false };
}

function notionPageId(path: string): string {
  const p = path.replace(/\/+$/, '');
  const uuid = NOTION_UUID.exec(p);
  if (uuid) return uuid[1].toLowerCase().replaceAll('-', '');
  const hex = NOTION_HEX.exec(p);
  if (hex) return hex[1].toLowerCase();
  return '';
}

function googlePathId(path: string, prefix: string): string {
  const i = path.indexOf(prefix);
  if (i < 0) return '';
  let rest = path.slice(i + prefix.length);
  const j = rest.indexOf('/');
  if (j >= 0) rest = rest.slice(0, j);
  return rest;
}

function miroBoardId(path: string): string {
  const prefix = '/app/board/';
  const i = path.indexOf(prefix);
  if (i < 0) return '';
  let rest = path.slice(i + prefix.length).replace(/\/+$/, '');
  const j = rest.indexOf('/');
  if (j >= 0) rest = rest.slice(0, j);
  return rest;
}

/** Lowercase scheme+host, path without trailing slash, query minus
 *  tracking params (sorted like Go's url.Values.Encode), no fragment. */
function genericKey(u: URL): string {
  const params: [string, string][] = [];
  u.searchParams.forEach((v, k) => {
    if (k.startsWith('utm_') || k === 'usp') return;
    params.push([k, v]);
  });
  params.sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0));
  // encodeURIComponent leaves space as %20 while Go's url.Values.Encode
  // writes + — normalise to + so both sides produce identical keys.
  const enc = (s: string) => encodeURIComponent(s).replaceAll('%20', '+');
  const q = params.map(([k, v]) => `${enc(k)}=${enc(v)}`).join('&');
  let key = `${u.protocol}//${u.host.toLowerCase()}${u.pathname.replace(/\/+$/, '')}`;
  if (q) key += `?${q}`;
  return key;
}
