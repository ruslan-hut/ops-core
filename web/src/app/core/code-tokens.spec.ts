import { CodeToken, codeTokens, isBslLang } from './code-tokens';

function kinds(tokens: CodeToken[]): string[] {
  return tokens.filter((t) => t.text.trim()).map((t) => `${t.kind}:${t.text.trim()}`);
}

describe('codeTokens', () => {
  const listing = [
    '#Если Сервер Тогда',
    '&НаСервере',
    'Процедура Тест(Знач Параметр) Экспорт // пояснение',
    '\tТекст = "Сказал ""да""";',
    '\tДата = \'20250101\';',
    '\tЕсли Параметр > 10.5 Тогда',
    '\t\tВозврат;',
    '\tКонецЕсли;',
    'КонецПроцедуры',
    '#КонецЕсли',
  ].join('\n');

  it('gives the listing back unchanged when joined', () => {
    expect(codeTokens('bsl', listing).map((t) => t.text).join('')).toBe(listing);
  });

  it('marks keywords, strings, comments, numbers and directives', () => {
    const k = kinds(codeTokens('bsl', listing));
    expect(k).toContain('meta:#Если Сервер Тогда');
    expect(k).toContain('meta:&НаСервере');
    expect(k).toContain('keyword:Процедура');
    expect(k).toContain('keyword:Знач');
    expect(k).toContain('keyword:Экспорт');
    expect(k).toContain('comment:// пояснение');
    expect(k).toContain('string:"Сказал ""да"""');
    expect(k).toContain("string:'20250101'");
    expect(k).toContain('number:10.5');
    expect(k).toContain('keyword:КонецПроцедуры');
    expect(k).not.toContain('keyword:Тест');
  });

  it('is case-insensitive and knows the English keywords', () => {
    const k = kinds(codeTokens('1c', 'IF x THEN Return; ENDIF'));
    expect(k).toEqual(['keyword:IF', 'plain:x', 'keyword:THEN', 'keyword:Return', 'plain:;', 'keyword:ENDIF']);
  });

  it('does not read a slash or quote inside a string as a comment', () => {
    const k = kinds(codeTokens('bsl', 'А = "http://x"; // ok'));
    expect(k).toContain('string:"http://x"');
    expect(k).toContain('comment:// ok');
  });

  it('keeps a word that only contains a keyword plain', () => {
    expect(kinds(codeTokens('bsl', 'ЕслиНет = Истина'))).toEqual(['plain:ЕслиНет =', 'keyword:Истина']);
  });

  it('leaves other languages as one plain token', () => {
    expect(codeTokens('go', 'if x {}')).toEqual([{ kind: 'plain', text: 'if x {}' }]);
    expect(isBslLang('BSL')).toBeTrue();
    expect(isBslLang('sql')).toBeFalse();
  });
});
