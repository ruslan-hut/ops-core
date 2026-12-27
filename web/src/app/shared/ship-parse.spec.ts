import { ParsedShip, parseShip } from './ship-parse';

/**
 * Every expected value here is what the pult's own parseShipLocal returned
 * for the same message and country (run against the pult itself,
 * 25.11.2026) — including the pult's misreadings, which are kept on purpose:
 * «Використати» must give the cells the pult gives.
 */
const E = (o: Partial<ParsedShip>): ParsedShip => ({
  country: '', name: '', surname: '', code: '', phone: '', city: '', zip: '', addr: '', email: '', note: '', ...o,
});

const CASES: { name: string; text: string; cc: string; want: ParsedShip }[] = [
  {
    name: 'one line, commas, surname first, Nova Poshta branch',
    text: 'Привіт! Мої дані: Петренко Марія, +380 67 123 45 67, Київ, відділення НП №25', cc: 'UA',
    want: E({ country: 'Україна', name: 'Марія', surname: 'Петренко', code: '+380', phone: '671234567', city: 'Київ', addr: 'відділення НП №25' }),
  },
  {
    name: 'Spanish lines with greeting, zip + city, country word, email',
    text: 'Hola! Maria Garcia Lopez\nCalle Mayor 12, 3B\n28013 Madrid\nSpain\n+34 612 345 678\nmaria@gmail.com', cc: 'ES',
    want: E({ country: 'Іспанія', name: 'Maria', surname: 'Garcia Lopez', code: '+34', phone: '612345678', city: 'Madrid', zip: '28013', addr: 'Calle Mayor 12, 3B', email: 'maria@gmail.com' }),
  },
  {
    name: 'Polish labels',
    text: 'Imię i nazwisko: Anna Kowalska\nUlica: ul. Marszałkowska 10/5\nKod pocztowy: 00-001\nMiasto: Warszawa\nTelefon: 512 345 678', cc: 'PL',
    want: E({ country: 'Польща', name: 'Anna', surname: 'Kowalska', code: '+48', phone: '512345678', city: 'Warszawa', zip: '00-001', addr: 'ul. Marszałkowska 10/5' }),
  },
  {
    name: 'UK postcode, phone without a code keeps the leading zero',
    text: 'Name: John Smith\nAddress: 221B Baker Street\nLondon NW1 6XE\nUK\nphone 07700 900123', cc: 'GB',
    want: E({ country: 'Велика Британія', name: 'John', surname: 'Smith', code: '+44', phone: '07700900123', city: 'London', zip: 'NW1 6XE', addr: '221B Baker Street' }),
  },
  {
    name: 'patronymic: surname first, name and patronymic after',
    text: 'Шевченко Олена Іванівна\nм. Львів\nНова пошта відділення 15\n0671234567', cc: 'UA',
    want: E({ country: 'Україна', name: 'Олена Іванівна', surname: 'Шевченко', code: '+380', phone: '0671234567', city: 'м. Львів', addr: 'Нова пошта відділення 15' }),
  },
  {
    name: 'pult misreading kept: «my details» taken for the name',
    text: 'Hi, my details:\nIoana Popescu, Strada Victoriei 25, 010061 Bucuresti, Romania, tel: 0722 123 456', cc: 'RO',
    want: E({ country: 'Румунія', name: 'my', surname: 'details', code: '+40', phone: '0722123456', city: 'Bucuresti', zip: '010061', addr: 'Strada Victoriei 25', note: 'Ioana Popescu' }),
  },
  {
    name: 'a short line with a digit continues the address',
    text: 'Мария Иванова\nул. Ленина 5\nкв. 12\n12345 Berlin\nGermany\n+49 151 23456789', cc: 'DE',
    want: E({ country: 'Німеччина', name: 'Мария', surname: 'Иванова', code: '+49', phone: '15123456789', city: 'Berlin', zip: '12345', addr: 'ул. Ленина 5, кв. 12' }),
  },
  {
    name: 'what fits no cell goes to the note',
    text: 'ciao! Giulia Rossi\nVia Roma 1\n00100 Roma\n+39 333 1234567\ngiulia.rossi@libero.it\ncitofono Rossi', cc: 'IT',
    want: E({ country: 'Італія', name: 'Giulia', surname: 'Rossi', code: '+39', phone: '3331234567', city: 'Roma', zip: '00100', addr: 'Via Roma 1', email: 'giulia.rossi@libero.it', note: 'citofono Rossi' }),
  },
  {
    name: 'no country anywhere: taken from the phone code',
    text: 'Telefon: +48 600 700 800\nEmail: test@example.pl', cc: '',
    want: E({ country: 'Польща', code: '+48', phone: '600700800', email: 'test@example.pl' }),
  },
  {
    name: 'one word becomes the city',
    text: 'Олена', cc: 'UA',
    want: E({ country: 'Україна', city: 'Олена' }),
  },
  {
    name: '00-prefixed international number, Czech zip with a space',
    text: 'Jan Novák, Václavské náměstí 1, 110 00 Praha, Czech, 00420 777 123 456', cc: 'CZ',
    want: E({ country: 'Чехія', name: 'Jan', surname: 'Novák', code: '+420', phone: '777123456', city: 'Praha', zip: '110 00', addr: 'Václavské náměstí 1' }),
  },
  {
    name: 'a four-digit zip outside BG/NL is not a zip',
    text: 'Getreidegasse 9, 5020 Salzburg\nLisa Maier\n+43 660 1234567', cc: 'AT',
    want: E({ country: 'Австрія', name: 'Lisa', surname: 'Maier', code: '+43', phone: '6601234567', addr: 'Getreidegasse 9', note: '5020 Salzburg' }),
  },
  {
    name: 'Dutch postcode with letters',
    text: 'Sophie de Vries, Damrak 1, 1012 LG Amsterdam, Nederland, +31 6 12345678', cc: 'NL',
    want: E({ country: 'Нідерланди', name: 'Sophie', surname: 'de Vries', code: '+31', phone: '612345678', city: 'Amsterdam', zip: '1012 LG', addr: 'Damrak 1' }),
  },
  {
    name: 'labelled recipient keeps the pult order (name, then surname)',
    text: 'Здравствуйте! Получатель: Коваленко Ирина\nГород: Одесса\nОтделение: 7\nТел: 050 111 22 33', cc: 'UA',
    want: E({ country: 'Україна', name: 'Коваленко', surname: 'Ирина', code: '+380', phone: '0501112233', city: 'Одесса', addr: '7' }),
  },
  {
    name: 'dashes before labels are dropped',
    text: '  - Name: Kate\n- Surname: Brown\n- City: Dublin\n- Zip: D02 X285\n- Phone: +353 85 123 4567', cc: 'IE',
    want: E({ country: 'Ірландія', name: 'Kate', surname: 'Brown', code: '+353', phone: '851234567', city: 'Dublin', zip: 'D02 X285' }),
  },
  {
    name: 'one line, everything in it',
    text: 'Петро Іваненко, Харків, Сумська 10, кв 5, 61000, 093-123-45-67, petro@ukr.net', cc: 'UA',
    want: E({ country: 'Україна', name: 'Петро', surname: 'Іваненко', code: '+380', phone: '0931234567', city: 'Харків', zip: '61000', addr: 'Сумська 10, кв 5', email: 'petro@ukr.net' }),
  },
  {
    name: 'empty message: only the blogger country',
    text: '', cc: 'UA',
    want: E({ country: 'Україна' }),
  },
];

describe('parseShip (the pult\'s «Використати»)', () => {
  for (const c of CASES) {
    it(c.name, () => {
      expect(parseShip(c.text, c.cc)).toEqual(c.want);
    });
  }
});
