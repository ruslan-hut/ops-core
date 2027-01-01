import { TestBed } from '@angular/core/testing';
import { RouteReuseStrategy, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { provideHttpClient } from '@angular/common/http';
import { provideHttpClientTesting, HttpTestingController } from '@angular/common/http/testing';
import { TranslateModule } from '@ngx-translate/core';
import { of, Subject, throwError } from 'rxjs';
import { RecordReuseStrategy } from '../../app.config';
import { routes } from '../../app.routes';
import { ConfirmService } from '../../../ui';
import { UserDetailComponent } from '../users/user-detail.component';
import { ServiceDetailComponent } from './service-detail.component';
import { AdminRead } from './admin-read';

describe('Administration records', () => {
  const admin = routes.flatMap((r) => r.children ?? []).find((r) => r.path === 'admin')!;
  const ask = jasmine.createSpy().and.resolveTo(false);

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [
        provideRouter(admin.children!), provideHttpClient(), provideHttpClientTesting(),
        { provide: RouteReuseStrategy, useClass: RecordReuseStrategy },
        { provide: ConfirmService, useValue: { ask } },
      ],
    });
  });

  it('cancels the previous history and retries only the current read', () => {
    const read = TestBed.runInInjectionContext(() => new AdminRead());
    const previous = new Subject<string>();
    const apply = jasmine.createSpy();
    read.load(() => previous, apply);
    let fail = true;
    read.load(() => fail ? throwError(() => new Error()) : of('current'), apply);
    previous.next('obsolete');
    expect(apply).not.toHaveBeenCalled();
    expect(read.state()).toBe('failed');
    fail = false;
    read.retry();
    expect(apply).toHaveBeenCalledOnceWith('current');
    expect(read.state()).toBe('ready');
  });

  it('keeps unsaved user edits and loads the next user only after discard', async () => {
    const harness = await RouterTestingHarness.create();
    const http = TestBed.inject(HttpTestingController);
    const page = await harness.navigateByUrl('/users/U1', UserDetailComponent);
    const users = ['U1', 'U2'].map(id => ({ id, name: id, email: id + '@example.com', systemRole: 'user' }));
    http.expectOne(r => r.url.endsWith('/users')).flush(users);
    page['form'].name = 'Draft';
    expect(await harness.navigateByUrl('/users/U2', UserDetailComponent)).toBe(page);
    expect(page['form'].name).toBe('Draft');
    page['form'].name = 'U1';
    const next = await harness.navigateByUrl('/users/U2', UserDetailComponent);
    http.expectOne(r => r.url.endsWith('/users')).flush(users);
    expect(next['form'].name).toBe('U2');
    expect(next['userId']).toBe('U2');
  });

  it('writes to the displayed service and protects pending changes', async () => {
    const harness = await RouterTestingHarness.create();
    const http = TestBed.inject(HttpTestingController);
    await harness.navigateByUrl('/services/first', ServiceDetailComponent);
    const page = await harness.navigateByUrl('/services/second', ServiceDetailComponent);
    const service = { id: 'second', name: 'Example', active: true, roles: [], redirectUris: [] };
    http.expectOne(r => r.url.endsWith('/services/second')).flush({ service, grants: [], setup: { ready: true } });
    page['formName'] = 'Edited';
    expect(await page.canLeave()).toBeFalse();
    page['save']();
    expect(page.canLeave()).toBeFalse();
    const patch = http.expectOne(r => r.method === 'PATCH');
    expect(patch.request.url).toMatch(/services\/second$/);
    patch.flush({ service: { ...service, name: 'Edited' } });
    expect(page.canLeave()).toBeTrue();
  });
});
