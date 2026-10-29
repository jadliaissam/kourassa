import type { ComponentProps } from 'react'
import { cn } from './cn'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger'
type Size = 'sm' | 'md' | 'icon'

const VARIANTS: Record<Variant, string> = {
  primary: 'bg-brand text-brand-fg shadow-xs hover:bg-brand-hover',
  secondary: 'border border-border-strong bg-surface text-fg shadow-xs hover:bg-surface-muted',
  ghost: 'text-fg hover:bg-surface-muted',
  danger: 'bg-danger text-brand-fg shadow-xs hover:bg-danger-hover',
}

const SIZES: Record<Size, string> = {
  sm: 'h-8 gap-1.5 px-3 text-sm',
  md: 'h-10 gap-2 px-4 text-sm',
  icon: 'size-10',
}

interface ButtonProps extends Omit<ComponentProps<'button'>, 'data-testid'> {
  /** data-testid of the button; the spinner is `${testId}-spinner`. */
  testId: string
  variant?: Variant
  size?: Size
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
      className={cn(
        'inline-flex shrink-0 select-none items-center justify-center rounded-md font-medium transition-colors duration-100',
        'disabled:pointer-events-none disabled:opacity-50',
        VARIANTS[variant],
        SIZES[size],
        className,
      )}
    >
      {loading && (
        <span
          data-testid={`${testId}-spinner`}
          aria-hidden="true"
          className="size-4 animate-spin rounded-full border-2 border-current border-e-transparent"
        />
      )}
      {children}
    </button>
  )
}
