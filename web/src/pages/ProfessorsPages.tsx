import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { AccountLogins } from '../admin/AccountLogins'
import { AdminShell } from '../admin/AdminShell'
import { resendInvite } from '../admin/invites-api'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import {
  professorKeys,
  professorQuery,
  professorsQuery,
  sendProfessorReset,
  setProfessorActive,
  type Membership,
  type PendingInvite,
  type Professor,
  type ProfessorFilter,
} from '../admin/professors-api'
import { errorMessageKey } from '../api/messages'
import { startImpersonation } from '../auth/impersonation-api'
import { GoogleReauthButton } from '../auth/GoogleSignIn'
import { McpProfessorCard } from './AdminMcpPage'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { InZone } from '../i18n/InZone'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { AltName } from '../ui/AltName'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Table } from '../ui/Table'
import { useToast } from '../ui/toast-context'

const listRoute = getRouteApi('/admin/professors/')
const detailRoute = getRouteApi('/admin/professors/$professorId')

function StatusBadge({ testId, status }: { testId: string; status: Professor['status'] }) {
  const { t } = useI18n()
  return (
    <Badge testId={testId} tone={status === 'active' ? 'success' : 'neutral'}>
      {t(`professors.status.${status}`)}
    </Badge>
  )
}

export function ProfessorsPage() {
  const { q } = listRoute.useSearch()
  // Keyed on the URL's search: back/forward resets the search box.
  return <ProfessorsDirectory key={q ?? ''} />
}

function ProfessorsDirectory() {
  const { t } = useI18n()
  const fmt = useFormat()
  const search = listRoute.useSearch()
  const navigate = listRoute.useNavigate()
  const q = search.q ?? ''
  const status: ProfessorFilter = search.status ?? 'all'
  const [draft, setDraft] = useState(q)
  const list = useInfiniteQuery(professorsQuery(q, status))
  const rows = list.data?.pages.flatMap((p) => p.professors) ?? []

  const submit = (e: FormEvent) => {
    e.preventDefault()
    void navigate({ search: { q: draft.trim() || undefined, status: search.status } })
  }

  return (
    <AdminShell active="professors">
      <PageHeader testId="professors-header" title={t('professors.title')} description={t('professors.description')} />
      <form data-testid="professors-filters" onSubmit={submit} className="mb-4 flex flex-wrap items-end gap-3">
        <div data-testid="professors-search-wrap" className="w-full max-w-sm">
          <Input testId="professors-search" label={t('professors.search')} type="search" value={draft} onChange={(e) => setDraft(e.target.value)} />
        </div>
        <div data-testid="professors-status-wrap" className="w-44">
          <Select
            testId="professors-status"
            label={t('orgs.status.label')}
            value={status}
            onChange={(e) => void navigate({ search: { q: search.q, status: e.target.value as ProfessorFilter } })}
            options={(['all', 'active', 'disabled'] as const).map((s) => ({ value: s, label: t(`professors.filter.${s}`) }))}
          />
        </div>
        <Button testId="professors-search-submit" type="submit" variant="secondary">
          {t('professors.searchSubmit')}
        </Button>
      </form>
      {list.isPending ? (
        <SkeletonText testId="professors-loading" lines={3} />
      ) : list.isError ? (
        <FormError testId="professors-error" message={t(errorMessageKey(list.error))} />
      ) : (
        <Table<Professor>
          testId="professors-table"
          caption={t('professors.title')}
          rows={rows}
          rowKey={(p) => p.id}
          empty={<EmptyState testId="professors-empty" icon="me" title={t('professors.empty')} />}
          columns={[
            {
              key: 'email',
              header: t('invites.col.email'),
              cell: (p) => (
                <Link
                  data-testid={`professors-link-${p.id}`}
                  to="/admin/professors/$professorId"
                  params={{ professorId: p.id }}
                  className="font-medium text-fg transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                >
                  <bdi data-testid={`professors-email-${p.id}`}>{p.email}</bdi>
                </Link>
              ),
            },
            { key: 'name', header: t('professors.col.name'), cell: (p) => (
              <>
                {p.display_name}
                <AltName name={p.alt_name} testId={`professor-alt-name-${p.id}`} className="block" />
              </>
            ),
          },
            { key: 'status', header: t('orgs.col.status'), cell: (p) => <StatusBadge testId={`professors-badge-${p.id}`} status={p.status} /> },
            { key: 'seen', header: t('professors.col.lastSeen'), cell: (p) => (p.last_seen_at ? fmt.relative(p.last_seen_at) : t('professors.never')) },
          ]}
        />
      )}
      {list.hasNextPage && (
        <div data-testid="professors-more" className="mt-4 flex justify-center">
          <Button testId="professors-load-more" variant="secondary" loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
            {t('orgs.loadMore')}
          </Button>
        </div>
      )}
    </AdminShell>
  )
}

