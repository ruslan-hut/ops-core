import { Injectable, inject } from '@angular/core';
import {TaskSummary, TaskStatus, allowedTransitions, closesWithoutReview, returnsToPrep, effectiveVisibility, needsAcceptance, pendingAcceptors, projectCircle, recallsReview} from '../shared/models';
import { StatusRoute, statusRoute } from '../shared/status-route';
import { SessionStore } from '../state/session.store';
import { UsersStore } from '../state/users.store';

/** The fields of a project that decide who is in it. */
interface ProjectPeople {
  createdBy?: string;
  responsible?: { email: string }[];
  participants?: { email: string }[];
}

/**
 * Frontend mirror of `auth/perm.go`. The backend is authoritative — the server
 * re-validates every mutation and returns 403 when the frontend was wrong.
 * This service exists only to hide buttons / disable forms for actions the
 * user couldn't actually perform, so the UX stays clean without a
 * round-trip-and-rollback.
 *
 * Authority comes from the org tree: `unitId` is where the caller sits,
 * `scope` is every unit they head (subtree included). The legacy process-role
 * codes it used to fall back on were dropped in Phase O4.
 */
@Injectable({ providedIn: 'root' })
export class PermissionService {
  private readonly session = inject(SessionStore);
  private readonly users = inject(UsersStore);

  /** System admins can do anything. */
  isSystemAdmin(): boolean { return this.session.isSystemAdmin(); }

  /** True when the caller heads at least one org unit. Mirrors auth.IsChief. */
  isChief(): boolean { return this.session.scope().length > 0; }

  /** True when the unit falls under the caller's chief authority. */
  inScope(unitId?: string): boolean {
    if (!unitId) return false;
    return this.session.scope().includes(unitId);
  }

  /** True when the unit belongs to the caller's department — the top-level
   *  group, any підрозділ of it. Grants read, not authority. Mirrors
   *  auth.InDepartment. */
  inDepartment(unitId?: string): boolean {
    return !!unitId && this.session.dept().includes(unitId);
  }

  /** True when the caller manages the unit's work: its chief, or a team lead
   *  over it. Mirrors auth.ManagesUnit. */
  managesUnit(unitId?: string): boolean {
    return !!unitId && (this.inScope(unitId) || this.session.lead().includes(unitId));
  }

  /** Casing is not meaningful for identity; the server compares the same way. */
  private isMe(email?: string): boolean {
    const me = this.session.user()?.email;
    return !!me && !!email && me.toLowerCase() === email.toLowerCase();
  }

  private amongst(people?: { email: string }[]): boolean {
    return (people ?? []).some((p) => this.isMe(p.email));
  }

  private inTaskProjectCircle(t: TaskSummary): boolean {
    return (t.projectPeople ?? []).some((e) => this.isMe(e));
  }

  /** Holds the rights of the responsible by leading the task's project. */
  private leadsTaskProject(t: TaskSummary): boolean {
    return !t.restricted && (t.projectLeads ?? []).some((e) => this.isMe(e));
  }

  /** Holds the job this task is a part of — the same rights, and unlike the
   *  project's leads a restricted part doesn't cut them off: its restriction
   *  is the job's own. Mirrors auth's ParentLeads. */
  private holdsTaskJob(t: TaskSummary): boolean {
    return (t.parentLeads ?? []).some((e) => this.isMe(e));
  }

  /** Named responsible, holding the job above it, or leading the project; a
   *  task nobody is responsible for falls to its author. Mirrors auth's
   *  responsibleFor. */
  private responsibleFor(t: TaskSummary): boolean {
    // Being named counts once the work is accepted; while it waits for
    // acceptance the named responsible only decide whether to take it.
    const named = t.status !== 'awaiting_acceptance' && this.amongst(t.responsible);
    return named || this.holdsTaskJob(t) || this.leadsTaskProject(t)
      || ((t.responsible ?? []).length === 0 && this.isMe(t.createdBy));
  }

  /** An agent's account on a task it filed. Mirrors auth's agentAuthor. */
  private agentAuthor(t: TaskSummary): boolean {
    return this.session.systemRole() === 'agent' && this.isMe(t.createdBy);
  }

