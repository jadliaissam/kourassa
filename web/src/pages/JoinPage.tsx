import { getRouteApi } from '@tanstack/react-router'
import { Preferences } from '../app/Preferences'
import { useI18n } from '../i18n/i18n-context'
import { AuthLayout } from '../layouts/AuthLayout'

const route = getRouteApi('/join')

/**
 * /join?code=<CODE>: where the class's join QR code and link lead. For now it
 * shows the code to keep; the join flow (confirm, pending, approval) fills
 * this page in M1-T05.
 */
export function JoinPage() {
  const { t } = useI18n()
  const { code } = route.useSearch()
  return (
    <AuthLayout testId="join" title={t('join.title')} subtitle={code ? t('join.soon') : t('join.noCode')} footer={<Preferences testId="join-prefs" />}>
      {code && (
        <p data-testid="join-code" dir="ltr" className="text-center font-mono text-3xl font-semibold tracking-[0.3em] text-accent">
          {code}
        </p>
      )}
    </AuthLayout>
  )
}
