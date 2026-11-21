import { cn } from './cn'

/**
 * The artboards' buttons (UX0-T04, design-spec §2):
 * - `primary`: the accent fill, white 600 text ("Démarrer une séance").
 * - `dark`: the ink fill ("Créer", "Lancer l'appel"); light in the dark theme.
 * - `secondary`: white, 1px border, ink 500 text.
 * - `ghost`: no fill, ink text; a tint on hover.
 * - `danger-text`: no fill, red 600 text ("Retirer de la classe").
 * - `danger-outline`: white, red-tinted border, red 600 text.
 * - `on-dark`: on an ink surface (the selection bar): a 10% light fill.
 * - `on-dark-danger`: a destructive action on that ink surface ("Retirer"):
 *   red text on a red tint (UX0-T05, Students).
 * - `projection`, `projection-outline` and `projection-ghost`: on the dark join
 *   card (Main's "Copier le code" white fill, "Projeter" outlined, "Nouveau code" bare), the projection palette
 *   in both themes.
 * - `soft`: the accent tint (Main's "Valider" in the to-do list).
 * - `danger`: the solid red fill, kept for the confirm buttons of the
 *   destructive dialogs that already use it.
 * Flat, as drawn: no gradient and no shadow; hover only shifts the fill.
 */
export type ButtonVariant = 'primary' | 'dark' | 'secondary' | 'ghost' | 'danger' | 'danger-text' | 'danger-outline' | 'on-dark' | 'on-dark-danger' | 'projection' | 'projection-outline' | 'projection-ghost' | 'soft'
/**
 * sm 34px, md 40px, lg 48px (phone actions, full width), hero 44px (a page
 * header's main action: Main's "Démarrer une séance", r12, px18), icon 36px
 * square (header controls).
 */
export type ButtonSize = 'sm' | 'md' | 'lg' | 'hero' | 'icon'

const VARIANTS: Record<ButtonVariant, string> = {
  primary: 'bg-brand font-semibold text-brand-fg hover:bg-brand-hover',
  dark: 'bg-inverse font-semibold text-inverse-fg hover:bg-inverse/85',
  secondary: 'border border-border bg-surface font-medium text-fg hover:border-border-strong hover:bg-surface-subtle',
  ghost: 'font-medium text-fg hover:bg-surface-muted',
  danger: 'bg-danger font-semibold text-brand-fg hover:bg-danger-hover',
  'danger-text': 'font-semibold text-danger-fg hover:bg-danger-subtle-alt',
  'danger-outline': 'border border-danger-border bg-surface font-semibold text-danger-fg hover:bg-danger-subtle-alt',
  'on-dark': 'bg-inverse-fg/10 font-medium text-inverse-fg hover:bg-inverse-fg/20',
  'on-dark-danger': 'bg-inverse-danger font-medium text-inverse-danger-fg hover:text-inverse-fg',
  projection: 'bg-projection-fg font-semibold text-projection-surface hover:bg-projection-fg/90',
  soft: 'bg-accent-subtle font-semibold text-accent-fg-strong hover:bg-accent-soft',
  'projection-ghost': 'font-semibold text-projection-fg hover:bg-projection-fg/10',
  'projection-outline': 'border border-projection-fg/20 font-semibold text-projection-fg hover:bg-projection-fg/10',
}

// Heights are minimums (min-h-*), never fixed, so larger text (browser
// setting, OS text scale, 200% zoom) grows the button instead of clipping it.
// The drawn sizes are the artboards' on phones too (their phone screens draw
// 34 and 40px buttons, and `lg` for the main actions); TOUCH_TARGET gives the
// smaller ones a 48px touch area.
const SIZES: Record<ButtonSize, string> = {
  sm: 'min-h-8.5 gap-1.5 rounded-control-sm px-3 py-1 text-body-sm',
  md: 'min-h-10 gap-2 rounded-control px-3.5 py-1.5 text-body',
  lg: 'min-h-12 w-full shrink gap-2 rounded-control-lg px-4 py-2 text-body',
  hero: 'min-h-11 gap-2.5 rounded-lg px-4.5 py-2 text-body',
  icon: 'size-9 rounded-md',
}

// On a touch screen, an invisible box centered on the button catches taps
// within 48 x 48 px at least, whatever the button's drawn size. A later
// sibling's box would cover an earlier button's edge, so neighbours narrower
// than 48px keep drawn width + gap >= 48px on coarse pointers (a group of
// icon buttons takes `pointer-coarse:gap-3`; the theme switch's segments grow
// to 48px).
export const TOUCH_TARGET =
  'relative pointer-coarse:before:absolute pointer-coarse:before:top-1/2 pointer-coarse:before:start-1/2 pointer-coarse:before:size-full pointer-coarse:before:min-h-12 pointer-coarse:before:min-w-12 pointer-coarse:before:-translate-1/2 rtl:pointer-coarse:before:translate-x-1/2'

/** Press feedback and the disabled look, shared by Button and IconButton. */
export const PRESS =
  'transition-[background-color,border-color,color,scale] duration-150 ease-out motion-safe:active:scale-98 motion-reduce:transition-none disabled:pointer-events-none disabled:opacity-50'

/** Button look, shared by <Button> and links styled as buttons (router <Link>). */
export function buttonClasses(variant: ButtonVariant = 'primary', size: ButtonSize = 'md', className?: string): string {
  return cn(
    'inline-flex shrink-0 select-none items-center justify-center whitespace-nowrap',
    TOUCH_TARGET,
    PRESS,
    VARIANTS[variant],
    SIZES[size],
    className,
  )
}
