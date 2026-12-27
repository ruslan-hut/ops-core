import { defaultRespView, respViewFromParams, respViewQueryParams, RespViewState } from './responsibility.view';

describe('respViewFromParams', () => {
  it('lands an editor on the process tree', () => {
    expect(respViewFromParams({}, true)).toEqual({ view: 'processes', tab: 'tree', mine: false });
  });

  it('lands a reader on their own matrix rows', () => {
    expect(respViewFromParams({}, false)).toEqual({ view: 'matrix', tab: 'tree', mine: true });
  });

  it('reads explicit values', () => {
    expect(respViewFromParams({ view: 'matrix', tab: 'table', mine: '1' }, true))
      .toEqual({ view: 'matrix', tab: 'table', mine: true });
  });

  it('lets a reader turn the personal filter off', () => {
    expect(respViewFromParams({ mine: '0' }, false).mine).toBeFalse();
  });

  it('falls back to the default on unknown values', () => {
    expect(respViewFromParams({ view: 'kanban', tab: 'grid', mine: 'yes' }, false))
      .toEqual(defaultRespView(false));
  });
});

describe('respViewQueryParams', () => {
  it('drops every param that equals the default', () => {
    for (const canEdit of [true, false]) {
      expect(respViewQueryParams(defaultRespView(canEdit), canEdit))
        .toEqual({ view: null, tab: null, mine: null });
    }
  });

  it('round-trips through the params', () => {
    const states: RespViewState[] = [
      { view: 'matrix', tab: 'table', mine: false },
      { view: 'processes', tab: 'table', mine: true },
      { view: 'matrix', tab: 'tree', mine: true },
    ];
    for (const canEdit of [true, false]) {
      for (const s of states) {
        expect(respViewFromParams(respViewQueryParams(s, canEdit), canEdit)).toEqual(s);
      }
    }
  });
});
