import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { TranslateModule } from '@ngx-translate/core';
import { IntegrationsStore } from '../../state/integrations.store';
import { AiSettingsComponent } from './ai-settings.component';
import { GuideSettingsComponent } from './guide-settings.component';
import { MailComponent } from './mail.component';
import { OnecAuditRunnerComponent } from './onec-audit-runner.component';

describe('Integration settings', () => {
  let http: HttpTestingController;
  const unavailable = { status: 503, statusText: 'Unavailable' };
  const request = (path: string, method = 'GET') =>
    http.expectOne(r => r.method === method && r.url.split('?')[0].endsWith('/admin/' + path));

  beforeEach(() => {
    TestBed.configureTestingModule({
      imports: [TranslateModule.forRoot()],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('requires a current account read and keeps the issued key on screen', () => {
    const settings = { onecAuditRunnerEmail: 'agent@example.com', onecAuditRunnerKeyConfigured: true };
    TestBed.inject(IntegrationsStore).loadSettings().subscribe();
    request('settings').flush(settings);
    const page = TestBed.createComponent(OnecAuditRunnerComponent).componentInstance;
    page.ngOnInit();
    page.rotate();
    request('settings').flush({}, unavailable);
    page.saveEmail();
    page.rotate();
    http.expectNone(r => r.method !== 'GET');
    page.settingsRead.retry();
    request('settings').flush(settings);
    expect(page.email()).toBe(settings.onecAuditRunnerEmail);
    page.rotate();
    expect(page.canLeave()).toBe(false);
    request('settings/onec-audit-runner-key', 'POST').flush({ settings, apiKey: 'sample' });
    expect(page.canLeave()).toBe(false);
    page.rotate();
    page.issuedKey.set(null);
    expect(page.canLeave()).toBe(true);
  });

  it('serializes AI model changes', () => {
    const page = TestBed.createComponent(AiSettingsComponent).componentInstance;
    page.ngOnInit();
    request('ai').flush({ defaultModel: 'a', models: [] });
    page.setModel('b');
    page.setModel('c');
    const write = request('ai', 'PATCH');
    expect(write.request.body).toEqual({ defaultModel: 'b' });
    write.flush({ defaultModel: 'b', models: [] });
    expect(page.saving()).toBeFalse();
  });

  it('retains edited guide fields across a failed refresh and updates the rest', () => {
    const page = TestBed.createComponent(GuideSettingsComponent).componentInstance;
    const guide = { model: '', maxTurns: 4, maxIterations: 3, timeoutSec: 60 };
    page.ngOnInit();
    request('settings').flush({ guide });
    page.form.maxTurns = 7;
    page.refresh();
    request('settings').flush({}, unavailable);
    page.settingsRead.retry();
    request('settings').flush({ guide: { ...guide, timeoutSec: 90 } });
    expect(page.form).toEqual({ ...guide, maxTurns: 7, timeoutSec: 90 });
  });

  it('cancels a pending history version when the editor closes', async () => {
    const page = TestBed.createComponent(GuideSettingsComponent).componentInstance;
    page.openPrompt();
    request('settings/guide-prompt').flush({ text: 'current' });
    request('settings/guide-prompt/versions').flush({ versions: [], total: 0 });
    await page.openVersion({ id: 'V1', action: 'saved', bytes: 3, at: '', by: '' });
    const read = request('settings/guide-prompt/versions/V1');
    page.closePrompt();
    expect(read.cancelled).toBeTrue();
    expect(page.promptDraft()).toBe('');
  });

  it('retries only the system read after a mail write and preserves edited fields', () => {
    const page = TestBed.createComponent(MailComponent).componentInstance;
    page.ngOnInit();
    request('settings').flush({});
    request('system').flush({ mail: { senderName: 'Original' } });
    page['edit']('senderName', 'Edited');
    page['patch']({ enabled: true });
    request('settings', 'PATCH').flush({});
    request('system').flush({}, unavailable);
    page['systemRead'].retry();
    request('system').flush({ mail: { sender: 'mail@example.com' } });
    expect(page['draft']()).toEqual({ senderName: 'Edited', senderEmail: 'mail@example.com', replyTo: '' });
  });
});
