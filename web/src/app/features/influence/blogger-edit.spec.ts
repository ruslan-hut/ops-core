import { Blogger } from '../../state/influence.store';
import { bloggerBody } from './blogger-edit.component';

describe('bloggerBody', () => {
  it('sends only the fields the server takes, numbers as numbers', () => {
    const stored = {
      id: 'BL1', handle: 'anna.nails', name: 'Anna', createdAt: '2026-10-25T13:11:44Z',
      hasShipping: true, followers: '12000', er: '3.5', rating: 4, promoCode: 'ANNA10',
    } as unknown as Partial<Blogger>;
    const body = bloggerBody(stored);
    expect(Object.keys(body)).not.toContain('id');
    expect(Object.keys(body)).not.toContain('createdAt');
    expect(Object.keys(body)).not.toContain('hasShipping');
    expect(body['followers']).toBe(12000);
    expect(body['er']).toBe(3.5);
    expect(body['rating']).toBe(4);
    expect(body['promoCode']).toBe('ANNA10');
  });
});
