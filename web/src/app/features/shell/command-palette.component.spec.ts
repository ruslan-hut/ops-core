import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { signal } from '@angular/core';
import { ComponentFixture, TestBed, fakeAsync, tick } from '@angular/core/testing';
import { Router } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';

import { ProjectsStore } from '../../state/projects.store';
import { TasksStore } from '../../state/tasks.store';
import { CommandPaletteComponent } from './command-palette.component';

describe('CommandPaletteComponent', () => {
  const LOADED = 'T969a254f-0a59-4456-ae40-8503ce4af285';
  const REMOTE = 'Tc32d41b2-f27b-456c-ab5a-35e066b66012';
  const loaded = { id: LOADED, title: 'Loaded task', status: 'in_progress' };
  const remote = { id: REMOTE, title: 'Remote task', status: 'closed' };
  const facade = { id: 'T11111111-0a59-4456-ae40-8503ce4af285', title: 'Paint the facade', status: 'draft' };
  /** Its number happens to spell the word. */
  const facadeByRef = { id: 'Tfacade01-f27b-456c-ab5a-35e066b66012', title: 'Numbered task', status: 'closed' };

  let fixture: ComponentFixture<CommandPaletteComponent>;
  let http: HttpTestingController;
  let navigate: jasmine.Spy;
  const tasks = signal<object[]>([]);

  const el = () => fixture.nativeElement as HTMLElement;
  const texts = (sel: string) => Array.from(el().querySelectorAll(sel)).map((n) => n.textContent!.trim());
  const labels = () => texts('.cmdk__item-label');
  const url = (ref: string) => `/api/v1/tasks/resolve/${ref}`;
  const input = () => el().querySelector<HTMLInputElement>('.cmdk__input')!;

  function type(q: string): void {
    input().value = q;
    input().dispatchEvent(new Event('input'));
    fixture.detectChanges();
  }

  function key(k: string): void {
    input().dispatchEvent(new KeyboardEvent('keydown', { key: k }));
    fixture.detectChanges();
  }

  /** Lets the typing pause pass and answers the request for `ref`. */
  function answer(ref: string, found: object[]): void {
    tick(200);
    http.expectOne(url(ref)).flush({ tasks: found });
    fixture.detectChanges();
  }

  function open(): void {
    fixture.componentInstance.show();
    fixture.detectChanges();
    tick();
    fixture.detectChanges();
  }

  beforeEach(() => {
    tasks.set([loaded, facade]);
    TestBed.configureTestingModule({
      imports: [CommandPaletteComponent, TranslateModule.forRoot()],
      providers: [
        provideHttpClient(), provideHttpClientTesting(),
        { provide: TasksStore, useValue: { tasks } },
        { provide: ProjectsStore, useValue: { projects: signal([{ id: 'p1', name: 'Facade project' }]) } },
      ],
    });
    http = TestBed.inject(HttpTestingController);
    navigate = spyOn(TestBed.inject(Router), 'navigate').and.resolveTo(true);
    fixture = TestBed.createComponent(CommandPaletteComponent);
    fixture.detectChanges();
  });
  afterEach(() => http.verify());

  const queries: [query: string, ref: string][] = [
    ['T969a254f', 'T969a254f'],
    ['969A254F', 'T969a254f'],
    [LOADED, LOADED],
    [`https://ops.example.com/task/T969a254f`, 'T969a254f'],
    [`https://ops.example.com/work/board?open=${LOADED}`, LOADED],
  ];
  for (const [query, ref] of queries) {
    it(`finds a loaded task by ${query}, once, and Enter opens it`, fakeAsync(() => {
      open();
      type(query);
      expect(labels()).toEqual(['Loaded task']);
      answer(ref, [loaded]);
      expect(labels()).toEqual(['Loaded task']);
      expect(texts('.cmdk__item-sub')).toEqual(['T969a254f · task.status.in_progress']);
      key('Enter');
      expect(navigate).toHaveBeenCalledOnceWith(['/work', 'board'], { queryParams: { open: LOADED } });
    }));
  }

  it('finds a task outside the loaded list, without "nothing found" while asking', fakeAsync(() => {
    open();
    type('c32d41b2');
    expect(texts('.cmdk__empty')).toEqual(['common.loading']);
    answer('Tc32d41b2', [remote]);
    expect(labels()).toEqual(['Remote task']);
    key('Enter');
    expect(navigate).toHaveBeenCalledOnceWith(['/work', 'board'], { queryParams: { open: REMOTE } });
  }));

  it('says nothing was found once the server knows no such task', fakeAsync(() => {
    open();
    type('Tc32d41b2');
    answer('Tc32d41b2', []);
    expect(texts('.cmdk__empty')).toEqual(['cmdk.empty']);
  }));

  it('keeps finding by title a word made of hex letters', fakeAsync(() => {
    open();
    type('facade');
    expect(labels()).toEqual(['Paint the facade', 'Facade project']);
    answer('Tfacade', []);
    expect(labels()).toEqual(['Paint the facade', 'Facade project']);
    expect(texts('.cmdk__group')).toEqual(['cmdk.sections.task', 'cmdk.sections.project']);
  }));

  it('puts the task found by number first, each group headed once', fakeAsync(() => {
    open();
    type('facade');
    answer('Tfacade', [facadeByRef]);
    expect(labels()).toEqual(['Numbered task', 'Paint the facade', 'Facade project']);
    expect(texts('.cmdk__group')).toEqual(['cmdk.sections.ref', 'cmdk.sections.task', 'cmdk.sections.project']);
    key('Enter');
    expect(navigate).toHaveBeenCalledOnceWith(['/work', 'board'], { queryParams: { open: facadeByRef.id } });
  }));

  it('lists a task matching by both number and title once', fakeAsync(() => {
    tasks.set([{ ...facadeByRef, title: 'Facade works' }]);
    open();
    type('facade');
    answer('Tfacade', [facadeByRef]);
    expect(labels()).toEqual(['Facade works', 'Facade project']);
    expect(texts('.cmdk__group')).toEqual(['cmdk.sections.ref', 'cmdk.sections.project']);
  }));

  it('keeps the row picked with the arrows when the answer lands above it', fakeAsync(() => {
    open();
    type('facade');
    key('ArrowDown');
    answer('Tfacade', [facadeByRef]);
    expect(texts('.cmdk__item--active .cmdk__item-label')).toEqual(['Facade project']);
  }));

  it('opens the first row on Enter even after an arrow pressed while waiting', fakeAsync(() => {
    open();
    type('Tc32d41b2');
    key('ArrowDown');
    answer('Tc32d41b2', [remote]);
    key('Enter');
    expect(navigate).toHaveBeenCalledOnceWith(['/work', 'board'], { queryParams: { open: REMOTE } });
  }));

  it('drops the request of an outdated query', fakeAsync(() => {
    open();
    type('Tc32d41b2');
    tick(200);
    const stale = http.expectOne(url('Tc32d41b2'));
    type('T0034ff');
    expect(stale.cancelled).toBeTrue();
    answer('T0034ff', []);
    expect(labels()).toEqual([]);
  }));

  it('does not carry an answer over to the next query', fakeAsync(() => {
    open();
    type('Tc32d41b2');
    answer('Tc32d41b2', [remote]);
    type('T0034ff');
    expect(labels()).toEqual([]);
    expect(texts('.cmdk__empty')).toEqual(['common.loading']);
    answer('T0034ff', []);
  }));

  it('asks once for a number typed without a pause, and never for a word', fakeAsync(() => {
    open();
    type('c32d41');
    tick(100);
    type('c32d41b2');
    answer('Tc32d41b2', []);
    type('zzzz');
    tick(200);
    http.expectNone(() => true);
    expect(texts('.cmdk__empty')).toEqual(['cmdk.empty']);
  }));

  it('cancels the request when it closes', fakeAsync(() => {
    open();
    type('Tc32d41b2');
    tick(200);
    const req = http.expectOne(url('Tc32d41b2'));
    el().querySelector<HTMLElement>('.cmdk__scrim')!.click();
    fixture.detectChanges();
    expect(req.cancelled).toBeTrue();
  }));

  it('survives a failed request and asks again for the next number', fakeAsync(() => {
    open();
    type('Tc32d41b2');
    tick(200);
    http.expectOne(url('Tc32d41b2')).error(new ProgressEvent('error'));
    fixture.detectChanges();
    expect(texts('.cmdk__empty')).toEqual(['cmdk.empty']);
    type('Tc32d41b2-f27b');
    answer('Tc32d41b2-f27b', [remote]);
    expect(labels()).toEqual(['Remote task']);
  }));
});
