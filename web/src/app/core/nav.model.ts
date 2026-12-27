/**
 * The application's navigation model — one list, three consumers.
 *
 * The shell sidebar, the command palette and the mobile bottom bar each used
 * to carry their own copy, and they had drifted: playbooks, templates,
 * recurring and responsibility were manager-gated in the sidebar but open in
 * the palette, and the bottom bar was ungated entirely. A gate that only holds
 * in one of three places is not a gate, so the list lives here now and the
 * consumers filter it.
 *
 * This is convenience, not security. Route guards (core/auth.guard.ts) and the
 * server's own gates are the boundary; hiding an entry only spares someone a
 * screen they cannot use.
 */

/** Which tier may see an entry. Absent means everyone signed in. `team` is the
 *  management tier plus team leads, whose team is their whole department.
 *  `graphEditor` is system admins plus holders of the graph_editor grant;
 *  `matrixEditor` the same for the matrix_editor grant. */
export type NavGate = 'chiefOrAdmin' | 'team' | 'systemAdmin' | 'paymentRequests' | 'graphEditor' | 'matrixEditor';

/** Workspace grouping, used for the sidebar's section headers and hues. */
export type NavDomain = 'overview' | 'work' | 'process' | 'budget' | 'marketing' | 'manage' | 'admin';

export interface NavEntry {
  path: string;
  /** i18n key for the label. */
  key: string;
  /** Material Symbols Outlined ligature name. */
  icon: string;
  domain: NavDomain;
  gate?: NavGate;
  /** A restricted section (api/internal/sections): shown only to those it is
   *  open to — by the admin's rule, never by role alone. */
  section?: string;
  /** One of the five essentials pinned to the mobile bottom bar. */
  bottom?: boolean;
}

/** Section header i18n key per domain; `overview` is deliberately unheaded. */
export const NAV_SECTION_KEY: Record<NavDomain, string | undefined> = {
  overview: undefined,
  work: 'nav.sections.work',
  process: 'nav.sections.processes',
  budget: 'nav.sections.budget',
  marketing: 'nav.sections.marketing',
  manage: 'nav.sections.manage',
  admin: 'nav.sections.admin',
};

