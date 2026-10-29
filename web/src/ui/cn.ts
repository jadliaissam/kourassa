import { twMerge } from 'tailwind-merge'

/**
 * Joins class names, skipping falsy values. Conflicting Tailwind utilities
 * resolve to the last one, so a caller's `className` (size-8, rounded-full, ...)
 * overrides a component's default instead of fighting it in the stylesheet.
 */
export function cn(...parts: (string | false | null | undefined)[]): string {
  return twMerge(parts.filter(Boolean).join(' '))
}
