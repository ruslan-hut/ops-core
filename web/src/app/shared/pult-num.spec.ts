import { parsePultNum } from './pult-num';

describe('parsePultNum', () => {
  const cases: [string, number | null][] = [
    ['', null], ['   ', null], ['abc', null],
    ['32 000', 32000], ['32 000', 32000], ['0,14', 0.14], ['0.14', 0.14],
    ['1.200.000', 1200000], ['32,000.5', 32000.5],
    ['32 тис.', 32000], ['32k', 32000], ['1,5 млн', 1500000], ['32 000 UAH', 32000],
  ];
  for (const [raw, want] of cases) {
    it(`reads «${raw}»`, () => expect(parsePultNum(raw)).toBe(want));
  }
});
