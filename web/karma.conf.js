// Karma configuration for the Angular unit-test suite.
//
// We pin the browser to the Chromium that puppeteer downloads so the
// suite is reproducible everywhere — the dev container (no system
// Chrome), CI runners, and a fresh laptop — without depending on a
// globally-installed browser. CHROME_BIN is resolved from puppeteer
// at load time; the GitHub Actions runner can still override it via
// the env var if it prefers its preinstalled Chrome.
//
// ChromeHeadlessCI adds --no-sandbox because Chromium can't sandbox
// inside an unprivileged container; without it headless Chrome exits
// immediately on boot.
//
// puppeteer's own executablePath() is async in current versions, which
// karma can't consume, so we resolve the installed browser binary
// synchronously by globbing puppeteer's cache dir. An explicit
// CHROME_BIN (set by a CI runner with its own Chrome) always wins.
function resolveChromeBin() {
  if (process.env.CHROME_BIN) return process.env.CHROME_BIN;
  const fs = require('fs');
  const path = require('path');
  const cacheDir =
    process.env.PUPPETEER_CACHE_DIR ||
    path.join(require('os').homedir(), '.cache', 'puppeteer');
  const chromeRoot = path.join(cacheDir, 'chrome');
  if (fs.existsSync(chromeRoot)) {
    for (const rev of fs.readdirSync(chromeRoot)) {
      // Platform layouts puppeteer uses inside its cache dir.
      const candidates = [
        path.join(chromeRoot, rev, 'chrome-linux64', 'chrome'),
        path.join(chromeRoot, rev, 'chrome-win64', 'chrome.exe'),
        path.join(chromeRoot, rev, 'chrome-mac-x64', 'Google Chrome for Testing.app', 'Contents', 'MacOS', 'Google Chrome for Testing'),
        path.join(chromeRoot, rev, 'chrome-mac-arm64', 'Google Chrome for Testing.app', 'Contents', 'MacOS', 'Google Chrome for Testing'),
      ];
      for (const bin of candidates) {
        if (fs.existsSync(bin)) return bin;
      }
    }
  }
  throw new Error(
    'No Chrome binary found. Run `npx puppeteer browsers install chrome` ' +
      'or set CHROME_BIN to a Chrome/Chromium executable.'
  );
}

process.env.CHROME_BIN = resolveChromeBin();

module.exports = function (config) {
  config.set({
    basePath: '',
    frameworks: ['jasmine', '@angular-devkit/build-angular'],
    plugins: [
      require('karma-jasmine'),
      require('karma-chrome-launcher'),
      require('karma-jasmine-html-reporter'),
      require('karma-coverage'),
      require('@angular-devkit/build-angular/plugins/karma'),
    ],
    client: {
      jasmine: {},
      clearContext: false,
    },
    jasmineHtmlReporter: { suppressAll: true },
    coverageReporter: {
      dir: require('path').join(__dirname, './coverage/opscore-web'),
      subdir: '.',
      reporters: [{ type: 'html' }, { type: 'text-summary' }],
    },
    reporters: ['progress', 'kjhtml'],
    browsers: ['ChromeHeadlessCI'],
    customLaunchers: {
      ChromeHeadlessCI: {
        base: 'ChromeHeadless',
        flags: ['--no-sandbox', '--disable-gpu', '--disable-dev-shm-usage'],
      },
    },
    restartOnFileChange: true,
  });
};
