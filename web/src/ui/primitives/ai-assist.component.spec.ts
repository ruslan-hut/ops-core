import { ComponentFixture, TestBed } from '@angular/core/testing';
import { TranslateModule } from '@ngx-translate/core';
import { AiAssistComponent, DsAiModelOption } from './ai-assist.component';

const MODELS: DsAiModelOption[] = [
  { id: 'claude-haiku-5-5', label: 'Claude Haiku 5.5' },
  { id: 'claude-opus-5-5', label: 'Claude Opus 5.5' },
];

describe('AiAssistComponent', () => {
  let fixture: ComponentFixture<AiAssistComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [AiAssistComponent, TranslateModule.forRoot()],
    }).compileComponents();
    fixture = TestBed.createComponent(AiAssistComponent);
    fixture.componentRef.setInput('models', MODELS);
    fixture.componentRef.setInput('value', 'claude-opus-5-5');
    fixture.detectChanges();
  });

  function select(): HTMLSelectElement | null {
    return fixture.nativeElement.querySelector('.ds-ai__select');
  }
  function button(): HTMLButtonElement {
    return fixture.nativeElement.querySelector('button');
  }

  it('emits run with the chosen model', () => {
    let ran = '';
    fixture.componentInstance.run.subscribe((m: string) => (ran = m));
    select()!.value = 'claude-haiku-5-5';
    select()!.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    button().click();
    expect(ran).toBe('claude-haiku-5-5');
  });

  it('hides the picker when there is only one model', () => {
    fixture.componentRef.setInput('models', [MODELS[1]]);
    fixture.detectChanges();
    expect(select()).toBeNull();
  });

  it('locks the picker while a run is in flight', () => {
    fixture.componentRef.setInput('loading', true);
    fixture.detectChanges();
    expect(select()!.disabled).toBeTrue();
  });
});
