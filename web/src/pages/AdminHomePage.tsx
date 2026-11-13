import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { adminHomeKey, adminHomeQuery, type AdminHome } from '../admin/home-api'
import { inviteError, resendInvite } from '../admin/invites-api'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { Revisions } from '../app/Revisions'
import { useI18n } from '../i18n/i18n-context'
import type { Formatters } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'

const linkClass = 'text-sm font-medium text-accent transition-colors duration-150 hover:underline motion-reduce:transition-none'

/** A size in the largest unit that keeps it at or above 1 (KB, MB, GB). */
function bytes(fmt: Formatters, n: number): string {
  const units = [
    ['gigabyte', 1024 ** 3],
    ['megabyte', 1024 ** 2],
    ['kilobyte', 1024],
  ] as const
  const [unit, size] = units.find(([, s]) => n >= s) ?? units[2]
  return fmt.number(n / size, { style: 'unit', unit, maximumFractionDigits: 1 })
}

/** Platform-admin landing: system health, pending onboarding, activity and recent audit events, refreshed live. */
export function AdminHomePage() {
  const { t } = useI18n()
  const home = useQuery(adminHomeQuery)
  return (
    <AdminShell active="home">
      <PageHeader testId="admin-home-header" title={t('admin.home.title')} description={t('admin.home.description')} />
      {home.isPending ? (
        <SkeletonText testId="admin-home-loading" lines={6} />
      ) : home.isError ? (
        <FormError testId="admin-home-error" message={t(errorMessageKey(home.error))} />
      ) : (
        <div data-testid="admin-home-body" className="flex flex-col gap-6">
          <Activity home={home.data} />
          <div data-testid="admin-home-grid" className="grid gap-6 lg:grid-cols-2">
            <Health home={home.data} />
            <Storage home={home.data} />
            <Onboarding home={home.data} />
            <RecentAudit home={home.data} />
          </div>
        </div>
      )}
    </AdminShell>
  )
}

function Card({ testId, title, action, children }: { testId: string; title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section data-testid={testId} aria-labelledby={`${testId}-title`} className="animate-fade-in rounded-lg border border-border bg-surface p-5 shadow-sm motion-reduce:animate-none">
      <div data-testid={`${testId}-head`} className="mb-4 flex items-center justify-between gap-3">
        <h2 id={`${testId}-title`} data-testid={`${testId}-title`} className="text-base font-semibold">
          {title}
        </h2>
        {action}
      </div>
      {children}
    </section>
  )
}

function Activity({ home }: { home: AdminHome }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const a = home.activity
  const tiles = [
    ['orgs', t('admin.home.activity.orgs'), a.orgs],
    ['professors', t('admin.home.activity.professors'), a.professors],
    ['seen', t('admin.home.activity.seen'), a.professors_seen_this_week],
    ['accepted', t('admin.home.activity.accepted'), a.invites_accepted_this_week],
    ['classes', t('admin.home.activity.classes'), a.classes],
    ['students', t('admin.home.activity.students'), a.students],
    ['sessions', t('admin.home.activity.sessions'), a.sessions_this_week],
    ['no-class', t('admin.home.activity.noClass'), a.professors_without_class],
    ['quizzes', t('admin.home.activity.quizzes'), a.quizzes_open],
    ['attempts', t('admin.home.activity.attempts'), a.attempts_this_week],
    ['publications', t('admin.home.activity.publications'), a.grade_publications_this_week],
  ] as const
  return (
    <section data-testid="admin-home-activity" aria-label={t('admin.home.activity.title')} className="grid grid-cols-2 gap-4 lg:grid-cols-4">
      {tiles.map(([id, label, n]) => (
        <div key={id} data-testid={`admin-home-stat-${id}`} className="animate-fade-in rounded-lg border border-border bg-surface p-4 shadow-sm motion-reduce:animate-none">
          <p data-testid={`admin-home-stat-${id}-label`} className="text-xs font-medium text-fg-muted">
            {label}
          </p>
          <p data-testid={`admin-home-stat-${id}-value`} className="mt-1 text-2xl font-semibold tabular-nums">
            {fmt.number(n)}
          </p>
        </div>
      ))}
    </section>
  )
}

