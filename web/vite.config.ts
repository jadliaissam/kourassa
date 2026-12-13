import { readFileSync } from 'node:fs'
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

// The Trusted Types directives of the production CSP (nginx/security.conf,
// M8-T09), enforced on `vite preview` too: the local e2e suite runs on the
// production build under them, so a string reaching an HTML sink fails it.
// Not on the dev server, whose client (the error overlay) writes HTML itself.
function trustedTypesCSP(): string {
  const conf = readFileSync(new URL('./nginx/security.conf', import.meta.url), 'utf8')
  const csp = /add_header Content-Security-Policy "([^"]+)"/.exec(conf)?.[1] ?? ''
  const directives = csp
    .split(';')
    .map((d) => d.trim())
    .filter((d) => d.startsWith('require-trusted-types-for ') || d.startsWith('trusted-types '))
  if (directives.length !== 2) throw new Error('nginx/security.conf: the CSP lacks its Trusted Types directives')
  return directives.join('; ')
}

// The release number (semver, package.json): shown in a corner of every page, tagged vX.Y.Z on each release.
const { version } = JSON.parse(readFileSync(new URL('./package.json', import.meta.url), 'utf8')) as { version: string }

export default defineConfig({
  plugins: [react(), tailwindcss()],
  define: { __APP_VERSION__: JSON.stringify(version) },
  server: { proxy },
  preview: { headers: { 'Content-Security-Policy': trustedTypesCSP() } },
  build: {
    target: 'es2022',
    sourcemap: false,
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    css: false,
    // The first test of a file that lazy-loads a big screen (the class page) can take
    // more than the 5 s default on a 2-core CI runner (ChatModeration, 2026-12-04).
    testTimeout: 30_000,
    restoreMocks: true,
    unstubGlobals: true,
    unstubEnvs: true,
  },
})
