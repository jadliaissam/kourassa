// The Arabic web font is registered at runtime, only when the locale is Arabic,
// so a French session never downloads it (a CSS @font-face would be fetched
// whenever any Arabic character is on screen, such as the "العربية" language
// switch). Fonts are self-hosted subsets (CSP font-src 'self').
//
// To change the Arabic font: replace the files in src/fonts/ (the other
// candidates, already subset, are in docs/specs/i18n-fonts/), then edit the
// imports and ARABIC_FACES below. The family name stays the same, so the
// font stack in index.css needs no change.
import cairo from '../fonts/cairo-arabic-wght.woff2?url'

/** Family name used in the --font-sans stack (index.css). */
export const ARABIC_FAMILY = 'Kourassa Arabic'

// Cairo, a variable font: one file serves every weight from 400 to 700. A
// static family would list one face per cut, such as
// `{ url: regular, weight: '400 500' }, { url: semibold, weight: '600 700' }`.
const ARABIC_FACES = [{ url: cairo, weight: '400 700' }]

// Arabic script only: Latin letters and digits keep using the Latin fonts
// (Inter, Space Grotesk, JetBrains Mono).
const ARABIC_RANGE = 'U+0600-06FF, U+200B-200F, U+202A-202E, U+2066-2069, U+25CC'

let started = false

/**
 * Registers the Arabic faces once. They are not downloaded here: like a CSS
 * @font-face, the browser fetches a face when text first needs its weight, and
 * shows a fallback font until it arrives (or for good, if the download fails).
 */
export function loadArabicFont() {
  if (started || typeof FontFace === 'undefined') return
  started = true
  for (const { url, weight } of ARABIC_FACES) {
    document.fonts.add(
      new FontFace(ARABIC_FAMILY, `url(${url}) format('woff2')`, {
        weight,
        unicodeRange: ARABIC_RANGE,
        display: 'swap',
      }),
    )
  }
}
