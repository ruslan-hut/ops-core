import { TranslateService } from '@ngx-translate/core';

import { DsPromptOptions } from '../../ui/primitives/confirm.service';
import { TaskStatus } from './models';

/** The question a return to preparation asks before it is sent: why, in
 *  words the people on the task will read. The server refuses it without. */
export function returnToPrepPrompt(translate: TranslateService, to: TaskStatus): DsPromptOptions {
  return {
    title: translate.instant('returnToPrep.title', { status: translate.instant('task.status.' + to) }),
    message: translate.instant(to === 'draft' ? 'returnToPrep.draftHint' : 'returnToPrep.acceptanceHint'),
    label: translate.instant('returnToPrep.reasonLabel'),
    multiline: true,
    maxlength: 2000,
    confirmLabel: translate.instant('returnToPrep.confirm'),
  };
}
