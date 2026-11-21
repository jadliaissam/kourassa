import type { ComponentProps } from 'react'
import { PRESS, TOUCH_TARGET } from './button-styles'
import { cn } from './cn'
import { Icon, type IconName, type IconSize } from './Icon'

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

const SIZES: Record<IconButtonSize, { box: string; icon: IconSize }> = {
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

interface IconButtonProps extends Omit<ComponentProps<'button'>, 'data-testid' | 'aria-label' | 'children'> {
  /** data-testid of the button; the icon is `${testId}-icon`, the spinner `${testId}-spinner`. */
  testId: string
  /** The accessible name (required: the button has no text). */
  label: string
  icon: IconName
  size?: IconButtonSize
  variant?: IconButtonVariant
  tone?: IconButtonTone
  /** Round instead of rounded (the send button, the avatar-sized actions). */
  round?: boolean
  /** Overrides the icon size the button size implies. */
  iconSize?: IconSize
  /** Flips the icon in RTL (a back chevron). */
  mirror?: boolean
  /**
   * An action is running: a spinner replaces the icon and aria-busy is set.
   * The button stays enabled (and focusable, so a toolbar keeps its tab
   * stop); the caller ignores clicks meanwhile.
   */
  loading?: boolean
}

export function IconButton({
  testId,
  label,
  icon,
  size = 'md',
  variant = 'ghost',
  tone = 'default',
  round = false,
  iconSize,
  mirror,
  loading = false,
  type = 'button',
  className,
  ...rest
}: IconButtonProps) {
  const s = SIZES[size]
  return (
    <button
      {...rest}
      data-testid={testId}
      type={type}
      aria-label={label}
      aria-busy={loading || undefined}
      className={cn(
        'inline-flex shrink-0 select-none items-center justify-center',
        TOUCH_TARGET,
        PRESS,
        s.box,
        variant === 'primary' || variant === 'on-dark' ? undefined : TONES[tone],
        VARIANTS[variant],
        round && 'rounded-full',
        className,
      )}
    >
      {loading ? (
        <span
          data-testid={`${testId}-spinner`}
          aria-hidden="true"
          className="size-4 animate-spin rounded-full border-2 border-current border-e-transparent motion-reduce:animate-none"
        />
      ) : (
        <Icon testId={`${testId}-icon`} name={icon} size={iconSize ?? s.icon} mirror={mirror} />
      )}
    </button>
  )
}
