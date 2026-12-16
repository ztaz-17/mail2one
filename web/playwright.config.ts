import { defineConfig } from '@playwright/test'

const PORT = 5175

export default defineConfig({
  testDir: './e2e',
  timeout: 40_000,
  expect: { timeout: 8_000 },
  fullyParallel: false,
  workers: 1,
  reporter: 'list',
  use: {
    baseURL: `http://127.0.0.1:${PORT}`,
    viewport: { width: 1440, height: 900 },
    locale: 'ru-RU',
    trace: 'retain-on-failure'
  },
  webServer: {
    command: 'node scripts/serve.mjs',
    url: `http://127.0.0.1:${PORT}/mail2one/`,
    reuseExistingServer: !process.env.CI,
    env: {
      MAIL2ONE_WEB_HOST: '127.0.0.1',
      MAIL2ONE_WEB_PORT: String(PORT),
      MAIL2ONE_BASE_PATH: '/mail2one'
    }
  }
})
