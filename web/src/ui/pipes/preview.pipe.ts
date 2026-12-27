import { Pipe, PipeTransform } from '@angular/core';

import { PREVIEW_ROWS } from '../primitives/show-more.component';

/** PreviewPipe cuts a list to its first rows unless expanded — the list half
 *  of `ds-show-more`. */
@Pipe({ name: 'preview', standalone: true })
export class PreviewPipe implements PipeTransform {
  transform<T>(list: readonly T[], expanded: boolean, limit = PREVIEW_ROWS): readonly T[] {
    return expanded || list.length <= limit ? list : list.slice(0, limit);
  }
}
