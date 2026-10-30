import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { createInvite, inviteError, invitesQuery, resendInvite, revokeInvite, type Invite, type InviteFilter } from '../admin/invites-api'
import { orgQuery } from '../admin/orgs-api'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Table } from '../ui/Table'
import { useToast } from '../ui/toast-context'

const route = getRouteApi('/admin/orgs/$orgId/invites')

const TONE = { pending: 'brand', expired: 'warning', accepted: 'success', revoked: 'neutral' } as const

export function InvitesPage() {
  const { t } = useI18n()
  const { orgId } = route.useParams()
  const filter: InviteFilter = route.useSearch().status ?? 'open'
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const toast = useToast()
  const org = useQuery(orgQuery(orgId))
  const invites = useQuery(invitesQuery(orgId, filter))
  const [inviting, setInviting] = useState(false)
  const [revoking, setRevoking] = useState<Invite | null>(null)

  const fail = (err: unknown) => toast.push({ kind: 'error', message: t(inviteError(err)!.key) })
  // A resend is an edit of the row: the list (its only page) stays.
  const resend = useMutation({
    mutationFn: (id: string) => resendInvite(queryClient, orgId, id),
    onSuccess: () => toast.push({ kind: 'success', message: t('invite.resent') }),
    onError: fail,
  })
  // Owner rule: after a delete (revoke), the list without filters.
  const revoke = useMutation({
    mutationFn: (id: string) => revokeInvite(queryClient, orgId, id),
    onSuccess: () => {
      setRevoking(null)
      toast.push({ kind: 'success', message: t('invite.revoked') })
      void navigate({ to: '/admin/orgs/$orgId/invites', params: { orgId }, search: {} })
    },
    onError: (err) => {
      setRevoking(null)
      fail(err)
    },
  })

  return (
    <AdminShell active="orgs">
      <BackLink testId="invites-back" to="/admin/orgs/$orgId" params={{ orgId }}>
        {org.data?.name ?? t('org.back')}
      </BackLink>
      <PageHeader
        testId="invites-header"
        title={t('invites.title')}
        description={t('invites.description')}
        actions={
          <Button testId="invites-new" disabled={!!org.data?.archived_at} onClick={() => setInviting(true)}>
            <Icon testId="invites-new-icon" name="plus" className="size-4" />
            {t('invites.new')}
          </Button>
        }
      />
      <div data-testid="invites-toolbar" className="mb-4 max-w-48">
        <Select
          testId="invites-status"
          label={t('orgs.status.label')}
          value={filter}
          onChange={(e) => void navigate({ to: '/admin/orgs/$orgId/invites', params: { orgId }, search: { status: e.target.value as InviteFilter } })}
          options={[
            { value: 'open', label: t('invites.filter.open') },
            { value: 'all', label: t('invites.filter.all') },
          ]}
        />
      </div>
      {invites.isPending ? (
        <SkeletonText testId="invites-loading" lines={3} />
      ) : invites.isError ? (
        <FormError testId="invites-error" message={t(errorMessageKey(invites.error))} />
      ) : (
        // Expiry in the org's time zone, as in the email.
        <TimeZoneProvider timeZone={org.data?.timezone}>
          <Table<Invite>
            testId="invites-table"
            caption={t('invites.title')}
            rows={invites.data}
            rowKey={(i) => i.id}
            empty={<EmptyState testId="invites-empty" icon="me" title={t(filter === 'open' ? 'invites.empty.open' : 'invites.empty.all')} />}
            columns={[
              { key: 'email', header: t('invites.col.email'), cell: (i) => <bdi data-testid={`invites-email-${i.id}`}>{i.email}</bdi> },
              {
                key: 'status',
                header: t('invites.col.status'),
                cell: (i) => (
                  <Badge testId={`invites-badge-${i.id}`} tone={TONE[i.status]}>
                    {t(`invite.status.${i.status}`)}
                  </Badge>
                ),
              },
              { key: 'expires', header: t('invites.col.expires'), cell: (i) => <Expires testId={`invites-expires-${i.id}`} at={i.expires_at} /> },
              {
                key: 'actions',
                header: t('invites.col.actions'),
                align: 'end',
                cell: (i) =>
                  (i.status === 'pending' || i.status === 'expired') && !org.data?.archived_at ? (
                    <div data-testid={`invites-actions-${i.id}`} className="flex justify-end gap-2">
                      <Button
                        testId={`invites-resend-${i.id}`}
                        variant="secondary"
                        size="sm"
                        loading={resend.isPending && resend.variables === i.id}
                        onClick={() => resend.mutate(i.id)}
                      >
                        {t('invite.resend')}
                      </Button>
                      <Button testId={`invites-revoke-${i.id}`} variant="ghost" size="sm" onClick={() => setRevoking(i)}>
                        {t('invite.revoke')}
                      </Button>
                    </div>
                  ) : null,
              },
            ]}
          />
        </TimeZoneProvider>
      )}
      <InviteModal orgId={orgId} defaultLocale={org.data?.locale_default ?? 'fr'} open={inviting} onClose={() => setInviting(false)} />
      <ConfirmModal
        testId="invite-revoke-confirm"
        open={revoking !== null}
        title={t('invite.revoke.title')}
        // First-strong isolation: the address keeps its order in Arabic.
        body={t('invite.revoke.body', { email: `\u2068${revoking?.email ?? ''}\u2069` })}
        confirmLabel={t('invite.revoke')}
        pending={revoke.isPending}
        onConfirm={() => revoking && revoke.mutate(revoking.id)}
        onClose={() => setRevoking(null)}
      />
    </AdminShell>
  )
}

