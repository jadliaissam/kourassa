// The admin's AI connector pages (MCP-T04; spec docs/specs/mcp.md "Admin
// screens", "Usage dashboard and alerts" and the "As built" notes).
// /admin/mcp: tabs Utilisation, Alertes, Réglages, Fournisseurs (the `tab`
// search parameter). /admin/professors/$id/mcp: one professor's 30 days,
// tools, connections (revoke) and limits override. Dates and hours are
// Casablanca's, as the server counts them.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { AdminShell } from '../admin/AdminShell'
import { McpAlertsTab } from '../admin/McpAlerts'
import { UsageBars } from '../admin/McpChart'
import { McpProvidersTab } from '../admin/McpProviders'
import { McpSettingsTab } from '../admin/McpSettings'
import { McpUsageTab, QuotaCell } from '../admin/McpUsage'
import { dailyBars, QUOTA_BAR } from '../admin/mcp-format'
import {
  deleteProfessorLimits,
  MCP_TIME_ZONE,
  mcpAdminKeys,
  mcpAlertCountQuery,
  parseLimit,
  professorMcpUsageQuery,
  putProfessorLimits,
  quotaTone,
  revokeProfessorGrant,
  type AdminGrant,
  type Limits,
  type LimitsView,
  type McpTab,
  type ProfessorUsage,
} from '../admin/mcp-api'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { McpProviderLogo } from '../app/McpProviderLogo'
import { SCOPE_WRITE } from '../app/mcp-api'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { PageHeader } from '../layouts/PageHeader'
import { AltName } from '../ui/AltName'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Input } from '../ui/Input'
import { ProgressBar } from '../ui/ProgressBar'
import { SkeletonText } from '../ui/Skeleton'
import { StatCard, StatGrid } from '../ui/StatCard'
import { Switch } from '../ui/Switch'
import { Table, type TableColumn } from '../ui/Table'
import { Tabs } from '../ui/Tabs'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'

const listRoute = getRouteApi('/admin/mcp')
const professorRoute = getRouteApi('/admin/professors/$professorId/mcp')

export function AdminMcpPage() {
  const { t } = useI18n()
  const { tab = 'usage' } = listRoute.useSearch()
  const navigate = listRoute.useNavigate()
  const unread = useQuery(mcpAlertCountQuery).data ?? 0
  const panel = (id: McpTab) =>
    id === 'usage' ? <McpUsageTab /> : id === 'alerts' ? <McpAlertsTab /> : id === 'settings' ? <McpSettingsTab /> : <McpProvidersTab />
  return (
    <AdminShell active="mcp">
      <TimeZoneProvider timeZone={MCP_TIME_ZONE}>
        <PageHeader testId="mcp-header" title={t('nav.mcp')} />
        <Tabs
          testId="mcp-tabs"
          label={t('nav.mcp')}
          activation="manual"
          value={tab}
          onChange={(v) => void navigate({ search: { tab: v === 'usage' ? undefined : (v as McpTab) }, replace: true })}
          tabs={[
            { id: 'usage', label: t('mcp.tab.usage'), content: tab === 'usage' ? panel('usage') : null },
            {
              id: 'alerts',
              label: t('mcp.tab.alerts'),
              content: tab === 'alerts' ? panel('alerts') : null,
              badge: unread > 0 ? { text: unread > 99 ? '99+' : String(unread), label: t('mcp.alerts.unreadCount', { count: unread }) } : undefined,
            },
            { id: 'settings', label: t('mcp.tab.settings'), content: tab === 'settings' ? panel('settings') : null },
            { id: 'providers', label: t('mcp.tab.providers'), content: tab === 'providers' ? panel('providers') : null },
          ]}
        />
      </TimeZoneProvider>
    </AdminShell>
  )
}

