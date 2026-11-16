import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// Same-origin in every environment: the SPA calls relative URLs and the dev
// server forwards the backend paths (nginx does the same in production).
const apiTarget = process.env.VITE_API_PROXY ?? 'http://localhost:8080'
// ws: the socket (GET /app/ws?v=1) is proxied too.
const backend = { target: apiTarget, changeOrigin: false, ws: true }
// Whole path segments only (keys starting with ^ are regexes), so an SPA
// route such as /applications is not swallowed by the /app prefix.
const proxy = {
  '^/app(/|\\?|$)': backend,
  '^/public/': backend,
  '^/cal/': backend,
  '^/healthz(\\?|$)': backend,
  '^/revision\\.txt(\\?|$)': backend,
}

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: { proxy },
  build: {
    target: 'es2022',
    sourcemap: false,
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    css: false,
    restoreMocks: true,
    unstubGlobals: true,
    unstubEnvs: true,
  },
})