export function ProfessorPage() {
  const { t } = useI18n()
  const { professorId } = detailRoute.useParams()
  const detail = useQuery(professorQuery(professorId))
  return (
    <AdminShell active="professors">
      <BackLink testId="professor-back" to="/admin/professors">
        {t('professors.title')}
      </BackLink>
      {detail.isPending ? (
        <SkeletonText testId="professor-loading" lines={4} />
      ) : detail.isError ? (
        <FormError testId="professor-error" message={t(errorMessageKey(detail.error))} />
      ) : (
        <ProfessorDetail data={detail.data} />
      )}
    </AdminShell>
  )
}

function ProfessorDetail({ data }: { data: { professor: Professor; orgs: Membership[]; invites: PendingInvite[] } }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const queryClient = useQueryClient()
  const toast = useToast()
  const p = data.professor
  const [confirmOff, setConfirmOff] = useState(false)
  const [impersonateIn, setImpersonateIn] = useState<Membership | null>(null)
  const fail = (err: unknown) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) })

  // Owner rule: an edit stays on the item's page.
  const status = useMutation({
    mutationFn: (active: boolean) => setProfessorActive(queryClient, p.id, active),
    onSuccess: (r) => {
      setConfirmOff(false)
      toast.push({ kind: 'success', message: t(r.status === 'active' ? 'professor.reactivated' : 'professor.deactivated') })
    },
    onError: (err) => {
      setConfirmOff(false)
      fail(err)
    },
  })
  const reset = useMutation({
    mutationFn: () => sendProfessorReset(p.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('professor.resetSent') }),
    onError: fail,
  })
  const resend = useMutation({
    mutationFn: (i: PendingInvite) => resendInvite(queryClient, i.org_id, i.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('invite.resent') }),
    onError: fail,
    onSettled: () => queryClient.invalidateQueries({ queryKey: professorKeys.detail(p.id) }),
  })
  const active = p.status === 'active'

  return (
    <>
      <PageHeader
        testId="professor-header"
        title={p.display_name}
        description={
          <>
            {p.email}
            <AltName name={p.alt_name} testId="professor-alt-name" className="ms-2" />
          </>
        }
        actions={
          <>
            <StatusBadge testId="professor-status" status={p.status} />
            <Button testId="professor-reset" variant="secondary" disabled={!active} loading={reset.isPending} onClick={() => reset.mutate()}>
              {t('professor.sendReset')}
            </Button>
            {active ? (
              <Button testId="professor-deactivate" variant="danger" onClick={() => setConfirmOff(true)}>
                {t('professor.deactivate')}
              </Button>
            ) : p.status === 'disabled' ? (
              <Button testId="professor-reactivate" loading={status.isPending} onClick={() => status.mutate(true)}>
                {t('professor.reactivate')}
              </Button>
            ) : null}
          </>
        }
      />
      <dl data-testid="professor-facts" className="mb-6 grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
        <div data-testid="professor-fact-seen">
          <dt data-testid="professor-fact-seen-label" className="text-fg-muted">
            {t('professors.col.lastSeen')}
          </dt>
          <dd data-testid="professor-fact-seen-value">{p.last_seen_at ? fmt.dateTime(p.last_seen_at) : t('professors.never')}</dd>
        </div>
        <div data-testid="professor-fact-created">
          <dt data-testid="professor-fact-created-label" className="text-fg-muted">
            {t('professor.created')}
          </dt>
          <dd data-testid="professor-fact-created-value">{fmt.date(p.created_at, 'long')}</dd>
        </div>
      </dl>

      <AccountLogins accountId={p.id} testId="professor-logins" />

      {/* The AI connector's use and limits (MCP-T04); the alert emails link here. */}
      <McpProfessorCard professorId={p.id} />

      <h2 data-testid="professor-orgs-title" className="mb-3 text-heading-lg text-fg">
        {t('professor.orgs')}
      </h2>
      <Table<Membership>
        testId="professor-orgs"
        caption={t('professor.orgs')}
        rows={data.orgs}
        rowKey={(m) => m.org_id}
        empty={<EmptyState testId="professor-orgs-none" icon="building" title={t('professor.noOrgs')} />}
        columns={[
          {
            key: 'org',
            header: t('orgs.col.name'),
            cell: (m) => (
              <Link data-testid={`professor-org-${m.org_id}`} to="/admin/orgs/$orgId" params={{ orgId: m.org_id }} className="font-medium hover:text-accent">
                {m.org_name}
              </Link>
            ),
          },
          {
            key: 'status',
            header: t('orgs.col.status'),
            cell: (m) => (
              <Badge testId={`professor-org-badge-${m.org_id}`} tone={m.status === 'active' && !m.org_archived ? 'success' : 'neutral'}>
                {t(m.org_archived ? 'orgs.badge.archived' : m.status === 'active' ? 'professor.member' : 'professor.memberDisabled')}
              </Badge>
            ),
          },
          { key: 'since', header: t('professor.since'), cell: (m) => <InZone timeZone={m.org_timezone}>{(f) => f.date(m.since, 'medium')}</InZone> },
          {
            key: 'actions',
            header: t('professor.col.actions'),
            align: 'end',
            // Read-only impersonation: the only way to see the professor's academic data.
            cell: (m) =>
              active && m.status === 'active' && !m.org_archived ? (
                <Button testId={`professor-impersonate-${m.org_id}`} variant="secondary" size="sm" onClick={() => setImpersonateIn(m)}>
                  {t('impersonation.start')}
                </Button>
              ) : null,
          },
        ]}
      />

      <h2 data-testid="professor-invites-title" className="mb-3 mt-8 text-heading-lg text-fg">
        {t('professor.invites')}
      </h2>
      <Table<PendingInvite>
        testId="professor-invites"
        caption={t('professor.invites')}
        rows={data.invites}
        rowKey={(i) => i.id}
        empty={<EmptyState testId="professor-invites-none" icon="inbox" title={t('invites.empty.open')} />}
        columns={[
          { key: 'org', header: t('orgs.col.name'), cell: (i) => i.org_name },
          {
            key: 'status',
            header: t('orgs.col.status'),
            cell: (i) => (
              <Badge testId={`professor-invite-badge-${i.id}`} tone={i.expired ? 'warning' : 'brand'}>
                {t(i.expired ? 'invite.status.expired' : 'invite.status.pending')}
              </Badge>
            ),
          },
          { key: 'expires', header: t('invites.col.expires'), cell: (i) => <InZone timeZone={i.org_timezone}>{(f) => f.dateTime(i.expires_at)}</InZone> },
          {
            key: 'actions',
            header: t('invites.col.actions'),
            align: 'end',
            cell: (i) => (
              <Button
                testId={`professor-invite-resend-${i.id}`}
                variant="secondary"
                size="sm"
                disabled={!active}
                loading={resend.isPending && resend.variables?.id === i.id}
                onClick={() => resend.mutate(i)}
              >
                {t('invite.resend')}
              </Button>
            ),
          },
        ]}
      />

      <ImpersonateModal professor={p} membership={impersonateIn} onClose={() => setImpersonateIn(null)} />
      <ConfirmModal
        testId="professor-deactivate-confirm"
        open={confirmOff}
        title={t('professor.deactivate.title')}
        body={t('professor.deactivate.body')}
        confirmLabel={t('professor.deactivate')}
        pending={status.isPending}
        onConfirm={() => status.mutate(false)}
        onClose={() => setConfirmOff(false)}
      />
    </>
  )
}