function Expires({ testId, at }: { testId: string; at: string }) {
  const fmt = useFormat()
  return <span data-testid={testId}>{fmt.dateTime(at)}</span>
}

function InviteModal({ orgId, defaultLocale, open, onClose }: { orgId: string; defaultLocale: 'fr' | 'ar'; open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const toast = useToast()
  const [email, setEmail] = useState('')
  const [locale, setLocale] = useState<'fr' | 'ar' | ''>('')
  const create = useMutation({
    mutationFn: () => createInvite(queryClient, orgId, email.trim(), locale || defaultLocale),
    // Owner rule: after a create, the list without filters.
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('invite.sent') })
      close()
      void navigate({ to: '/admin/orgs/$orgId/invites', params: { orgId }, search: {} })
    },
  })
  const err = inviteError(create.error)

  function close() {
    setEmail('')
    setLocale('')
    create.reset()
    onClose()
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!create.isPending) create.mutate()
  }

  return (
    <Modal
      testId="invite-create"
      open={open}
      onClose={close}
      title={t('invite.create.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="invite-create-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="invite-create-submit" type="submit" form="invite-create-form" loading={create.isPending}>
            {t('invite.send')}
          </Button>
        </>
      }
    >
      <form id="invite-create-form" data-testid="invite-create-form" onSubmit={submit} className="flex flex-col gap-4">
        <Input
          testId="invite-create-email"
          label={t('invite.field.email')}
          type="email"
          required
          dir="ltr"
          autoComplete="off"
          value={email}
          error={err?.field ? t(err.key) : undefined}
          onChange={(e) => setEmail(e.target.value)}
        />
        <Select
          testId="invite-create-locale"
          label={t('invite.field.locale')}
          hint={t('invite.field.localeHint')}
          value={locale || defaultLocale}
          onChange={(e) => setLocale(e.target.value as 'fr' | 'ar')}
          options={[
            { value: 'fr', label: t('language.fr') },
            { value: 'ar', label: t('language.ar') },
          ]}
        />
        {err && !err.field && <FormError testId="invite-create-error" message={t(err.key)} />}
      </form>
    </Modal>
  )
}
