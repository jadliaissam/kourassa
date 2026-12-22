import { cn } from '../ui/cn'

/** The release number (semver, from package.json), as shown to people. */
export const APP_VERSION = `v${__APP_VERSION__}`

// Marks a page whose header already shows the version: the corner copy then hides.
const BADGE_ATTR = 'data-app-version-badge'

/** The release number in a header: a small pill beside the wordmark. */
export function VersionBadge({ testId, className }: { testId: string; className?: string }) {
  return (
    <span
      data-testid={testId}
      {...{ [BADGE_ATTR]: '' }}
      dir="ltr"
      title={APP_VERSION}
      className={cn(
        'inline-flex shrink-0 items-center rounded-full border border-border px-1.5 py-px font-mono text-[11px] leading-4 text-fg-muted select-all',
        className,
      )}
    >
      {APP_VERSION}
    </span>
  )
}

// The release number in a corner of every page without a header badge:
// small and faint, never in the way (no taps, under the bars and dialogs).
export function AppVersion() {
  return (
    <span
      data-testid="app-version"
      aria-hidden="true"
      className="pointer-events-none fixed end-1 bottom-0.5 z-0 font-mono text-[9px] leading-none text-fg-muted opacity-40 select-none print:hidden [body:has([data-app-version-badge])_&]:hidden"
    >
      {APP_VERSION}
    </span>
  )
}
