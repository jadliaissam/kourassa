import { Link, useRouter } from '@tanstack/react-router'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { AuthLayout } from '../layouts/AuthLayout'
import { Button } from '../ui/Button'

export function NotFoundPage() {
  const { t } = useI18n()
  return (
    <AuthLayout testId="not-found" title={t('error.notFound.title')} subtitle={t('error.notFound.description')}>
      <Link
        data-testid="not-found-home"
        to="/"
        className="inline-flex h-10 items-center justify-center rounded-md bg-brand px-4 text-sm font-medium text-brand-fg shadow-xs hover:bg-brand-hover"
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
