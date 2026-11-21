import type { ComponentProps } from 'react'
import { Icon, type IconName, type IconSize } from './Icon'
import { ICON_BUTTON_SIZES, iconButtonClasses, type IconButtonSize, type IconButtonTone, type IconButtonVariant } from './icon-button-styles'

export type { IconButtonSize, IconButtonTone, IconButtonVariant } from './icon-button-styles'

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
  const s = ICON_BUTTON_SIZES[size]
  return (
    <button
      {...rest}
      data-testid={testId}
      type={type}
      aria-label={label}
      aria-busy={loading || undefined}
      className={iconButtonClasses({ size, variant, tone, round, className })}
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