  /** A closed project shuts the caller out whatever the task says about them.
   *  Mirrors auth's outsideProject. */
  private outsideProject(t: TaskSummary): boolean {
    return !!t.projectRestricted && !this.isSystemAdmin() && !this.inTaskProjectCircle(t);
  }

  /**
   * canViewTask: the task's audience (canDiscussTask), plus whoever its
   * visibility level — its own or its project's — adds, plus the company's
   * head on any task neither restricted nor in a closed project. Mirrors
   * tasks.CanView.
   *
   * Mostly informational on the client — the server now scopes GET /tasks, so
   * an invisible task never arrives in the first place.
   */
  canViewTask(t: TaskSummary): boolean {
    if (this.canDiscussTask(t)) return true;
    if (t.restricted) return false;
    if (this.inTaskProjectCircle(t)) return true;
    if (t.projectRestricted) return false;
    if (this.session.seesEverything()) return true;
    const level = effectiveVisibility(t.visibility, t.projectVisibility, !!t.linkedProjectId);
    return level === 'all' || (level === 'chiefs' && this.isChief());
  }

  /**
   * canCommentTask: the task's audience, plus any chief who can read it.
   * Mirrors auth.CanCommentTask.
   */
  canCommentTask(t: TaskSummary): boolean {
    return this.canDiscussTask(t) || (this.isChief() && this.canViewTask(t));
  }

  /**
   * canDiscussTask: escalating and kudos — involved in it, in a unit the
   * caller heads, or in the caller's own department. Reading it through a
   * visibility level is not enough. Mirrors auth.InTaskAudience.
   */
  canDiscussTask(t: TaskSummary): boolean {
    if (this.isSystemAdmin()) return true;
    if (this.outsideProject(t)) return false;
    if (this.isMe(t.createdBy) || this.isMe(t.ownerEmail) || this.isMe(t.reviewer?.email)) return true;
    if (this.amongst(t.responsible) || this.amongst(t.participants) || this.amongst(t.watchers)) {
      return true;
    }
    if (this.holdsTaskJob(t) || this.leadsTaskProject(t)) return true;
    if (t.restricted || t.projectRestricted) return false;
    return this.inDepartment(t.unitId) || this.managesUnit(t.unitId);
  }

  /**
   * canManageTask: everything about a task but its sign-off. The responsible,
   * the highest role on a task; the chief over the owning unit and the leads of
   * its project have the same rights, admins aside. An author who isn't
   * responsible reads and comments — except on a draft, which is their own
   * unfinished writing until they release it, and on a task still waiting for
   * acceptance, which stays theirs until everyone named has taken it. Mirrors
   * auth.CanManageTask.
   */
  canManageTask(t: TaskSummary): boolean {
    if (this.isSystemAdmin()) return true;
    if (this.outsideProject(t)) return false;
    if ((t.status === 'draft' || t.status === 'awaiting_acceptance') && this.isMe(t.createdBy)) return true;
    if (this.responsibleFor(t)) return true;
    return this.chiefOver(t);
  }

  /**
   * The chief or a team lead over the task's unit, or over the unit of anyone
   * doing it — the people of the units the caller manages are `/team/my`
   * (UsersStore.myTeam, loaded by the task panel). Never on a restricted task
   * or one of a closed project. Mirrors auth's chiefOver.
   */
  private chiefOver(t: TaskSummary): boolean {
    if (t.restricted || t.projectRestricted) return false;
    if (this.managesUnit(t.unitId)) return true;
    const team = this.users.myTeam();
    if (team.length === 0) return false;
    // Over a doer's unit only on a task they can read (auth.chiefOver).
    const overDoer = (t.responsible ?? []).some((p) => team.some((u) => !!u.email && u.email.toLowerCase() === p.email?.toLowerCase()));
    return overDoer && this.canViewTask(t);
  }

  /**
   * canEditTask: what the task says — its fields, its deadline and, up to
   * review, its people. Whoever manages it, plus its author and its reviewer;
   * watchers read and comment only. An agent's authorship lets it carry on,
   * not reshape. Mirrors auth.CanEditTask.
   */
  canEditTask(t: TaskSummary): boolean {
    // A closed or archived task is the record: only an admin corrects it.
    if (this.session.isSystemAdmin()) return true;
    if (isFinished(t)) return false;
    if (this.canManageTask(t)) return true;
    if (this.outsideProject(t)) return false;
    return (this.isMe(t.createdBy) && this.session.systemRole() !== 'agent') || this.isMe(t.reviewer?.email);
  }

