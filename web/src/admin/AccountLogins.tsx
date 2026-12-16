// The admin's "login addresses" card of one professor's or student's account:
// the primary address (changed, or sent a reset link, unless the account
// signs in with Google) and the login emails (added, sent their link again,
// removed). Spec docs/specs/auth.md "Login emails".
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Checkbox } from '../ui/Checkbox'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import {
  MAX_LOGIN_EMAILS,
  accountLoginsQuery,
  addLoginEmail,
  changePrimaryEmail,
  loginsErrorKey,
  removeLoginEmail,
  sendLoginEmailLink,
  sendPrimaryReset,
  type LoginEmail,
} from './login-emails-api'
import { ConfirmModal, FormError } from './period-ui'

export function AccountLogins({ accountId, testId }: { accountId: string; testId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const logins = useQuery(accountLoginsQuery(accountId))
  const [changing, setChanging] = useState(false)
  const [adding, setAdding] = useState('')
  const [removing, setRemoving] = useState<LoginEmail | null>(null)
  const fail = (err: unknown) => toast.push({ kind: 'error', message: t(loginsErrorKey(err)) })

  const reset = useMutation({
    mutationFn: () => sendPrimaryReset(accountId),
    onSuccess: () => toast.push({ kind: 'success', message: t('logins.resetSent') }),
    onError: fail,
  })
  const add = useMutation({
    mutationFn: (email: string) => addLoginEmail(qc, accountId, email),
    onSuccess: () => {
      setAdding('')
      toast.push({ kind: 'success', message: t('logins.added') })
    },
  })
  const link = useMutation({
    mutationFn: (e: LoginEmail) => sendLoginEmailLink(accountId, e.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('logins.linkSent') }),
    onError: fail,
  })
  const remove = useMutation({
    mutationFn: (e: LoginEmail) => removeLoginEmail(qc, accountId, e.id),
    onSuccess: () => {
      setRemoving(null)
      toast.push({ kind: 'success', message: t('logins.removed') })
    },
  })

  if (logins.isPending) return <SkeletonText testId={`${testId}-loading`} lines={3} />
  if (logins.isError) return <FormError testId={`${testId}-error`} message={t(loginsErrorKey(logins.error))} />
  const { account, emails } = logins.data
  const active = account.status === 'active'
  const google = account.google_linked
  const submitAdd = (e: FormEvent) => {
    e.preventDefault()
    const email = adding.trim()
    if (email && !add.isPending) add.mutate(email)
  }

  return (
    <Card testId={testId} as="section" className="mb-6">
      <h2 data-testid={`${testId}-title`} className="text-heading text-fg">
        {t('logins.title')}
      </h2>
      <p data-testid={`${testId}-hint`} className="mb-4 text-sm text-fg-muted">
        {t('logins.hint')}
      </p>

      <div data-testid={`${testId}-primary`} className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-border p-3">
        <div data-testid={`${testId}-primary-text`} className="min-w-0">
          <p data-testid={`${testId}-primary-label`} className="text-xs text-fg-muted">
            {t('logins.primary')}
          </p>
          <p data-testid={`${testId}-primary-email`} className="break-all font-medium text-fg">
            <bdi data-testid={`${testId}-primary-email-value`}>{account.email}</bdi>
          </p>
          {google && (
            <p data-testid={`${testId}-google`} className="mt-1 text-xs text-fg-muted">
              {t('logins.googleNote')}
            </p>
          )}
        </div>
        <div data-testid={`${testId}-primary-actions`} className="flex flex-wrap gap-2">
          <Button testId={`${testId}-change`} variant="secondary" size="sm" disabled={google || !active} onClick={() => setChanging(true)}>
            {t('logins.change')}
          </Button>
          <Button testId={`${testId}-reset`} variant="secondary" size="sm" disabled={google || !active} loading={reset.isPending} onClick={() => reset.mutate()}>
            {t('logins.sendReset')}
          </Button>
        </div>
      </div>

      <h3 data-testid={`${testId}-emails-title`} className="mb-2 mt-5 text-sm font-semibold text-fg">
        {t('logins.emails')}
      </h3>
      {emails.length === 0 ? (
        <p data-testid={`${testId}-emails-none`} className="text-sm text-fg-muted">
          {t('logins.none')}
        </p>
      ) : (
        <ul data-testid={`${testId}-emails`} className="divide-y divide-border rounded-xl border border-border">
          {emails.map((e) => (
            <li key={e.id} data-testid={`${testId}-email-${e.id}`} className="flex flex-wrap items-center justify-between gap-3 p-3">
              <div data-testid={`${testId}-email-${e.id}-text`} className="min-w-0">
                <p data-testid={`${testId}-email-${e.id}-address`} className="break-all text-fg">
                  <bdi data-testid={`${testId}-email-${e.id}-address-value`}>{e.email}</bdi>
                </p>
                <p data-testid={`${testId}-email-${e.id}-added`} className="text-xs text-fg-muted">
                  {t('logins.addedOn', { when: fmt.date(e.created_at, 'medium') })}
                </p>
              </div>
              <div data-testid={`${testId}-email-${e.id}-actions`} className="flex flex-wrap items-center gap-2">
                <Badge testId={`${testId}-email-${e.id}-status`} tone={e.pending ? 'neutral' : e.has_password ? 'success' : 'warning'}>
                  {t(e.pending ? 'logins.status.proposed' : e.has_password ? 'logins.status.ready' : 'logins.status.pending')}
                </Badge>
                <Button
                  testId={`${testId}-email-${e.id}-link`}
                  variant="secondary"
                  size="sm"
                  disabled={!active || e.pending}
                  loading={link.isPending && link.variables?.id === e.id}
                  onClick={() => link.mutate(e)}
                >
                  {t(e.has_password ? 'logins.sendReset' : 'logins.resendLink')}
                </Button>
                <Button testId={`${testId}-email-${e.id}-remove`} variant="ghost" size="sm" onClick={() => setRemoving(e)}>
                  {t('logins.remove')}
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}

      {emails.length < MAX_LOGIN_EMAILS ? (
        <form data-testid={`${testId}-add`} noValidate className="mt-4 flex flex-wrap items-end gap-2" onSubmit={submitAdd} onChange={() => add.error && add.reset()}>
          <div data-testid={`${testId}-add-wrap`} className="min-w-0 flex-[1_1_240px]">
            <Input
              testId={`${testId}-add-email`}
              type="email"
              autoComplete="off"
              label={t('logins.add.label')}
              hint={t('logins.add.hint')}
              value={adding}
              maxLength={320}
              onChange={(e) => setAdding(e.target.value)}
            />
          </div>
          <Button testId={`${testId}-add-submit`} type="submit" variant="secondary" disabled={!active || !adding.trim()} loading={add.isPending}>
            {t('logins.add.submit')}
          </Button>
          {add.error && (
            <div data-testid={`${testId}-add-error-wrap`} className="basis-full">
              <FormError testId={`${testId}-add-error`} message={t(loginsErrorKey(add.error))} />
            </div>
          )}
        </form>
      ) : (
        <p data-testid={`${testId}-add-full`} className="mt-4 text-sm text-fg-muted">
          {t('logins.full', { n: MAX_LOGIN_EMAILS })}
        </p>
      )}

      <ChangeEmailModal testId={`${testId}-change-modal`} open={changing} accountId={accountId} current={account.email} onClose={() => setChanging(false)} />
      <ConfirmModal
        testId={`${testId}-remove-confirm`}
        open={removing !== null}
        title={t('logins.remove.title')}
        body={t('logins.remove.body', { email: removing?.email ?? '' })}
        confirmLabel={t('logins.remove')}
        pending={remove.isPending}
        error={remove.error ? t(loginsErrorKey(remove.error)) : undefined}
        onConfirm={() => removing && remove.mutate(removing)}
        onClose={() => {
          setRemoving(null)
          remove.reset()
        }}
      />
    </Card>
  )
}

/** The new primary address; saving ends every session of the account. */
function ChangeEmailModal({ testId, open, accountId, current, onClose }: { testId: string; open: boolean; accountId: string; current: string; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [email, setEmail] = useState('')
  const [sendReset, setSendReset] = useState(true)
  const save = useMutation({
    mutationFn: () => changePrimaryEmail(qc, accountId, email.trim(), sendReset),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t(sendReset ? 'logins.changedReset' : 'logins.changed') })
      close()
    },
  })
  const close = () => {
    setEmail('')
    setSendReset(true)
    save.reset()
    onClose()
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (email.trim() && !save.isPending) save.mutate()
  }
  return (
    <Modal
      testId={testId}
      open={open}
      onClose={close}
      title={t('logins.change.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${testId}-cancel`} variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${testId}-submit`} type="submit" form={`${testId}-form`} loading={save.isPending} disabled={!email.trim()}>
            {t('logins.change.submit')}
          </Button>
        </>
      }
    >
      <form id={`${testId}-form`} data-testid={`${testId}-form`} noValidate className="flex flex-col gap-4" onSubmit={submit}>
        <p data-testid={`${testId}-body`} className="text-sm text-fg-muted">
          {t('logins.change.body', { email: current })}
        </p>
        <Input
          testId={`${testId}-email`}
          type="email"
          autoComplete="off"
          label={t('logins.change.label')}
          value={email}
          maxLength={320}
          onChange={(e) => {
            setEmail(e.target.value)
            if (save.error) save.reset()
          }}
        />
        <Checkbox testId={`${testId}-reset`} label={t('logins.change.sendReset')} checked={sendReset} onChange={(e) => setSendReset(e.target.checked)} />
        {save.error && <FormError testId={`${testId}-error`} message={t(loginsErrorKey(save.error))} />}
      </form>
    </Modal>
  )
}
