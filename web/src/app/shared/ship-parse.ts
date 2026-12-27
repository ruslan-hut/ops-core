/**
 * Marketing · the pult's «Використати»: a blogger's message with delivery
 * details, read into the delivery cells. It is the pult's parseShipLocal
 * line for line, so the same message gives
 * the same cells; ship-parse.spec.ts pins answers taken from the pult itself.
 *
 * It runs in the browser on purpose: the message is an address, and reading
 * it here means the raw text reaches the server only inside the sealed block
 * the card saves. It lives in shared/ because it matches Cyrillic, which the
 * features/ guard keeps out of feature code.
 */

/** The delivery cells in the pult's order (SHIP_F). */
export const SHIP_FIELDS = ['country', 'name', 'surname', 'code', 'phone', 'city', 'zip', 'addr', 'email', 'note'] as const;
export type ShipField = (typeof SHIP_FIELDS)[number];
export type ParsedShip = Record<ShipField, string>;

/** The pult's COUNTRIES: the country cell holds the Ukrainian name from here. */
const COUNTRY_NAMES: Record<string, string> = {
  UA: 'Україна', PL: 'Польща', DE: 'Німеччина', CZ: 'Чехія', SK: 'Словаччина', RO: 'Румунія', MD: 'Молдова',
  LT: 'Литва', LV: 'Латвія', EE: 'Естонія', HU: 'Угорщина', BG: 'Болгарія', GR: 'Греція', HR: 'Хорватія', RS: 'Сербія',
  SI: 'Словенія', AT: 'Австрія', CH: 'Швейцарія', IT: 'Італія', ES: 'Іспанія', PT: 'Португалія', FR: 'Франція', BE: 'Бельгія',
  NL: 'Нідерланди', IE: 'Ірландія', GB: 'Велика Британія', SE: 'Швеція', NO: 'Норвегія', DK: 'Данія', FI: 'Фінляндія',
  US: 'США', CA: 'Канада', KZ: 'Казахстан', GE: 'Грузія', AZ: 'Азербайджан', AM: 'Вірменія', TR: 'Туреччина', IL: 'Ізраїль', AE: 'ОАЕ',
  CY: 'Кіпр', MT: 'Мальта', LU: 'Люксембург', UZ: 'Узбекистан', SA: 'Саудівська Аравія', QA: 'Катар', KW: 'Кувейт', AU: 'Австралія', NZ: 'Нова Зеландія',
  MX: 'Мексика', BR: 'Бразилія', AR: 'Аргентина', JP: 'Японія', KR: 'Південна Корея', IN: 'Індія', ZA: 'ПАР',
};
const cname = (c: string): string => COUNTRY_NAMES[c] || c || '—';

/** The pult's PHONE_CODE. */
const PHONE_CODE: Record<string, string> = {
  UA: '+380', PL: '+48', DE: '+49', CZ: '+420', SK: '+421', RO: '+40', MD: '+373', LT: '+370', LV: '+371', EE: '+372', HU: '+36', BG: '+359',
  GR: '+30', HR: '+385', RS: '+381', SI: '+386', AT: '+43', CH: '+41', IT: '+39', ES: '+34', PT: '+351', FR: '+33', BE: '+32', NL: '+31',
  IE: '+353', GB: '+44', SE: '+46', NO: '+47', DK: '+45', FI: '+358', US: '+1', CA: '+1', KZ: '+7', GE: '+995', AZ: '+994', AM: '+374',
  TR: '+90', IL: '+972', AE: '+971', CY: '+357', MT: '+356', LU: '+352', UZ: '+998', SA: '+966', QA: '+974', KW: '+965', AU: '+61',
  NZ: '+64', MX: '+52', BR: '+55', AR: '+54', JP: '+81', KR: '+82', IN: '+91', ZA: '+27',
};

