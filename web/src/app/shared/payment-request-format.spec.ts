import { DELETED_STATUS, formatAmount, paymentDisplayStatus, paymentStatusToken, recipientKindKey } from './payment-request-format';

describe('formatAmount', () => {
  it('groups for the locale and keeps every digit', () => {
    expect(formatAmount('1234567.50', 'en')).toBe('1,234,567.50');
    expect(formatAmount('12345678901234567890.12', 'en')).toBe('12,345,678,901,234,567,890.12');
  });

  it('uses the separators of the reader', () => {
    const uk = formatAmount('1234.5', 'uk');
    expect(uk.replace(/\s/g, ' ')).toBe('1 234,50');
  });

  it('always shows two decimal digits', () => {
    expect(formatAmount('999', 'en')).toBe('999.00');
    expect(formatAmount('-1000', 'en')).toBe('-1,000.00');
    expect(formatAmount('5211.7', 'en')).toBe('5,211.70');
    expect(formatAmount('0.125', 'en')).toBe('0.125');
  });

  it('shows anything else as it came', () => {
    expect(formatAmount('12,5 грн', 'en')).toBe('12,5 грн');
    expect(formatAmount('', 'en')).toBe('');
    expect(formatAmount(undefined, 'en')).toBe('');
  });
});

describe('paymentStatusToken', () => {
  it('colours the known statuses and leaves new ones neutral', () => {
    expect(paymentStatusToken('Отказано')).toBe('blocked');
    expect(paymentStatusToken('НовыйСтатус')).toBeUndefined();
  });
});

describe('recipientKindKey', () => {
  it('names what is not a payee', () => {
    expect(recipientKindKey('СтатьиЗатрат')).toBe('paymentRequests.recipientKind.costArticle');
    expect(recipientKindKey('Налоги')).toBe('paymentRequests.recipientKind.tax');
  });

  it('leaves a counterparty, nothing and a new catalog as a plain recipient', () => {
    expect(recipientKindKey('Контрагенты')).toBeUndefined();
    expect(recipientKindKey(undefined)).toBeUndefined();
    expect(recipientKindKey('НовыйСправочник')).toBeUndefined();
  });
});

describe('paymentDisplayStatus', () => {
  it('shows the deletion mark over the last status, in red', () => {
    expect(paymentDisplayStatus({ status: 'Утверждено', active: false })).toBe(DELETED_STATUS);
    expect(paymentStatusToken(DELETED_STATUS)).toBe('blocked');
  });

  it('keeps 1C\'s status on a live request', () => {
    expect(paymentDisplayStatus({ status: 'Утверждено', active: true })).toBe('Утверждено');
    expect(paymentDisplayStatus({ status: 'Подготовка' })).toBe('Подготовка');
  });
});