  /**
   * canChangeReviewer: whoever may edit the task, up to and including review —
   * except the people doing the work, unless they edit it in another capacity:
   * the check on their own work isn't theirs to take off. Mirrors
   * auth.CanChangeReviewer.
   */
  canChangeReviewer(t: TaskSummary): boolean {
    if (this.isSystemAdmin()) return true;
    if (isFinished(t) || !this.canEditTask(t)) return false;
    if (!t.reviewer?.email) return true;
    return this.isMe(t.reviewer.email) || this.isMe(t.createdBy)
      || this.leadsTaskProject(t) || this.holdsTaskJob(t) || this.chiefOver(t);
  }

  /** Who sees a task — restricted and its visibility level: whoever manages it. */
  canSetRestricted(t: TaskSummary): boolean { return this.canManageTask(t) && this.canEditTask(t); }

  /**
   * canProgressTask: moving the work forward — status, checklist steps,
   * check-ins, escalations. Whoever manages the task, plus its owner. Mirrors
   * auth.CanProgressTask.
   */
  canProgressTask(t: TaskSummary): boolean {
    if (!this.outsideProject(t) && (this.isMe(t.ownerEmail) || this.agentAuthor(t))) return true;
    return this.canManageTask(t);
  }

  /**
   * canAssignTask: putting work on someone or moving it between departments.
   * Admin, or a chief over the *target* unit. Mirrors auth.CanAssignTask.
   */
  canAssignTask(targetUnitId?: string): boolean {
    if (this.isSystemAdmin()) return true;
    return this.inScope(targetUnitId);
  }

  /**
   * canRouteTask: filing a task under a department. What canAssignTask
   * allows, and besides that any chief to any unit — chiefs hand work across
   * departments, and that unit's chief then runs it. Mirrors tasks.CanRouteTo.
   */
  canRouteTask(unitId?: string): boolean {
    if (!unitId) return false;
    return this.canAssignTask(unitId) || this.isChief();
  }

  /** Whether the caller picks a task's department at all: admins and chiefs. */
  canChooseUnit(): boolean { return this.isSystemAdmin() || this.isChief(); }

  /**
   * canAddToProject: filing a task under a project. Whoever leads it, anyone in
   * its circle, an admin, or a chief (of a closed project, only one in its
   * circle — the only one who would see it anyway). Mirrors
   * tasks.CanAddToProject.
   */
  canAddToProject(p: ProjectPeople): boolean {
    return this.isChief() || this.canLeadProject(p) || this.inProjectCircle(p);
  }

  /** inProjectCircle: one of a project's own people — its author, responsible
   *  or participants. Membership, not a view right: an open project is read by
   *  everyone and that confers nothing. Mirrors auth.InProjectCircle. */
  inProjectCircle(p: ProjectPeople): boolean {
    return projectCircle(p).some((e) => this.isMe(e));
  }

  /** The circle the caller may hand work inside, empty when they are not in it:
   *  a project is a department for the people in it, so a member may put work
   *  on a member whatever the org tree says. Takes a task's `projectPeople` or
   *  `projectCircle(project)`. Mirrors tasks.AssignableInProject — the staff
   *  directory's own `assignable` flag knows nothing about projects. */
  assignableCircle(circle?: readonly string[]): string[] {
    const list = (circle ?? []).map((e) => e.trim().toLowerCase()).filter(Boolean);
    return list.some((e) => this.isMe(e)) ? list : [];
  }

  /** canLeadProject: who sees a project, deleting it, its files. Its responsible
   *  or an admin; a project nobody leads falls to its author. Mirrors
   *  auth.CanLeadProject. */
  canLeadProject(p: { createdBy?: string; responsible?: { email: string }[] }): boolean {
    if (this.isSystemAdmin() || this.amongst(p.responsible)) return true;
    return (p.responsible ?? []).length === 0 && this.isMe(p.createdBy);
  }