/** /admin/professors/$professorId/mcp. */
export function ProfessorMcpPage() {
  const { t } = useI18n()
  const { professorId } = professorRoute.useParams()
  const usage = useQuery(professorMcpUsageQuery(professorId))
  return (
    <AdminShell active="mcp">
      <TimeZoneProvider timeZone={MCP_TIME_ZONE}>
        <div data-testid="mcp-prof-links" className="flex flex-wrap gap-x-6">
          <BackLink testId="mcp-prof-back" to="/admin/mcp">
            {t('nav.mcp')}
          </BackLink>
          <BackLink testId="mcp-prof-account" to="/admin/professors/$professorId" params={{ professorId }}>
            {t('mcp.professor.account')}
          </BackLink>
        </div>
        {usage.isPending ? (
          <SkeletonText testId="mcp-prof-loading" lines={6} />
        ) : usage.isError ? (
          <FormError testId="mcp-prof-error" message={t(errorMessageKey(usage.error))} />
        ) : (
          <ProfessorMcp data={usage.data} />
        )}
      </TimeZoneProvider>
    </AdminShell>
  )
}

function ProfessorMcp({ data: u }: { data: ProfessorUsage }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const toolColumns: TableColumn<ProfessorUsage['tools'][number]>[] = [
    { key: 'tool', header: t('mcp.professor.tool'), cell: (r) => <code data-testid={`mcp-prof-tool-${r.tool.replace(/[^a-z0-9]+/g, '-')}`}>{r.tool}</code> },
    { key: 'calls', header: t('mcp.usage.calls'), align: 'end', cell: (r) => fmt.number(r.calls) },
    { key: 'errors', header: t('mcp.usage.errors'), align: 'end', cell: (r) => fmt.number(r.errors) },
    { key: 'refused', header: t('mcp.usage.refused'), align: 'end', cell: (r) => fmt.number(r.refused) },
  ]
  const title = t('mcp.professor.chart', { days: u.days })
  return (
    <div data-testid="mcp-prof" className="flex flex-col gap-4">
      <PageHeader
        testId="mcp-prof-header"
        title={u.professor.name}
        description={
          <>
            {u.professor.email}
            <AltName name={u.professor.alt_name} testId="mcp-prof-alt-name" className="ms-2" />
          </>
        }
        actions={
          u.overridden ? (
            <Badge testId="mcp-prof-custom" tone="accent">
              {t('mcp.limits.custom')}
            </Badge>
          ) : undefined
        }
      />
      <StatGrid testId="mcp-prof-stats" label={t('mcp.usage.totals')}>
        <StatCard
          testId="mcp-prof-today"
          label={t('mcp.usage.today')}
          value={fmt.number(u.calls_today)}
          unit={` / ${fmt.number(u.limits.effective.calls_per_day)}`}
          tone={quotaTone(u.quota_percent) === 'danger' ? 'danger' : quotaTone(u.quota_percent) === 'warning' ? 'warning' : 'default'}
          note={
            u.quota_percent != null ? (
              <ProgressBar
                testId="mcp-prof-today-bar"
                value={Math.min(100, u.quota_percent)}
                tone={QUOTA_BAR[quotaTone(u.quota_percent)]}
                label={t('mcp.usage.quota')}
                valueText={fmt.percent(u.quota_percent / 100, 1)}
              />
            ) : undefined
          }
        />
        <StatCard testId="mcp-prof-refused-today" label={t('mcp.usage.refusedToday')} value={fmt.number(u.refused_today)} tone={u.refused_today > 0 ? 'danger' : 'default'} />
        <StatCard testId="mcp-prof-writes-hour" label={t('mcp.usage.writesHour')} value={fmt.number(u.writes_hour)} />
        <StatCard
          testId="mcp-prof-total"
          label={t('mcp.professor.total', { days: u.days })}
          value={fmt.number(u.totals.calls)}
          note={t('mcp.professor.totalNote', { errors: fmt.number(u.totals.errors), refused: fmt.number(u.totals.refused) })}
        />
      </StatGrid>
      <Card testId="mcp-prof-chart-card" as="section">
        <h2 data-testid="mcp-prof-chart-title" className="mb-3 text-heading">
          {title}
        </h2>
        <UsageBars testId="mcp-prof-chart" label={title} bars={dailyBars(u.daily, fmt, t)} />
      </Card>
      <section data-testid="mcp-prof-tools" className="flex flex-col gap-2">
        <h2 data-testid="mcp-prof-tools-title" className="text-heading">
          {t('mcp.professor.tools')}
        </h2>
        <Table
          testId="mcp-prof-tools-table"
          caption={t('mcp.professor.tools')}
          columns={toolColumns}
          rows={u.tools}
          rowKey={(r) => r.tool.replace(/[^a-z0-9]+/g, '-')}
          density="sm"
          empty={
            <p data-testid="mcp-prof-tools-empty" className="px-4 py-6 text-center text-sm text-fg-muted">
              {t('mcp.usage.empty')}
            </p>
          }
        />
      </section>
      <Grants professorId={u.professor.id} grants={u.grants} />
      <LimitsForm key={u.limits.override.updated_at ?? 'none'} professorId={u.professor.id} limits={u.limits} />
    </div>
  )
}

