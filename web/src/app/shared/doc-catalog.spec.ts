import { DocumentMeta } from '../state/documents.store';
import { WikiIndexEntry } from '../state/wiki.store';
import { WikiRubric } from './wiki-rubrics';
import {
  HANDBOOK, SHELF_DEPT, SHELF_PROJECTS, buildEntries, cleanTitle, contentQuery, filterEntries, foldRows,
  groupByShelf, hitsServe, mergeContentHits, normText, onShelf, rankRows, rubricShelves, shelfCase, shelfOf, shelvesOf,
  snippetParts, splitVariant, typeOf,
} from './doc-catalog';

let n = 0;
function doc(over: Partial<DocumentMeta> = {}): DocumentMeta {
  n++;
  return {
    id: `DC${n}`, title: `Doc ${n}`, kind: 'document', lang: 'uk', status: 'manual',
    createdAt: '2026-11-01T00:00:00Z', updatedAt: '2026-11-02T00:00:00Z', ...over,
  };
}

function register(title: string, pos: number, section: string): DocumentMeta {
  return doc({
    title, status: 'link_only',
    source: { url: `https://www.notion.so/x-${String(pos).padStart(32, '0')}`, provider: 'notion', normKey: `notion:${pos}` },
    graph: { docType: 'train', catalog: { pos, section } },
  });
}

const handbook: WikiIndexEntry[] = [
  { slug: 'ops-guide', order: 1, icon: 'menu_book', title: 'Як працювати в OpsCore', subtitle: 'Задачі', summary: '' } as WikiIndexEntry,
];

const lenses = { inMyDepartment: (u: string) => u === 'MKT' || u === 'SMM' };
const all = { shelf: '', q: '', type: '', source: '', contentOnly: false };