  /** canEditProject: its leads, an admin, or the chief or a team lead over
   *  the project's unit — not of a closed project. It is also who writes the
   *  project's materials. Mirrors auth.CanEditProject. */
  canEditProject(p: { createdBy?: string; responsible?: { email: string }[]; restricted?: boolean; ownerUnitId?: string }): boolean {
    if (this.canLeadProject(p)) return true;
    return !p.restricted && this.managesUnit(p.ownerUnitId);
  }

  /**
   * canRequestDeadlineChange: whoever moves the work along without being able
   * to change the deadline themselves (the owner) may ask for more time, as long
   * as there isn't already a pending ask.
   */
  canRequestDeadlineChange(t: TaskSummary): boolean {
    if (!this.canProgressTask(t) || this.canManageTask(t)) return false;
    return !this.pendingDeadlineRequest(t);
  }

  /** The open deadline request on a task, if any. */
  pendingDeadlineRequest(t: TaskSummary) {
    return (t.deadlineRequests ?? []).find((r) => r.status === 'pending');
  }

  /** canDecideDeadlineChange: the same authority that could move it directly. */
  canDecideDeadlineChange(t: TaskSummary): boolean { return this.canManageTask(t); }

  /**
   * canStartTask: the gate on moves INTO in_progress / awaiting_review.
   * Whoever is doing the work, or the chief accountable
   * for the unit — the last so a stalled task can be rescued when the assignee
   * has left. Now the same set as canProgressTask; the name survives because
   * `start` is a pinned gate in stages.json. Mirrors auth.CanStartTask.
   */
  canStartTask(t: TaskSummary): boolean {
    return this.canProgressTask(t);
  }

  /**
   * canFinalCloseTask: the sign-off, awaiting_review → closed. With a reviewer
   * on the task it is theirs alone, plus admins; without one, whoever manages
   * it. Mirrors auth.CanFinalCloseTask.
   */
  canFinalCloseTask(t: TaskSummary): boolean {
    if (t.reviewer?.email) return this.isSystemAdmin() || this.isMe(t.reviewer.email);
    return this.canManageTask(t);
  }

  /**
   * canReturnTask: awaiting_review → awaiting_start — pulled back by whoever
   * submitted it, or rejected by whoever signs it off. Mirrors
   * auth.CanReturnTask.
   */
  canReturnTask(t: TaskSummary): boolean {
    return this.canStartTask(t) || this.canFinalCloseTask(t);
  }

  /**
   * canRecallReview: awaiting_review → in_progress — the people doing the work
   * take back what they handed in, with the deadline it had. Nobody does it for
   * them. Mirrors auth.CanRecallReview.
   */
  canRecallReview(t: TaskSummary): boolean {
    return !this.outsideProject(t) && (this.amongst(t.responsible) || this.isMe(t.ownerEmail) || this.agentAuthor(t));
  }

  /**
   * canAcceptTask: accepting a task sent to the caller or sending it back to
   * its author — only the people it still waits for, each for themselves;
   * admins don't accept on anyone's behalf. Mirrors auth.CanAcceptTask.
   */
  canAcceptTask(t: TaskSummary): boolean {
    if (t.status !== 'awaiting_acceptance' || this.outsideProject(t)) return false;
    return pendingAcceptors(t).some((e) => this.isMe(e));
  }

  /**
   * canChangeResponsible: who does the task. Whoever may edit it, up to and
   * including review; on a closed or archived task, admins only. Mirrors
   * auth.CanChangeResponsible.
   */
  canChangeResponsible(t: TaskSummary): boolean {
    if (this.isSystemAdmin()) return true;
    return !isFinished(t) && this.canEditTask(t);
  }

  /**
   * canChangeParticipants: the watchers. Whoever may edit the task until it is
   * closed or archived; then admins only. Mirrors auth.CanChangeParticipants.
   */
  canChangeParticipants(t: TaskSummary): boolean {
    if (this.isSystemAdmin()) return true;
    return !isFinished(t) && this.canEditTask(t);
  }

  /** Whether releasing the draft as the caller has to wait for someone else
   *  to accept it. An agent's account releases what it filed without
   *  acceptance. Mirrors tasks.ReleaseNeedsAcceptance. */
  needsAcceptance(t: TaskSummary): boolean {
    return !this.agentAuthor(t) && needsAcceptance(t, this.session.user()?.email ?? '');
  }