const REASON_TEXT: Partial<Record<string, MessageKey>> = {
  admin: 'mcp.reason.admin',
  professor_revoked: 'mcp.reason.professor',
  replaced: 'mcp.reason.replaced',
  provider_disabled: 'mcp.reason.provider',
}

function Grants({ professorId, grants }: { professorId: string; grants: AdminGrant[] }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [confirm, setConfirm] = useState<AdminGrant | null>(null)
  const revoke = useMutation({
    mutationFn: (g: AdminGrant) => revokeProfessorGrant(professorId, g.id),
    onSuccess: () => {
      setConfirm(null)
      toast.push({ kind: 'success', message: t('mcp.grants.revoked') })
    },
    onError: (err) => {
      setConfirm(null)
      toast.push({ kind: 'error', message: t(errorMessageKey(err)) })
    },
    onSettled: () => qc.invalidateQueries({ queryKey: mcpAdminKeys.all }),
  })
  return (
    <Card testId="mcp-prof-grants" as="section">
      <h2 data-testid="mcp-prof-grants-title" className="mb-2 text-heading">
        {t('mcp.professor.grants')}
      </h2>
      {grants.length === 0 ? (
        <p data-testid="mcp-prof-grants-empty" className="text-sm text-fg-muted">
          {t('mcp.professor.noGrants')}
        </p>
      ) : (
        <ul data-testid="mcp-prof-grants-list" className="divide-y divide-border">
          {grants.map((g) => {
            const id = `mcp-prof-grant-${g.id}`
            return (
              <li key={g.id} data-testid={id} data-revoked={g.revoked_at ? 'true' : 'false'} className="flex flex-wrap items-center gap-3 py-3">
                <McpProviderLogo testId={`${id}-logo`} provider={g.provider} size="sm" />
                <div data-testid={`${id}-text`} className="min-w-0 flex-1">
                  <p data-testid={`${id}-name`} className="flex flex-wrap items-center gap-2 font-medium">
                    <bdi data-testid={`${id}-provider`}>{g.provider.name}</bdi>
                    <span data-testid={`${id}-client`} className="text-sm font-normal text-fg-muted">
                      <bdi data-testid={`${id}-client-name`}>{g.client.name}</bdi>
                    </span>
                    <Badge testId={`${id}-scope`} tone={g.scopes.includes(SCOPE_WRITE) ? 'warning' : 'neutral'}>
                      {t(g.scopes.includes(SCOPE_WRITE) ? 'mcp.scope.write' : 'mcp.scope.read')}
                    </Badge>
                  </p>
                  <p data-testid={`${id}-meta`} className="text-sm text-fg-muted">
                    {t('mcp.grants.meta', {
                      org: g.org.name,
                      since: fmt.date(g.created_at),
                      used: g.last_used_at ? fmt.relative(g.last_used_at) : t('mcp.grants.neverUsed'),
                    })}
                  </p>
                  {g.revoked_at && (
                    <p data-testid={`${id}-revoked`} className="text-sm text-danger-fg">
                      {t('mcp.professor.revokedOn', {
                        when: fmt.dateTime(g.revoked_at),
                        reason: g.revoked_reason ? t(REASON_TEXT[g.revoked_reason] ?? 'mcp.reason.other') : t('mcp.reason.other'),
                      })}
                    </p>
                  )}
                </div>
                {!g.revoked_at && (
                  <Button testId={`${id}-revoke`} variant="danger-outline" size="sm" onClick={() => setConfirm(g)}>
                    {t('mcp.professor.revoke')}
                  </Button>
                )}
              </li>
            )
          })}
        </ul>
      )}
      <ConfirmModal
        testId="mcp-prof-revoke-confirm"
        open={confirm !== null}
        title={t('mcp.professor.revokeTitle')}
        body={confirm ? t('mcp.professor.revokeBody', { client: confirm.client.name, org: confirm.org.name }) : ''}
        confirmLabel={t('mcp.professor.revoke')}
        pending={revoke.isPending}
        onConfirm={() => confirm && revoke.mutate(confirm)}
        onClose={() => setConfirm(null)}
      />
    </Card>
  )
}

