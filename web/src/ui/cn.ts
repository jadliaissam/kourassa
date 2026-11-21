import { extendTailwindMerge } from 'tailwind-merge'

// The theme steps index.css adds to Tailwind's (UX0-T01). Without them
// tailwind-merge would read `text-caption` as a text color and drop it next to
// `text-fg-muted`, and would not see `rounded-control` and `rounded-md` as the
// same property. Keep in sync with the --text-*, --radius-* and --shadow-*
// tokens of index.css (cn.test.tsx checks a few).
const twMerge = extendTailwindMerge({
  extend: {
    theme: {
      text: ['display', 'title-1', 'title-1-m', 'title-2', 'title-dialog', 'title-3', 'heading-lg', 'heading', 'body', 'body-sm', 'caption', 'micro', 'overline', 'overline-date', 'initials-xs', 'initials-sm', 'initials', 'initials-xl'],
      radius: ['4xs', '3xs', '2xs', 'code', 'tile-sm', 'control-sm', 'control', 'control-lg', 'dialog', 'sheet', 'pill'],
      shadow: ['fab', 'glow'],
    },
    // border-create (--border-width-create) is a width, not a border color.
    classGroups: { 'border-w': [{ border: ['create'] }] },
  },
})

/**
 * Joins class names, skipping falsy values. Conflicting Tailwind utilities
 * resolve to the last one, so a caller's `className` (size-8, rounded-full, ...)
 * overrides a component's default instead of fighting it in the stylesheet.
 */
export function cn(...parts: (string | false | null | undefined)[]): string {
  return twMerge(parts.filter(Boolean).join(' '))
}