describe('doc-catalog', () => {
  it('cleanTitle drops emoji the UI never renders', () => {
    expect(cleanTitle('\u{1F381} Велком Бокс — Регламент')).toBe('Велком Бокс — Регламент');
    expect(cleanTitle(`${String.fromCodePoint(0x26a0, 0xfe0f)} Інструкція з запуску`)).toBe('Інструкція з запуску');
  });

  it('cleanTitle keeps symbols that are not emoji', () => {
    expect(cleanTitle('Dark\u2122 Base \u00A9 2026')).toBe('Dark\u2122 Base \u00A9 2026');
  });

  it('a rubric shows one spelling, its first document\'s, and is never lower-case first', () => {
    const entries = buildEntries([doc({ rubric: '\u043f\u0440\u043e\u0434\u0430\u0436\u0456' }), register('A', 9, '\u041f\u0420\u041e\u0414\u0410\u0416\u0406')], []);
    expect(new Set(entries.map((e) => e.shelf.label))).toEqual(new Set(['\u041f\u0440\u043e\u0434\u0430\u0436\u0456']));
    expect(shelvesOf(entries).length).toBe(1);
  });

  it('two documents with the same version number are not folded together', () => {
    const rows = foldRows(buildEntries([register('X (v1)', 1, 'S'), register('X (v1)', 2, 'S'), register('X (v2)', 3, 'S')], []));
    expect(rows.length).toBe(3);
    expect(rows.every((r) => r.variants.length === 0)).toBeTrue();
  });

  it('normText folds case, apostrophes and ё', () => {
    expect(normText("Об’єкт  Ревʼю 'Ёлка'")).toBe('обєкт ревю елка');
  });

  it('shelfCase puts a capitalised register section in sentence case, abbreviations kept', () => {
    expect(shelfCase('МЕТОДИЧКИ ТА ІНСТРУКЦІЇ ПРОДАЖІВ / CRM')).toBe('Методички та інструкції продажів / CRM');
    expect(shelfCase('НАВЧАННЯ, АДАПТАЦІЯ, ОНБОРДИНГ')).toBe('Навчання, адаптація, онбординг');
    expect(shelfCase('Регламенти B2B')).toBe('Регламенти B2B');
  });

  it('splitVariant reads language and version suffixes', () => {
    expect(splitVariant('DARK PRO BASE (UA)')).toEqual({ base: 'DARK PRO BASE', variant: 'UA' });
    expect(splitVariant('DARK IRON GEL (eng)')).toEqual({ base: 'DARK IRON GEL', variant: 'ENG' });
    expect(splitVariant('BASE (UA')).toEqual({ base: 'BASE', variant: 'UA' });
    expect(splitVariant('Відео-інструкції (V2)')).toEqual({ base: 'Відео-інструкції', variant: 'v2' });
    expect(splitVariant('Методичка CRM (v1–v4)').variant).toBe('v1–v4');
    expect(splitVariant('DARK TOP COAT (камуфлюючі топи)').variant).toBe('');
    expect(splitVariant('(UA)').variant).toBe('');
  });

  it('typeOf reads the graph card, then the category, then the kind', () => {
    expect(typeOf(doc({ graph: { docType: 'reg' } }))).toBe('reg');
    expect(typeOf(doc({ graph: { docType: 'weird' } }))).toBe('other');
    expect(typeOf(doc({ category: 'instruction' }))).toBe('instr');
    expect(typeOf(doc({ kind: 'diagram' }))).toBe('flow');
    expect(typeOf(doc())).toBe('');
  });

  it('shelfOf: a rubric set by hand, else the register section, else the type', () => {
    expect(shelfOf(doc({ rubric: 'Склад', graph: { catalog: { pos: 3, section: 'БАЗИ ЗНАНЬ' } } })).label).toBe('Склад');
    expect(shelfOf(register('X', 3, 'БАЗИ ЗНАНЬ')).label).toBe('Бази знань');
    expect(shelfOf(doc({ graph: { docType: 'reg' } })).labelKey).toBe('regulations');
    expect(shelfOf(doc({ category: 'brief' })).labelKey).toBe('projectMaterials');
    expect(shelfOf(doc()).labelKey).toBe('other');
    // A rubric spelled like a register section shares its shelf.
    expect(shelfOf(doc({ rubric: 'бази знань' })).key).toBe(shelfOf(register('Y', 4, 'БАЗИ ЗНАНЬ')).key);
  });

  it('orders the index: handbook, operational types, the register by position, the rest', () => {
    const entries = buildEntries([
      doc({ category: 'brief' }),
      register('Онбординг', 143, 'НАВЧАННЯ, АДАПТАЦІЯ, ОНБОРДИНГ'),
      register('База знань', 1, 'БАЗИ ЗНАНЬ'),
      doc({ graph: { docType: 'reg' } }),
      doc({ rubric: 'Свій розділ' }),
    ], handbook);
    expect(shelvesOf(entries).map((s) => s.shelf.labelKey || s.shelf.label)).toEqual([
      HANDBOOK, 'regulations', 'Бази знань', 'Навчання, адаптація, онбординг', 'Свій розділ', 'projectMaterials',
    ]);
  });

  it('folds numbered versions by the title, languages never', () => {
    const entries = buildEntries([
      register('Base (UA)', 1, 'S'), register('Base (PL)', 2, 'S'),
      register('Guide (v2)', 4, 'S'), register('Guide (v1)', 3, 'S'),
    ], []);
    const rows = foldRows(entries);
    expect(rows.map((r) => r.title)).toEqual(['Base (UA)', 'Base (PL)', 'Guide']);
    expect(rows[2].variants.map((v) => v.variant)).toEqual(['v1', 'v2']);
  });

  describe('language versions', () => {
    // Titles that say nothing in common: only the link makes them one.
    const linked = () => buildEntries([
      doc({ id: 'cz', title: 'Zaklad (CZ)', lang: 'cs', versionIds: ['ua', 'en'] }),
      doc({ id: 'en', title: 'Base', lang: 'en', versionIds: ['cz', 'ua'], graph: { docType: 'train', catalog: { pos: 9, section: 'S' } } }),
      doc({ id: 'ua', title: 'База (UA', lang: 'uk', versionIds: ['cz', 'en'], graph: { docType: 'train', catalog: { pos: 5, section: 'S' } } }),
      register('First', 4, 'S'), register('Last', 6, 'S'),
    ], []);

    it('make one row under the Ukrainian one, on its shelf and in its place', () => {
      const entries = linked();
      const rows = foldRows(entries);
      expect(rows.map((r) => r.title)).toEqual(['First', 'База', 'Last']);
      expect(rows[1].primary.id).toBe('ua');
      expect(rows[1].variants.map((v) => v.variant)).toEqual(['UA', 'EN', 'CZ']);
      const shelves = shelvesOf(entries);
      expect(shelves.length).toBe(1);
      expect(shelves[0].count).toBe(3);
    });

    it('any version found brings the whole row', () => {
      const rows = rankRows(filterEntries(linked(), { ...all, q: 'zaklad' }, lenses), 'zaklad');
      expect(rows.length).toBe(1);
      expect(rows[0].primary.id).toBe('ua');
      expect(rows[0].variants.length).toBe(3);
    });

    it('a content hit in one version shows its passage on the row', () => {
      const entries = linked();
      const rows = mergeContentHits([], entries, [{ id: 'cz', snippet: 'text', marks: [] }]);
      expect(rows.length).toBe(1);
      expect(rows[0].primary.id).toBe('ua');
      expect(rows[0].snippet).toEqual([{ text: 'text', mark: false }]);
    });

    it('without a Ukrainian one the next language in order leads', () => {
      const rows = foldRows(buildEntries([
        doc({ id: 'a', title: 'A', lang: 'ru', versionIds: ['b', 'c'] }),
        doc({ id: 'b', title: 'B', lang: 'cs', versionIds: ['a', 'c'] }),
        doc({ id: 'c', title: 'C', lang: 'pl', versionIds: ['a', 'b'] }),
      ], []));
      expect(rows.map((r) => r.primary.id)).toEqual(['c']);
      expect(rows[0].variants.map((v) => v.variant)).toEqual(['PL', 'CZ', 'RU']);
    });

    it('a version that is gone from the list is dropped, and a lone one is plain', () => {
      const rows = foldRows(buildEntries([doc({ id: 'a', title: 'A (UA)', versionIds: ['gone'] })], []));
      expect(rows[0].title).toBe('A (UA)');
      expect(rows[0].variants).toEqual([]);
    });
  });

  it('search matches every word across title, aliases and summary', () => {
    const entries = buildEntries([
      doc({ title: 'Інструкція по роботі з Рефаундами', summary: 'повернення коштів' }),
      doc({ title: 'Звіт', graph: { docType: 'report', aliases: ['Контроль вигрузок'] } }),
      doc({ title: 'Інше' }),
    ], handbook);
    expect(filterEntries(entries, { ...all, q: 'повернення КОШТІВ' }, lenses).map((e) => e.title)).toEqual(['Інструкція по роботі з Рефаундами']);
    expect(filterEntries(entries, { ...all, q: 'вигрузок' }, lenses).map((e) => e.title)).toEqual(['Звіт']);
    expect(filterEntries(entries, { ...all, q: 'opscore' }, lenses).map((e) => e.id)).toEqual(['hb:ops-guide']);
  });

  it('filters by lens, type, source and content', () => {
    const entries = buildEntries([
      doc({ title: 'Відділу', ownerUnitId: 'SMM', access: 'department' }),
      doc({ title: 'Чужого відділу', ownerUnitId: 'SALES' }),
      doc({ title: 'Проєкту', projectIds: ['p1'], access: 'project', category: 'brief' }),
      register('Лише посилання', 5, 'БАЗИ ЗНАНЬ'),
    ], handbook);
    const titles = (f: Partial<typeof all>) => filterEntries(entries, { ...all, ...f }, lenses).map((e) => e.title);
    expect(titles({ shelf: SHELF_DEPT })).toEqual(['Відділу']);
    expect(titles({ shelf: SHELF_PROJECTS })).toEqual(['Проєкту']);
    expect(titles({ type: 'brief' })).toEqual(['Проєкту']);
    expect(titles({ source: 'notion' })).toEqual(['Лише посилання']);
    expect(titles({ contentOnly: true, shelf: 'r:бази знань' })).toEqual([]);
    expect(titles({ shelf: HANDBOOK })).toEqual(['Як працювати в OpsCore']);
  });

  it('an external entry opens its source; the rest open in the portal', () => {
    const [ext, own] = buildEntries([register('A', 1, 'S'), doc({ title: 'B' })], []);
    expect(ext.external).toBeTrue();
    expect(ext.url).toContain('notion.so');
    expect(own.external).toBeFalse();
    expect(own.link).toEqual(['/wiki/doc', own.id]);
  });

  it('ranks title matches ahead of matches elsewhere, groups by shelf in index order', () => {
    const entries = buildEntries([
      doc({ title: 'Про бартер', summary: 'склад' }),
      doc({ title: 'Склад та операції', graph: { docType: 'reg' } }),
    ], []);
    expect(rankRows(entries, 'склад').map((r) => r.title)).toEqual(['Склад та операції', 'Про бартер']);
    expect(groupByShelf(entries).map((g) => g.shelf.labelKey)).toEqual(['regulations', 'other']);
  });

  describe('content search', () => {
    const hit = (id: string, snippet = `text of ${id}`, marks: [number, number][] = [[0, 4]]) => ({ id, snippet, marks });

    it('asks only from three characters, normalised', () => {
      expect(contentQuery('  аб ')).toBe('');
      expect(contentQuery('п\u2019я')).toBe('');
      expect(contentQuery('  Акт   ПОВЕРНЕННЯ ')).toBe('акт повернення');
      expect(contentQuery('Ёлка')).toBe('елка');
    });

    it('lets earlier hits stand only for a narrowing of their query', () => {
      expect(hitsServe('регл', 'регламент')).toBeTrue();
      expect(hitsServe('акт', 'акт повернення')).toBeTrue();
      expect(hitsServe('регламент', 'оплата')).toBeFalse();
      expect(hitsServe('регламент', 'регл')).toBeFalse();
      expect(hitsServe('', 'регламент')).toBeFalse();
      expect(hitsServe('регл', '')).toBeFalse();
    });

    it('cuts a snippet at its marks, whatever order or overlap they come in', () => {
      expect(snippetParts('Оформити акт повернення', [[9, 12], [13, 23]])).toEqual([
        { text: 'Оформити ', mark: false }, { text: 'акт', mark: true }, { text: ' ', mark: false },
        { text: 'повернення', mark: true },
      ]);
      expect(snippetParts('abcdef', [[2, 4], [0, 3]])).toEqual([
        { text: 'abc', mark: true }, { text: 'd', mark: true }, { text: 'ef', mark: false },
      ]);
      expect(snippetParts('abc', [[1, 99], [5, 6]])).toEqual([{ text: 'a', mark: false }, { text: 'bc', mark: true }]);
      expect(snippetParts('abc', [])).toEqual([{ text: 'abc', mark: false }]);
    });

    const entries = buildEntries([
      doc({ id: 'R1', title: 'Регламент повернень' }),
      doc({ id: 'B1', title: 'Бартер', graph: { docType: 'reg' } }),
      doc({ id: 'O1', title: 'Оплата рахунків', graph: { docType: 'reg' } }),
      doc({ id: 'V1', title: 'Стандарт сервісу (UA)', lang: 'uk', versionIds: ['V2'], graph: { docType: 'reg' } }),
      doc({ id: 'V2', title: 'Стандарт сервісу (PL)', lang: 'pl', versionIds: ['V1'], graph: { docType: 'reg' } }),
      doc({ id: 'X1', title: 'Інша полиця', graph: { docType: 'train' } }),
    ], handbook);
    const pool = filterEntries(entries, all, lenses);
    const byCard = rankRows(filterEntries(entries, { ...all, q: 'повернен' }, lenses), 'повернен');

    it('adds what the content found under what the cards found, best hit first', () => {
      const rows = mergeContentHits(byCard, pool, [hit('O1'), hit('R1'), hit('B1')]);
      expect(rows.map((r) => r.primary.id)).toEqual(['R1', 'O1', 'B1']);
      expect(rows[0]).toBe(byCard[0]);
      expect(rows[0].snippet).toBeUndefined();
      expect(rows[1].snippet).toEqual([{ text: 'text', mark: true }, { text: ' of O1', mark: false }]);
    });

    it('keeps to the pool: another shelf, a filtered-out or unknown document, the handbook', () => {
      const shelfPool = filterEntries(entries, { ...all, shelf: 't:regulations' }, lenses);
      const rows = mergeContentHits([], shelfPool, [hit('X1'), hit('hb:ops-guide'), hit('GONE'), hit('B1')]);
      expect(rows.map((r) => r.primary.id)).toEqual(['B1']);
    });

    it('folds variants found together into one row placed and cut by its best hit', () => {
      const rows = mergeContentHits(byCard, pool, [hit('B1'), hit('V2', 'PL passage'), hit('V1', 'UA passage')]);
      expect(rows.map((r) => r.title)).toEqual(['Регламент повернень', 'Бартер', 'Стандарт сервісу']);
      const folded = rows[2];
      expect(folded.variants.map((v) => v.variant)).toEqual(['UA', 'PL']);
      expect(folded.snippet?.map((p) => p.text).join('')).toBe('PL passage');
    });

    it('never gives two rows one key', () => {
      const rows = mergeContentHits(byCard, pool, [hit('V1'), hit('V2'), hit('O1')]);
      expect(new Set(rows.map((r) => r.key)).size).toBe(rows.length);
      expect(rows.slice(byCard.length).every((r) => r.key.startsWith('c|'))).toBeTrue();
    });

    it('with no hits is the cards\' result as it was', () => {
      expect(mergeContentHits(byCard, pool, [])).toEqual(byCard);
    });
  });

  describe('wiki sections', () => {
    const rubric = (id: string, title: string, order: number, parentId?: string, createdBy = 'root@x'): WikiRubric =>
      ({ id, title, order, parentId, createdBy, createdAt: '', updatedAt: '' });
    const rubrics = [
      rubric('WR2', 'Продажі', 2, undefined, 'sales@x'),
      rubric('WR1', 'Бази знань', 1),
      rubric('WR11', 'Склад', 1, 'WR1', 'chief@x'),
      rubric('WR12', 'Анкети', 2, 'WR1'),
      rubric('WR3', 'Порожній', 3, undefined, 'chief@x'),
    ];

    it('files a document by its section, a register section by a top-level name, the rest as before', () => {
      const shelves = rubricShelves(rubrics);
      expect(shelfOf(doc({ rubricId: 'WR11' }), shelves)).toEqual(jasmine.objectContaining({
        key: 'w:WR11', label: 'Склад', parent: 'w:WR1', path: 'Бази знань / Склад',
      }));
      expect(shelfOf(register('X', 3, 'БАЗИ ЗНАНЬ'), shelves).key).toBe('w:WR1');
      expect(shelfOf(doc({ rubric: 'продажі' }), shelves).key).toBe('w:WR2');
      // A section gone from the tree leaves the document to the fallbacks.
      expect(shelfOf(doc({ rubricId: 'WRgone', graph: { docType: 'reg' } }), shelves).labelKey).toBe('regulations');
      expect(shelfOf(register('Y', 4, 'МЕТОДИЧКИ'), shelves).key).toBe('r:методички');
    });

    it('lists the tree in its order, a section with its subsections, ahead of the register', () => {
      const entries = buildEntries([
        doc({ rubricId: 'WR11' }), doc({ rubricId: 'WR12' }), doc({ rubricId: 'WR12' }),
        doc({ rubricId: 'WR2' }), register('Онбординг', 143, 'НАВЧАННЯ'), doc({ graph: { docType: 'reg' } }),
      ], handbook, rubrics);
      expect(shelvesOf(entries, rubrics).map((s) => [s.shelf.labelKey || s.shelf.label, s.depth, s.count])).toEqual([
        [HANDBOOK, 0, 1], ['regulations', 0, 1],
        ['Бази знань', 0, 3], ['Склад', 1, 1], ['Анкети', 1, 2], ['Продажі', 0, 1],
        ['Навчання', 0, 1],
      ]);
    });

    it('lists an empty section only to whom it is shown, with its parent', () => {
      const entries = buildEntries([doc({ rubricId: 'WR2' })], [], rubrics);
      const mine = (r: WikiRubric) => r.createdBy === 'chief@x';
      expect(shelvesOf(entries, rubrics).map((s) => s.shelf.label)).toEqual(['Продажі']);
      expect(shelvesOf(entries, rubrics, mine).map((s) => [s.shelf.label, s.depth, s.count])).toEqual([
        ['Бази знань', 0, 0], ['Склад', 1, 0], ['Продажі', 0, 1], ['Порожній', 0, 0],
      ]);
    });

    it('a section\'s shelf holds its subsections\' documents; search reads the section name', () => {
      const entries = buildEntries([doc({ rubricId: 'WR11', title: 'Залишки' }), doc({ rubricId: 'WR1' })], [], rubrics);
      expect(entries.filter((e) => onShelf(e, 'w:WR1', lenses)).length).toBe(2);
      expect(entries.filter((e) => onShelf(e, 'w:WR11', lenses)).length).toBe(1);
      expect(filterEntries(entries, { ...all, q: 'бази склад' }, lenses).map((e) => e.title)).toEqual(['Залишки']);
      expect(groupByShelf(entries).map((g) => g.shelf.key)).toEqual(['w:WR1', 'w:WR11']);
    });
  });
});
