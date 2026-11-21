import type { ReactNode } from 'react'
import { cn } from './cn'
import { Icon, type IconName } from './Icon'

/**
 * The status tones of design-spec §1.2, as the artboards draw their 22px
 * pills: neutral (F0EFEB / fg-secondary, the most drawn), accent ("Prolongé",
 * info), success ("Ouvert", "Présent"), warning ("En retard"), todo ("11 à
 * noter"), danger ("Non rendu"), dark (ink fill), and the tag tones pink,
 * blue and cyan (group and kind tags). `brand` is the former name of accent.
 */
export type BadgeTone = 'neutral' | 'accent' | 'brand' | 'success' | 'warning' | 'todo' | 'danger' | 'dark' | 'pink' | 'blue' | 'cyan'

const TONES: Record<BadgeTone, { pill: string; dot: string }> = {
  neutral: { pill: 'bg-neutral-subtle text-fg-secondary', dot: 'bg-fg-muted' },
  accent: { pill: 'bg-accent-subtle text-accent-fg-strong', dot: 'bg-accent' },
  brand: { pill: 'bg-accent-subtle text-accent-fg-strong', dot: 'bg-accent' },
  success: { pill: 'bg-success-subtle text-success-fg', dot: 'bg-success' },
  warning: { pill: 'bg-warning-subtle text-warning-fg', dot: 'bg-warning' },
  todo: { pill: 'bg-todo-subtle text-todo-fg', dot: 'bg-orange' },
  danger: { pill: 'bg-danger-subtle text-danger-fg', dot: 'bg-danger' },
  dark: { pill: 'bg-inverse text-inverse-fg', dot: 'bg-inverse-fg' },
  pink: { pill: 'bg-avatar-pink text-avatar-pink-fg', dot: 'bg-avatar-pink-fg' },
  blue: { pill: 'bg-avatar-blue text-avatar-blue-fg', dot: 'bg-avatar-blue-fg' },
  cyan: { pill: 'bg-cyan-subtle text-cyan-fg', dot: 'bg-cyan-fg' },
}

interface BadgeProps {
  /** data-testid of the badge; parts are `${testId}-dot`, `-icon`. */
  testId: string
  tone?: BadgeTone
  /** A 6px dot before the text, in the tone's solid color (decorative: the text says it). */
  dot?: boolean
  /** A leading 11px icon (decorative). */
  icon?: IconName
  /**
   * `pill` (default): r999, 11px, the status pills. `tag`: r6, 12px, the
   * group and kind tags ("TD1", "QCM").
   */
  shape?: 'pill' | 'tag'
  className?: string
  children: ReactNode
}

export function Badge({ testId, tone = 'neutral', dot = false, icon, shape = 'pill', className, children }: BadgeProps) {
  const t = TONES[tone]
  return (
    <span
      data-testid={testId}
      className={cn(
        'inline-flex min-h-5.5 items-center gap-1 px-2 font-semibold whitespace-nowrap',
        shape === 'pill' ? 'rounded-pill text-micro' : 'rounded-xs text-caption',
        t.pill,
        className,
      )}
    >
      {dot && <span data-testid={`${testId}-dot`} aria-hidden="true" className={cn('size-1.5 shrink-0 rounded-full', t.dot)} />}
      {icon && <Icon testId={`${testId}-icon`} name={icon} size={11} />}
      {children}
    </span>
  )
}

/** A Badge with its status dot: "● Ouvert". */
export function StatusPill(props: Omit<BadgeProps, 'dot' | 'shape'>) {
  return <Badge {...props} dot />
}
