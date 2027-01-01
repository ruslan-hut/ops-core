import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { WorkstationComponent } from './workstation.component';
import { WorkstationsComponent } from './workstations.component';

describe('Workstation screens', () => {
  const url = '/api/v1/security/workstations';
  const unavailable = { status: 503, statusText: 'Unavailable' };
  const pc = { computer: 'PC-A', active: true, expectedMode: 'Clean', note: 'Desk', flags: [], lastByTrigger: {} };
  const detail = { workstation: pc, runs: [], canEdit: true };
  let http: HttpTestingController;
  let fixture: ComponentFixture<WorkstationComponent>;
  const root = () => fixture.nativeElement as HTMLElement;

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [WorkstationComponent, WorkstationsComponent, TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(WorkstationComponent);
  });
  afterEach(() => http.verify());

  function open(computer = pc.computer): void {
    fixture.componentRef.setInput('computer', computer);
    fixture.detectChanges();
  }

  it('cancels the previous read and save when the routed PC changes', () => {
    open();
    const first = http.expectOne(url + '/PC-A');
    open('PC-B');
    expect(first.cancelled).toBeTrue();
    http.expectOne(url + '/PC-B').flush({ ...detail, workstation: { ...pc, computer: 'PC-B' } });
    fixture.detectChanges();
    fixture.componentInstance.save();
    const save = http.expectOne(url + '/PC-B');
    expect(save.request.method).toBe('PATCH');
    open();
    expect(save.cancelled).toBeTrue();
    expect(root().querySelector('.wd__edit')).toBeNull();
    http.expectOne(url + '/PC-A').flush({ ...detail, canEdit: false });
    fixture.detectChanges();
    fixture.componentInstance.save();
    expect(root().querySelector('.wd__edit')).toBeNull();
  });

  it('keeps edits made during the previous save and prevents duplicate writes', () => {
    open();
    http.expectOne(url + '/PC-A').flush(detail);
    fixture.detectChanges();
    fixture.componentInstance.save();
    fixture.componentInstance.save();
    const save = http.expectOne(url + '/PC-A');
    const input = root().querySelector<HTMLInputElement>('ds-input input')!;
    input.value = 'Updated';
    input.dispatchEvent(new Event('input'));
    fixture.detectChanges();
    save.flush(detail);
    fixture.detectChanges();
    expect(input.value).toBe('Updated');
    fixture.componentInstance.save();
    const next = http.expectOne(url + '/PC-A');
    expect(next.request.body.note).toBe('Updated');
    next.flush({ workstation: { ...pc, note: 'Updated' } });
  });

  it('retries the same PC and preserves the query on return', () => {
    fixture.componentRef.setInput('q', 'Desk');
    open();
    http.expectOne(url + '/PC-A').flush({}, unavailable);
    fixture.detectChanges();
    root().querySelector<HTMLButtonElement>('.wd__state button')!.click();
    http.expectOne(url + '/PC-A').flush({}, { status: 404, statusText: 'Not Found' });
    fixture.detectChanges();
    expect(root().querySelector('.wd__state button')).toBeNull();
    expect(root().querySelector('ds-page a')?.getAttribute('href')).toContain('/security?q=Desk');
  });

  it('exposes the same run details on both layouts', () => {
    open();
    http.expectOne(url + '/PC-A').flush({
      ...detail, runs: [{ runId: '01', trigger: 'Scheduled', mode: 'Clean', user: 'operator', bytes: 42, skipped: 5 }],
    });
    fixture.detectChanges();
    root().querySelector<HTMLButtonElement>('.wd__desktop button')!.click();
    fixture.detectChanges();
    for (const selector of ['.wd__mobile', '.wd__desktop']) {
      expect(root().querySelector(selector + ' .wd__details')?.textContent).toContain('operator');
      expect(root().querySelector(selector + ' button')?.getAttribute('aria-expanded')).toBe('true');
    }
  });

  it('clears the last check and stale list on a failed refresh', () => {
    const list = TestBed.createComponent(WorkstationsComponent);
    list.detectChanges();
    http.expectOne(url).flush({ workstations: [pc], check: { silentWorkdays: 3 } });
    list.detectChanges();
    expect(list.nativeElement.querySelector('.ws__mobile').textContent).toContain('Desk');
    list.componentInstance.load();
    http.expectOne(url).flush({}, unavailable);
    list.detectChanges();
    expect(list.nativeElement.querySelector('.ws__check')).toBeNull();
    expect(list.nativeElement.querySelector('.ws__link')).toBeNull();
  });
});
