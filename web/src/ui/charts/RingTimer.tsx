import { cn } from '../cn'

/** 34px (MobileSession), 44px (Session), 56px (SessionProjection). */
export type RingTimerSize = 34 | 44 | 56

const SIZE: Record<RingTimerSize, string> = { 34: 'size-8.5', 44: 'size-11', 56: 'size-14' }
// r 18 in a 44 viewBox: the circumference the artboards draw (113.1).
const C = 2 * Math.PI * 18

interface RingTimerProps {
  /** data-testid of the ring; parts are `-svg`, `-track`, `-arc`, `-text`. */
  testId: string
  /** Seconds left. */
  remaining: number
  /** Seconds of a full turn (20 for the QR code). */
  total: number
  /** What a screen reader reads ("Nouveau QR dans 14 secondes"); the ring is one image. */
  label: string
  /** In the middle; defaults to the rounded-up seconds and "s" ("14s"). */
  text?: string
  size?: RingTimerSize
  className?: string
}

/**
 * The QR code's renewal countdown (UX0-T07; Session, MobileSession,
 * SessionProjection): a 4px ring, r18 in a 44 viewBox scaled to the size,
 * a white 15% track and the projection-ring arc (A5B4FC, round caps) for
 * the time left, from the top clockwise; the seconds 12/700 white in the
 * middle. Drawn on the projection surfaces only (dark in both themes). The
 * arc eases between ticks (no motion when reduced).
 */
export function RingTimer({ testId, remaining, total, label, text, size = 44, className }: RingTimerProps) {
  const left = total > 0 ? Math.min(1, Math.max(0, remaining / total)) : 0
  return (
    <span data-testid={testId} data-chart="ring" role="img" aria-label={label} className={cn('relative inline-flex shrink-0 items-center justify-center', SIZE[size], className)}>
      <svg data-testid={`${testId}-svg`} viewBox="0 0 44 44" aria-hidden="true" className="absolute inset-0 size-full -rotate-90">
        <circle data-testid={`${testId}-track`} cx="22" cy="22" r="18" fill="none" strokeWidth="4" className="stroke-projection-fg/15" />
        <circle
          data-testid={`${testId}-arc`}
          cx="22"
          cy="22"
          r="18"
          fill="none"
          strokeWidth="4"
          strokeLinecap="round"
          strokeDasharray={C}
          strokeDashoffset={C * (1 - left)}
          className="stroke-projection-ring transition-[stroke-dashoffset] duration-1000 ease-linear motion-reduce:transition-none"
        />
      </svg>
      <span data-testid={`${testId}-text`} aria-hidden="true" className="relative text-caption leading-none font-bold text-projection-fg tabular-nums">
        {text ?? `${Math.max(0, Math.ceil(remaining))}s`}
      </span>
    </span>
  )
}
