import { parseRedirects, roleName } from './service-access.store';

describe('service access helpers', () => {
  it('reads redirect URIs one a line, blanks dropped', () => {
    expect(parseRedirects(' https://a.example.com/cb \r\n\n http://localhost:5173/cb\n')).toEqual([
      'https://a.example.com/cb',
      'http://localhost:5173/cb',
    ]);
    expect(parseRedirects('')).toEqual([]);
  });

  it('names a role in the current language, the code when unknown', () => {
    const roles = [{ code: 'manager', nameEn: 'Manager', nameUk: 'Menedzher' }];
    expect(roleName(roles, 'manager', 'en')).toBe('Manager');
    expect(roleName(roles, 'manager', 'uk')).toBe('Menedzher');
    expect(roleName(roles, 'admin', 'en')).toBe('admin');
    expect(roleName(roles, undefined, 'en')).toBe('');
  });
});
