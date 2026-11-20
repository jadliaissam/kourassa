#!/usr/bin/env node
// Renders a design-canvas artboard (docs/ui-redesign/mockups/<Name>.dc.html) to a PNG.
// Dev-only. Reuses the Playwright install of e2e/ (run `npm ci` there once).
//
//   node docs/ui-redesign/render.mjs <Artboard> [--out file.png] [--width N] [--height N]
//        [--accent '#4F46E5'] [--rtl] [--dark] [--full]
//
// The artboard is plain HTML with inline styles; the canvas runtime (support.js and the
// text/x-dc script) is dropped, `{{accent}}` is substituted, and the viewport is the
// `$preview` size of the artboard (fallback: canvas.json, then 1440x900 / 390x844).
// Desktop artboards are fluid (`expand: fill`): they keep the viewport width and the
// screenshot is the viewport height unless --full is given. Mobile ones are fixed-size.
import { createRequire } from 'node:module'
import { readFileSync, mkdirSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const mockups = resolve(here, 'mockups')

export function loadArtboard(name, accent = '#4F46E5') {
  const file = resolve(mockups, `${name.replace(/\.dc\.html$/, '')}.dc.html`)
  let html = readFileSync(file, 'utf8')
  const props = /data-props='([^']*)'/.exec(html)
  let preview = null
  if (props) {
    try {
      preview = JSON.parse(props[1].replace(/&quot;/g, '"')).$preview ?? null
    } catch {}
  }
  if (!preview) {
    const boards = JSON.parse(readFileSync(resolve(mockups, 'canvas.json'), 'utf8')).boards ?? {}
    const b = boards[`${name.replace(/\.dc\.html$/, '')}.dc.html`]
    preview = b ? { width: b.w, height: b.h } : null
  }
  if (!preview) {
    preview = name.startsWith('M') && !/^(Mail|Main)/.test(name) ? { width: 390, height: 844 } : { width: 1440, height: 900 }
  }
  html = html
    .replace(/<script\b[^>]*\bsrc="\.\/support\.js"[^>]*><\/script>/g, '')
    .replace(/<script\b[^>]*type="text\/x-dc"[\s\S]*?<\/script>/g, '')
    .replace(/\{\{\s*accent\s*\}\}/g, accent)
  return { html, preview, dir: mockups }
}

// Opens the artboard in `browser` and returns the page; the caller screenshots and closes it.
export async function openArtboard(browser, name, opts = {}) {
  const { html, preview } = loadArtboard(name, opts.accent)
  const width = opts.width ?? preview.width
  const height = opts.height ?? preview.height
  const ctx = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: 1 })
  const page = await ctx.newPage()
  const errors = []
  page.on('console', (m) => m.type() === 'error' && errors.push(m.text()))
  page.on('pageerror', (e) => errors.push(String(e)))
  // Links to sibling artboards must not navigate; the document is loaded from a data-less blob.
  await page.setContent(html, { waitUntil: 'networkidle' })
  if (opts.rtl) await page.evaluate(() => (document.documentElement.dir = 'rtl'))
  await page.evaluate(() => document.fonts.ready)
  const fonts = await page.evaluate(() =>
    ['Inter', 'Space Grotesk', 'JetBrains Mono'].map((f) => [
      f,
      [...document.fonts].some((ff) => ff.family.replace(/"/g, '') === f && ff.status === 'loaded'),
    ]),
  )
  return { page, ctx, errors, fonts, width, height }
}

async function main() {
  const argv = process.argv.slice(2)
  const flag = (n) => argv.includes(`--${n}`)
  const val = (n) => (argv.includes(`--${n}`) ? argv[argv.indexOf(`--${n}`) + 1] : undefined)
  const name = argv.find((a, i) => !a.startsWith('--') && !argv[i - 1]?.startsWith('--') ) ?? argv[0]
  if (!name || name.startsWith('--')) {
    console.error('usage: render.mjs <Artboard> [--out f.png] [--width N] [--height N] [--accent #hex] [--rtl] [--dark] [--full]')
    process.exit(2)
  }
  const require = createRequire(resolve(here, '../../e2e/package.json'))
  const { chromium } = require('@playwright/test')
  const browser = await chromium.launch()
  try {
    const out = resolve(val('out') ?? `${name}.png`)
    mkdirSync(dirname(out), { recursive: true })
    const r = await openArtboard(browser, name, {
      accent: val('accent'),
      width: val('width') && Number(val('width')),
      height: val('height') && Number(val('height')),
      rtl: flag('rtl'),
    })
    if (flag('dark')) await r.page.emulateMedia({ colorScheme: 'dark' }) // artboards are light only: no effect, kept for symmetry
    await r.page.screenshot({ path: out, fullPage: flag('full') })
    // Faces load lazily: only Inter is on every artboard, so only its absence is a failure.
    if (!r.fonts.find(([f]) => f === 'Inter')?.[1]) console.error('warning: Inter not loaded (offline? the artboards use Google Fonts)')
    for (const e of r.errors) console.error(`console error: ${e}`)
    console.log(`${out} (${r.width}x${r.height})`)
    await r.ctx.close()
  } finally {
    await browser.close()
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await main()
