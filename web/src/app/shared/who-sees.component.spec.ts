import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';
import { of, throwError } from 'rxjs';

import { ApiService } from '../core/api.service';
import { taskAudience } from './access';
import { WhoSeesComponent } from './who-sees.component';

describe('WhoSeesComponent', () => {
  const api = { get: jasmine.createSpy('get'), post: jasmine.createSpy('post') };
  let fixture: ComponentFixture<WhoSeesComponent>;
  const el = () => fixture.nativeElement as HTMLElement;

  beforeEach(() => {
    api.get.calls.reset();
    api.get.and.returnValue(of({ entries: [
      { kind: 'everyone', right: 'read' },
      { kind: 'person', right: 'act', email: 'a@x', name: 'Анна', roles: ['responsible'] },
    ] }));
    TestBed.configureTestingModule({
      imports: [WhoSeesComponent, TranslateModule.forRoot()],
      providers: [{ provide: ApiService, useValue: api }],
    });
    fixture = TestBed.createComponent(WhoSeesComponent);
  });

  const settle = (source: string) => {
    fixture.componentRef.setInput('source', source);
    fixture.detectChanges();
    tick(200);
    fixture.detectChanges();
  };

  it('lists what the server says, and asks once per real change', fakeAsync(() => {
    settle(taskAudience('T1', 'stamp'));
    expect(api.get).toHaveBeenCalledOnceWith('/tasks/T1/audience', undefined);
    expect(el().querySelectorAll('.ws__row').length).toBe(2);
    expect(el().textContent).toContain('Анна');

    settle(taskAudience('T1', 'stamp'));
    expect(api.get).toHaveBeenCalledTimes(1);

    settle(taskAudience('T1', 'stamp', 'restricted'));
    expect(api.get.calls.mostRecent().args).toEqual(['/tasks/T1/audience', { access: 'restricted' }]);
  }));

  it('says when the project\'s people are left out', fakeAsync(() => {
    settle(taskAudience('T1', 'stamp'));
    expect(el().querySelector('.ws__note--warn')).toBeNull();

    api.get.and.returnValue(of({ entries: [], projectPeopleLeftOut: true }));
    settle(taskAudience('T1', 'stamp2'));
    expect(el().querySelector('.ws__note--warn')).not.toBeNull();
  }));

  it('says so when it could not ask', fakeAsync(() => {
    api.get.and.returnValue(throwError(() => new Error('down')));
    settle(taskAudience('T1', 'stamp'));
    expect(el().querySelector('.ws__note')).not.toBeNull();
    expect(el().querySelector('.ws__row')).toBeNull();
  }));
});
