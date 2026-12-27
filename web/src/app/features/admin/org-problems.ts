import { OrgProblem } from '../../state/integrations.store';

/** How bad a broken reference in the 1C tree is, as a priority token.
 *
 *  A broken parent or a cycle silently narrows someone's permissions, so those
 *  are critical. Two chief posts in one department is critical for the
 *  opposite reason — the tree picks one, so someone may hold chief scope who
 *  shouldn't. An employee with no position is worth knowing about but not
 *  alarming. */
export function problemSeverity(kind: OrgProblem['kind']): 'critical' | 'high' | 'medium' {
  switch (kind) {
    case 'cycle':
    case 'self_parent':
    case 'depth_exceeded':
    case 'multiple_chief_positions':
      return 'critical';
    case 'dangling_parent':
    case 'unknown_position':
    case 'headless_unit':
    case 'vacant_chief_position':
      return 'high';
    default:
      return 'medium';
  }
}
