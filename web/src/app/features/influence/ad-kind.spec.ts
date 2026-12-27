import { AD_KINDS, isAdKind, kindLabelKey } from './ad-kind';

describe('ad-kind', () => {
  it('counts the same kinds as adverts as the pult', () => {
    expect(AD_KINDS.filter((k) => isAdKind(k))).toEqual(['ad', 'ad_content', 'unboxing']);
    expect(isAdKind('')).toBeTrue();
    expect(isAdKind(undefined)).toBeTrue();
    expect(isAdKind('banner')).toBeFalse();
  });

  it('names only what is not an advert', () => {
    expect(kindLabelKey('presspack')).toBe('influence.adCard.kinds.presspack');
    for (const k of ['', undefined, 'ad', 'unboxing', 'banner']) expect(kindLabelKey(k)).toBe('');
  });
});