type LimitField = keyof Limits
const LIMIT_FIELDS: LimitField[] = ['calls_per_minute', 'calls_per_day', 'writes_per_hour']
const LIMIT_LABEL: Record<LimitField, MessageKey> = {
  calls_per_minute: 'mcp.limit.minute',
  calls_per_day: 'mcp.limit.day',
  writes_per_hour: 'mcp.limit.writesHour',
}

/** The override: empty fields inherit the global value; Réinitialiser deletes it. */
function LimitsForm({ professorId, limits: l }: { professorId: string; limits: LimitsView }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const o = l.override
  const [enabled, setEnabled] = useState(o.enabled !== false)
  const [values, setValues] = useState<Record<LimitField, string>>({
    calls_per_minute: o.calls_per_minute == null ? '' : String(o.calls_per_minute),
    calls_per_day: o.calls_per_day == null ? '' : String(o.calls_per_day),
    writes_per_hour: o.writes_per_hour == null ? '' : String(o.writes_per_hour),
  })
  const [note, setNote] = useState(o.note ?? '')
  const [tried, setTried] = useState(false)
  const parsed = Object.fromEntries(LIMIT_FIELDS.map((f) => [f, parseLimit(values[f])])) as Record<LimitField, number | null | undefined>
  const invalid = LIMIT_FIELDS.some((f) => parsed[f] === undefined)
  const done = (key: MessageKey) => {
    toast.push({ kind: 'success', message: t(key) })
    void qc.invalidateQueries({ queryKey: mcpAdminKeys.all })
  }
  const save = useMutation({
    mutationFn: () =>
      putProfessorLimits(professorId, {
        // On is the default: only "off" is stored.
        enabled: enabled ? null : false,
        calls_per_minute: parsed.calls_per_minute ?? null,
        calls_per_day: parsed.calls_per_day ?? null,
        writes_per_hour: parsed.writes_per_hour ?? null,
        note: note.trim() || null,
      }),
    onSuccess: () => done('mcp.limits.saved'),
  })
  const reset = useMutation({ mutationFn: () => deleteProfessorLimits(professorId), onSuccess: () => done('mcp.limits.saved') })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (!invalid && !save.isPending) save.mutate()
  }
  const hasOverride = o.updated_at !== undefined
  const err = save.error ?? reset.error
  return (
    <Card testId="mcp-limits" as="section">
      <h2 data-testid="mcp-limits-title" className="text-heading">
        {t('mcp.limits.title')}
      </h2>
      <p data-testid="mcp-limits-hint" className="mb-3 text-sm text-fg-muted">
        {t('mcp.limits.hint')}
      </p>
      <dl data-testid="mcp-limits-effective" className="mb-4 grid gap-2 text-sm sm:grid-cols-3">
        {LIMIT_FIELDS.map((f) => {
          const custom = o[f] != null
          return (
            <div key={f} data-testid={`mcp-limits-effective-${f.replaceAll('_', '-')}`} className="rounded-xl bg-surface-muted px-3 py-2">
              <dt data-testid={`mcp-limits-effective-${f.replaceAll('_', '-')}-label`} className="text-xs text-fg-muted">
                {t(LIMIT_LABEL[f])}
              </dt>
              <dd data-testid={`mcp-limits-effective-${f.replaceAll('_', '-')}-value`} className="flex flex-wrap items-center gap-2 font-semibold">
                {fmt.number(l.effective[f])}
                <Badge testId={`mcp-limits-effective-${f.replaceAll('_', '-')}-source`} tone={custom ? 'accent' : 'neutral'}>
                  {t(custom ? 'mcp.limits.custom' : 'mcp.limits.default')}
                </Badge>
              </dd>
            </div>
          )
        })}
      </dl>
      <form data-testid="mcp-limits-form" noValidate onSubmit={submit} className="flex flex-col gap-3">
        <Switch testId="mcp-limits-enabled" label={t('mcp.limits.access')} hint={t('mcp.limits.accessHint')} checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
        <div data-testid="mcp-limits-fields" className="flex flex-wrap gap-3">
          {LIMIT_FIELDS.map((f) => (
            <div key={f} data-testid={`mcp-limits-${f.replaceAll('_', '-')}-wrap`} className="min-w-0 flex-[1_1_12rem]">
              <Input
                testId={`mcp-limits-${f.replaceAll('_', '-')}`}
                label={t(LIMIT_LABEL[f])}
                hint={t('mcp.limits.inherit', { value: fmt.number(l.global[f]) })}
                placeholder={String(l.global[f])}
                inputMode="numeric"
                dir="ltr"
                value={values[f]}
                error={tried && parsed[f] === undefined ? t('mcp.settings.badLimit') : undefined}
                onChange={(e) => setValues({ ...values, [f]: e.target.value })}
              />
            </div>
          ))}
        </div>
        <Textarea testId="mcp-limits-note" label={t('mcp.limits.note')} value={note} maxLength={500} counter rows={2} onChange={(e) => setNote(e.target.value)} />
        {err && <FormError testId="mcp-limits-error" message={t(errorMessageKey(err, { bad_limits: 'mcp.settings.badLimit', bad_note: 'mcp.limits.badNote' }))} />}
        <div data-testid="mcp-limits-actions" className="flex flex-wrap justify-end gap-2">
          <Button testId="mcp-limits-reset" variant="ghost" disabled={!hasOverride} loading={reset.isPending} onClick={() => reset.mutate()}>
            {t('mcp.limits.reset')}
          </Button>
          <Button testId="mcp-limits-save" type="submit" loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      </form>
    </Card>
  )
}

