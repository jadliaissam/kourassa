import { Link, useRouter } from '@tanstack/react-router'
import { useEffect } from 'react'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { AuthLayout } from '../layouts/AuthLayout'
import { Button } from '../ui/Button'
import { reportClient } from '../observability/log'
import { buttonClasses } from '../ui/button-styles'

export function NotFoundPage() {
  const { t } = useI18n()
  return (
    <AuthLayout testId="not-found" title={t('error.notFound.title')} subtitle={t('error.notFound.description')}>
      <Link
        data-testid="not-found-home"
        to="/"
        className={buttonClasses('primary', 'md')}
      >
        {t('error.notFound.home')}
      </Link>
    </AuthLayout>
  )
}

/** Route error boundary: a loader or guard failed (API down, network). */
export function ErrorPage({ error }: { error: unknown }) {
  const { t } = useI18n()
  const router = useRouter()
  useEffect(() => {
    // A failed API call was reported by the client already; report the rest
    // (a render or loader bug).
    if (error instanceof Error && error.name !== 'ApiError') {
      reportClient({ level: 'error', kind: 'route_error', message: error.message, stack: error.stack })
    }
  }, [error])
  return (
    <AuthLayout testId="error-page" title={t('error.page.title')} subtitle={t('error.page.description')}>
      <p data-testid="error-page-detail" role="alert" className="text-sm text-fg-muted">
        {t(errorMessageKey(error))}
      </p>
      <Button testId="error-page-retry" onClick={() => void router.invalidate()}>
        {t('error.page.retry')}
      </Button>
    </AuthLayout>
  )
}
