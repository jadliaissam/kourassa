import { useContext, type ReactNode } from 'react'
import { VersionBadge } from '../app/AppVersion'
import { I18nContext } from '../i18n/i18n-context'
import { cn } from '../ui/cn'

interface AuthLayoutProps {
  /** Parts: `-brand`, `-card`, `-title`, `-subtitle`, `-body`, `-footer`. */
  testId: string
  title: string
  subtitle?: string
  children: ReactNode
  /** Below the card: language and theme switches. */
  footer?: ReactNode
  /** `narrow` (default): the sign-in card; `wide`: two columns on large screens (the AI connector's consent). */
  width?: 'narrow' | 'wide'
}

/** Centered card for login, invite acceptance and password reset. */
export function AuthLayout({ testId, title, subtitle, children, footer, width = 'narrow' }: AuthLayoutProps) {
  // The wordmark follows the language ("كراسة" in Arabic); outside a provider (kit demos) it stays Latin.
  const brand = useContext(I18nContext)?.t('app.name') ?? 'Kourassa'
  return (
    <div
      data-testid={testId}
      className="relative isolate flex min-h-dvh flex-col items-center justify-center gap-6 overflow-hidden bg-canvas p-4 text-fg"
    >
      {/* Soft brand glow behind the card. */}
      <div
        data-testid={`${testId}-glow`}
        aria-hidden="true"
        className="pointer-events-none absolute top-1/4 -z-10 size-96 -translate-y-1/2 rounded-full bg-brand/15 blur-3xl"
      />
      <div data-testid={`${testId}-brand-row`} className="flex animate-fade-in items-center gap-2 motion-reduce:animate-none">
        <span data-testid={`${testId}-brand`} className="text-3xl font-semibold tracking-tight text-accent rtl:tracking-normal">
          {brand}
        </span>
        <VersionBadge testId={`${testId}-version`} />
      </div>
      <main
        data-testid={`${testId}-card`}
        data-width={width}
        className={cn(
          'flex w-full animate-pop-in flex-col gap-5 rounded-2xl border border-border bg-surface p-6 motion-reduce:animate-none sm:p-8',
          width === 'wide' ? 'max-w-5xl' : 'max-w-sm',
        )}
      >
        <div className="flex flex-col gap-1" data-testid={`${testId}-heading`}>
          <h1 data-testid={`${testId}-title`} className="text-heading-lg text-fg text-balance">
            {title}
          </h1>
          {subtitle && (
            <p data-testid={`${testId}-subtitle`} className="text-sm text-fg-muted">
              {subtitle}
            </p>
          )}
        </div>
        <div data-testid={`${testId}-body`} className="flex flex-col gap-4">
          {children}
        </div>
      </main>
      {footer && (
        <div data-testid={`${testId}-footer`} className="flex animate-fade-in items-center gap-3 motion-reduce:animate-none">
          {footer}
        </div>
      )}
    </div>
  )
}
