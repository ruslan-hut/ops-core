import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { NEVER, of, throwError } from 'rxjs';
import { ApiService } from '../../core/api.service';
import { ConfirmService } from '../../../ui/primitives/confirm.service';
import { PlaybookFormComponent } from './playbook-form.component';

describe('Playbook editor', () => {
  let editor: PlaybookFormComponent;
  let get: jasmine.Spy;
  let patch: jasmine.Spy;
  let ask: jasmine.Spy;
  const person = {email: 'former@example.org', name: 'Former assignee'};
  const step = {title: 'Review', durationDays: 0, offsetDays: 0, priority: 'medium', dependsOn: []};
  const template = {
    name: 'Campaign',
    steps: [
      {...step, id: 'a', defaultResponsible: person, ownerRole: 'CMO'},
      {...step, id: 'b', title: 'Publish', dependsOn: ['a'], description: 'Instructions'}
    ]
  };

  beforeEach(() => {
    get = jasmine.createSpy().and.returnValue(of(template));
    patch = jasmine.createSpy().and.returnValue(NEVER);
    ask = jasmine.createSpy().and.resolveTo(false);
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [
        provideRouter([]),
        {provide: ActivatedRoute, useValue: {snapshot: {paramMap: convertToParamMap({id: 'demo'})}}},
        {provide: ApiService, useValue: {get, patch}},
        {provide: ConfirmService, useValue: {ask}}
      ]
    }).overrideComponent(PlaybookFormComponent, {set: {template: '', imports: []}});
    editor = TestBed.createComponent(PlaybookFormComponent).componentInstance;
    editor.loadTemplate();
  });

  it('does not silently remove an existing blanked step or its references', () => {
    editor.f.steps[0].title = '  ';
    editor.submit(new Event('submit'));
    expect(patch).not.toHaveBeenCalled();
    expect(editor.f.steps[1].dependsOn).toEqual(['a']);
  });

  it('validates whole days without converting an empty number input into a milestone', () => {
    for (const days of [null, -1, 0.5, NaN]) expect(editor.validDays(days)).toBeFalse();
    expect(editor.validDays(0)).toBeTrue();
    editor.f.steps[0].durationDays = -1;
    editor.submit(new Event('submit'));
    expect(patch).not.toHaveBeenCalled();
  });

  it('preserves missing people, descriptions and step ids and blocks concurrent saves', async () => {
    editor.submit(new Event('submit'));
    editor.submit(new Event('submit'));
    expect(patch).toHaveBeenCalledTimes(1);
    expect(patch.calls.mostRecent().args[1].steps).toEqual(template.steps);
    expect(await editor.canLeave()).toBeFalse();
  });

  it('prevents indirect cycles between existing and new steps', () => {
    editor.addBlankStep();
    const [a, b, c] = editor.f.steps;
    editor.toggleDetails(c);
    editor.toggleDependency(c, b.id);
    editor.toggleDetails(a);
    editor.toggleDependency(a, c.id);
    expect(a.dependsOn).toEqual([]);
    expect(editor.blocked.has(c.id)).toBeTrue();
  });

  it('only removes links after confirming the affected steps', async () => {
    const [a, b] = editor.f.steps;
    await editor.removeStep(a, 0);
    expect(b.dependsOn).toEqual(['a']);
    ask.and.resolveTo(true);
    await editor.removeStep(a, 0);
    expect(editor.f.steps).toEqual([b]);
    expect(b.dependsOn).toEqual([]);
  });

  it('prompts on edits and clears the old role when switching positions', async () => {
    expect(await editor.canLeave()).toBeTrue();
    const a = editor.f.steps[0];
    editor.choosePosition(a, 'position1');
    editor.choosePosition(a, '');
    expect(a.ownerRole).toBe('');
    expect(await editor.canLeave()).toBeFalse();
    expect(ask).toHaveBeenCalledTimes(1);
  });

  it('distinguishes an unavailable template from a missing one', () => {
    get.and.returnValues(throwError(() => ({status: 503})), throwError(() => ({status: 404})));
    editor.loadTemplate();
    expect(editor.templateState()).toBe('failed');
    editor.loadTemplate();
    expect(editor.templateState()).toBe('missing');
  });
});
