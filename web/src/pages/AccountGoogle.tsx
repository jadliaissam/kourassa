// The account page's Google link and the first password of a Google-only account (G-T03).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { linkGoogle, providersQuery, setFirstPassword, unlinkGoogle } from '../auth/google-api'
import { GoogleReauthButton } from '../auth/GoogleSignIn'
import { meQuery, type Account } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { Button } from '../ui/Button'
import { PasswordInput } from '../ui/PasswordInput'
import { useToast } from '../ui/toast-context'
import { MIN_PASSWORD } from '../workspace/password'

const CARD = 'scroll-mt-4 rounded-2xl border border-border bg-surface px-4 py-3.5 md:rounded-3xl md:px-6 md:py-5.5'

export function GoogleSection({ me }: { me: Account }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const providers = useQuery(providersQuery)
  const link = useMutation({ mutationFn: linkGoogle })
  const unlink = useMutation({
    mutationFn: unlinkGoogle,
    onSettled: () => queryClient.invalidateQueries({ queryKey: meQuery.queryKey, exact: true }),
  })
  if (!providers.data?.google) return null
  const noPassword = me.has_password === false
  const err = link.error ?? unlink.error
  return (
    <section data-testid="account-google" className={CARD}>
      <h2 data-testid="account-google-title" className="text-heading md:text-title-3">
        {t('google.title')}
      </h2>
      <p data-testid="account-google-state" className="mb-4 text-sm text-fg-muted">
        {t(me.google_linked ? 'google.linked' : 'google.notLinked')}
      </p>
      {me.google_linked && noPassword && (
        <p data-testid="account-google-no-password" className="mb-4 text-sm text-fg-muted">
          {t('google.noPassword')}
        </p>
      )}
      {err && (
        <div data-testid="account-google-error-wrap" className="mb-4">
          <FormError testId="account-google-error" message={t(errorMessageKey(err, { no_password: 'google.noPassword' }))} />
        </div>
      )}
      {me.google_linked ? (
        <Button testId="account-google-unlink" variant="secondary" disabled={noPassword} loading={unlink.isPending} onClick={() => unlink.mutate()}>
          {t('google.unlink')}
        </Button>
      ) : (
        <Button testId="account-google-link" variant="secondary" loading={link.isPending} onClick={() => link.mutate()}>
          {t('google.link')}
        </Button>
      )}
    </section>
  )
}

/** No current password to give: the server asks for a fresh Google confirmation instead. */
export function SetPasswordSection({ email, onChanged }: { email: string; onChanged: () => void }) {
  const { t } = useI18n()
  const toast = useToast()
  const queryClient = useQueryClient()
  const [next, setNext] = useState('')
  const save = useMutation({
    mutationFn: () => setFirstPassword(next),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('google.passwordSet') })
      onChanged()
      void queryClient.invalidateQueries({ queryKey: meQuery.queryKey, exact: true })
    },
  })
  const reauth = isApiError(save.error) && save.error.code === 'reauth_required'
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!save.isPending) save.mutate()
  }
  return (
    <section data-testid="account-password" className={CARD}>
      <h2 data-testid="account-password-title" className="text-heading md:text-title-3">
        {t('account.password.title')}
      </h2>
      <p data-testid="account-password-hint" className="mb-4 text-sm text-fg-muted">
        {t('google.setPasswordHint')}
      </p>
      <form data-testid="account-password-form" onSubmit={submit} className="flex flex-col gap-4">
        <input data-testid="account-password-username" type="email" autoComplete="username" value={email} readOnly hidden />
        <PasswordInput
          testId="account-password-new"
          autoComplete="new-password"
          label={t('account.password.new')}
          hint={t('account.password.rule', { min: MIN_PASSWORD })}
          dir="ltr"
          required
          minLength={MIN_PASSWORD}
          value={next}
          onChange={(e) => {
            setNext(e.target.value)
            if (save.error) save.reset()
          }}
        />
        {save.isError && (
          <FormError
            testId="account-password-error"
            message={t(
              errorMessageKey(save.error, {
                reauth_required: 'google.reauthNeeded',
                invalid_password: 'account.password.invalid',
                password_changed: 'account.password.changedElsewhere',
              }),
            )}
          />
        )}
        {reauth && <GoogleReauthButton testId="account-password-reauth" />}
        <Button testId="account-password-submit" type="submit" className="self-start" loading={save.isPending}>
          {t('google.setPassword')}
        </Button>
      </form>
    </section>
  )
}