/** The professor page's MCP card (MCP-T04): today's use against the quota and a link to the detail. */
export function McpProfessorCard({ professorId }: { professorId: string }) {
  const { t } = useI18n()
  const usage = useQuery(professorMcpUsageQuery(professorId))
  const u = usage.data
  return (
    <Card testId="professor-mcp" as="section" className="mb-6">
      <div data-testid="professor-mcp-head" className="flex flex-wrap items-center justify-between gap-3">
        <h2 data-testid="professor-mcp-title" className="text-heading">
          {t('nav.mcp')}
        </h2>
        <Link
          data-testid="professor-mcp-link"
          to="/admin/professors/$professorId/mcp"
          params={{ professorId }}
          className="text-sm font-medium text-accent hover:underline"
        >
          {t('mcp.professor.open')}
        </Link>
      </div>
      {usage.isPending ? (
        <SkeletonText testId="professor-mcp-loading" lines={2} />
      ) : usage.isError ? (
        <FormError testId="professor-mcp-error" message={t(errorMessageKey(usage.error))} />
      ) : (
        u && (
          <TimeZoneProvider timeZone={MCP_TIME_ZONE}>
            <div data-testid="professor-mcp-body" className="mt-3 flex flex-wrap items-start gap-6 text-sm">
              <QuotaCell testId="professor-mcp-quota" used={u.calls_today} limit={u.limits.effective.calls_per_day} percent={u.quota_percent} />
              <p data-testid="professor-mcp-grants">{t('mcp.professor.activeGrants', { count: u.grants.filter((g) => !g.revoked_at).length })}</p>
              {u.overridden && (
                <Badge testId="professor-mcp-custom" tone="accent">
                  {t('mcp.limits.custom')}
                </Badge>
              )}
              {!u.limits.enabled && (
                <Badge testId="professor-mcp-off" tone="danger">
                  {t('mcp.limits.accessOff')}
                </Badge>
              )}
            </div>
          </TimeZoneProvider>
        )
      )}
    </Card>
  )
}
