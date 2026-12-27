import { Injectable } from '@angular/core';
import { TranslateDefaultParser } from '@ngx-translate/core';

@Injectable()
export class SingleBraceTranslateParser extends TranslateDefaultParser {
  override templateMatcher = /\{\s?([^{}\s]+)\s?\}/g;
}
