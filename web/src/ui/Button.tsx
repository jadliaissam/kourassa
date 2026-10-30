import type { ComponentProps } from 'react'
import { buttonClasses, type ButtonSize, type ButtonVariant } from './button-styles'

interface ButtonProps extends Omit<ComponentProps<'button'>, 'data-testid'> {
  /** data-testid of the button; the spinner is `${testId}-spinner`. */
  testId: string
  variant?: ButtonVariant
  size?: ButtonSize
  /** Disables the button and shows a spinner while an action is running. */
  loading?: boolean
}

export function Button({
  testId,
  variant = 'primary',
  size = 'md',
  loading = false,
  type = 'button',
  disabled,
  className,
  children,
  ...rest
}: ButtonProps) {
  return (
    <button
      {...rest}
      data-testid={testId}
      type={type}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      className={buttonClasses(variant, size, className)}
    >
      {loading && (
        <span
          data-testid={`${testId}-spinner`}
          aria-hidden="true"
          className="size-4 animate-spin rounded-full border-2 border-current border-e-transparent motion-reduce:animate-none"
        />
      )}
      {children}
    </button>
  )
}