function Row({ testId, label, children }: { testId: string; label: string; children: ReactNode }) {
  return (
    <div data-testid={testId} className="flex items-baseline justify-between gap-4 py-2">
      <dt data-testid={`${testId}-label`} className="text-sm text-fg-muted">
        {label}
      </dt>
      <dd data-testid={`${testId}-value`} className="text-end text-sm font-medium tabular-nums">
        {children}
      </dd>
    </div>
  )
}

function Health({ home }: { home: AdminHome }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { system } = home
  return (
    <Card testId="admin-home-health" title={t('admin.home.health.title')}>
      <dl data-testid="admin-home-health-list" className="divide-y divide-border">
        <Row testId="admin-home-backup" label={t('admin.home.health.backup')}>
          {system.backup ? (
            t('admin.home.health.backupAt', { at: fmt.relative(system.backup.at), size: bytes(fmt, system.backup.bytes) })
          ) : (
            <Badge testId="admin-home-backup-none" tone="warning">
              {t('admin.home.health.backupNone')}
            </Badge>
          )}
        </Row>
        <Row testId="admin-home-db" label={t('admin.home.health.db')}>
          {bytes(fmt, system.storage.db_bytes)}
        </Row>
        <Row testId="admin-home-ws" label={t('admin.home.health.ws')}>
          {fmt.number(system.ws_connections)}
        </Row>
        <Row testId="admin-home-files" label={t('admin.home.health.files')}>
          {t('admin.home.health.filesValue', { count: system.storage.files, size: bytes(fmt, system.storage.file_bytes) })}
        </Row>
        <div data-testid="admin-home-revision-row" className="py-2">
          <dt data-testid="admin-home-revision-label" className="mb-1 text-sm text-fg-muted">
            {t('admin.home.health.revision')}
          </dt>
          <dd data-testid="admin-home-revision-value">
            <Revisions testId="admin-home-revision" />
          </dd>
        </div>
      </dl>
      <p data-testid="admin-home-measured" className="mt-3 text-xs text-fg-muted">
        {t('admin.home.health.measured', { at: fmt.relative(system.storage.measured_at, home.generated_at) })}
      </p>
    </Card>
  )
}

function Storage({ home }: { home: AdminHome }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const { top_orgs: orgs, top_professors: profs } = home.system.storage
  return (
    <Card testId="admin-home-storage" title={t('admin.home.storage.title')}>
      {orgs.length === 0 && profs.length === 0 ? (
        <EmptyState testId="admin-home-storage-empty" title={t('admin.home.storage.empty')} />
      ) : (
        <div data-testid="admin-home-storage-lists" className="flex flex-col gap-4">
          {orgs.length > 0 && (
            <dl data-testid="admin-home-storage-orgs" aria-label={t('admin.home.storage.orgs')} className="divide-y divide-border">
              {orgs.map((o) => (
                <Row key={o.org_id} testId={`admin-home-storage-org-${o.org_id}`} label={o.org_name}>
                  {bytes(fmt, o.bytes)}
                </Row>
              ))}
            </dl>
          )}
          {profs.length > 0 && (
            <dl data-testid="admin-home-storage-professors" aria-label={t('admin.home.storage.professors')} className="divide-y divide-border">
              {profs.map((p) => (
                <Row key={p.account_id} testId={`admin-home-storage-prof-${p.account_id}`} label={p.display_name}>
                  {bytes(fmt, p.bytes)}
                </Row>
              ))}
            </dl>
          )}
        </div>
      )}
    </Card>
  )
}

