import { Project } from '../../shared/models';
import { cleanLinkRows, hasInitiativeOnlyData, projectErrorKey } from './project-kind';

describe('project-kind helpers', () => {
  const base: Project = {
    id: 'pj1', name: 'X', kind: 'initiative', status: 'active',
    createdBy: 'a@b.c', createdAt: '', updatedAt: '',
  };

  it('hasInitiativeOnlyData spots any field a product drops', () => {
    expect(hasInitiativeOnlyData(base)).toBeFalse();
    expect(hasInitiativeOnlyData({ ...base, why: 'w', links: [{ label: 'a', url: 'https://a' }] })).toBeFalse();
    expect(hasInitiativeOnlyData({ ...base, endDate: '2026-01-01' })).toBeTrue();
    expect(hasInitiativeOnlyData({ ...base, successCriteria: 'done' })).toBeTrue();
    expect(hasInitiativeOnlyData({ ...base, successCriteria: '  ' })).toBeFalse();
    expect(hasInitiativeOnlyData({ ...base, kpiBonus: 100 })).toBeTrue();
    expect(hasInitiativeOnlyData({ ...base, targetMetrics: [{ name: 'm', value: 1, unit: '' }] })).toBeTrue();
    expect(hasInitiativeOnlyData({ ...base, parentId: 'pj2' })).toBeTrue();
  });

  it('cleanLinkRows trims and drops blank rows', () => {
    expect(cleanLinkRows([
      { label: ' Repo ', url: ' https://github.com/x ' },
      { label: '', url: '' },
      { label: '', url: 'https://prod.example' },
    ])).toEqual([
      { label: 'Repo', url: 'https://github.com/x' },
      { label: '', url: 'https://prod.example' },
    ]);
  });

  it('projectErrorKey maps only the kind-split codes', () => {
    expect(projectErrorKey('not_for_product')).toBe('projects.errors.notForProduct');
    expect(projectErrorKey('product_has_initiatives')).toBe('projects.errors.productHasInitiatives');
    expect(projectErrorKey('invalid_parent')).toBe('projects.errors.invalidParent');
    expect(projectErrorKey('invalid_link')).toBe('projects.errors.invalidLink');
    expect(projectErrorKey('missing_name')).toBeNull();
    expect(projectErrorKey(undefined)).toBeNull();
  });
});
