import { TaskSummary } from '../../shared/models';

/** Someone a comment can @mention. */
export interface MentionPerson { email: string; name: string; }

/** Where the typeahead stands: the `@` position and what follows it. */
export interface MentionState { at: number; fragment: string; }

/**
 * Who a comment on `t` may @mention — everyone directly on the task (author,
 * owner, responsible, participants, watchers), de-duplicated and sorted by
 * name. The server validates against the same set, so a mention outside it is
 * dropped at write time. Shared by the task panel's composer and the inline
 * comment box on the lists.
 */
export function mentionAudience(t: TaskSummary): MentionPerson[] {
  const seen = new Set<string>();
  const out: MentionPerson[] = [];
  const add = (email?: string, name?: string) => {
    const e = (email || '').toLowerCase().trim();
    if (!e || seen.has(e)) return;
    seen.add(e);
    out.push({ email: e, name: (name || '').trim() || e });
  };
  if (t.createdBy) add(t.createdBy, t.createdBy);
  if (t.ownerEmail) add(t.ownerEmail, t.ownerEmail);
  for (const p of t.responsible ?? []) add(p.email, p.name);
  for (const p of t.participants ?? []) add(p.email, p.name);
  for (const p of t.watchers ?? []) add(p.email, p.name);
  out.sort((a, b) => a.name.localeCompare(b.name));
  return out;
}

/** The `@fragment` right before the cursor, or null when the cursor is not
 *  in one (no `@`, whitespace after it, or a fragment too long to be a name). */
export function mentionAt(text: string, cursor: number): MentionState | null {
  const before = text.slice(0, cursor);
  const at = before.lastIndexOf('@');
  if (at === -1) return null;
  const fragment = before.slice(at + 1);
  if (fragment.length > 30 || /\s/.test(fragment)) return null;
  return { at, fragment };
}

/** Audience members whose name or email contains the fragment, at most 8. */
export function mentionMatches(audience: MentionPerson[], fragment: string): MentionPerson[] {
  const q = fragment.toLowerCase();
  return audience
    .filter((p) => !q || p.name.toLowerCase().includes(q) || p.email.toLowerCase().includes(q))
    .slice(0, 8);
}

/** Replaces the `@fragment` with `@FirstName ` — the visible token; the email
 *  rides in the comment's mentions[]. Returns the new text and cursor. */
export function insertMention(text: string, state: MentionState, person: MentionPerson): { text: string; cursor: number } {
  const display = (person.name || person.email).split(/\s+/)[0];
  const before = text.slice(0, state.at) + '@' + display + ' ';
  return { text: before + text.slice(state.at + 1 + state.fragment.length), cursor: before.length };
}
