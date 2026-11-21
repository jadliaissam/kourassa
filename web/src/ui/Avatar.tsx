import { cn } from './cn'
import { avatarTone, initials, type AvatarTone } from './avatar-tone'

/**
 * Initials avatars (UX0-T04). The artboards draw them at 22 to 40px in rows,
 * lists and headers (30px the most) and 72px on the account page; initials
 * are 600 and scale with the circle (Space Grotesk at 72px). The tone comes
 * from a stable hash of the member id; the signed-in user is the accent.
 */
export type AvatarSize = 22 | 26 | 28 | 30 | 32 | 34 | 36 | 40 | 72

const SIZES: Record<AvatarSize, string> = {
  22: 'size-5.5 text-initials-xs',
  26: 'size-6.5 text-initials-sm',
  28: 'size-7 text-initials',
  30: 'size-7.5 text-initials',
  32: 'size-8 text-micro',
  34: 'size-8.5 text-body-sm',
  36: 'size-9 text-caption',
  40: 'size-10 text-body',
  72: 'size-18 font-display text-initials-xl',
}

const TONES: Record<AvatarTone | 'self', string> = {
  peach: 'bg-avatar-peach text-avatar-peach-fg',
  green: 'bg-avatar-green text-avatar-green-fg',
  indigo: 'bg-avatar-indigo text-avatar-indigo-fg',
  pink: 'bg-avatar-pink text-avatar-pink-fg',
  blue: 'bg-avatar-blue text-avatar-blue-fg',
  sand: 'bg-avatar-sand text-avatar-sand-fg',
  self: 'bg-brand text-brand-fg',
}

interface AvatarProps {
  testId: string
  /** The person's name: the initials come from it. */
  name: string
  /** The key of the tone (the member id); the name when absent. */
  toneKey?: string
  size?: AvatarSize
  /** The signed-in user: the accent fill. */
  self?: boolean
  /**
   * Decorative by default (the name is written next to it). With a label, the
   * avatar is an image with that name, for an avatar shown alone.
   */
  label?: string
  className?: string
}

export function Avatar({ testId, name, toneKey, size = 30, self = false, label, className }: AvatarProps) {
  return (
    <span
      data-testid={testId}
      role={label ? 'img' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      className={cn(
        'inline-flex shrink-0 select-none items-center justify-center rounded-full font-semibold leading-none',
        SIZES[size],
        TONES[self ? 'self' : avatarTone(toneKey ?? name)],
        className,
      )}
    >
      {initials(name)}
    </span>
  )
}

interface AvatarStackProps {
  /** data-testid of the stack; avatars are `${testId}-avatar-${key}`, the count `${testId}-more`. */
  testId: string
  people: { key: string; name: string }[]
  /** How many avatars are drawn (default 4); the rest are counted. */
  max?: number
  size?: AvatarSize
  /** The text after the stack ("+8 en ligne"); given the number not drawn. */
  more?: (hidden: number) => string
  /** The accessible name of the group ("12 étudiants en ligne"). */
  label: string
  className?: string
}

/** Overlapping avatars (-8px, a 2px surface ring) and the "+8" count, as Discussion draws them. */
export function AvatarStack({ testId, people, max = 4, size = 30, more, label, className }: AvatarStackProps) {
  const shown = people.slice(0, max)
  const hidden = people.length - shown.length
  return (
    <div data-testid={testId} role="group" aria-label={label} className={cn('inline-flex items-center gap-2', className)}>
      <span data-testid={`${testId}-avatars`} className="flex">
        {shown.map((p, i) => (
          <Avatar
            key={p.key}
            testId={`${testId}-avatar-${p.key}`}
            name={p.name}
            toneKey={p.key}
            size={size}
            className={cn('ring-2 ring-surface', i > 0 && '-ms-2')}
          />
        ))}
      </span>
      {hidden > 0 && (
        <span data-testid={`${testId}-more`} aria-hidden="true" className="text-caption text-fg-muted">
          {more ? more(hidden) : `+${hidden}`}
        </span>
      )}
    </div>
  )
}
