import { cn } from './cn'

export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger'
export type ButtonSize = 'sm' | 'md' | 'icon'

const VARIANTS: Record<ButtonVariant, string> = {
  // Top-lit gradient that deepens on hover, with a soft brand glow (smsgate).
  primary:
    'bg-brand bg-linear-to-b from-brand to-brand-strong text-brand-fg shadow-xs inset-ring inset-ring-brand-fg/10 hover:to-brand-hover hover:shadow-glow',
  secondary: 'border border-border bg-surface text-fg shadow-xs hover:border-border-strong hover:bg-surface-muted',
  ghost: 'text-fg-muted hover:bg-surface-muted hover:text-fg',
  danger: 'bg-danger text-brand-fg shadow-xs inset-ring inset-ring-brand-fg/10 hover:bg-danger-hover',
}

const SIZES: Record<ButtonSize, string> = {
  sm: 'h-8 gap-1.5 rounded-lg px-3 text-[13px]',
  md: 'h-10 gap-2 rounded-xl px-4 text-sm',
  icon: 'size-10 rounded-xl',
}

/** Button look, shared by <Button> and links styled as buttons (router <Link>). */
export function buttonClasses(variant: ButtonVariant = 'primary', size: ButtonSize = 'md', className?: string): string {
  return cn(
    'inline-flex shrink-0 select-none items-center justify-center font-medium whitespace-nowrap',
    // Press feedback: a quick shrink on click (motion-safe only).
    'transition-[background-color,border-color,color,box-shadow,scale,--tw-gradient-to] duration-150 ease-out motion-safe:active:scale-[0.97] motion-reduce:transition-none',
    'disabled:pointer-events-none disabled:opacity-50',
    VARIANTS[variant],
    SIZES[size],
    className,
  )
}
