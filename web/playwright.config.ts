import { defineConfig } from '@playwright/test'
export default defineConfig({
  testDir: './tests',
  testMatch: '**/*.e2e.ts',
  use: { baseURL: 'http://127.0.0.1:18765', headless: true, launchOptions: { executablePath: process.env.SCOUT_BROWSER || undefined } },
  webServer: { command: 'npm run dev -- --host 127.0.0.1 --port 18765', port: 18765, reuseExistingServer: false },
})
