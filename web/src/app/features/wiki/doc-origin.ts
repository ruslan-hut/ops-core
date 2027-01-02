import { Params } from '@angular/router';

/** The project screen a document was opened from, passed in the navigation
 *  state: the reader's way back leads there and not to the wiki. */
export interface DocOrigin {
  /** The project whose card it was; absent for the materials list. */
  project?: string;
  query: Params;
}

/** Router state for a link to the reader. */
export function docOriginState(origin: DocOrigin): { docOrigin: DocOrigin } {
  return { docOrigin: origin };
}
