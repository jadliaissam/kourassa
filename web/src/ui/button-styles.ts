import { cn } from './cn'

export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger'
export type ButtonSize = 'sm' | 'md' | 'icon'

const VARIANTS: Record<ButtonVariant, string> = {
  // Top-lit gradient that deepens on hover. No hover glow: shadow-glow is the
  // focus halo (UX0-T01), and the button's focus ring is the global outline.
  primary:
    'bg-brand bg-linear-to-b from-brand to-brand-strong text-brand-fg shadow-xs inset-ring inset-ring-brand-fg/10 hover:to-brand-hover',
  secondary: 'border border-border bg-surface text-fg shadow-xs hover:border-border-strong hover:bg-surface-muted',
  ghost: 'text-fg-muted hover:bg-surface-muted hover:text-fg',
  danger: 'bg-danger text-brand-fg shadow-xs inset-ring inset-ring-brand-fg/10 hover:bg-danger-hover',
}

// Heights are minimums (min-h-*), never fixed, so larger text (browser
// setting, OS text scale, 200% zoom) grows the button instead of clipping it.
// md is 48px tall on phones (forms/forms §5); the smaller sizes keep their
// look and get a 48px touch area from TOUCH_TARGET.
const SIZES: Record<ButtonSize, string> = {
  sm: 'min-h-8 gap-1.5 rounded-lg px-3 py-1 text-[0.8125rem]',
  md: 'min-h-10 gap-2 rounded-xl px-4 py-1.5 text-sm max-sm:min-h-12',
  icon: 'size-10 rounded-xl',
}

// On a touch screen, an invisible box centered on the button catches taps
// within 48 x 48 px at least, whatever the button's drawn size. A later
// sibling's box would cover an earlier button's edge, so neighbours narrower
// than 48px keep drawn width + gap >= 48px on coarse pointers (a group of
// icon buttons takes `pointer-coarse:gap-3`; the theme switch's segments grow
// to 48px).
const TOUCH_TARGET =
  'relative pointer-coarse:before:absolute pointer-coarse:before:top-1/2 pointer-coarse:before:start-1/2 pointer-coarse:before:size-full pointer-coarse:before:min-h-12 pointer-coarse:before:min-w-12 pointer-coarse:before:-translate-1/2 rtl:pointer-coarse:before:translate-x-1/2'

/** Button look, shared by <Button> and links styled as buttons (router <Link>). */
export function buttonClasses(variant: ButtonVariant = 'primary', size: ButtonSize = 'md', className?: string): string {
  return cn(
    'inline-flex shrink-0 select-none items-center justify-center font-medium whitespace-nowrap',
    TOUCH_TARGET,
    // Press feedback: a quick shrink on click (motion-safe only).
    'transition-[background-color,border-color,color,box-shadow,scale,--tw-gradient-to] duration-150 ease-out motion-safe:active:scale-[0.97] motion-reduce:transition-none',
    'disabled:pointer-events-none disabled:opacity-50',
    VARIANTS[variant],
    SIZES[size],
    className,
  )
}
