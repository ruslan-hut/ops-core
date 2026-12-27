import { decorateRefs, findRefs, nameRefs } from './audit-refs';

const A = '8f1c2d3e-0000-4000-8000-00000000000a';
const B = '8F1C2D3E-0000-4000-8000-00000000000B';

describe('audit refs', () => {
  it('finds references the way the server does', () => {
    expect(findRefs(`Поставщик Catalog.Контрагенты:${A}, провёл User:${B}.`))
      .toEqual([`Catalog.Контрагенты:${A}`, `User:${B.toLowerCase()}`]);
    expect(findRefs(`\`Catalog.Склады:${A}\`,\`Catalog.Склады:${A}\``)).toEqual([`Catalog.Склады:${A}`]);
    expect(findRefs('Document.ПриходнаяНакладная.МодульОбъекта:123')).toEqual([]);
    expect(findRefs(`Enum.ВидыОпераций:${A}`)).toEqual([]);
    expect(findRefs(`xCatalog.Склады:${A}`)).toEqual([]);
    expect(findRefs(`Catalog.Склады:${A}ab`)).toEqual([]);
    expect(findRefs(null)).toEqual([]);
  });

  it('puts names into text, never into an attribute, escaping them', () => {
    const names = new Map([[`Catalog.Контрагенты:${A}`, 'ТОВ <Постачальник>']]);
    const html = `<p>См. <code>Catalog.Контрагенты:${A}</code> и User:${B}</p><a href="Catalog.Контрагенты:${A}">x</a>`;
    const out = decorateRefs(html, names);
    expect(out).toContain(`<code><span class="ds-ref" title="Catalog.Контрагенты:${A}">ТОВ &lt;Постачальник&gt;</span></code>`);
    expect(out).toContain(`User:${B}`);
    expect(out).toContain(`href="Catalog.Контрагенты:${A}"`);
    expect(decorateRefs(html, new Map())).toBe(html);
  });

  it('names plain text', () => {
    expect(nameRefs(`склад Catalog.Склады:${A}`, new Map([[`Catalog.Склады:${A}`, 'Основний']]))).toBe('склад Основний');
  });
});
