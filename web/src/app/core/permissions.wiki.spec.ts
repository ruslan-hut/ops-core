import { TestBed } from '@angular/core/testing';
import { PermissionService } from './permissions.service';
import { SessionStore } from '../state/session.store';
import { UsersStore } from '../state/users.store';

/**
 * The wiki's write gates, mirrors of documents.wikiActor (rubric.go) and
 * documents.canEdit / Handler.Delete. The same people as the Go table tests
 * (rubric_test.go, rubric_integration_test.go): an admin, an editor who wrote
 * the thing, an editor who did not, a chief of the unit without the grant and
 * an employee without it.
 */
describe('PermissionService wiki gates (mirror of documents.wikiActor / canEdit)', () => {
  let me = '';
  let admin = false;
  let grant = false;
  let scope: string[] = [];

  const sessionStub = {
    user: () => ({ email: me, name: 'U', unitId: 'MKT', wikiEditor: grant }),
    isSystemAdmin: () => admin,
    seesEverything: () => false,
    systemRole: () => (admin ? 'admin' : 'user'),
    scope: () => scope,
    unitId: () => 'MKT',
    dept: () => ['MKT', 'SMM'],
    lead: () => [] as string[],
  };

  const as = (who: 'admin' | 'author' | 'otherEditor' | 'unitChief' | 'employee') => {
    admin = who === 'admin';
    grant = who === 'author' || who === 'otherEditor';
    me = { admin: 'root@x', author: 'chief@x', otherEditor: 'sales@x', unitChief: 'plain@x', employee: 'mk@x' }[who];
    scope = who === 'unitChief' || who === 'author' ? ['MKT', 'SMM'] : [];
  };

  const own = { createdBy: 'Chief@x' };
  const admins = { createdBy: 'root@x' };
  const ownDoc = { createdBy: 'chief@x', ownerUnitId: 'MKT' };
  const unitDoc = { createdBy: 'root@x', ownerUnitId: 'MKT' };
  const graphDoc = { createdBy: 'chief@x', graph: {} };
  const projects: Record<string, { createdBy: string; responsible: { email: string }[]; ownerUnitId: string }> = {
    p1: { createdBy: 'mk@x', responsible: [{ email: 'mk@x' }], ownerUnitId: 'SALES' },
  };
  const project = (id: string) => projects[id];
  const material = { createdBy: 'mk@x', projectIds: ['p1'], ownerUnitId: 'MKT' };

  const usersStub = { myTeam: () => [] };

  let svc: PermissionService;
  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [{ provide: SessionStore, useValue: sessionStub }, { provide: UsersStore, useValue: usersStub }] });
    svc = TestBed.inject(PermissionService);
  });

  const table: [string, 'admin' | 'author' | 'otherEditor' | 'unitChief' | 'employee', boolean[]][] = [
    // top, under own, under admin's, edit own, edit admin's, edit own doc, edit unit doc, delete own doc, delete graph doc
    ['admin', 'admin', [true, true, true, true, true, true, true, true, true]],
    ['editor, the author', 'author', [true, true, false, true, false, true, false, true, false]],
    ['editor, not the author', 'otherEditor', [true, false, false, false, false, false, false, false, false]],
    ['a unit\'s chief without the grant', 'unitChief', [false, false, false, false, false, false, false, false, false]],
    ['an employee without the grant', 'employee', [false, false, false, false, false, false, false, false, false]],
  ];

  for (const [name, who, want] of table) {
    it(name, () => {
      as(who);
      expect([
        svc.canCreateRubric(),
        svc.canCreateRubric(own),
        svc.canCreateRubric(admins),
        svc.canEditRubric(own),
        svc.canEditRubric(admins),
        svc.canEditDocument(ownDoc, project),
        svc.canEditDocument(unitDoc, project),
        svc.canDeleteDocument(ownDoc, project),
        svc.canDeleteDocument(graphDoc, project),
      ]).toEqual(want);
    });
  }

  it('isWikiEditor is the grant or admin, never a post', () => {
    as('unitChief');
    expect(svc.isWikiEditor()).toBeFalse();
    as('author');
    expect(svc.isWikiEditor()).toBeTrue();
    as('admin');
    expect(svc.isWikiEditor()).toBeTrue();
  });

  it('project materials keep their own rule', () => {
    as('unitChief');
    expect(svc.canEditDocument(material, project)).toBeTrue();
    expect(svc.canDeleteDocument(material, project)).toBeFalse();
    as('employee');
    expect(svc.canEditDocument(material, project)).toBeTrue();
    expect(svc.canDeleteDocument(material, project)).toBeTrue();
    expect(svc.canDeleteDocument({ ...material, projectIds: ['p1', 'gone'] }, project)).toBeFalse();
    as('otherEditor');
    expect(svc.canEditDocument(material, project)).toBeFalse();
  });
});
