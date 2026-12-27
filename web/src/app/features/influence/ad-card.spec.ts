import { num, parseHandle } from './ad-card.component';

describe('ad card input readers', () => {
  it('reads numbers the way the pult types them', () => {
    expect(num('1 170')).toBe(1170);
    expect(num('1 170,5')).toBe(1170.5);
    expect(num('')).toBeUndefined();
    expect(num('abc')).toBeUndefined();
    expect(num(0)).toBe(0);
  });

  it('takes a nick out of what is pasted', () => {
    expect(parseHandle('@Nails.By_Olena')).toBe('nails.by_olena');
    expect(parseHandle('https://www.instagram.com/olena.pro/?hl=uk')).toBe('olena.pro');
    expect(parseHandle('  ')).toBe('');
  });
});
