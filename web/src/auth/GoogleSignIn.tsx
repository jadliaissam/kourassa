import { useMutation, useQuery } from '@tanstack/react-query'
import { useRouterState } from '@tanstack/react-router'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { keepInviteToken, providersQuery, reauthWithGoogle, startGoogle } from './google-api'

function Failure({ testId, message }: { testId: string; message: string }) {
  return (
    <p data-testid={testId} role="alert" className="animate-step-in rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg motion-reduce:animate-none">
      {message}
    </p>
  )
}

interface Props {
  testId: string
  returnTo?: string
  joinCode?: string
  inviteToken?: string
}

/** "or" and "Continue with Google"; nothing when Google sign-in is off. */
export default function GoogleSignIn({ testId, returnTo, joinCode, inviteToken }: Props) {
  const { t, locale } = useI18n()
  const providers = useQuery(providersQuery)
  const start = useMutation({
    mutationFn: () => {
      if (inviteToken) keepInviteToken(inviteToken)
      return startGoogle({ return_to: returnTo, invite_token: inviteToken, join_code: joinCode, locale })
    },
  })
  if (!providers.data?.google) return null
  return (
    <div data-testid={`${testId}-block`} className="flex flex-col gap-4">
      <div data-testid={`${testId}-divider`} className="flex items-center gap-3 text-xs text-fg-muted">
        <span data-testid={`${testId}-divider-start`} className="h-px flex-1 bg-border" />
        <span data-testid={`${testId}-divider-label`}>{t('login.or')}</span>
        <span data-testid={`${testId}-divider-end`} className="h-px flex-1 bg-border" />
      </div>
      <Button testId={testId} variant="secondary" loading={start.isPending} onClick={() => start.mutate()}>
        {t('login.google')}
      </Button>
      {start.isError && <Failure testId={`${testId}-error`} message={t(errorMessageKey(start.error))} />}
    </div>
  )
}

/** The re-authentication of an account without a password; comes back to this page. */
export function GoogleReauthButton({ testId }: { testId: string }) {
  const { t } = useI18n()
  const here = useRouterState({ select: (s) => s.location.href })
  const providers = useQuery(providersQuery)
  const start = useMutation({ mutationFn: () => reauthWithGoogle(here) })
  if (!providers.data?.google) return null
  return (
    <div data-testid={`${testId}-block`} className="flex flex-col gap-2">
      <Button testId={testId} variant="secondary" className="self-start" loading={start.isPending} onClick={() => start.mutate()}>
        {t('google.reauth')}
      </Button>
      {start.isError && <Failure testId={`${testId}-error`} message={t(errorMessageKey(start.error))} />}
    </div>
  )
}
