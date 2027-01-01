import { DsAccessOption } from '../../ui/primitives/access-block.component';
import { AccessChoice, TaskSummary, Visibility, widerVisibility } from './models';

/** What a task may choose depends on its project: this much of one. */
export interface ProjectLimit { restricted?: boolean; visibility?: Visibility; }

export interface AccessOption extends DsAccessOption { value: AccessChoice; }

const option = (value: AccessChoice, icon: string, key: string, closed = false): AccessOption =>
  ({ value, icon, labelKey: `access.${key}.label`, hintKey: `access.${key}.hint`, closed });

const CHIEFS = option('chiefs', 'supervisor_account', 'chiefs');
const ALL = option('all', 'public', 'all');
const CLOSED_TASK = option('restricted', 'lock', 'closedTask', true);
/** In a project, closing a task also shuts out the project's people. */
const CLOSED_IN_PROJECT = option('restricted', 'lock', 'closedInProject', true);

const PROJECT_OPTIONS: AccessOption[] = [
  option('', 'groups', 'projectUnit'), CHIEFS, ALL, option('restricted', 'lock', 'projectClosed', true),
];

/** Every access block lists its choices in this order: default, wider, closed. */
export function projectAccessOptions(): AccessOption[] { return PROJECT_OPTIONS; }

/** Templates bind these directly, so the same limit must give the same array. */
const taskOptions = new Map<string, AccessOption[]>();

/** What a task may choose: never wider than its project, and in a closed one
 *  only closing it further. Mirrors auth.EffectiveVisibility. */
export function taskAccessOptions(project: ProjectLimit | null): AccessOption[] {
  const key = project ? `${!!project.restricted}|${project.visibility ?? ''}` : 'none';
  let found = taskOptions.get(key);
  if (!found) {
    found = buildTaskOptions(project);
    taskOptions.set(key, found);
  }
  return found;
}

function buildTaskOptions(project: ProjectLimit | null): AccessOption[] {
  if (!project) return [option('', 'groups', 'unit'), CHIEFS, ALL, CLOSED_TASK];
  if (project.restricted) return [option('', 'lock', 'inProjectClosed', true), CLOSED_IN_PROJECT];
  const level = project.visibility ?? '';
  const base = option('', level === 'all' ? 'public' : level === 'chiefs' ? 'supervisor_account' : 'groups',
    level === 'all' ? 'inProjectAll' : level === 'chiefs' ? 'inProjectChiefs' : 'inProject');
  const wider = [CHIEFS, ALL].filter((o) => !widerVisibility(o.value as Visibility, level));
  return [base, ...wider, CLOSED_IN_PROJECT];
}

/** The project a task's choices are limited by; null outside any project. */
export function projectLimitOf(t: TaskSummary): ProjectLimit | null {
  return t.linkedProjectId ? { restricted: t.projectRestricted, visibility: t.projectVisibility } : null;
}

/** The task's own setting as one choice. A level above what its project allows
 *  (left from before tasks were capped) reads as what it effectively is. */
export function taskAccessValue(t: TaskSummary): AccessChoice {
  if (t.restricted) return 'restricted';
  const own = t.visibility ?? '';
  if (!t.linkedProjectId) return own;
  return t.projectRestricted || widerVisibility(own, t.projectVisibility) ? '' : own;
}

export function projectAccessValue(p: { restricted?: boolean; visibility?: Visibility }): AccessChoice {
  return p.restricted ? 'restricted' : (p.visibility ?? '');
}

/** The choices of a document's access block (api documents.Access*): a
 *  section's default never offers a project, a document only when it serves
 *  one. Value '' is the whole company. */
export interface DocAccessOption extends DsAccessOption { value: '' | 'chiefs' | 'department' | 'people' | 'project'; }

const docOption = (value: DocAccessOption['value'], icon: string, key: string, closed = false): DocAccessOption =>
  ({ value, icon, labelKey: `access.doc.${key}.label`, hintKey: `access.doc.${key}.hint`, closed });

