import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { contrast, CSS_PATH, generate, readPalette, scale, SEEDS_PATH } from './gen-theme.mjs'
import { escape, render, resName } from './gen-strings.mjs'

const css = readFileSync(CSS_PATH, 'utf8')
const seeds = JSON.parse(readFileSync(SEEDS_PATH, 'utf8'))

test('the default seed rebuilds smsgate brand-600', () => {
  const b = scale({ hue: 278, chroma: 0.22 })
  assert.deepEqual([b[600].r, b[600].g, b[600].b], [0x5b, 0x56, 0xed])
})

test('roles reference only known colours, light and dark', () => {
  const p = readPalette(css)
  assert.ok(p.light.primary && p.dark.primary)
  assert.ok(generate(css, seeds))
})

test('a preset with unreadable text on primary is refused', () => {
  const bad = { ...seeds, presets: [{ id: 'pale', primary: { hue: 170, chroma: 0.13 }, secondary: seeds.secondary }] }
  assert.throws(() => generate(css, bad), /contrast too low/)
})

test('contrast of black on white is 21', () => {
  assert.equal(Math.round(contrast({ r: 0, g: 0, b: 0, a: 255 }, { r: 255, g: 255, b: 255, a: 255 })), 21)
})

test('string resources: names, escaping and plurals', () => {
  assert.equal(resName('auth.login-title'), 'auth_login_title')
  assert.equal(escape("l'heure \"x\" & <b>"), "l\\'heure \\\"x\\\" &amp; &lt;b&gt;")
  assert.equal(escape('@home'), '\\@home')
  const xml = render({ a: 'x', p: { one: '{count} un', other: '{count} plus' } }, { a: 'x', p: { one: 'a', other: 'b' } }, 'fr')
  assert.match(xml, /<plurals name="p">/)
  assert.match(xml, /<item quantity="one">\{count\} un<\/item>/)
})