/**
 * Starts a read-only impersonation of the professor in one org: a reason
 * (kept with the audit trail) and the admin's password (re-authentication,
 * Round 66). Lands in the professor's workspace under the banner.
 */
function ImpersonateModal({ professor, membership, onClose }: { professor: Professor; membership: Membership | null; onClose: () => void }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [reason, setReason] = useState('')
  const [password, setPassword] = useState('')
  const useGoogle = useQuery(meQuery).data?.has_password === false
  const close = () => {
    setReason('')
    setPassword('')
    start.reset()
    onClose()
  }
  const start = useMutation({
    mutationFn: (m: Membership) =>
      startImpersonation(queryClient, useGoogle ? null : password, { account_id: professor.id, org_id: m.org_id, reason: reason.trim() }),
    onSuccess: (_account, m) => void navigate({ to: '/workspace/$orgId', params: { orgId: m.org_id } }),
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (membership && reason.trim() && (useGoogle || password)) start.mutate(membership)
  }
  return (
    <Modal
      testId="impersonate"
      open={membership !== null}
      onClose={close}
      title={t('impersonation.start.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="impersonate-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="impersonate-submit" type="submit" form="impersonate-form" loading={start.isPending} disabled={!reason.trim() || (!useGoogle && !password)}>
            {t('impersonation.start')}
          </Button>
        </>
      }
    >
      <form id="impersonate-form" data-testid="impersonate-form" className="flex flex-col gap-4" onSubmit={submit}>
        <p data-testid="impersonate-message" className="text-sm text-fg-muted">
          {t('impersonation.start.body')} <bdi data-testid="impersonate-org">{membership?.org_name}</bdi>
        </p>
        <Input
          testId="impersonate-reason"
          label={t('impersonation.reason')}
          hint={t('impersonation.reason.hint')}
          value={reason}
          maxLength={500}
          required
          onChange={(e) => setReason(e.target.value)}
        />
        {useGoogle ? (
          <GoogleReauthButton testId="impersonate-reauth" />
        ) : (
          <Input
            testId="impersonate-password"
            label={t('impersonation.password')}
            hint={t('impersonation.password.hint')}
            type="password"
            autoComplete="current-password"
            dir="ltr"
            value={password}
            required
            onChange={(e) => setPassword(e.target.value)}
          />
        )}
        {start.isError && (
          <FormError
            testId="impersonate-error"
            message={t(
              errorMessageKey(start.error, {
                wrong_password: 'impersonation.error.wrongPassword',
                reauth_required: 'impersonation.error.reauth',
                invalid_reason: 'impersonation.error.reason',
                not_found: 'impersonation.error.unavailable',
                account_disabled: 'impersonation.error.unavailable',
              }),
            )}
          />
        )}
      </form>
    </Modal>
  )
}
