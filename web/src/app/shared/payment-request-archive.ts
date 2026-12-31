/**
 * A payment request's files as the server reads them (T2bab2d7b, T7ce2e7ed):
 * every file of a ZIP archive becomes a file of the request, the model reads
 * those and the ones a person attached, and the server adds up what was
 * bought. Money here is only shown: the sums and totals are the server's, in
 * its strings.
 */
import { PaymentRequestFile } from './models';

export const ZIP_MIME = 'application/zip';

export type AutoFileState = 'pending' | 'done' | 'failed';
export type DocCheck = 'lines_mismatch' | 'no_total' | 'no_amount';

export interface ArchiveZip {
  sha256: string;
  name: string;
  fileId?: string;
  state: 'unpacking' | 'done' | 'refused';
  /** Why the whole archive was refused: corrupt_archive, archive_too_large, too_many_entries, unpacked_too_large. */
  error?: string;
  laid: number;
}

export interface ReceiptDoc {
  isDocument: boolean;
  type?: 'receipt' | 'invoice' | 'waybill' | 'payment' | 'other';
  sellerName?: string;
  sellerCode?: string;
  number?: string;
  dateTime?: string;
  currency?: string;
  total?: string;
}

export interface ArchiveFile {
  sha256: string;
  name: string;
  mimeType: string;
  sizeBytes: number;
  state: AutoFileState;
  /** Set on a file a person attached; absent on one laid out of an archive. */
  origin?: 'manual';
  /** 1C has it as a payment instruction: left out of the list. */
  payment?: boolean;
  /** Why the reading failed (an ai_* code or unreadable). */
  error?: string;
  doc?: ReceiptDoc;
  label?: string;
  check?: DocCheck;
  duplicateOf?: string;
  total?: string;
}

export interface SkippedEntry {
  zip: string;
  name: string;
  reason: string;
}

export interface ArchiveItem {
  name: string;
  quantity?: string;
  amount: string;
  currency: string;
  /** SHA-256 of every file the line came from, first one first. */
  files: string[];
  difference?: boolean;
}

export interface CurrencyTotal {
  currency: string;
  amount: string;
}

export interface ArchiveDelivery {
  state: 'pending' | 'done' | 'refused';
  error?: string;
}

export interface ArchiveView {
  zips: ArchiveZip[];
  files: ArchiveFile[];
  skipped: SkippedEntry[];
  items: ArchiveItem[];
  totals: CurrencyTotal[];
  sellers: number;
  busy: boolean;
  progress: { total: number; done: number; failed: number; pending: number };
  /** How the archives' files went to 1C, and how the list did. */
  delivery?: ArchiveDelivery;
  list?: ArchiveDelivery;
  fromOneC?: boolean;
  /** The request's amount by the archives: set only when everything is read and
   *  the total is in one currency, the one asked for. */
  amount?: string;
}

/** What a file shows as its state, most pressing first. */
export type FileMark = 'reading' | 'failed' | 'payment' | 'duplicate' | 'notDocument' | 'check' | 'ok';

export function fileMark(f: ArchiveFile): FileMark {
  if (f.state === 'pending') return 'reading';
  if (f.state === 'failed') return 'failed';
  if (f.payment || f.doc?.type === 'payment') return 'payment';
  if (f.duplicateOf) return 'duplicate';
  if (!f.doc?.isDocument) return 'notDocument';
  if (f.check) return 'check';
  return 'ok';
}

/** The names of the files a list line came from, by their SHA-256. */
export function sourceNames(view: ArchiveView, item: ArchiveItem): string[] {
  const byHash = new Map(view.files.map((f) => [f.sha256, f.name]));
  return item.files.map((h) => byHash.get(h) ?? h.slice(0, 8));
}

/** A file of the list to show among the request's files. */
export interface FilePick {
  sha256: string;
  name: string;
  origin?: 'manual';
}

/**
 * Where a file of the list stands among the request's files, -1 when it is not
 * there. By its bytes; then by name among the files of its origin, since a
 * .p7s is kept there unpacked, under another hash and without its extension.
 */
export function pickedIndex(files: readonly PaymentRequestFile[], pick: FilePick): number {
  const bySha = pick.sha256 ? files.findIndex((f) => f.sha256 === pick.sha256) : -1;
  if (bySha >= 0 || !pick.name) return bySha;
  const name = pick.name.replace(/\.p7s$/i, '');
  let match = -1;
  for (const [index, file] of files.entries()) {
    if ((file.origin === 'auto') !== (pick.origin !== 'manual')) continue;
    if (file.name !== name && file.name !== pick.name) continue;
    if (match !== -1) return -1;
    match = index;
  }
  if (match === -1) return -1;
  const candidate = files[match];
  if (pick.sha256 && candidate.sha256 && (name === pick.name || candidate.name !== name)) return -1;
  return match;
}

/** Whether the form should keep asking: a file still being read, or an archive not seen yet. */
export function archivePending(view: ArchiveView | null, files: readonly { id: string; mimeType: string }[]): boolean {
  if (view?.busy) return true;
  const zips = files.filter((f) => f.mimeType === ZIP_MIME);
  return zips.some((z) => !view?.zips.some((k) => k.fileId === z.id));
}

/** Whether Send waits for the reading: only a draft with an archive does. */
export function archiveHoldsSend(view: ArchiveView | null, files: readonly { id: string; mimeType: string }[]): boolean {
  return files.some((f) => f.mimeType === ZIP_MIME) && archivePending(view, files);
}

/** Whether there is anything read, or being read, to show. */
export function hasArchive(view: ArchiveView | null): view is ArchiveView {
  return !!view && (view.zips.length > 0 || view.files.length > 0);
}