  /**
   * canUnpackTask: whoever manages THIS task, so not every chief in the company.
   * Mirrors auth.CanUnpackTask.
   */
  canUnpackTask(t: TaskSummary): boolean {
    return this.canManageTask(t);
  }

  /**
   * canReturnToPrep: taking accepted work back to preparation — an admin, or
   * the chief whose scope holds the task's unit; never on a restricted task or
   * in a closed project. Mirrors auth.CanReturnToPrep.
   */
  canReturnToPrep(t: TaskSummary): boolean {
    if (this.isSystemAdmin()) return true;
    return !this.outsideProject(t) && !t.restricted && !t.projectRestricted && this.inScope(t.unitId);
  }

  /**
   * canMoveTask: whether the caller may move `t` to `to` — the transition
   * table (allowedTransitions) plus the server's per-move gate (moveDenied):
   * the sign-off out of review is the reviewer's, sending it back the
   * submitter's or the reviewer's, taking a hand-in back the doer's, releasing a draft the manager's, a direct
   * close of an unreviewed task the doer's; everything else needs
   * canProgressTask. Shared by the task panel and the My Tasks list so the
   * two never offer different moves.
   */
  canMoveTask(t: TaskSummary, to: TaskStatus): boolean {
    if (!allowedTransitions(t).includes(to)) return false;
    // Undoing what the doers agreed to is the head's decision, not part of
    // doing the work. A round with nobody to accept would complete on the spot.
    if (returnsToPrep(t.status, to)) {
      if (!this.canReturnToPrep(t)) return false;
      return to === 'draft' || needsAcceptance(t, this.session.user()?.email ?? '');
    }
    // Taking a sent task back is the author's (or whoever manages it); the
    // people it waits for send it back through acceptance instead.
    if (t.status === 'awaiting_acceptance' && to === 'draft') return this.canManageTask(t);
    if (t.status === 'draft') {
      const release = this.canManageTask(t) || (!this.outsideProject(t) && this.agentAuthor(t));
      if (to === 'awaiting_acceptance') return this.needsAcceptance(t) && release;
      // Any other way out of a draft would hand the work to people who have
      // not taken it.
      if (this.needsAcceptance(t)) return false;
    }
    if (t.status === 'awaiting_review' && to === 'closed') return this.canFinalCloseTask(t);
    if (t.status === 'awaiting_review' && to === 'awaiting_start') return this.canReturnTask(t);
    if (recallsReview(t.status, to)) return this.canRecallReview(t);
    if (t.status === 'draft' && to === 'awaiting_start') {
      return this.canManageTask(t) || (!this.outsideProject(t) && this.agentAuthor(t));
    }
    if (to === 'closed') {
      return closesWithoutReview(t, to) ? this.canStartTask(t) : this.canFinalCloseTask(t);
    }
    return this.canProgressTask(t);
  }

  /** How the caller gets `t` to `to` in one go: the chain of ordinary moves,
   *  each gated like a single move, or why not (shared/status-route.ts). A
   *  mirror of the server's `tasks.Route`, which walks the chain and decides;
   *  here it only picks what to offer and what reason to show beside what
   *  isn't. */
  statusRoute(t: TaskSummary, to: TaskStatus): StatusRoute {
    return statusRoute(t, to, (from, next) => this.canMoveTask({ ...t, status: from }, next));
  }

  /**
   * taskRole: the caller's structural relationship to a task — the
   * display-time slot the stage-guidance strip uses to pick its copy. NOT a
   * permission (the can* helpers stay authoritative); mirrors
   * auth.TaskRoleFor including its two deliberate choices: an unrelated system
   * admin reads the manager copy, and someone outside the task's unit reads
   * the bystander copy (guidance never advertises cross-department
   * intervention).
   */
  taskRole(t: TaskSummary): 'creator' | 'responsible' | 'manager' | 'participant' | 'bystander' {
    const me = this.session.user()?.email;
    if (!me) return this.isSystemAdmin() ? 'manager' : 'bystander';
    if (this.outsideProject(t) && !this.isSystemAdmin()) return 'bystander';
    if (this.isMe(t.ownerEmail)) return 'responsible';
    if (this.amongst(t.responsible)) return 'responsible';
    if ((!t.restricted && !t.projectRestricted && this.managesUnit(t.unitId)) || this.leadsTaskProject(t)) return 'manager';
    if (this.isMe(t.createdBy)) return 'creator';
    if (this.amongst(t.participants) || this.amongst(t.watchers)) return 'participant';
    if (this.isSystemAdmin()) return 'manager';
    return 'bystander';
  }