const DOC_BASE: DocAccessOption[] = [
  docOption('', 'public', 'company'),
  docOption('chiefs', 'lock', 'chiefs', true),
  docOption('department', 'groups', 'department'),
  docOption('people', 'lock', 'people', true),
];
const DOC_WITH_PROJECT: DocAccessOption[] = [...DOC_BASE, docOption('project', 'workspaces', 'project', true)];

export function docAccessOptions(withProject: boolean): DocAccessOption[] {
  return withProject ? DOC_WITH_PROJECT : DOC_BASE;
}

/** "Who sees" of a saved document (GET), refetched when the stamp moves. */
export function documentAudience(id: string, stamp: string): string {
  return JSON.stringify({ path: `/documents/${id}/audience`, stamp } satisfies AudienceSource);
}

/** "Who sees" of a choice not saved yet: a new document, or `id` with the
 *  change previewed. */
export function documentDraftAudience(d: {
  id?: string; access: string; ownerUnitId: string; readers: readonly string[]; projectIds?: readonly string[]; section?: string;
}): string {
  return JSON.stringify({
    path: '/documents/audience',
    body: {
      id: d.id || undefined, access: d.access, ownerUnitId: d.ownerUnitId,
      readers: d.access === 'people' ? d.readers : [], projectIds: d.projectIds, section: d.section ?? '',
    },
  } satisfies AudienceSource);
}

/** GET …/audience. */
export interface AudienceResponse { entries: AudienceEntry[]; projectPeopleLeftOut?: boolean; }

/** One row of "who sees this": a group or a person, from GET …/audience. */
export interface AudienceEntry {
  kind: 'everyone' | 'allChiefs' | 'unit' | 'unitChiefs' | 'companyHeads' | 'person' | 'admins' | 'section';
  /** A restricted section's key (kind section). */
  section?: string;
  right: 'read' | 'comment' | 'act' | 'manage';
  scope?: 'tasks';
  email?: string;
  name?: string;
  roles?: string[];
  unitId?: string;
  unitName?: string;
  chiefName?: string;
}

/** What <op-who-sees> asks for: a saved object, optionally with an unsaved choice
 *  (GET), or something not created yet (POST). */
export interface AudienceSource {
  path: string;
  /** Only so a saved change refetches; the server doesn't read it. */
  stamp?: string;
  access?: AccessChoice;
  body?: unknown;
}

export function taskAudience(id: string, stamp: string, access?: AccessChoice): string {
  return JSON.stringify({ path: `/tasks/${id}/audience`, stamp, access } satisfies AudienceSource);
}

export function projectAudience(id: string, stamp: string, access?: AccessChoice): string {
  return JSON.stringify({ path: `/projects/${id}/audience`, stamp, access } satisfies AudienceSource);
}

const emailsOnly = (people: { email: string }[]) => people.map((p) => ({ email: p.email }));

export function taskDraftAudience(d: {
  access: AccessChoice; responsible: { email: string }[]; participants: { email: string }[];
  reviewer?: { email: string };
  unitId: string; linkedProjectId: string;
}): string {
  return JSON.stringify({
    path: '/tasks/audience',
    body: {
      access: d.access, responsible: emailsOnly(d.responsible), participants: emailsOnly(d.participants),
      reviewer: d.reviewer ? { email: d.reviewer.email } : undefined,
      unitId: d.unitId, linkedProjectId: d.linkedProjectId,
    },
  } satisfies AudienceSource);
}

export function projectDraftAudience(d: {
  access: AccessChoice; responsible: { email: string }[]; participants: { email: string }[]; ownerUnitId: string;
}): string {
  return JSON.stringify({
    path: '/projects/audience',
    body: {
      access: d.access, responsible: emailsOnly(d.responsible), participants: emailsOnly(d.participants),
      ownerUnitId: d.ownerUnitId,
    },
  } satisfies AudienceSource);
}
