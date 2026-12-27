/**
 * Splits a code section's listing into tokens for highlighting. Only BSL
 * (the 1C language) is understood; any other language comes back as one
 * plain token, so the reader shows it as before. Joining the tokens' text
 * always gives the listing back unchanged.
 */

export type CodeTokenKind = 'plain' | 'keyword' | 'string' | 'comment' | 'number' | 'meta';

export interface CodeToken {
  kind: CodeTokenKind;
  text: string;
}

/** Language names a code section may carry for BSL. */
const BSL_LANGS = new Set(['bsl', '1c', '1с', 'onec']);

/** BSL keywords, Russian and English, lower case (BSL is case-insensitive). */
const BSL_KEYWORDS = new Set([
  'если', 'тогда', 'иначеесли', 'иначе', 'конецесли', 'для', 'каждого', 'из', 'по', 'цикл',
  'конеццикла', 'пока', 'процедура', 'конецпроцедуры', 'функция', 'конецфункции', 'перем',
  'возврат', 'продолжить', 'прервать', 'и', 'или', 'не', 'попытка', 'исключение',
  'конецпопытки', 'вызватьисключение', 'новый', 'экспорт', 'знач', 'истина', 'ложь',
  'неопределено', 'перейти', 'выполнить', 'добавитьобработчик', 'удалитьобработчик',
  'асинх', 'ждать',
  'if', 'then', 'elsif', 'else', 'endif', 'for', 'each', 'in', 'to', 'do', 'enddo', 'while',
  'procedure', 'endprocedure', 'function', 'endfunction', 'var', 'return', 'continue', 'break',
  'and', 'or', 'not', 'try', 'except', 'endtry', 'raise', 'new', 'export', 'val', 'true',
  'false', 'undefined', 'null', 'goto', 'execute', 'addhandler', 'removehandler', 'async', 'await',
]);

export function isBslLang(lang: string | undefined): boolean {
  return BSL_LANGS.has((lang ?? '').toLowerCase());
}

export function codeTokens(lang: string | undefined, text: string): CodeToken[] {
  if (!text) return [];
  return isBslLang(lang) ? bslTokens(text) : [{ kind: 'plain', text }];
}

const WORD = /[\p{L}\p{N}_]/u;
const WORD_START = /[\p{L}_]/u;

function bslTokens(src: string): CodeToken[] {
  const out: CodeToken[] = [];
  const push = (kind: CodeTokenKind, text: string): void => {
    const last = out[out.length - 1];
    if (last && last.kind === kind) last.text += text;
    else out.push({ kind, text });
  };
  let i = 0;
  let lineStart = true;
  while (i < src.length) {
    const ch = src[i];

    if (ch === '\n') {
      push('plain', ch);
      i++;
      lineStart = true;
      continue;
    }
    if (ch === ' ' || ch === '\t' || ch === '\r') {
      push('plain', ch);
      i++;
      continue;
    }

    // Comment to the end of the line.
    if (ch === '/' && src[i + 1] === '/') {
      const end = lineEnd(src, i);
      push('comment', src.slice(i, end));
      i = end;
      lineStart = false;
      continue;
    }

    // Preprocessor line: #Если, #Область, #КонецЕсли …
    if (ch === '#' && lineStart) {
      const end = lineEnd(src, i);
      push('meta', src.slice(i, end));
      i = end;
      lineStart = false;
      continue;
    }
    lineStart = false;

    // Compilation directive or annotation: &НаСервере, &Перед.
    if (ch === '&' && i + 1 < src.length && WORD_START.test(src[i + 1])) {
      let j = i + 1;
      while (j < src.length && WORD.test(src[j])) j++;
      push('meta', src.slice(i, j));
      i = j;
      continue;
    }

    // String "…" with "" as an escaped quote; it may run over several lines
    // (continuation lines start with |).
    if (ch === '"') {
      let j = i + 1;
      while (j < src.length) {
        if (src[j] === '"') {
          if (src[j + 1] === '"') {
            j += 2;
            continue;
          }
          j++;
          break;
        }
        j++;
      }
      push('string', src.slice(i, j));
      i = j;
      continue;
    }

    // Date literal '20250101'.
    if (ch === "'") {
      const close = src.indexOf("'", i + 1);
      const end = close < 0 ? lineEnd(src, i) : close + 1;
      push('string', src.slice(i, end));
      i = end;
      continue;
    }

    if (ch >= '0' && ch <= '9') {
      let j = i;
      while (j < src.length && /[0-9.]/.test(src[j])) j++;
      push('number', src.slice(i, j));
      i = j;
      continue;
    }

    if (WORD_START.test(ch)) {
      let j = i;
      while (j < src.length && WORD.test(src[j])) j++;
      const word = src.slice(i, j);
      push(BSL_KEYWORDS.has(word.toLowerCase()) ? 'keyword' : 'plain', word);
      i = j;
      continue;
    }

    push('plain', ch);
    i++;
  }
  return out;
}

function lineEnd(src: string, from: number): number {
  const nl = src.indexOf('\n', from);
  return nl < 0 ? src.length : nl;
}
