#!/usr/bin/env node
// Side-by-side comparison of an artboard and an app route (UX0-T02). Dev-only; see README.md.
//   node docs/ui-redesign/compare.mjs <Artboard> <route> [--variant rtl|dark] [--base URL]
//        [--email E] [--password P] [--out dir] [--sizes 1440x900,390x844]
// Writes <out>/<Artboard>[-variant]-<width>.png (mockup left, app right) plus the two halves.
import { createRequire } from 'node:module'
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { openArtboard } from './render.mjs'

const here = dirname(fileURLToPath(import.meta.url))
const argv = process.argv.slice(2)
const val = (n, d) => (argv.includes(`--${n}`) ? argv[argv.indexOf(`--${n}`) + 1] : d)
const [screen, route] = argv
if (!screen || !route || screen.startsWith('--') || route.startsWith('--')) {
  console.error('usage: compare.mjs <Artboard> <route> [--variant rtl|dark] [--base URL] [--email E] [--password P] [--out dir]')
  process.exit(2)
}
const variant = val('variant', '')
if (variant && variant !== 'rtl' && variant !== 'dark') {
  console.error(`unknown variant "${variant}" (rtl or dark)`)
  process.exit(2)
}
const base = val('base', 'http://localhost:5173')
const email = val('email', 'nadia@kourassa.local')
const password = val('password', 'kourassa-local')
const out = resolve(val('out', resolve(here, 'shots', screen)))
const sizes = val('sizes', '1440x900,390x844').split(',').map((s) => s.split('x').map(Number))
const suffix = variant ? `-${variant}` : ''

const require = createRequire(resolve(here, '../../e2e/package.json'))
const { chromium } = require('@playwright/test')
mkdirSync(out, { recursive: true })
const browser = await chromium.launch()
let failed = false

// ROUTE may use {org} (the professor's first organization) and {class} (the first class of
// that organization): the ids are random per seed. Resolved from the links of the signed-in app.
async function resolveRoute(page) {
  let r = route
  if (r.includes('{org}') || r.includes('{class}')) {
    const orgHref = await page.locator('a[href^="/workspace/"]').first().getAttribute('href', { timeout: 10000 })
    r = r.replace('{org}', orgHref.split('/')[2])
    if (r.includes('{class}')) {
      await page.goto(`/workspace/${orgHref.split('/')[2]}`)
      const cls = await page.locator('a[href*="/classes/"]').first().getAttribute('href', { timeout: 10000 })
      r = r.replace('{class}', /\/classes\/([^/?#]+)/.exec(cls)[1])
    }
  }
  return r
}

async function appShot([width, height], file) {
  const ctx = await browser.newContext({
    viewport: { width, height },
    baseURL: base,
    colorScheme: variant === 'dark' ? 'dark' : 'light',
    locale: variant === 'rtl' ? 'ar' : 'fr-FR',
  })
  const url = new URL(base)
  if (variant === 'rtl') await ctx.addCookies([{ name: 'kourassa-locale', value: 'ar', url: url.origin }])
  await ctx.addInitScript((dark) => {
    try {
      localStorage.setItem('kourassa-theme', dark ? 'dark' : 'light')
    } catch {}
  }, variant === 'dark')
  const page = await ctx.newPage()
  const errors = []
  page.on('console', (m) => m.type() === 'error' && errors.push(m.text()))
  await page.goto(`/login?returnTo=${encodeURIComponent('/workspace')}`)
  await page.getByTestId('login-email').fill(email)
  await page.getByTestId('login-password').fill(password)
  await page.getByTestId('login-submit').click()
  await page.waitForURL((u) => !u.pathname.startsWith('/login'), { timeout: 15000 })
  await page.waitForLoadState('networkidle')
  await page.goto(await resolveRoute(page))
  await page.waitForLoadState('networkidle')
  await page.evaluate(() => document.fonts.ready)
  await page.screenshot({ path: file })
  await ctx.close()
  for (const e of errors) console.error(`app console error: ${e}`)
}

async function pair(file, left, right, width) {
  const b64 = (f) => readFileSync(f).toString('base64')
  const ctx = await browser.newContext({ viewport: { width: width * 2 + 48, height: 600 } })
  const page = await ctx.newPage()
  await page.setContent(
    `<body style="margin:0;background:#888;display:flex;gap:16px;padding:16px;align-items:flex-start;font:12px sans-serif">
     <img src="data:image/png;base64,${b64(left)}"><img src="data:image/png;base64,${b64(right)}"></body>`,
  )
  await page.screenshot({ path: file, fullPage: true })
  await ctx.close()
}

for (const [width, height] of sizes) {
  const base_ = resolve(out, `${screen}${suffix}-${width}`)
  const left = `${base_}.mockup.png`
  const right = `${base_}.app.png`
  try {
    const board = await openArtboard(browser, screen, { width, height, rtl: variant === 'rtl' })
    await board.page.screenshot({ path: left, fullPage: width < 800 })
    for (const e of board.errors) console.error(`mockup console error: ${e}`)
    await board.ctx.close()
    await appShot([width, height], right)
    await pair(`${base_}.png`, left, right, width)
    console.log(`${base_}.png`)
  } catch (e) {
    failed = true
    console.error(`${width}x${height} failed: ${e.message.split('\n')[0]}`)
  }
}
await browser.close()
process.exit(failed ? 1 : 0)
