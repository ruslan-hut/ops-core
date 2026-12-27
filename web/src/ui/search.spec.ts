import { matchesQuery, normSearch, searchTokens } from './search';

describe('matchesQuery', () => {
  const name = 'Артеменко Ксенія Андріївна';
  const email = 'managerofproduct@example.com';

  it('matches a word anywhere, not only at the start', () => {
    expect(matchesQuery('ксен', name, email)).toBeTrue();
    expect(matchesQuery('ртемЕ', name, email)).toBeTrue();
    expect(matchesQuery('дріїв', name, email)).toBeTrue();
  });

  it('matches words in any order', () => {
    expect(matchesQuery('ксенія артеменко', name, email)).toBeTrue();
    expect(matchesQuery('  артеменко   ксен ', name, email)).toBeTrue();
  });

  it('searches name and email together', () => {
    expect(matchesQuery('managerof', name, email)).toBeTrue();
    expect(matchesQuery('артеменко managerof', name, email)).toBeTrue();
  });

  it('needs every word to match', () => {
    expect(matchesQuery('ксенія поліщук', name, email)).toBeFalse();
  });

  it('treats apostrophe variants as one', () => {
    expect(matchesQuery("мар'ян", 'Марʼяна Коваль')).toBeTrue();
    expect(matchesQuery('мар’ян', "Мар'яна Коваль")).toBeTrue();
  });

  it('matches everything on a blank query and survives missing fields', () => {
    expect(matchesQuery('', name)).toBeTrue();
    expect(matchesQuery('   ', undefined)).toBeTrue();
    expect(matchesQuery('x', undefined, null)).toBeFalse();
  });
});

describe('normSearch / searchTokens', () => {
  it('lowercases and collapses whitespace', () => {
    expect(normSearch('  A  b ')).toBe('a b');
    expect(searchTokens(' Ксенія  Артеменко ')).toEqual(['ксенія', 'артеменко']);
    expect(searchTokens('')).toEqual([]);
  });
});
