import { TestBed } from '@angular/core/testing';
import { PermissionService } from './permissions.service';
import { SessionStore } from '../state/session.store';
import { UsersStore } from '../state/users.store';
import { Task } from '../shared/models';

/**
 * taskRole() is the TS mirror of auth.TaskRoleFor (Go). This spec pins
 * the same resolution matrix the Go test pins (task_role_test.go), so
 * the two sides can only drift by failing one of the suites. Priorities
 * matter as much as membership — creator beats responsible beats
 * chief-over-the-unit beats participant.
 */
describe('PermissionService.taskRole (mirror of auth.TaskRoleFor)', () => {
  let me = 'user@x';
  let sysAdmin = false;
  let sysRole = 'user';
  let scope: string[] = [];
  let unitId = '';
  let dept: string[] = [];
  let lead: string[] = [];
  let seesEverything = false;

  const sessionStub = {
    user: () => ({ email: me, name: 'U', unitId }),
    isSystemAdmin: () => sysAdmin,
    systemRole: () => sysRole,
    scope: () => scope,
    unitId: () => unitId,
    // As SessionStore.dept: the department's units, the own unit always in.
    dept: () => (unitId && !dept.includes(unitId) ? [...dept, unitId] : dept),
    lead: () => lead,
    seesEverything: () => seesEverything,
  };

  const task = (over: Partial<Task> = {}): Task => ({
    id: 'T1', title: 't', why: '', successCriteria: '', status: 'in_progress',
    priority: 'medium', responsible: [{ email: 'resp@x', name: 'R' }],
    participants: [{ email: 'part@x', name: 'P' }],
    watchers: [{ email: 'watch@x', name: 'W' }],
    steps: [], checkins: [], escalations: [], comments: [], history: [],
    createdBy: 'creator@x', ownerEmail: 'owner@x', unitId: 'it-dev',
    createdAt: '', updatedAt: '',
    ...over,
  } as Task);

  const usersStub = { myTeam: () => [] };

  let svc: PermissionService;

  beforeEach(() => {
    me = 'user@x'; sysAdmin = false; scope = []; unitId = ''; dept = []; lead = []; seesEverything = false;
    TestBed.configureTestingModule({
      providers: [{ provide: SessionStore, useValue: sessionStub }, { provide: UsersStore, useValue: usersStub }],
    });
    svc = TestBed.inject(PermissionService);
  });

  it('the company head reads and comments on an open task under no unit, never a closed one (tasks.CanView)', () => {
    const nowhere = task({ unitId: '', responsible: [], participants: [], watchers: [], ownerEmail: '' });
    me = 'ceo@x'; unitId = 'root'; scope = ['root', 'it'];
    expect(svc.canViewTask(nowhere)).toBeFalse();
    seesEverything = true;
    expect(svc.canViewTask(nowhere)).toBeTrue();
    expect(svc.canCommentTask(nowhere)).toBeTrue();
    expect(svc.canViewTask({ ...nowhere, restricted: true })).toBeFalse();
    expect(svc.canViewTask({ ...nowhere, linkedProjectId: 'P', projectRestricted: true })).toBeFalse();
  });

  it('restricted task: unit and chief rights drop, people on it and admins keep theirs', () => {
    const closed = task({ restricted: true });
    me = 'peer@x'; unitId = 'it-dev';
    expect(svc.canViewTask(closed)).toBeFalse();
    expect(svc.canViewTask(task())).toBeTrue();

    me = 'chief@x'; unitId = 'it'; scope = ['it', 'it-dev'];
    expect(svc.canViewTask(closed)).toBeFalse();
    expect(svc.canManageTask(closed)).toBeFalse();
    expect(svc.canManageTask(task())).toBeTrue();

    me = 'watch@x'; unitId = ''; scope = [];
    expect(svc.canViewTask(closed)).toBeTrue();
    expect(svc.canSetRestricted(closed)).toBeFalse();

    me = 'creator@x';
    expect(svc.canSetRestricted(closed)).toBeFalse();

    me = 'resp@x';
    expect(svc.canSetRestricted(closed)).toBeTrue();

    me = 'stranger@x'; sysAdmin = true;
    expect(svc.canViewTask(closed)).toBeTrue();
    expect(svc.canSetRestricted(closed)).toBeTrue();
  });

  it('a task is never wider than its project', () => {
    me = 'stranger@x'; unitId = 'sales';
    expect(svc.canViewTask(task({ visibility: 'all' }))).toBeTrue();
    expect(svc.canViewTask(task({ visibility: 'all', linkedProjectId: 'pj' }))).toBeFalse();
    expect(svc.canViewTask(task({ linkedProjectId: 'pj', projectVisibility: 'all' }))).toBeTrue();
    expect(svc.canViewTask(task({ visibility: 'chiefs', linkedProjectId: 'pj', projectVisibility: 'all' }))).toBeFalse();
  });

  it('the circle reads a project\'s tasks; a closed project shuts out everyone else', () => {
    const inProject = task({ linkedProjectId: 'pj', projectPeople: ['member@x'] });
    me = 'member@x'; unitId = 'sales';
    expect(svc.canViewTask(inProject)).toBeTrue();
    expect(svc.canDiscussTask(inProject)).toBeFalse();
    expect(svc.canViewTask({ ...inProject, restricted: true })).toBeFalse();

    const closed = task({ linkedProjectId: 'pj', projectRestricted: true, projectPeople: ['member@x'] });
    expect(svc.canViewTask(closed)).toBeTrue();
    me = closed.createdBy;
    expect(svc.canViewTask(closed)).toBeFalse();
    expect(svc.canManageTask(closed)).toBeFalse();
    me = closed.responsible[0].email;
    expect(svc.canProgressTask(closed)).toBeFalse();
  });

  it('a chief who can read a task may comment on it, and gains nothing else', () => {
    me = 'cfo@x'; unitId = 'finance'; scope = ['finance'];
    const open = task({ visibility: 'chiefs' });
    expect(svc.canCommentTask(open)).toBeTrue();
    expect(svc.canDiscussTask(open)).toBeFalse();
    expect(svc.canManageTask(open)).toBeFalse();
    expect(svc.canCommentTask(task())).toBeFalse();
    expect(svc.canCommentTask(task({ visibility: 'all', restricted: true }))).toBeFalse();
    me = 'stranger@x'; unitId = 'sales'; scope = [];
    expect(svc.canCommentTask(task({ visibility: 'all' }))).toBeFalse();
  });

  it('visibility level opens reading only, and a restricted task ignores it', () => {
    me = 'stranger@x'; unitId = 'sales';
    expect(svc.canViewTask(task({ visibility: 'all' }))).toBeTrue();
    expect(svc.canDiscussTask(task({ visibility: 'all' }))).toBeFalse();
    expect(svc.canViewTask(task({ visibility: 'chiefs' }))).toBeFalse();
    expect(svc.canViewTask(task({ visibility: 'all', restricted: true }))).toBeFalse();

    me = 'cfo@x'; unitId = 'finance'; scope = ['finance'];
    expect(svc.canViewTask(task({ linkedProjectId: 'pj', projectVisibility: 'chiefs' }))).toBeTrue();
    expect(svc.canManageTask(task({ linkedProjectId: 'pj', projectVisibility: 'chiefs' }))).toBeFalse();
    expect(svc.canDiscussTask(task({ linkedProjectId: 'pj', projectVisibility: 'chiefs' }))).toBeFalse();
  });

  it('doing the work beats having written it', () => {
    me = 'creator@x';
    expect(svc.taskRole(task({ responsible: [{ email: 'creator@x', name: '' }] }))).toBe('responsible');
  });

  it('owner_email folds into responsible', () => {
    me = 'owner@x';
    expect(svc.taskRole(task())).toBe('responsible');
  });

  it('responsible[] member resolves responsible', () => {
    me = 'resp@x';
    expect(svc.taskRole(task())).toBe('responsible');
  });

  it('chief over the unit resolves manager; a chief elsewhere resolves bystander', () => {
    me = 'chief@x';
    scope = ['it-dev'];
    unitId = 'it-dev';
    expect(svc.taskRole(task({ unitId: 'it-dev' }))).toBe('manager');

    scope = ['sales'];
    unitId = 'sales';
    expect(svc.taskRole(task({ unitId: 'it-dev' }))).toBe('bystander');
  });

  it('participants and watchers both resolve participant', () => {
    me = 'part@x';
    expect(svc.taskRole(task())).toBe('participant');
    me = 'watch@x';
    expect(svc.taskRole(task())).toBe('participant');
  });

  it('structurally-unrelated system admin reads the manager copy', () => {
    me = 'admin@x'; sysAdmin = true;
    expect(svc.taskRole(task())).toBe('manager');
  });

  it('admin who created the task reads the creator copy', () => {
    me = 'creator@x'; sysAdmin = true;
    expect(svc.taskRole(task())).toBe('creator');
  });

  it('nobody resolves bystander', () => {
    me = 'nobody@x';
    expect(svc.taskRole(task())).toBe('bystander');
  });
});

