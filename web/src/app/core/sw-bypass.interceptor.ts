import { HttpInterceptorFn } from '@angular/common/http';

/**
 * Keeps multipart uploads away from the service worker.
 *
 * ngsw only *caches* GETs, but its fetch handler still answers every request
 * and re-issues the ones it doesn't cache through `fetch(event.request)`
 * inside the worker. On WebKit a request whose body is a `FormData` cannot be
 * replayed that way — the body stream is already spoken for — and the upload
 * dies with "could not process multipart message". It shows up only on an
 * installed PWA on iOS, because that is where the worker is both registered
 * and the only path to the network.
 *
 * `ngsw-bypass` makes the worker ignore the request entirely (Driver.onFetch),
 * so the page's own fetch reaches the network untouched. Scoped to bodies that
 * are FormData: everything else is a JSON body, which replays fine and should
 * keep going through the worker.
 */
export const swBypassInterceptor: HttpInterceptorFn = (req, next) => {
  if (typeof FormData === 'undefined' || !(req.body instanceof FormData)) {
    return next(req);
  }
  return next(req.clone({ setHeaders: { 'ngsw-bypass': 'true' } }));
};
