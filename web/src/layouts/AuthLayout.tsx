import type { ReactNode } from 'react'

interface AuthLayoutProps {
  /** Parts: `-brand`, `-card`, `-title`, `-subtitle`, `-body`, `-footer`. */
  testId: string
  title: string
  subtitle?: string
  children: ReactNode
  /** Below the card: language and theme switches. */
  footer?: ReactNode
}

/** Centered card for login, invite acceptance and password reset. */
export function AuthLayout({ testId, title, subtitle, children, footer }: AuthLayoutProps) {
  return (
    <div data-testid={testId} className="flex min-h-dvh flex-col items-center justify-center gap-6 bg-canvas p-4 text-fg">
      <span data-testid={`${testId}-brand`} className="text-3xl font-semibold tracking-tight text-brand">
        Kourassa
      </span>
      <main
        data-testid={`${testId}-card`}
        className="flex w-full max-w-sm flex-col gap-5 rounded-xl border border-border bg-surface p-6 shadow-md"
      >
        <div className="flex flex-col gap-1" data-testid={`${testId}-heading`}>
          <h1 data-testid={`${testId}-title`} className="text-xl font-semibold">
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
        <div data-testid={`${testId}-footer`} className="flex items-center gap-3">
          {footer}
        </div>
      )}
    </div>
  )
}
