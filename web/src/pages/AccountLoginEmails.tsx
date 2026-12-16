// The account page's login emails (spec docs/specs/auth.md "Login emails"):
// the addresses an admin added that also sign in to this account, each with
// its own password. The owner changes a login email's password or removes it;
// the primary address stays and cannot be removed. An address from a
// professor's official list waits for the owner's yes (Accept or Refuse)
// before it signs in. Shown only when there is one.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { acceptMyEmail, changeMyEmailPassword, loginsErrorKey, myEmailsQuery, removeMyEmail, type LoginEmail } from '../admin/login-emails-api'
import { useI18n } from '../i18n/i18n-context'
import { MIN_PASSWORD } from '../workspace/password'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { PasswordInput } from '../ui/PasswordInput'
import { useToast } from '../ui/toast-context'
import { ACCOUNT_CARD, SectionHead } from './AccountParts'

export function LoginEmailsSection() {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const mine = useQuery(myEmailsQuery())
  const [editing, setEditing] = useState<LoginEmail | null>(null)
  const [removing, setRemoving] = useState<LoginEmail | null>(null)
  const remove = useMutation({
    mutationFn: (e: LoginEmail) => removeMyEmail(qc, e.id),
    onSuccess: () => {
      setRemoving(null)
      toast.push({ kind: 'success', message: t('logins.removed') })
    },
  })
  const accept = useMutation({
    mutationFn: (e: LoginEmail) => acceptMyEmail(qc, e.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('logins.mine.accepted') }),
    onError: (err) => toast.push({ kind: 'error', message: t(loginsErrorKey(err)) }),
  })
  if (!mine.data || mine.data.emails.length === 0) return null

  return (
    <section data-testid="account-logins" className={ACCOUNT_CARD}>
      <SectionHead testId="account-logins" title={t('logins.mine.title')} hint={t('logins.mine.hint')} />
      <ul data-testid="account-logins-list" className="divide-y divide-border rounded-xl border border-border">
        <li data-testid="account-logins-primary" className="flex flex-wrap items-center justify-between gap-3 p-3">
          <p data-testid="account-logins-primary-email" className="break-all text-fg">
            <bdi data-testid="account-logins-primary-email-value">{mine.data.primary}</bdi>
          </p>
          <Badge testId="account-logins-primary-badge" tone="neutral">
            {t('logins.primary')}
          </Badge>
        </li>
        {mine.data.emails.map((e) => (
          <li key={e.id} data-testid={`account-logins-${e.id}`} className="flex flex-wrap items-center justify-between gap-3 p-3">
            <div data-testid={`account-logins-${e.id}-text`} className="min-w-0">
              <p data-testid={`account-logins-${e.id}-email`} className="break-all text-fg">
                <bdi data-testid={`account-logins-${e.id}-email-value`}>{e.email}</bdi>
              </p>
              {e.pending ? (
                <p data-testid={`account-logins-${e.id}-proposed`} className="text-xs text-fg-muted">
                  {t('logins.mine.proposed')}
                </p>
              ) : (
                !e.has_password && (
                  <p data-testid={`account-logins-${e.id}-pending`} className="text-xs text-fg-muted">
                    {t('logins.mine.pending')}
                  </p>
                )
              )}
            </div>
            <div data-testid={`account-logins-${e.id}-actions`} className="flex flex-wrap gap-2">
              {e.pending && (
                <Button
                  testId={`account-logins-${e.id}-accept`}
                  size="sm"
                  loading={accept.isPending && accept.variables?.id === e.id}
                  onClick={() => accept.mutate(e)}
                >
                  {t('logins.mine.accept')}
                </Button>
              )}
              {e.has_password && !e.pending && (
                <Button testId={`account-logins-${e.id}-password`} variant="secondary" size="sm" onClick={() => setEditing(e)}>
                  {t('account.password.submit')}
                </Button>
              )}
              <Button testId={`account-logins-${e.id}-remove`} variant="ghost" size="sm" onClick={() => setRemoving(e)}>
                {e.pending ? t('logins.mine.refuse') : t('logins.remove')}
              </Button>
            </div>
          </li>
        ))}
      </ul>
      <EmailPasswordModal email={editing} onClose={() => setEditing(null)} />
      <ConfirmModal
        testId="account-logins-remove-confirm"
        open={removing !== null}
        title={t(removing?.pending ? 'logins.mine.refuseTitle' : 'logins.remove.title')}
        body={t(removing?.pending ? 'logins.mine.refuseBody' : 'logins.mine.removeBody', { email: removing?.email ?? '' })}
        confirmLabel={t(removing?.pending ? 'logins.mine.refuse' : 'logins.remove')}
        pending={remove.isPending}
        error={remove.error ? t(loginsErrorKey(remove.error)) : undefined}
        onConfirm={() => removing && remove.mutate(removing)}
        onClose={() => {
          setRemoving(null)
          remove.reset()
        }}
      />
    </section>
  )
}

/** A login email's new password, confirmed by its current one; that address's other sessions end. */
function EmailPasswordModal({ email, onClose }: { email: LoginEmail | null; onClose: () => void }) {
  const { t } = useI18n()
  const toast = useToast()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const save = useMutation({
    mutationFn: () => changeMyEmailPassword(email!.id, current, next),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('account.password.changedAlone') })
      close()
    },
  })
  const close = () => {
    setCurrent('')
    setNext('')
    save.reset()
    onClose()
  }
  const short = next.length > 0 && next.length < MIN_PASSWORD
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (current && next.length >= MIN_PASSWORD && !save.isPending) save.mutate()
  }
  return (
    <Modal
      testId="account-logins-password"
      open={email !== null}
      onClose={close}
      title={t('logins.mine.passwordTitle')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="account-logins-password-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button
            testId="account-logins-password-submit"
            type="submit"
            form="account-logins-password-form"
            loading={save.isPending}
            disabled={!current || next.length < MIN_PASSWORD}
          >
            {t('account.password.submit')}
          </Button>
        </>
      }
    >
      <form id="account-logins-password-form" data-testid="account-logins-password-form" noValidate className="flex flex-col gap-4" onSubmit={submit}>
        {/* For password managers: which entry this form updates. */}
        <input data-testid="account-logins-password-username" type="email" autoComplete="username" value={email?.email ?? ''} readOnly hidden />
        <PasswordInput
          testId="account-logins-password-current"
          autoComplete="current-password"
          label={t('account.password.current')}
          value={current}
          onChange={(e) => {
            setCurrent(e.target.value)
            if (save.error) save.reset()
          }}
        />
        <PasswordInput
          testId="account-logins-password-new"
          autoComplete="new-password"
          label={t('account.password.new')}
          hint={t('account.password.rule', { min: MIN_PASSWORD })}
          error={short ? t('account.password.tooShort') : undefined}
          value={next}
          onChange={(e) => {
            setNext(e.target.value)
            if (save.error) save.reset()
          }}
        />
        {save.error && <FormError testId="account-logins-password-error" message={t(loginsErrorKey(save.error))} />}
      </form>
    </Modal>
  )
}
