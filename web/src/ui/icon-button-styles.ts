import { PRESS, TOUCH_TARGET } from './button-styles'
import { cn } from './cn'
import type { IconSize } from './Icon'

/**
 * The artboards' icon-only buttons (UX0-T04): 36px r10 in the desktop header,
 * 44px r12 in the phone header and the rail, 34px r8 and 30px r8 in rows and
 * toolbars. Drawn transparent with an ink icon (`ghost`), bordered white
 * (`secondary`, the ± point steppers), on the accent (`primary`, the send
 * button) or on an ink surface (`on-dark`). On touch screens the touch area
 * is 48px whatever the drawn size.
 */
export type IconButtonSize = 'xs' | 'sm' | 'md' | 'lg'
export type IconButtonVariant = 'ghost' | 'secondary' | 'primary' | 'on-dark'
/** The icon color of the ghost and secondary variants. */
export type IconButtonTone = 'default' | 'secondary' | 'muted' | 'danger' | 'success'

export const ICON_BUTTON_SIZES: Record<IconButtonSize, { box: string; icon: IconSize }> = {
  xs: { box: 'size-7.5 rounded-sm', icon: 14 },
  sm: { box: 'size-8.5 rounded-sm', icon: 16 },
  md: { box: 'size-9 rounded-md', icon: 18 },
  lg: { box: 'size-11 rounded-lg', icon: 20 },
}

const VARIANTS: Record<IconButtonVariant, string> = {
  ghost: 'hover:bg-surface-muted',
  secondary: 'border border-border bg-surface hover:border-border-strong hover:bg-surface-subtle',
  primary: 'bg-brand text-brand-fg hover:bg-brand-hover',
  'on-dark': 'text-inverse-fg hover:bg-inverse-fg/10',
}

const TONES: Record<IconButtonTone, string> = {
  default: 'text-fg',
  secondary: 'text-fg-secondary hover:text-fg',
  muted: 'text-fg-muted hover:text-fg',
  danger: 'text-danger-fg',
  success: 'text-success-fg',
}

/** The IconButton look, shared with links drawn as icon buttons (the phone header's back link). */
export function iconButtonClasses({
  size = 'md',
  variant = 'ghost',
  tone = 'default',
  round = false,
  className,
}: { size?: IconButtonSize; variant?: IconButtonVariant; tone?: IconButtonTone; round?: boolean; className?: string } = {}): string {
  return cn(
    'inline-flex shrink-0 select-none items-center justify-center',
    TOUCH_TARGET,
    PRESS,
    ICON_BUTTON_SIZES[size].box,
    variant === 'primary' || variant === 'on-dark' ? undefined : TONES[tone],
    VARIANTS[variant],
    round && 'rounded-full',
    className,
  )
}
