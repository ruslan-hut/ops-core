import { PaymentRequestFile } from './models';
import { ArchiveFile, ArchiveView, archiveHoldsSend, archivePending, fileMark, hasArchive, pickedIndex, sourceNames } from './payment-request-archive';

function view(over: Partial<ArchiveView> = {}): ArchiveView {
  return {
    zips: [], files: [], skipped: [], items: [], totals: [], sellers: 0, busy: false,
    progress: { total: 0, done: 0, failed: 0, pending: 0 }, ...over,
  };
}

function file(over: Partial<ArchiveFile> = {}): ArchiveFile {
  return { sha256: 'a'.repeat(64), name: 'IMG_1.jpg', mimeType: 'image/jpeg', sizeBytes: 1, state: 'done', doc: { isDocument: true }, ...over };
}

describe('payment request archive', () => {
  it('marks a file by its most pressing state', () => {
    expect(fileMark(file({ state: 'pending' }))).toBe('reading');
    expect(fileMark(file({ state: 'failed' }))).toBe('failed');
    expect(fileMark(file({ duplicateOf: 'b', check: 'no_total' }))).toBe('duplicate');
    expect(fileMark(file({ doc: { isDocument: false } }))).toBe('notDocument');
    expect(fileMark(file({ check: 'lines_mismatch' }))).toBe('check');
    expect(fileMark(file({ doc: { isDocument: true, type: 'payment' } }))).toBe('payment');
    expect(fileMark(file({ payment: true }))).toBe('payment');
    expect(fileMark(file({ payment: true, state: 'pending' }))).toBe('reading');
    expect(fileMark(file())).toBe('ok');
  });

  it('names the files a line came from', () => {
    const v = view({ files: [file({ sha256: 'x1', name: 'one.jpg' }), file({ sha256: 'x2', name: 'two.pdf' })] });
    expect(sourceNames(v, { name: 'Water', amount: '1.00', currency: 'UAH', files: ['x2', 'x1', 'deadbeef00'] }))
      .toEqual(['two.pdf', 'one.jpg', 'deadbeef']);
  });

  it('finds a laid-out file by its bytes, else by name among the laid-out ones', () => {
    const f = (n: number, name: string, over: Partial<PaymentRequestFile> = {}): PaymentRequestFile =>
      ({ n, name, mimeType: 'application/pdf', sizeBytes: 1, source: 'file', viewable: true, ...over });
    const files = [f(0, 'a.pdf', { sha256: 's0' }), f(1, 'a.pdf', { sha256: 's1', origin: 'auto' }), f(2, 'b.pdf', { sha256: 's2', origin: 'auto' })];
    expect(pickedIndex(files, { sha256: 's2', name: 'a.pdf' })).toBe(2);
    expect(pickedIndex(files, { sha256: 'x', name: 'a.pdf' })).toBe(-1);
    expect(pickedIndex([f(0, 'a.pdf', { origin: 'auto' })], { sha256: 'x', name: 'a.pdf' })).toBe(0);
    expect(pickedIndex([...files, f(3, 'b.pdf', { origin: 'auto' })], { sha256: 'x', name: 'b.pdf.p7s' })).toBe(-1);
    expect(pickedIndex(files, { sha256: 'x', name: 'b.pdf.p7s' })).toBe(2);
    expect(pickedIndex(files, { sha256: 'x', name: '' })).toBe(-1);
    expect(pickedIndex(files, { sha256: 'x', name: 'c.pdf' })).toBe(-1);
    expect(pickedIndex(files, { sha256: 'x', name: 'a.pdf.p7s', origin: 'manual' })).toBe(0);
    expect(pickedIndex(files, { sha256: 'x', name: 'b.pdf', origin: 'manual' })).toBe(-1);
  });

  it('keeps asking while an archive is unpacked, read or not yet seen', () => {
    const zip = [{ id: 'F1', mimeType: 'application/zip' }];
    expect(archivePending(null, [{ id: 'F0', mimeType: 'image/png' }])).toBeFalse();
    expect(archivePending(null, zip)).toBeTrue();
    expect(archivePending(view({ busy: true }), zip)).toBeTrue();
    expect(archivePending(view(), zip)).toBeTrue();
    expect(archivePending(view({ zips: [{ sha256: 's', name: 'a.zip', fileId: 'F1', state: 'done', laid: 3 }] }), zip)).toBeFalse();
  });

  it('follows the reading of attached files, but holds Send only for an archive', () => {
    const pdf = [{ id: 'F0', mimeType: 'application/pdf' }];
    const zip = [...pdf, { id: 'F1', mimeType: 'application/zip' }];
    expect(archivePending(view({ busy: true }), pdf)).toBeTrue();
    expect(archivePending(view(), pdf)).toBeFalse();
    expect(archiveHoldsSend(view({ busy: true }), pdf)).toBeFalse();
    expect(archiveHoldsSend(view({ busy: true }), zip)).toBeTrue();
    expect(archiveHoldsSend(null, zip)).toBeTrue();
  });

  it('shows an archive only with something in it', () => {
    expect(hasArchive(null)).toBeFalse();
    expect(hasArchive(view())).toBeFalse();
    expect(hasArchive(view({ files: [file()] }))).toBeTrue();
  });
});
