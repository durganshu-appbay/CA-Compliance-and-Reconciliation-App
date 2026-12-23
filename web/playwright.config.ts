import { defineConfig, devices } from '@playwright/test'

// End-to-end tests run against tools/e2eserver: a throwaway database with the invented test
// company and a fake TallyPrime. Run `npm run build` first, as the server embeds web/dist.
// Needs CA_TEST_DATABASE_URL, like the Go tests.
export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: 'list',
  use: { baseURL: 'http://localhost:8091', trace: 'retain-on-failure' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: 'go run ../tools/e2eserver',
    url: 'http://localhost:8091/healthz',
    reuseExistingServer: false,
    timeout: 180_000,
    stdout: 'pipe',
  },
})
