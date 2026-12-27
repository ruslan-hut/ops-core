import { PreviewPipe } from './preview.pipe';

describe('PreviewPipe', () => {
  const pipe = new PreviewPipe();
  const list = Array.from({ length: 12 }, (_, i) => i);

  it('cuts a long list to the first 10 rows', () => {
    expect(pipe.transform(list, false)).toEqual(list.slice(0, 10));
  });

  it('returns the whole list when expanded', () => {
    expect(pipe.transform(list, true)).toBe(list);
  });

  it('leaves a short list untouched', () => {
    const short = list.slice(0, 3);
    expect(pipe.transform(short, false)).toBe(short);
  });

  it('honours a custom limit', () => {
    expect(pipe.transform(list, false, 2)).toEqual([0, 1]);
  });
});
