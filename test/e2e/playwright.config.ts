import { defineConfig, devices } from '../../web/node_modules/@playwright/test'

export default defineConfig({
  expect: {
    timeout: 15_000,
  },
  fullyParallel: false,
  outputDir: '../../test-results/playwright',
  reporter: [['list'], ['html', { open: 'never', outputFolder: '../../test-results/playwright-html' }]],
  retries: process.env.CI ? 1 : 0,
  testDir: './specs',
  timeout: 90_000,
  use: {
    baseURL: process.env.KASM_MANAGER_URL ?? 'http://127.0.0.1:18080',
    ignoreHTTPSErrors: true,
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
    video: 'retain-on-failure',
    ...devices['Desktop Chrome'],
  },
  workers: 1,
})
