import { ApplicationConfig, LOCALE_ID, inject, isDevMode, provideZoneChangeDetection } from '@angular/core';
import { ActivatedRouteSnapshot, BaseRouteReuseStrategy, RouteReuseStrategy, provideRouter, withComponentInputBinding } from '@angular/router';
import { HttpClient, provideHttpClient, withInterceptors, withFetch } from '@angular/common/http';
import { provideAnimations } from '@angular/platform-browser/animations';
import { provideServiceWorker } from '@angular/service-worker';
import { TranslateLoader, TranslateParser, provideTranslateService } from '@ngx-translate/core';
import { TranslateHttpLoader } from '@ngx-translate/http-loader';

import { routes } from './app.routes';
import { apiErrorInterceptor } from './core/api-error.interceptor';
import { authInterceptor } from './core/auth.interceptor';
import { swBypassInterceptor } from './core/sw-bypass.interceptor';
import { DEFAULT_LANGUAGE } from './core/i18n/language';
import { SingleBraceTranslateParser } from './core/i18n/single-brace.parser';
import { ActiveLocaleId } from './core/i18n/locale';
import { TranslationService } from './core/i18n/translation.service';

export function translationLoaderFactory(http: HttpClient): TranslateLoader {
  return new TranslateHttpLoader(http, '/assets/i18n/', '.json');
}

export class RecordReuseStrategy extends BaseRouteReuseStrategy {
  override shouldReuseRoute(next: ActivatedRouteSnapshot, current: ActivatedRouteSnapshot): boolean {
    if (!super.shouldReuseRoute(next, current)) return false;
    const key = next.routeConfig?.data?.['recordKey'];
    if (!key) return true;
    return key === 'id'
      ? next.paramMap.get(key) === current.paramMap.get(key)
      : next.queryParamMap.get(key) === current.queryParamMap.get(key);
  }
}

export const appConfig: ApplicationConfig = {
  providers: [
    provideZoneChangeDetection({ eventCoalescing: true }),
    { provide: RouteReuseStrategy, useClass: RecordReuseStrategy },
    provideRouter(routes, withComponentInputBinding()),
    // Order matters: apiErrorInterceptor wraps authInterceptor, so the
    // failure it reports is the one left after the refresh-and-retry,
    // not the 401 that set the retry off.
    provideHttpClient(withFetch(), withInterceptors([apiErrorInterceptor, authInterceptor, swBypassInterceptor])),
    provideAnimations(),

    provideTranslateService({
      defaultLanguage: DEFAULT_LANGUAGE,
      loader: {
        provide: TranslateLoader,
        useFactory: translationLoaderFactory,
        deps: [HttpClient]
      },
      parser: {
        provide: TranslateParser,
        useClass: SingleBraceTranslateParser
      }
    }),
    { provide: LOCALE_ID, useFactory: () => new ActiveLocaleId(inject(TranslationService)) },

    provideServiceWorker('ngsw-worker.js', {
      enabled: !isDevMode(),
      registrationStrategy: 'registerWhenStable:30000'
    })
  ]
};
