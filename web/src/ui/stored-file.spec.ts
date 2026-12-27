import { isPreviewableImage } from './stored-file';

describe('isPreviewableImage', () => {
  it('shows the picture types every browser renders', () => {
    for (const m of ['image/png', 'image/jpeg', 'image/gif', 'image/webp', 'IMAGE/PNG']) {
      expect(isPreviewableImage(m)).withContext(m).toBeTrue();
    }
  });

  it('keeps HEIC, other files and nothing as files', () => {
    for (const m of ['image/heic', 'application/pdf', 'video/mp4', '', null, undefined]) {
      expect(isPreviewableImage(m)).withContext(String(m)).toBeFalse();
    }
  });
});
