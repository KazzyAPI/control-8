/// <reference types="vitest/config" />
import react from '@vitejs/plugin-react'
import { readFileSync } from 'node:fs'
import { defineConfig } from 'vite'

const { version } = JSON.parse(readFileSync('./package.json', 'utf8')) as { version: string }

/** Every asset stays a file of its own, because the content security policy has no `data:` addresses. */
const assetsInlineLimit = 0

export default defineConfig({
  plugins: [react()],
  build: { assetsInlineLimit },
  define: { __C8_VERSION__: JSON.stringify(version) },
  server: { proxy: { '/api': 'http://localhost:8000', '/auth': 'http://localhost:8000' } },
  test: { environment: 'jsdom', include: ['src/**/*.test.{ts,tsx}'], setupFiles: ['src/test/setup.ts'], testTimeout: 20_000 },
})
