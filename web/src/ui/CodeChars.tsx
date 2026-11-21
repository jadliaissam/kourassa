import { Fragment } from 'react'
import { cn } from './cn'

const SIZES = {
  // Main's join card: 34x44 boxes, r9, 22px, gap 6.
  md: { box: 'h-11 w-8.5 rounded-control-sm text-title-1-m', gap: 'gap-1.5' },
  // Session's check-in code: 40x50, r10, 24px, gap 6.
  lg: { box: 'h-12.5 w-10 rounded-md text-2xl', gap: 'gap-1.5' },
  // SessionProjection: 66x82, r10, 52px, gap 10.
  xl: { box: 'h-20.5 w-16.5 rounded-md text-[3.25rem]', gap: 'gap-2.5' },
} as const

interface CodeCharsProps {
  /** data-testid of the code; each box is `${testId}-char-${i}`. */
  testId: string
  code: string
  /** What the code is ("Code d’inscription"): read with the characters one by one. */
  label: string
  size?: keyof typeof SIZES
  /** A short dash every `group` characters (Main splits the join code 4 + 4). */
  group?: number
  /** The projection draws the letters in the light indigo (C7D2FE). */
  tone?: 'default' | 'projection'
  className?: string
}

/**
 * A join or check-in code split per character (UX0-T05; Main, Session,
 * SessionProjection): JetBrains Mono 700 in boxes with a 8% white fill and a
 * 14-16% white border, on the projection's dark surfaces (the only place the
 * artboards draw it). Left to right in Arabic too. Assistive tech reads the
 * label and the characters spaced ("M P E 8 …"), so each is spelled out.
 */
export function CodeChars({ testId, code, label, size = 'md', group, tone = 'default', className }: CodeCharsProps) {
  const chars = [...code]
  const s = SIZES[size]
  return (
    <div data-testid={testId} data-code={code} dir="ltr" className={cn('flex items-center font-mono font-bold', s.gap, tone === 'projection' ? 'text-projection-code' : 'text-projection-fg', className)}>
      <span data-testid={`${testId}-label`} className="sr-only">
        {`${label}, ${chars.join(' ')}`}
      </span>
      {chars.map((c, i) => (
        <Fragment key={i}>
          {group && i > 0 && i % group === 0 && (
            <span data-testid={`${testId}-dash-${i}`} aria-hidden="true" className="h-0.5 w-2.5 shrink-0 rounded-4xs bg-projection-fg/30" />
          )}
          <span
            data-testid={`${testId}-char-${i}`}
            aria-hidden="true"
            className={cn('flex shrink-0 items-center justify-center border border-projection-fg/15 bg-projection-fg/8 leading-none', s.box)}
          >
            {c}
          </span>
        </Fragment>
      ))}
    </div>
  )
}
