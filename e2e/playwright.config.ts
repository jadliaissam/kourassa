import { defineConfig, devices } from '@playwright/test'

// Runs against a deployed site; PUBLIC_BASE_URL is required (no local server).
const baseURL = process.env.PUBLIC_BASE_URL

export default defineConfig({
  testDir: './tests',
  // A slow local machine, one worker, about 60 lazy chunks per page.
  timeout: 120_000,
  expect: { timeout: 15_000 },
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 2 : 0,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL,
    // Roadmap 2.7: tests select by data-testid only.
    testIdAttribute: 'data-testid',
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
})