/** Render order is list order. */
export const NAV: readonly NavEntry[] = [
  // ---- Overview: where a person lands and what is theirs ----
  { path: 'today', key: 'nav.today', icon: 'wb_sunny', domain: 'overview', bottom: true },
  // The org-wide dashboard is a management lens; for an employee it only
  // duplicated Today's personal blocks.
  { path: 'dashboard', key: 'nav.dashboard', icon: 'space_dashboard', domain: 'overview', gate: 'team' },
  { path: 'me', key: 'nav.me', icon: 'account_circle', domain: 'overview' },

  // ---- Work: the daily drivers ----
  // Board, table, calendar and timeline used to be four entries here. They are
  // four renderings of one dataset, so they are now four views of one screen
  // and the choice between them is a control inside it rather than a decision
  // to make in the sidebar. The list is open to everyone: GET /tasks is
  // scoped server-side, so the table shows an employee only what the board does.
  { path: 'work', key: 'nav.work', icon: 'view_kanban', domain: 'work', bottom: true },
  { path: 'my-tasks', key: 'nav.myTasks', icon: 'check_circle', domain: 'work', bottom: true },
  { path: 'projects', key: 'nav.projects', icon: 'workspaces', domain: 'work', bottom: true },
  // Review reports from the 1C configuration repo: IT's, by the admin's rule (sections.Review).
  { path: 'review', key: 'nav.review', icon: 'rate_review', domain: 'work', section: 'review' },

  // ---- Processes: mostly authoring surfaces ----
  { path: 'wiki', key: 'nav.wiki', icon: 'menu_book', domain: 'process' },
  { path: 'bp', key: 'nav.bp', icon: 'account_tree', domain: 'process', gate: 'chiefOrAdmin' },
  // Playbooks are chief-authored: the server refuses create/instantiate to
  // anyone else, so an employee meets them only as the tasks a run spawns.
  { path: 'playbooks', key: 'nav.playbooks', icon: 'assignment', domain: 'process', gate: 'chiefOrAdmin' },
  // Templates and routines are one spec differing only in when it fires, so
  // they are two views of /library rather than two entries here. Playbooks and
  // BP stayed separate: a playbook spawns runs, a BP is a scored document.
  // Ungated: anyone may write a routine for their own recurring work or reuse
  // a template; edit and delete stay creator-or-admin on the server.
  { path: 'library', key: 'nav.library', icon: 'auto_awesome_motion', domain: 'process' },
  // Everyone reads the responsibility map (an employee lands on their own
  // rows); editing and import stay chief/admin on the server.
  { path: 'responsibility', key: 'nav.responsibility', icon: 'assignment_ind', domain: 'process' },
  { path: 'responsibility/import', key: 'nav.respImport', icon: 'upload_file', domain: 'process', gate: 'matrixEditor' },
  // The knowledge graph, in testing: admins and the people the
  // knowledge_graph section names; the import and every edit additionally
  // need the graph_editor grant (or admin), enforced by the server.
  { path: 'graph', key: 'nav.graph', icon: 'hub', domain: 'process', section: 'knowledge_graph' },
  { path: 'graph/import', key: 'nav.graphImport', icon: 'database_upload', domain: 'process', section: 'knowledge_graph', gate: 'graphEditor' },
  // The bot-guide's web dialog and its test suite: a working tool of the
  // knowledge-graph section, not administration — its settings are under
  // /admin/ai.
  { path: 'guide', key: 'nav.guideBot', icon: 'psychology', domain: 'process', section: 'knowledge_graph' },
  // «Аудит 1С»: the 1C audit agent's work and the owner's decisions, by the
  // admin's rule (sections.OneCAudit).
  { path: 'onec-audit', key: 'nav.onecAudit', icon: 'fact_check', domain: 'process', section: 'onec_audit' },

  // ---- Budget ----
  // The server answers who has this: being a system admin gives nothing here.
  { path: 'payment-requests', key: 'nav.paymentRequests', icon: 'request_quote', domain: 'budget', gate: 'paymentRequests' },

  // ---- Marketing ----
  // The blogger work: products and stock from 1C, bloggers, ads, shipments.
  // Open to whoever the admin's rule names (sections.Influence) — being a
  // system admin grants nothing here, as with payment requests.
  { path: 'influence', key: 'nav.influence', icon: 'campaign', domain: 'marketing', section: 'influence' },

  // ---- Management ----
  // Triage is gone from here: it is the Today screen's team lens now, so a
  // chief meets it where they already land instead of as a second inbox they
  // had to remember to open.
  { path: 'team', key: 'nav.team', icon: 'group', domain: 'manage', gate: 'team' },
  { path: 'analytics', key: 'nav.analytics', icon: 'insights', domain: 'manage', gate: 'team' },
  // Information security: the office PCs' cleanup runs, for admins and whom
  // the security section's rule names (sections.Security).
  { path: 'security', key: 'nav.security', icon: 'shield', domain: 'manage', section: 'security' },

  // ---- Administration ----
  // Running the installation rather than running the company. One entry: the
  // pages behind it are /admin's own sub-menu (ADMIN_PAGES) — a chief manages
  // their people on /team, not in the user table.
  { path: 'admin', key: 'nav.admin', icon: 'admin_panel_settings', domain: 'admin', gate: 'systemAdmin' },
];

/** A page of the Administration console, under /admin/<path>. */
export interface AdminPage {
  path: string;
  /** i18n key for the label. */
  key: string;
  /** Material Symbols Outlined ligature name. */
  icon: string;
  /** i18n key of the group caption the page sits under in the column; the
   *  pages of a group are listed together. */
  group?: string;
}

/** The Administration console's sub-menu, in render order. The host renders
 *  it and the command palette offers each page to admins directly. */
