import { defineConfig } from '@playwright/test'

/** Files run side by side against one server. Only write.spec.ts changes its database. */
const workers = 2

/**
 * Runs against the real binary (`make build` first) with a break-glass password and without a cluster. `C8_CHROMIUM` points at a browser
 * that is installed already, for a machine that cannot download one.
 */
export default defineConfig({
  testDir: 'e2e',
  timeout: 60_000,
  workers,
  use: { baseURL: 'http://127.0.0.1:8123', actionTimeout: 10_000, launchOptions: { executablePath: process.env.C8_CHROMIUM || undefined } },
  webServer: { command: 'sh e2e/serve.sh', url: 'http://127.0.0.1:8123/healthz', timeout: 30_000, reuseExistingServer: false },
})
