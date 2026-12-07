import { defineConfig } from '@playwright/test';

// `make e2e-web` sets E2E_BROWSER and runs only the tests of the web page in Chromium (tag @browser); `make e2e`, which
// CI runs, skips them, so CI needs no browser.
const browser = Boolean(process.env.E2E_BROWSER);

// The system is started by `make e2e` (scripts/check.sh), which passes the addresses in the environment.
export default defineConfig({
  testDir: './tests',
  grep: browser ? /@browser/ : undefined,
  grepInvert: browser ? undefined : /@browser/,
  // Tests share one database and one Redis but never one row: every test creates its own email and uses its own caller address.
  fullyParallel: true,
  workers: 4,
  retries: 0,
  timeout: 20_000,
  reporter: [['list'], ['html', { open: 'never' }]],
  use: {
    baseURL: process.env.E2E_BASE_URL ?? 'http://127.0.0.1:18080',
  },
});
