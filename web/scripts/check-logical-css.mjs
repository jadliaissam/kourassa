// Part of `npm run lint`: fails on physical (left/right) CSS in web/src.
// Rules and the `logical-css-ok: <reason>` opt-out are in logical-css.mjs.
import { fileURLToPath } from 'node:url'
import { scanTree } from './logical-css.mjs'

const offenders = scanTree(fileURLToPath(new URL('../src/', import.meta.url)))
if (offenders.length > 0) {
  console.error('Physical left/right CSS found; use logical utilities (ms-, me-, ps-, pe-, start-, end-, text-start, ...):')
  for (const o of offenders) console.error(`  src/${o}`)
  process.exit(1)
}
console.log('logical-css: ok')
