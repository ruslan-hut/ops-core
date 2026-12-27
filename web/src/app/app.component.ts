import { Component, OnInit, inject } from '@angular/core';
import { RouterOutlet } from '@angular/router';
import { AuthService } from './core/auth.service';
import { ThemeService } from './core/theme.service';
import { TranslationService } from './core/i18n/translation.service';
import { SwUpdateService } from './core/sw-update.service';
import { ConfirmHostComponent } from '../ui/primitives/confirm.component';
import { ToastHostComponent } from '../ui/primitives/toast.component';

@Component({
  selector: 'op-root',
  standalone: true,
  imports: [RouterOutlet, ConfirmHostComponent, ToastHostComponent],
  template: `
    <router-outlet />
    <!-- Both live above the outlet so a dialog or a toast outlives the
         navigation that raised it. -->
    <ds-confirm-host />
    <ds-toast-host />
  `
})
export class AppComponent implements OnInit {
  private readonly auth = inject(AuthService);
  // Eager-inject so their constructor effects (theme + lang) run on bootstrap.
  private readonly _theme = inject(ThemeService);
  private readonly _i18n = inject(TranslationService);
  private readonly swUpdate = inject(SwUpdateService);

  ngOnInit(): void {
    this.auth.bootstrap();   // resume WebSocket on reload when session exists
    this.swUpdate.init();
  }
}
