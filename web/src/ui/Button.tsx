import type { ComponentProps } from 'react'
import { buttonClasses, type ButtonSize, type ButtonVariant } from './button-styles'
import { Icon, type IconName } from './Icon'

interface ButtonProps extends Omit<ComponentProps<'button'>, 'data-testid'> {
  /** data-testid of the button; parts are `${testId}-spinner`, `-icon`, `-icon-end`. */
  testId: string
  variant?: ButtonVariant
  size?: ButtonSize
  /** Disables the button and shows a spinner while an action is running. */
  loading?: boolean
  /** A leading icon (16px, 15px in `sm`), replaced by the spinner while loading. */
  icon?: IconName
  /** A trailing icon (a chevron for a menu, an arrow), mirrored in RTL when `mirrorIconEnd`. */
  iconEnd?: IconName
  mirrorIconEnd?: boolean
}

export function Button({
  testId,
  variant = 'primary',
  size = 'md',
  loading = false,
  icon,
  iconEnd,
  mirrorIconEnd,
  type = 'button',
  disabled,
  className,
  children,
  ...rest
}: ButtonProps) {
  const iconSize = size === 'sm' ? 15 : 16
  return (
    <button
      {...rest}
      data-testid={testId}
      type={type}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      className={buttonClasses(variant, size, className)}
    >
      {loading ? (
        <span
          data-testid={`${testId}-spinner`}
          aria-hidden="true"
          className="size-4 animate-spin rounded-full border-2 border-current border-e-transparent motion-reduce:animate-none"
        />
      ) : (
        icon && <Icon testId={`${testId}-icon`} name={icon} size={iconSize} />
      )}
      {children}
      {iconEnd && <Icon testId={`${testId}-icon-end`} name={iconEnd} size={iconSize} mirror={mirrorIconEnd} />}
    </button>
  )
}
