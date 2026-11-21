import { cn } from './cn'
import { ICONS, type IconName } from './icon-paths'

export type { IconName } from './icon-paths'

// The sizes the artboards draw (13-22px, plus 11 and 12 inside badges).
const SIZES = {
  11: 'size-2.75',
  12: 'size-3',
  13: 'size-3.25',
  14: 'size-3.5',
  15: 'size-3.75',
  16: 'size-4',
  17: 'size-4.25',
  18: 'size-4.5',
  19: 'size-4.75',
  20: 'size-5',
  22: 'size-5.5',
} as const

export type IconSize = keyof typeof SIZES

interface IconProps {
  testId: string
  name: IconName
  /** Drawn size in px (default 20); a caller `size-*` class also works. */
  size?: IconSize
  /** Flips the icon in RTL (for icons that point along the reading direction). */
  mirror?: boolean
  className?: string
}

/** Decorative icon (hidden from assistive tech); the path is `${testId}-path`, a filled part `${testId}-fill`. */
export function Icon({ testId, name, size, mirror, className }: IconProps) {
  const icon: string | { d?: string; fill: string } = ICONS[name]
  const stroke = typeof icon === 'string' ? icon : icon.d
  const fill = typeof icon === 'string' ? undefined : icon.fill
  return (
    <svg
      data-testid={testId}
      aria-hidden="true"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={cn('size-5 shrink-0', size && SIZES[size], mirror && 'rtl:-scale-x-100', className)}
    >
      {stroke && <path data-testid={`${testId}-path`} d={stroke} />}
      {fill && <path data-testid={`${testId}-fill`} d={fill} fill="currentColor" stroke="none" />}
    </svg>
  )
}