const CTRY_RE: [string, RegExp][] = [['PL', /\b(poland|polska)\b|польщ|польш/i], ['ES', /\b(spain|españa|espana)\b|іспан|испан/i], ['IT', /\b(italy|italia)\b|італ|итал/i], ['FR', /\b(france)\b|франц/i],
  ['GB', /\b(uk|united kingdom|england|great britain|scotland|wales)\b|британ|англ/i], ['DE', /\b(germany|deutschland)\b|німеч|герман/i], ['BG', /\b(bulgaria)\b|болгар|българ/i],
  ['RO', /\b(romania|românia)\b|румун|румын/i], ['UA', /\b(ukraine)\b|україн|украин/i], ['CZ', /\b(czech|česko|czechia)\b|чех/i], ['NL', /\b(netherlands|nederland)\b|нідерл|нидерл/i], ['PT', /\b(portugal)\b|португ/i]];
const LBL: [Exclude<ShipField, 'code' | 'note'>, RegExp][] = [['surname', /^(surname|last name|прізвище|фамилия|nazwisko|apellidos?|cognome)(?=[\s:.\-–—]|$)/i], ['name', /^(name|first name|full name|recipient|імʼя|ім'я|имя|піб|пiб|фіо|фио|отримувач|получатель|imię( i nazwisko)?|nazwisko|nombre|nome( e cognome)?|nom)(?=[\s:.\-–—]|$)/i], ['phone', /^(phone|tel|telephone|mobile|телефон|тел|номер|telefon|teléfono|telefono|téléphone)(?=[\s:.\-–—]|$)/i],
  ['email', /^(e-?mail|пошта|почта|mail)(?=[\s:.\-–—]|$)/i], ['city', /^(city|town|місто|город|miasto|ciudad|città|citta|ville|населений пункт)(?=[\s:.\-–—]|$)/i], ['zip', /^(zip|post ?code|postal code|індекс|индекс|kod( pocztowy)?|código postal|cap|cp)(?=[\s:.\-–—]|$)/i],
  ['addr', /^(address|addr|street|адреса|адрес|вулиця|улица|відділення|отделение|ulica|dirección|direccion|indirizzo|adresse)(?=[\s:.\-–—]|$)/i], ['country', /^(country|країна|страна|kraj|país|pais|paese|pays)(?=[\s:.\-–—]|$)/i]];
const SUR_RE = /(енко|чук|ук|юк|ко|ська|ський|цька|цький|зька|зький|ова|ева|єва|ов|ев|єв|ін|іна|їна|ина|ич|ак|як|ець|ій)$/i;
const GREET = /^(hola|hi|hello|hey|dear|привіт|привет|добрий день|добрый день|cześć|dzień dobry|ciao|buongiorno|bonjour|salut)[\s!,.]*/i;
const PH_WORD = /^(tel|phone|mob|mobile|móvil|movil|cell|телефон|тел|моб|nr|номер)\.?:?$/i;
const ZIP: Record<string, RegExp> = { PL: /\b\d{2}-\d{3}\b/, GB: /\b[A-Z]{1,2}\d[A-Z\d]? ?\d[A-Z]{2}\b/i, RO: /\b\d{6}\b/, BG: /\b\d{4}\b/, CZ: /\b\d{3} ?\d{2}\b/, NL: /\b\d{4} ?[A-Z]{2}\b/i, PT: /\b\d{4}-\d{3}\b/ };

/**
 * Reads a blogger's message into the delivery cells, as the pult's
 * parseShipLocal does. `cc` is the blogger's country code: it picks the
 * postcode shape and fills the country and phone code the message left out.
 */
export function parseShip(t: string, cc: string): ParsedShip {
  const o = Object.fromEntries(SHIP_FIELDS.map((k) => [k, ''])) as ParsedShip;
  const codes = [...new Set(Object.values(PHONE_CODE))].sort((a, b) => b.length - a.length);
  const setPhone = (raw: string) => {
    let p = raw.replace(/[^\d+]/g, '').replace(/^00/, '+');
    const c = p.startsWith('+') ? codes.find((x) => p.startsWith(x)) : null;
    if (c) { o.code = c; p = p.slice(c.length); }
    o.phone = p;
  };
  // lines → pieces: «Label: value» stays whole; greetings and «My details:» go; the rest splits on commas
  const pieces: { k?: ShipField; v: string }[] = [];
  String(t || '').replace(/\r/g, '').split(/\n+/).map((l) => l.trim()).filter(Boolean).forEach((l0) => {
    let l = l0.replace(/^[^\wа-яіїєґ+]+/i, '');
    const lb = LBL.find(([, re]) => re.test(l));
    if (lb) { const v = l.replace(lb[1], '').replace(/^[\s:.\-–—]+/, '').trim(); if (v) { pieces.push({ k: lb[0], v }); return; } }
    l = l.replace(GREET, '');
    if (l.includes(':')) { const i = l.lastIndexOf(':'), pre = l.slice(0, i); if (!/\d/.test(pre) && l.slice(i + 1).trim()) l = l.slice(i + 1); }
    l.split(/,\s*/).map((x) => x.trim()).filter(Boolean).forEach((v) => pieces.push({ v }));
  });
  const left: string[] = [];
  pieces.forEach(({ k, v }) => {
    if (k) { if (k === 'phone') setPhone(v); else if (!o[k]) o[k] = v; return; }
    let l = v;
    const em = l.match(/[\w.+-]+@[\w-]+(\.[\w-]+)+/);
    if (em && !o.email) { o.email = em[0]; l = l.replace(em[0], ' ').trim(); }
    const ph = [...l.matchAll(/\+?\d[\d\s().-]{7,}\d/g)].find((m) => m[0].replace(/\D/g, '').length >= 9);
    if (ph && !o.phone) { setPhone(ph[0]); l = l.replace(ph[0], ' ').trim(); }
    l = l.replace(/[\s:.\-–—]+$/, '').trim();
    if (l && !PH_WORD.test(l)) left.push(l);
  });
  const rest: string[] = [];
  left.forEach((l) => {
    const ct = CTRY_RE.find(([, re]) => re.test(l));
    if (ct && !o.country) {
      o.country = cname(ct[0]); cc = ct[0];
      const l2 = l.replace(ct[1], ' ').replace(/[\s,]+$/, '').trim();
      if (l2.length > 1) rest.push(l2);
      return;
    }
    rest.push(l);
  });
  const zre = ZIP[cc] || /\b\d{5}\b/, out: string[] = [];
  rest.forEach((l) => {
    const z = !o.zip && l.match(zre);
    if (z) {
      o.zip = z[0].toUpperCase();
      const c = l.replace(z[0], ' ').replace(/^[\s,-]+|[\s,-]+$/g, '').trim();
      if (c && !o.city && !/\d/.test(c)) o.city = c; else if (c) out.push(c);
      return;
    }
    out.push(l);
  });
  let prev = '';
  out.forEach((l) => {
    if (prev === 'addr' && /\d/.test(l) && l.length <= 7) { o.addr += ', ' + l; return; }   // «2B», «кв. 5» — the address goes on
    if (!o.name && !/\d/.test(l) && l.split(/\s+/).length >= 2 && l.split(/\s+/).length <= 4 && !/[@:]/.test(l)) { o.name = l; prev = 'name'; return; }
    if (!o.addr && /\d/.test(l)) { o.addr = l; prev = 'addr'; return; }
    if (!o.city && !/\d/.test(l) && l.split(/\s+/).length <= 3) { o.city = l; prev = 'city'; return; }
    o.note = [o.note, l].filter(Boolean).join('; '); prev = 'note';
  });
  if (o.name && !o.surname) {
    const w = o.name.split(/\s+/).filter(Boolean);
    if (w.length >= 3 && /(вна|івна|ович|евич|йович|ич|ivna|ovych)$/i.test(w[w.length - 1])) { o.surname = w[0]; o.name = w.slice(1).join(' '); }
    else if (w.length === 2 && /[а-яіїєґ]/i.test(o.name) && SUR_RE.test(w[0]) && !SUR_RE.test(w[1])) { o.surname = w[0]; o.name = w[1]; }   // «Петренко Марія» — surname first
    else if (w.length >= 2) { o.name = w[0]; o.surname = w.slice(1).join(' '); }
  }
  // no country written — take it from the phone code (+34 → Spain), else the blogger's
  const byCode = o.code ? Object.keys(PHONE_CODE).find((c) => PHONE_CODE[c] === o.code) : '';
  if (!o.country && (byCode || cc)) o.country = cname(byCode || cc) || '';
  if (!o.code && o.phone) o.code = PHONE_CODE[cc] || '';
  return o;
}
