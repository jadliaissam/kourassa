import type { ComponentProps } from 'react'
import { cn } from './cn'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger'
type Size = 'sm' | 'md' | 'icon'

const VARIANTS: Record<Variant, string> = {
  // Top-lit gradient that deepens on hover, with a soft brand glow (smsgate).
  primary:
    'bg-brand bg-linear-to-b from-brand to-brand-strong text-brand-fg shadow-xs inset-ring inset-ring-brand-fg/10 hover:to-brand-hover hover:shadow-glow',
  secondary: 'border border-border bg-surface text-fg shadow-xs hover:border-border-strong hover:bg-surface-muted',
  ghost: 'text-fg-muted hover:bg-surface-muted hover:text-fg',
  danger: 'bg-danger text-brand-fg shadow-xs inset-ring inset-ring-brand-fg/10 hover:bg-danger-hover',
}

const SIZES: Record<Size, string> = {
  sm: 'h-8 gap-1.5 rounded-lg px-3 text-[13px]',
  md: 'h-10 gap-2 rounded-xl px-4 text-sm',
  icon: 'size-10 rounded-xl',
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
        'inline-flex shrink-0 select-none items-center justify-center font-medium',
        // Press feedback: a quick shrink on click (motion-safe only).
        'transition-[background-color,border-color,color,box-shadow,scale] duration-150 ease-out motion-safe:active:scale-[0.97] motion-reduce:transition-none',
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
          className="size-4 animate-spin rounded-full border-2 border-current border-e-transparent motion-reduce:animate-none"
        />
      )}
      {children}
    </button>
  )
}
