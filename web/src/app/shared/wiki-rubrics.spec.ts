import { WikiRubric, moveOrder, rubricErrorKey, rubricOptions, rubricPath, rubricTree, rubricsInOrder } from './wiki-rubrics';

const rubric = (id: string, title: string, order: number, parentId?: string, createdBy = 'root@x'): WikiRubric =>
  ({ id, title, order, parentId, createdBy, createdAt: '', updatedAt: '' });

const list = [
  rubric('B', 'Продажі', 3, undefined, 'sales@x'),
  rubric('A', 'Маркетинг', 1, undefined, 'chief@x'),
  rubric('A2', 'SMM', 2, 'A', 'chief@x'),
  rubric('A1', 'Бренд', 1, 'A'),
  rubric('C', 'Інструкції', 2),
  rubric('X1', 'Сирота', 1.5, 'gone'),
];

describe('wiki-rubrics', () => {
  it('builds the tree in order, a tie settled by name, an orphan at the top', () => {
    expect(rubricTree(list).map((n) => [n.rubric.id, n.children.map((c) => c.id)])).toEqual([
      ['A', ['A1', 'A2']], ['X1', []], ['C', []], ['B', []],
    ]);
    const tie = [rubric('P', 'Продажі', 1), rubric('I', 'Інструкції', 1)];
    expect(rubricTree(tie).map((n) => n.rubric.id)).toEqual(['I', 'P']);
    expect(rubricsInOrder(list).map((r) => r.id)).toEqual(['A', 'A1', 'A2', 'X1', 'C', 'B']);
  });

  it('names a subsection by its path', () => {
    expect(rubricPath(list[2], list)).toBe('Маркетинг / SMM');
    expect(rubricPath(list[1], list)).toBe('Маркетинг');
  });

  it('offers the sections one may file into, and keeps the current one', () => {
    const mine = (r: WikiRubric) => r.createdBy === 'chief@x';
    expect(rubricOptions(list, mine)).toEqual([
      { value: 'A', label: 'Маркетинг' }, { value: 'A2', label: 'Маркетинг / SMM' },
    ]);
    expect(rubricOptions(list, mine, 'C').map((o) => o.value)).toEqual(['A', 'A2', 'C']);
  });

  it('moves a section between its neighbours without renumbering them', () => {
    expect(moveOrder(list, 'C', -1)).toBe(1.25);
    expect(moveOrder(list, 'X1', -1)).toBe(0);
    expect(moveOrder(list, 'A', -1)).toBeNull();
    expect(moveOrder(list, 'B', 1)).toBeNull();
    expect(moveOrder(list, 'A', 1)).toBe(1.75);
    expect(moveOrder(list, 'C', 1)).toBe(4);
    expect(moveOrder(list, 'A1', 1)).toBe(3);
    expect(moveOrder(list, 'gone', 1)).toBeNull();
  });

  it('names a section endpoint\'s errors, the access ones by the documents\' copy', () => {
    expect(rubricErrorKey('rubric_not_empty')).toBe('wiki.rubrics.errors.rubric_not_empty');
    expect(rubricErrorKey('unknown_reader')).toBe('wiki.import.errors.unknown_reader');
    expect(rubricErrorKey('teapot')).toBe('common.error');
    expect(rubricErrorKey(undefined)).toBe('common.error');
  });
});