function Onboarding({ home }: { home: AdminHome }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const queryClient = useQueryClient()
  const toast = useToast()
  const { pending, expired, invites } = home.onboarding
  // One-click resend from the home; the invite stays an invite of its org.
  const resend = useMutation({
    mutationFn: ({ orgId, id }: { orgId: string; id: string }) => resendInvite(queryClient, orgId, id),
    onSuccess: () => toast.push({ kind: 'success', message: t('invite.resent') }),
    onError: (err) => toast.push({ kind: 'error', message: t(inviteError(err)!.key) }),
    onSettled: () => queryClient.invalidateQueries({ queryKey: adminHomeKey }),
  })
  return (
    <Card
      testId="admin-home-onboarding"
      title={t('admin.home.onboarding.title')}
      action={
        <div data-testid="admin-home-onboarding-counts" className="flex gap-2">
          <Badge testId="admin-home-onboarding-pending" tone="brand">
            {t('admin.home.onboarding.pending', { count: pending })}
          </Badge>
          <Badge testId="admin-home-onboarding-expired" tone={expired > 0 ? 'warning' : 'neutral'}>
            {t('admin.home.onboarding.expired', { count: expired })}
          </Badge>
        </div>
      }
    >
      {invites.length === 0 ? (
        <EmptyState testId="admin-home-onboarding-empty" icon="check" title={t('admin.home.onboarding.empty')} />
      ) : (
        <ul data-testid="admin-home-invites" className="divide-y divide-border">
          {invites.map((i) => (
            <li key={i.id} data-testid={`admin-home-invite-${i.id}`} className="flex items-center justify-between gap-3 py-2">
              <div data-testid={`admin-home-invite-${i.id}-text`} className="min-w-0">
                <p data-testid={`admin-home-invite-${i.id}-email`} className="truncate text-sm font-medium">
                  <bdi data-testid={`admin-home-invite-${i.id}-email-text`}>{i.email}</bdi>
                </p>
                <p data-testid={`admin-home-invite-${i.id}-meta`} className="truncate text-xs text-fg-muted">
                  <Link
                    data-testid={`admin-home-invite-${i.id}-org`}
                    to="/admin/orgs/$orgId/invites"
                    params={{ orgId: i.org_id }}
                    search={{}}
                    className="transition-colors duration-150 hover:text-accent motion-reduce:transition-none"
                  >
                    {i.org_name}
                  </Link>
                  {' · '}
                  {t(i.status === 'expired' ? 'admin.home.onboarding.expiredOn' : 'admin.home.onboarding.expiresOn', { at: fmt.dateTime(i.expires_at) })}
                </p>
              </div>
              <div data-testid={`admin-home-invite-${i.id}-actions`} className="flex shrink-0 items-center gap-2">
                <Badge testId={`admin-home-invite-${i.id}-status`} tone={i.status === 'expired' ? 'warning' : 'neutral'}>
                  {t(`invite.status.${i.status}`)}
                </Badge>
                <Button
                  testId={`admin-home-invite-${i.id}-resend`}
                  variant="secondary"
                  size="sm"
                  loading={resend.isPending && resend.variables?.id === i.id}
                  disabled={resend.isPending}
                  onClick={() => resend.mutate({ orgId: i.org_id, id: i.id })}
                >
                  {t('invite.resend')}
                </Button>
              </div>
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}

function RecentAudit({ home }: { home: AdminHome }) {
  const { t } = useI18n()
  const fmt = useFormat()
  return (
    <Card
      testId="admin-home-audit"
      title={t('admin.home.audit.title')}
      action={
        <Link data-testid="admin-home-audit-all" to="/admin/audit" className={linkClass}>
          {t('admin.home.audit.all')}
        </Link>
      }
    >
      {home.audit.length === 0 ? (
        <EmptyState testId="admin-home-audit-empty" title={t('audit.empty')} />
      ) : (
        <ul data-testid="admin-home-audit-list" className="divide-y divide-border">
          {home.audit.map((e) => (
            <li key={e.id} data-testid={`admin-home-audit-${e.id}`} className="flex items-baseline justify-between gap-3 py-2">
              <div data-testid={`admin-home-audit-${e.id}-text`} className="min-w-0">
                <code data-testid={`admin-home-audit-${e.id}-action`} dir="ltr" className="font-mono text-xs">
                  {e.action}
                </code>
                <p data-testid={`admin-home-audit-${e.id}-who`} className="truncate text-xs text-fg-muted">
                  <bdi data-testid={`admin-home-audit-${e.id}-actor`}>{e.actor_email ?? t('audit.anonymous')}</bdi>
                  {e.org_name && ` · ${e.org_name}`}
                </p>
              </div>
              <time data-testid={`admin-home-audit-${e.id}-at`} dateTime={e.at} className="shrink-0 text-xs text-fg-muted tabular-nums">
                {fmt.relative(e.at, home.generated_at)}
              </time>
            </li>
          ))}
        </ul>
      )}
    </Card>
  )
}