  /**
   * canDeleteTask: whoever manages the task. Work under way with a reviewer takes
   * the reviewer or an admin: deleting it would skip the sign-off. Mirrors
   * auth.CanDeleteTask.
   */
  canDeleteTask(t: TaskSummary): boolean {
    const underWay = t.status === 'in_progress' || t.status === 'blocked' || t.status === 'awaiting_review';
    if (underWay && t.reviewer?.email) return this.canFinalCloseTask(t);
    return this.canManageTask(t);
  }

  /** Generic creator-or-admin gate for templates / recurring / etc. */
  canDeleteOwnedArtifact(createdBy: string): boolean {
    if (this.isSystemAdmin()) return true;
    return this.isMe(createdBy);
  }

  /** The admin's wiki_editor grant — never a post. The server reads it from
   *  the record on every write; this is what the session last saw. */
  private holdsWikiGrant(): boolean {
    return this.session.user()?.wikiEditor === true;
  }

  /** Who writes wiki sections at all: admins and holders of the grant. */
  isWikiEditor(): boolean {
    return this.isSystemAdmin() || this.holdsWikiGrant();
  }

  /** A section at the top (no parent) or a subsection under `parent`: an
   *  admin anywhere, an editor at the top or under a section of their own.
   *  Mirrors documents.wikiActor.canCreateRubric. */
  canCreateRubric(parent?: WikiOwned): boolean {
    if (this.isSystemAdmin()) return true;
    return this.holdsWikiGrant() && (!parent || this.isMe(parent.createdBy));
  }

  /** Rename, sort, move, delete a section — and file a document into it: an
   *  admin any, an editor only one they created. Mirrors
   *  documents.wikiActor.canEditRubric. */
  canEditRubric(r: WikiOwned): boolean {
    return this.isSystemAdmin() || (this.holdsWikiGrant() && this.isMe(r.createdBy));
  }

  /** Who edits a portal document: an admin always; a project's material, an
   *  editor of one of its projects or whoever manages the unit that keeps it;
   *  any other document, its author alone. Mirrors documents.canEdit. */
  canEditDocument(d: WikiDocument, project: ProjectLookup): boolean {
    if (this.isSystemAdmin()) return true;
    const ids = d.projectIds ?? [];
    if (ids.length) {
      return this.managesUnit(d.ownerUnitId) || ids.some((id) => {
        const p = project(id);
        return !!p && this.canEditProject(p);
      });
    }
    return this.isMe(d.createdBy);
  }

  /** Who deletes one: an admin; the author of a project's material while
   *  every project of it is theirs to edit; the author of any other document
   *  the knowledge graph does not know. Mirrors documents.Handler.Delete. */
  canDeleteDocument(d: WikiDocument, project: ProjectLookup): boolean {
    if (this.isSystemAdmin()) return true;
    if (!this.isMe(d.createdBy)) return false;
    const ids = d.projectIds ?? [];
    if (ids.length) {
      return ids.every((id) => {
        const p = project(id);
        return !!p && this.canEditProject(p);
      });
    }
    return !d.graph;
  }
}

/** Anything a wiki write is judged by its author on. */
interface WikiOwned {
  createdBy?: string;
}

/** The fields of a portal document its write gates read. */
interface WikiDocument extends WikiOwned {
  projectIds?: string[];
  ownerUnitId?: string;
  graph?: unknown;
}

/** Finds a project the caller sees, by id. */
type ProjectLookup = (id: string) => { createdBy?: string; responsible?: { email: string }[]; restricted?: boolean; ownerUnitId?: string } | undefined;

/** A closed or archived task keeps its people (TaskZone.Finished). */
function isFinished(t: TaskSummary): boolean {
  return t.status === 'closed' || t.status === 'archived';
}