/**
 * The org-tree permission model, mirroring auth/perm_test.go.
 *
 * The central assertion is the manage/progress split: the assignee runs the
 * work but doesn't get to move the deadline. If the two suites disagree, the
 * UI will show buttons the server rejects — which is exactly the
 * round-trip-and-rollback this mirror exists to avoid.
 */
describe('PermissionService (org-tree model)', () => {
  let me = 'dev@x';
  let sysAdmin = false;
  let sysRole = 'user';
  let scope: string[] = [];
  let unitId = '';
  let dept: string[] = [];
  let lead: string[] = [];

  const sessionStub = {
    user: () => ({ email: me, name: 'U', unitId }),
    isSystemAdmin: () => sysAdmin,
    systemRole: () => sysRole,
    scope: () => scope,
    unitId: () => unitId,
    // As SessionStore.dept: the department's units, the own unit always in.
    dept: () => (unitId && !dept.includes(unitId) ? [...dept, unitId] : dept),
    lead: () => lead,
    seesEverything: () => false,
  };

  const task = (over: Partial<Task> = {}): Task => ({
    id: 'T1', title: 't', why: '', successCriteria: '', status: 'in_progress',
    priority: 'medium', responsible: [{ email: 'dev@x', name: 'D' }],
    participants: [], watchers: [],
    steps: [], checkins: [], escalations: [], comments: [], history: [],
    createdBy: 'boss@x', unitId: 'it-dev', createdAt: '', updatedAt: '',
    ...over,
  } as Task);

  /** /team/my: the people of the units the caller manages. */
  let team: { email: string }[] = [];
  const usersStub = { myTeam: () => team };

  let svc: PermissionService;

  beforeEach(() => {
    me = 'dev@x'; sysAdmin = false; scope = []; unitId = ''; dept = []; lead = []; team = [];
    TestBed.configureTestingModule({
      providers: [{ provide: SessionStore, useValue: sessionStub }, { provide: UsersStore, useValue: usersStub }],
    });
    svc = TestBed.inject(PermissionService);
  });

  it('a draft belongs to whoever wrote it, released work to its responsible', () => {
    const draft = task({ status: 'draft', createdBy: 'author@x', responsible: [{ email: 'dev@x', name: 'D' }] });
    me = 'author@x'; unitId = 'sales';
    expect(svc.canManageTask(draft)).toBeTrue();
    // Someone else is named, so it goes to them for acceptance first.
    expect(svc.canMoveTask(draft, 'awaiting_start')).toBeFalse();
    expect(svc.canMoveTask(draft, 'awaiting_acceptance')).toBeTrue();
    expect(svc.canManageTask(task({ ...draft, status: 'awaiting_acceptance' }))).toBeTrue();
    expect(svc.canManageTask(task({ ...draft, status: 'awaiting_start' }))).toBeFalse();
    me = 'stranger@x';
    expect(svc.canManageTask(draft)).toBeFalse();
  });

  it('a task waiting for acceptance is the author\'s; the named decide, nothing more', () => {
    const sent = task({
      status: 'awaiting_acceptance', createdBy: 'author@x', unitId: 'sales',
      responsible: [{ email: 'dev@x', name: 'D' }, { email: 'qa@x', name: 'Q' }],
      acceptance: [
        { kind: 'sent', round: 1, by: 'author@x', at: '' },
        { kind: 'accepted', round: 1, by: 'qa@x', at: '' },
      ],
    });
    me = 'dev@x';
    expect(svc.canAcceptTask(sent)).toBeTrue();
    expect(svc.canManageTask(sent)).toBeFalse();
    expect(svc.canProgressTask(sent)).toBeFalse();
    expect(svc.canMoveTask(sent, 'draft')).toBeFalse();
    me = 'qa@x';
    expect(svc.canAcceptTask(sent)).toBeFalse();
    me = 'author@x';
    expect(svc.canAcceptTask(sent)).toBeFalse();
    expect(svc.canMoveTask(sent, 'draft')).toBeTrue();
    me = 'root@x'; sysAdmin = true;
    expect(svc.canAcceptTask(sent)).toBeFalse();
    sysAdmin = false;
  });

  it('everyone on the task but watchers edits it, its people up to review; a chief or team lead over a doer too', () => {
    const t0 = task({ createdBy: 'author@x', unitId: 'sales', reviewer: { email: 'qa@x', name: 'QA' }, participants: [{ email: 'w@x', name: 'W' }] });
    const open = ['draft', 'awaiting_start', 'in_progress', 'blocked', 'awaiting_review'] as const;
    for (const who of ['author@x', 'qa@x', 'dev@x']) {
      me = who;
      for (const status of open) {
        const t = task({ ...t0, status });
        expect(svc.canEditTask(t)).withContext(`${who} ${status}`).toBeTrue();
        expect(svc.canChangeResponsible(t)).withContext(`${who} ${status}`).toBeTrue();
        expect(svc.canChangeParticipants(t)).withContext(`${who} ${status}`).toBeTrue();
        // The doer can't take off the check on their own work.
        expect(svc.canChangeReviewer(t)).withContext(`${who} ${status}`).toBe(who !== 'dev@x');
      }
      expect(svc.canChangeResponsible(task({ ...t0, status: 'closed' }))).withContext(who).toBeFalse();
      // A closed task is the record: nobody but an admin edits it.
      expect(svc.canEditTask(task({ ...t0, status: 'closed' }))).withContext(who).toBeFalse();
      expect(svc.canEditTask(task({ ...t0, status: 'archived' }))).withContext(who).toBeFalse();
    }
    // Waiting for their acceptance, the doer only decides.
    me = 'dev@x';
    expect(svc.canEditTask(task({ ...t0, status: 'awaiting_acceptance', acceptance: [] }))).toBeFalse();
    me = 'w@x';
    expect(svc.canEditTask(t0)).toBeFalse();
    expect(svc.canChangeResponsible(t0)).toBeFalse();
    // The chief over the doer's unit (not the task's) — through /team/my.
    me = 'dchief@x'; scope = ['design'];
    expect(svc.canEditTask(t0)).toBeFalse();
    team = [{ email: 'DEV@x' }];
    // Only on a task they can read: here another department's.
    expect(svc.canEditTask(t0)).toBeFalse();
    unitId = 'design'; dept = ['sales', 'design'];
    expect(svc.canEditTask(t0)).toBeTrue();
    expect(svc.canManageTask(t0)).toBeTrue();
    expect(svc.canChangeReviewer(t0)).toBeTrue();
    expect(svc.canEditTask(task({ ...t0, restricted: true }))).toBeFalse();
    me = 'tl@x'; scope = []; lead = ['sales']; team = []; unitId = ''; dept = [];
    expect(svc.canChangeResponsible(t0)).toBeTrue();
    expect(svc.canChangeResponsible(task({ ...t0, status: 'archived' }))).toBeFalse();
    me = 'root@x'; sysAdmin = true; lead = [];
    expect(svc.canChangeResponsible(task({ ...t0, status: 'closed' }))).toBeTrue();
    expect(svc.canEditTask(task({ ...t0, status: 'closed' }))).toBeTrue();
  });

  it('an agent does not reshape what it filed', () => {
    sysRole = 'agent'; me = 'author@x';
    expect(svc.canEditTask(task({ createdBy: 'author@x' }))).toBeFalse();
    sysRole = 'user';
  });

  it('the ops shortcut does not skip acceptance; a draft only on its author releases straight', () => {
    me = 'author@x'; unitId = 'sales';
    const ops = task({ status: 'draft', createdBy: 'author@x', tags: ['ops'] });
    expect(svc.canMoveTask(ops, 'in_progress')).toBeFalse();
    const own = task({ ...ops, responsible: [{ email: 'author@x', name: 'A' }] });
    expect(svc.canMoveTask(own, 'in_progress')).toBeTrue();
    expect(svc.canMoveTask(own, 'awaiting_start')).toBeTrue();
    expect(svc.canMoveTask(own, 'awaiting_acceptance')).toBeFalse();
  });

  it('the department reads every підрозділ of it; a team lead manages only their own', () => {
    const marketing = ['mkt', 'mkt-smm', 'mkt-pr'];
    const pr = task({ unitId: 'mkt-pr', createdBy: 'pr@x', responsible: [{ email: 'pr@x', name: 'P' }] });
    const smm = task({ unitId: 'mkt-smm', createdBy: 'smm@x', responsible: [{ email: 'smm@x', name: 'S' }] });

    me = 'smm@x2'; unitId = 'mkt-smm'; dept = marketing;
    expect(svc.canViewTask(pr)).toBeTrue();
    expect(svc.canCommentTask(pr)).toBeTrue();
    expect(svc.canManageTask(pr)).toBeFalse();

    me = 'lead@x'; lead = ['mkt-smm'];
    expect(svc.canManageTask(smm)).toBeTrue();
    expect(svc.taskRole(smm)).toBe('manager');
    expect(svc.canManageTask(pr)).toBeFalse();
    expect(svc.canViewTask(pr)).toBeTrue();
    expect(svc.canManageTask(task({ ...smm, restricted: true }))).toBeFalse();
    expect(svc.isChief()).toBeFalse();
  });

  it('the responsible hold every right; an author who is not one reads and comments', () => {
    const t = task();
    expect(svc.canProgressTask(t)).toBe(true);
    expect(svc.canManageTask(t)).toBe(true);
    expect(svc.canDeleteTask(t)).toBe(true);
    expect(svc.canSetRestricted(t)).toBe(true);
    me = 'boss@x';
    expect(svc.canManageTask(t)).toBe(false);
    expect(svc.canEditTask(t)).toBe(true);
    expect(svc.canProgressTask(t)).toBe(false);
    expect(svc.canSetRestricted(t)).toBe(false);
    expect(svc.canViewTask(t)).toBe(true);
    expect(svc.canCommentTask(t)).toBe(true);
    expect(svc.taskRole(t)).toBe('creator');
  });

  it('an agent carries on with what it filed, and no more', () => {
    sysRole = 'agent';
    me = 'boss@x';
    const draft = task({ status: 'draft' });
    expect(svc.canProgressTask(task())).toBe(true);
    // Filed on someone else: released straight to work, no acceptance.
    expect(svc.needsAcceptance(draft)).toBe(false);
    expect(svc.canMoveTask(draft, 'awaiting_acceptance')).toBe(false);
    expect(svc.canMoveTask(draft, 'awaiting_start')).toBe(true);
    expect(svc.canManageTask(task())).toBe(false);
    me = 'other@x';
    expect(svc.canProgressTask(task())).toBe(false);
    sysRole = 'user';
  });

  it('a task nobody is responsible for falls to its author', () => {
    me = 'boss@x';
    expect(svc.canManageTask({ ...task(), responsible: [] })).toBe(true);
  });

  it('a project lead has the rights of the responsible, except on a task closed on its own', () => {
    me = 'lead@x';
    const t = { ...task(), projectPeople: ['lead@x'], projectLeads: ['lead@x'] };
    expect(svc.canManageTask(t)).toBe(true);
    expect(svc.canCommentTask(t)).toBe(true);
    expect(svc.canManageTask({ ...t, projectRestricted: true })).toBe(true);
    expect(svc.canManageTask({ ...t, restricted: true })).toBe(false);
    expect(svc.canViewTask({ ...t, restricted: true })).toBe(false);
  });

  it('whoever holds the job holds its parts, restricted or not', () => {
    me = 'coord@x';
    const part = { ...task(), parentLeads: ['coord@x'] };
    expect(svc.canManageTask(part)).toBe(true);
    expect(svc.canCommentTask(part)).toBe(true);
    // A part's restriction is its job's own, so it doesn't shut the holder out.
    expect(svc.canManageTask({ ...part, restricted: true })).toBe(true);
    expect(svc.canViewTask({ ...part, restricted: true })).toBe(true);
    // A closed project still does.
    expect(svc.canManageTask({ ...part, projectRestricted: true })).toBe(false);
    me = 'nobody@x';
    expect(svc.canManageTask(part)).toBe(false);
  });

  it('the responsible cannot change a reviewer already on the task', () => {
    const reviewer = { email: 'qa@x', name: 'QA' };
    expect(svc.canChangeReviewer({ ...task(), reviewer })).toBe(false);
    expect(svc.canChangeReviewer({ ...task(), reviewer: null })).toBe(true);
    me = 'qa@x';
    expect(svc.canChangeReviewer({ ...task(), reviewer })).toBe(true);
    me = 'other@x';
    scope = [task().unitId ?? ''];
    expect(svc.canChangeReviewer({ ...task(), reviewer })).toBe(true);
    scope = [];
  });

  it('only someone who cannot change the deadline asks for one', () => {
    expect(svc.canRequestDeadlineChange(task())).toBe(false);
    me = 'owner@x';
    expect(svc.canRequestDeadlineChange({ ...task(), ownerEmail: 'owner@x' })).toBe(true);
  });

  it('a project is led by its responsible, its author only when nobody is', () => {
    me = 'boss@x';
    expect(svc.canLeadProject({ createdBy: 'boss@x', responsible: [{ email: 'lead@x' }] })).toBe(false);
    expect(svc.canLeadProject({ createdBy: 'boss@x', responsible: [] })).toBe(true);
    me = 'lead@x';
    expect(svc.canLeadProject({ createdBy: 'boss@x', responsible: [{ email: 'lead@x' }] })).toBe(true);
  });

  it('a project admits its own people: they file tasks in it and assign each other', () => {
    const project = { createdBy: 'boss@x', responsible: [{ email: 'lead@x' }], participants: [{ email: 'smm@x' }] };
    me = 'smm@x';
    expect(svc.canAddToProject(project)).toBe(true);
    expect(svc.inProjectCircle(project)).toBe(true);
    expect(svc.assignableCircle(['SMM@x', 'dev@x'])).toEqual(['smm@x', 'dev@x']);
    me = 'outsider@x';
    expect(svc.canAddToProject(project)).toBe(false);
    expect(svc.inProjectCircle(project)).toBe(false);
    expect(svc.assignableCircle(['smm@x', 'dev@x'])).toEqual([]);
    expect(svc.assignableCircle(undefined)).toEqual([]);
  });

  it('a chief over the unit can manage; over a sibling unit cannot', () => {
    me = 'chief@x';
    scope = ['it', 'it-dev'];
    expect(svc.canManageTask(task())).toBe(true);
    expect(svc.canManageTask(task({ unitId: 'sales' }))).toBe(false);
  });

  it('only a doer takes a hand-in back', () => {
    const t = { ...task(), status: 'awaiting_review' as const, reviewer: { email: 'qa@x', name: 'QA' } };
    expect(svc.canMoveTask(t, 'in_progress')).toBe(svc.canRecallReview(t));
    expect(svc.canRecallReview(t)).toBe(true);
    expect(svc.canRecallReview({ ...t, ownerEmail: '', responsible: [{ email: 'other@x', name: 'O' }] })).toBe(false);
  });

  it('statusRoute: the assignee sends reviewed work in, never closes it', () => {
    const t = task({ reviewer: { email: 'boss@x', name: 'B' } });
    expect(svc.statusRoute(t, 'awaiting_review')).toEqual({ path: ['awaiting_review'] });
    expect(svc.statusRoute(t, 'blocked')).toEqual({ path: ['blocked'] });
    expect(svc.statusRoute(t, 'closed')).toEqual({ block: 'reviewer' });
  });

  it('statusRoute: a draft with no reviewer closes in one pick, step by step', () => {
    const t = task({ status: 'draft', reviewer: undefined });
    expect(svc.statusRoute(t, 'closed')).toEqual({ path: ['awaiting_start', 'in_progress', 'closed'] });
  });

  it('canMoveTask: only the reviewer signs off; without one the doer closes', () => {
    const inReview = task({ status: 'awaiting_review', reviewer: { email: 'boss@x', name: 'B' } });
    expect(svc.canMoveTask(inReview, 'closed')).toBe(false);
    expect(svc.canMoveTask(inReview, 'awaiting_start')).toBe(true);
    expect(svc.canMoveTask(inReview, 'in_progress')).toBe(true);
    me = 'boss@x';
    expect(svc.canMoveTask(inReview, 'closed')).toBe(true);
    // Taking a hand-in back is the doer's alone.
    expect(svc.canMoveTask(inReview, 'in_progress')).toBe(false);
    me = 'dev@x';
    expect(svc.canMoveTask(task({ reviewer: undefined }), 'closed')).toBe(true);
  });

  it('canReturnToPrep: an admin or the chief over the unit, nobody else', () => {
    const t = task({ status: 'in_progress', projectLeads: ['pl@x'] });
    const cases: { name: string; set: () => void; task: Task; want: boolean }[] = [
      { name: 'admin', set: () => { sysAdmin = true; }, task: t, want: true },
      { name: 'chief of the unit', set: () => { me = 'head@x'; scope = ['it', 'it-dev']; }, task: t, want: true },
      { name: 'chief of another unit', set: () => { me = 'sales@x'; scope = ['sales']; }, task: t, want: false },
      { name: 'team lead', set: () => { me = 'tl@x'; unitId = 'it-dev'; lead = ['it-dev']; }, task: t, want: false },
      { name: 'responsible', set: () => { me = 'dev@x'; }, task: t, want: false },
      { name: 'author', set: () => { me = 'boss@x'; }, task: t, want: false },
      { name: 'project lead', set: () => { me = 'pl@x'; }, task: t, want: false },
      { name: 'chief on a restricted task', set: () => { me = 'head@x'; scope = ['it-dev']; }, task: task({ restricted: true }), want: false },
      { name: 'chief outside a closed project', set: () => { me = 'head@x'; scope = ['it-dev']; },
        task: task({ projectRestricted: true, projectPeople: ['dev@x'] }), want: false },
    ];
    for (const c of cases) {
      me = 'dev@x'; sysAdmin = false; scope = []; unitId = ''; lead = [];
      c.set();
      expect(svc.canReturnToPrep(c.task)).withContext(c.name).toBe(c.want);
    }
  });

  it('canMoveTask: the chief returns work to draft, and to acceptance only with somebody to accept', () => {
    me = 'head@x'; scope = ['it-dev'];
    const t = task({ status: 'in_progress' });
    expect(svc.canMoveTask(t, 'draft')).toBe(true);
    expect(svc.canMoveTask(t, 'awaiting_acceptance')).toBe(true);
    const onlyAuthor = task({ status: 'in_progress', responsible: [{ email: 'boss@x', name: 'B' }] });
    expect(svc.canMoveTask(onlyAuthor, 'draft')).toBe(true);
    expect(svc.canMoveTask(onlyAuthor, 'awaiting_acceptance')).toBe(false);
    expect(svc.statusRoute(task({ status: 'awaiting_review', reviewer: { email: 'q@x', name: 'Q' } }), 'draft'))
      .toEqual({ block: 'inReview' });
    me = 'dev@x'; scope = [];
    expect(svc.canMoveTask(t, 'draft')).toBe(false);
    expect(svc.statusRoute(t, 'draft')).toEqual({ block: 'noRights' });
  });

  it('canMoveTask: a stranger gets no moves', () => {
    me = 'nobody@x';
    expect(svc.statusRoute(task(), 'blocked')).toEqual({ block: 'noRights' });
    expect(svc.statusRoute(task(), 'closed')).toEqual({ block: 'noRights' });
  });

  it('isChief is a scope length check', () => {
    expect(svc.isChief()).toBe(false);
    scope = ['it-dev'];
    expect(svc.isChief()).toBe(true);
  });

  it('a colleague in the same unit can view but not act', () => {
    me = 'peer@x';
    unitId = 'it-dev';
    const t = task();
    expect(svc.canViewTask(t)).toBe(true);
    expect(svc.canProgressTask(t)).toBe(false);
    expect(svc.canManageTask(t)).toBe(false);
  });

  it('someone in another unit cannot view', () => {
    me = 'sales@x';
    unitId = 'sales';
    expect(svc.canViewTask(task())).toBe(false);
  });

  it('unrouted work is not visible company-wide', () => {
    me = 'stranger@x';
    unitId = 'sales';
    scope = ['sales'];
    expect(svc.canViewTask(task({ unitId: '', responsible: [], createdBy: 'x@x' }))).toBe(false);
  });

  it('an empty unit is never in scope', () => {
    scope = ['it-dev'];
    expect(svc.inScope('')).toBe(false);
    expect(svc.inScope(undefined)).toBe(false);
  });

  it('canAssignTask keys off the target unit, not the current one', () => {
    me = 'chief@x';
    scope = ['it', 'it-dev'];
    expect(svc.canAssignTask('it-dev')).toBe(true);
    expect(svc.canAssignTask('sales')).toBe(false);
    expect(svc.canAssignTask('')).toBe(false);
  });

  it('email comparison ignores case', () => {
    me = 'Boss@X.com';
    expect(svc.canManageTask(task({ responsible: [{ email: 'boss@x.com', name: 'B' }] }))).toBe(true);
  });

  it('deadline requests: the owner may ask, but only one at a time', () => {
    me = 'owner@x';
    const t = task({ ownerEmail: 'owner@x' });
    expect(svc.canRequestDeadlineChange(t)).toBe(true);

    const pending = task({
      ownerEmail: 'owner@x',
      deadlineRequests: [{
        id: 'd1', requestedBy: 'dev@x', requestedAt: '', proposedDeadline: '',
        reason: 'r', status: 'pending',
      }],
    });
    expect(svc.canRequestDeadlineChange(pending)).toBe(false);
    expect(svc.pendingDeadlineRequest(pending)?.id).toBe('d1');
  });

  it('deciding a deadline request needs manage authority', () => {
    const t = task();
    expect(svc.canDecideDeadlineChange(t)).toBe(true); // the responsible can
    me = 'boss@x';
    expect(svc.canDecideDeadlineChange(t)).toBe(false); // an author who isn't one cannot
  });

  // ---- chief authority over the subtree (mirrors perm_test.go) ----

  it('a chief over the unit can do everything the author can', () => {
    me = 'cto@x';
    scope = ['it', 'it-dev'];
    const t = task();
    expect(svc.canViewTask(t)).toBe(true);
    expect(svc.canManageTask(t)).toBe(true);
    expect(svc.canProgressTask(t)).toBe(true);
    expect(svc.canStartTask(t)).toBe(true);
    expect(svc.canFinalCloseTask(t)).toBe(true);
    expect(svc.canUnpackTask(t)).toBe(true);
    expect(svc.canDeleteTask(t)).toBe(true);
  });

  it('a chief of another unit gets nothing', () => {
    me = 'sales@x';
    scope = ['sales'];
    const t = task();
    expect(svc.canStartTask(t)).toBe(false);
    expect(svc.canFinalCloseTask(t)).toBe(false);
    expect(svc.canUnpackTask(t)).toBe(false);
    expect(svc.canDeleteTask(t)).toBe(false);
  });

  it('work under way with a reviewer is deleted by the reviewer or an admin only', () => {
    const t = { ...task(), status: 'in_progress', reviewer: { email: 'qa@x', name: 'QA' } } as Task;
    expect(svc.canDeleteTask(t)).toBe(false); // me === 'dev@x', a responsible
    expect(svc.canDeleteTask({ ...t, status: 'draft' } as Task)).toBe(true);
    expect(svc.canDeleteTask({ ...t, status: 'closed' } as Task)).toBe(true);
    me = 'qa@x';
    expect(svc.canDeleteTask(t)).toBe(true);
  });

  it('the responsible does all of it but skip a reviewer', () => {
    const t = task(); // me === 'dev@x', a responsible
    expect(svc.canStartTask(t)).toBe(true);
    expect(svc.canDeleteTask(t)).toBe(true);
    expect(svc.canUnpackTask(t)).toBe(true);
    expect(svc.canFinalCloseTask(task({ reviewer: { email: 'qa@x', name: 'Q' } }))).toBe(false);
  });

  it('unrouted work stays with the people on it and admins', () => {
    me = 'cto@x';
    scope = ['it', 'it-dev'];
    const t = task({ unitId: '' });
    expect(svc.canManageTask(t)).toBe(false);
    expect(svc.canDeleteTask(t)).toBe(false);
    expect(svc.canUnpackTask(t)).toBe(false);
    me = 'dev@x';
    scope = [];
    expect(svc.canDeleteTask(t)).toBe(true);
    me = 'boss@x';
    expect(svc.canDeleteTask(t)).toBe(false);
  });

});
