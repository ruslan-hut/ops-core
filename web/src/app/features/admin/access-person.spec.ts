import { SectionView } from '../../state/sections.store';
import { autoLines, historyLines, manualSwitches } from './access-person';

const section = (key: SectionView['key'], extra: Partial<SectionView> = {}): SectionView =>
  ({ key, path: key, units: [], users: [], ...extra });

describe('access-person', () => {
  const sections: SectionView[] = [
    section('review', { users: [{ id: 'p1' }], units: [{ id: 'IT', name: 'IT' }] }),
    section('payment_requests', { managedByModule: true }),
    section('knowledge_graph', { adminsIn: true }),
  ];

  it('lists every grant and every rule an admin writes, never a module section', () => {
    const sw = manualSwitches('p1', {
      graph_editor: { via: ['grant'] },
      payment_requests: { via: ['onec', 'view_all'] },
      review: { via: ['person'] },
      knowledge_graph: { via: ['role'] },
    }, sections);
    expect(sw.map((s) => `${s.key}:${s.on}`)).toEqual([
      'graph_editor:true', 'wiki_editor:false', 'matrix_editor:false',
      'payment_requests:false', 'payment_view_all:true',
      'review:true', 'knowledge_graph:false',
    ]);
    expect(sw.find((s) => s.key === 'knowledge_graph')?.alsoByRole).toBeTrue();
  });

  it('marks a named person who would still enter through a unit', () => {
    const sw = manualSwitches('p1', { review: { via: ['unit'], unit: 'IT' } }, sections);
    const review = sw.find((s) => s.key === 'review')!;
    expect(review.on).toBeTrue();
    expect(review.alsoByUnit).toBeTrue();
  });

  it('names automatic rights at their source, in reading order', () => {
    const lines = autoLines(
      { admin: true, heads: ['Fin'], leads: ['SMM'], extraUnits: ['Sales'] },
      {
        admin: { via: ['role'] },
        review: { via: ['unit'], unit: 'IT' },
        knowledge_graph: { via: ['role'] },
        payment_requests: { via: ['grant', 'onec', 'position', 'approver'] },
        graph_editor: { via: ['grant'] },
      },
      ['admin', 'review', 'payment_requests', 'knowledge_graph', 'graph_editor'],
    );
    expect(lines.map((l) => l.kind + ('unit' in l ? ':' + l.unit : '') + ('via' in l ? ':' + l.via : ''))).toEqual([
      'admin', 'head:Fin', 'lead:SMM', 'extra:Sales',
      'sectionUnit:IT', 'payment:onec', 'payment:position', 'payment:approver', 'sectionRole',
    ]);
  });

  it('has no automatic lines for a person with only switched grants', () => {
    expect(autoLines(undefined, { graph_editor: { via: ['grant'] }, review: { via: ['person'] } }, ['review', 'graph_editor'])).toEqual([]);
  });

  it('words history rows', () => {
    const lines = historyLines([
      { at: '2026-12-09T10:00:00Z', actor: 'a', what: 'review', on: true, source: 'section' },
      { at: '2026-12-09T09:00:00Z', actor: 'a', what: 'graph_editor', on: false, source: 'audit' },
      { at: '2026-12-09T08:00:00Z', actor: 'a', what: 'admin', role: 'user', source: 'audit' },
      { at: '2026-12-09T07:00:00Z', actor: 'a', what: 'extra_units', units: [], source: 'audit' },
    ]);
    expect(lines.map((l) => l.textKey)).toEqual([
      'adminAccess.person.history.on', 'adminAccess.person.history.off',
      'adminAccess.person.history.roleOther', 'adminAccess.person.history.extraCleared',
    ]);
  });
});