export const ADMIN_PAGES: readonly AdminPage[] = [
  { path: 'status', key: 'nav.adminStatus', icon: 'monitor_heart' },
  { path: 'users', key: 'nav.users', icon: 'manage_accounts' },
  { path: 'access', key: 'nav.accessSections', icon: 'lock_person' },
  { path: 'services', key: 'nav.adminServices', icon: 'passkey' },
  { path: 'integrations/onec', key: 'nav.integrationOnec', icon: 'sync_alt', group: 'nav.integrations' },
  { path: 'integrations/telegram', key: 'nav.integrationTelegram', icon: 'send', group: 'nav.integrations' },
  { path: 'integrations/mail', key: 'nav.integrationMail', icon: 'mail', group: 'nav.integrations' },
  { path: 'integrations/mcp', key: 'nav.integrationMcp', icon: 'api', group: 'nav.integrations' },
  { path: 'integrations/workstations', key: 'nav.integrationWorkstations', icon: 'computer', group: 'nav.integrations' },
  { path: 'integrations/onec-audit', key: 'nav.integrationOnecAudit', icon: 'fact_check', group: 'nav.integrations' },
  { path: 'integrations/notices', key: 'nav.integrationNotices', icon: 'notifications_active', group: 'nav.integrations' },
  { path: 'ai', key: 'nav.ai', icon: 'auto_awesome' },
  { path: 'journal', key: 'nav.adminJournal', icon: 'history' },
  { path: 'document-reads', key: 'nav.adminDocumentReads', icon: 'policy' },
  { path: 'logs', key: 'nav.logs', icon: 'receipt_long' },
];

/** Whether a caller of the given tier may see the entry. */
export function navAllowed(
  entry: { gate?: NavGate; section?: string },
  isAdmin: boolean,
  isChief: boolean,
  paymentRequests = false,
  isTeamLead = false,
  isGraphEditor = false,
  sections: readonly string[] = [],
  isMatrixEditor = false,
): boolean {
  // A section entry follows the section's rule — an admin included (the
  // server lists a section an admin enters by role among theirs). A gate on
  // top narrows it further.
  if (entry.section && !sections.includes(entry.section)) return false;
  if (!entry.gate) return true;
  if (entry.gate === 'systemAdmin') return isAdmin;
  if (entry.gate === 'paymentRequests') return paymentRequests;
  if (entry.gate === 'team') return isAdmin || isChief || isTeamLead;
  if (entry.gate === 'graphEditor') return isAdmin || isGraphEditor;
  if (entry.gate === 'matrixEditor') return isAdmin || isMatrixEditor;
  return isAdmin || isChief;
}

/** The entries a caller of the given tier may see, in render order. */
export function visibleNav(
  isAdmin: boolean,
  isChief: boolean,
  paymentRequests = false,
  isTeamLead = false,
  isGraphEditor = false,
  sections: readonly string[] = [],
  isMatrixEditor = false,
): NavEntry[] {
  return NAV.filter((e) => navAllowed(e, isAdmin, isChief, paymentRequests, isTeamLead, isGraphEditor, sections, isMatrixEditor));
}

/**
 * The mobile bottom bar: at most five, and never gated ones — a phone has room
 * for the essentials only, and the sixth slot belongs to "More".
 */
export function bottomNav(isAdmin: boolean, isChief: boolean, isGraphEditor = false): NavEntry[] {
  return visibleNav(isAdmin, isChief, false, false, isGraphEditor).filter((e) => e.bottom).slice(0, 5);
}

/**
 * Whether the sidebar entry at `path` is the current one for `url`. An entry
 * owns its own page and the pages under it (/graph/PC… belongs to the
 * knowledge graph) — except a sub-page that is a sidebar entry of its own:
 * on /graph/import only "Graph import" is current, not "Knowledge graph".
 * Prefix matching alone lit both.
 */
export function navEntryActive(path: string, url: string, entries: readonly { path: string }[] = NAV): boolean {
  const clean = url.split(/[?#]/)[0].replace(/\/+$/, '');
  const own = '/' + path;
  if (clean === own) return true;
  if (!clean.startsWith(own + '/')) return false;
  return !entries.some((e) => e.path !== path && e.path.startsWith(path + '/') &&
    (clean === '/' + e.path || clean.startsWith('/' + e.path + '/')));
}
