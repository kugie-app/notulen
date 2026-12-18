import { defineConfig } from '@playwright/test'

// End-to-end smoke test. Needs the API running (make api, or CI starts it) and
// serves the web app with Vite. API_URL defaults to http://localhost:8080.
const API = process.env.API_URL ?? 'http://localhost:8080'
const PORT = Number(process.env.E2E_PORT ?? 5190)

export default defineConfig({
  testDir: './e2e',
  timeout: 60_000,
  retries: process.env.CI ? 1 : 0,
  use: { baseURL: `http://localhost:${PORT}`, locale: 'id-ID', trace: 'retain-on-failure' },
  webServer: {
    command: `pnpm exec vite --port ${PORT} --strictPort`,
    port: PORT,
    reuseExistingServer: !process.env.CI,
    env: { VITE_API_URL: API },
  },
})
