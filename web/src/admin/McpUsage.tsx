// The AI connector's "Utilisation" tab (MCP-T04; spec docs/specs/mcp.md
// "Usage dashboard and alerts" and "As built (MCP-T03)"): a range of
// Casablanca days (7 by default, 31 at most), the totals, the load chart
// (hourly up to 14 days while the server keeps hours, else daily), the split
// by provider and the professors sorted by load, paged.
import { useInfiniteQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { AltName } from '../ui/AltName'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Input } from '../ui/Input'
import { ProgressBar } from '../ui/ProgressBar'
import { SkeletonText } from '../ui/Skeleton'
import { StatCard, StatGrid } from '../ui/StatCard'
import { Table, type TableColumn } from '../ui/Table'
import { UsageBars } from './McpChart'
import { dailyBars, hourlyBars, QUOTA_BAR, hourlyCoversFrom } from './mcp-format'
import {
  addDays,
  HOURLY_MAX_DAYS,
  mcpToday,
  mcpUsageQuery,
  quotaTone,
  rangeDays,
  rangeError,
  type DayPoint,
  type HourPoint,
  type ProfessorLoad,
  type ProviderUsage,
} from './mcp-api'
import { FormError } from './period-ui'

/** Today's calls against the daily quota: the figures and the bar (amber from 80 %, red from 100 %). */
export function QuotaCell({ testId, used, limit, percent }: { testId: string; used: number; limit: number; percent: number | null }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const tone = quotaTone(percent)
  return (
    <div data-testid={testId} data-tone={tone} className="flex min-w-32 flex-col gap-1">
      <span data-testid={`${testId}-text`} className="tabular-nums">
        {t('mcp.usage.ofQuota', { used: fmt.number(used), limit: fmt.number(limit) })}
        {percent != null && (
          <span data-testid={`${testId}-percent`} className={tone === 'ok' ? 'text-fg-muted' : tone === 'warning' ? 'font-semibold text-warning-fg' : 'font-semibold text-danger-fg'}>
            {' · '}
            {fmt.percent(percent / 100, 1)}
          </span>
        )}
      </span>
      {percent != null && <ProgressBar testId={`${testId}-bar`} value={Math.min(100, percent)} tone={QUOTA_BAR[tone]} label={t('mcp.usage.quota')} />}
    </div>
  )
}

export function McpUsageTab() {
  const { t } = useI18n()
  const fmt = useFormat()
  const today = useMemo(() => mcpToday(), [])
  const [draft, setDraft] = useState({ from: addDays(today, -6), to: today })
  const [range, setRange] = useState(draft)
  const problem = rangeError(draft.from, draft.to)
  const change = (next: { from: string; to: string }) => {
    setDraft(next)
    if (!rangeError(next.from, next.to)) setRange(next)
  }
  const usage = useInfiniteQuery(mcpUsageQuery(range.from, range.to))
  const first = usage.data?.pages[0]
  const professors = useMemo(() => usage.data?.pages.flatMap((p) => p.professors) ?? [], [usage.data])

  return (
    <div data-testid="mcp-usage" className="flex flex-col gap-4">
      <div data-testid="mcp-usage-range" className="flex flex-wrap items-end gap-3">
        <div data-testid="mcp-usage-from-wrap" className="w-44">
          <Input testId="mcp-usage-from" type="date" label={t('audit.filter.from')} value={draft.from} max={today} onChange={(e) => change({ ...draft, from: e.target.value })} />
        </div>
        <div data-testid="mcp-usage-to-wrap" className="w-44">
          <Input testId="mcp-usage-to" type="date" label={t('audit.filter.to')} value={draft.to} max={today} onChange={(e) => change({ ...draft, to: e.target.value })} />
        </div>
        <p data-testid="mcp-usage-range-hint" className="pb-2.5 text-xs text-fg-muted">
          {t('mcp.usage.rangeHint')}
        </p>
      </div>
      {problem && <FormError testId="mcp-usage-range-error" message={t(problem === 'tooLong' ? 'mcp.usage.rangeTooLong' : 'mcp.usage.rangeInvalid')} />}
      {usage.isPending ? (
        <SkeletonText testId="mcp-usage-loading" lines={5} />
      ) : usage.isError ? (
        <FormError testId="mcp-usage-error" message={t(errorMessageKey(usage.error))} />
      ) : (
        first && (
          <>
            <StatGrid testId="mcp-usage-totals" label={t('mcp.usage.totals')}>
              <StatCard testId="mcp-usage-total-calls" label={t('mcp.usage.calls')} value={fmt.number(first.totals.calls)} />
              <StatCard testId="mcp-usage-total-writes" label={t('mcp.usage.writes')} value={fmt.number(first.totals.writes)} />
              <StatCard testId="mcp-usage-total-errors" label={t('mcp.usage.errors')} value={fmt.number(first.totals.errors)} />
              <StatCard
                testId="mcp-usage-total-refused"
                label={t('mcp.usage.refused')}
                value={fmt.number(first.totals.refused)}
                tone={first.totals.refused > 0 ? 'danger' : 'default'}
              />
              <StatCard
                testId="mcp-usage-total-professors"
                label={t('admin.home.activity.professors')}
                value={fmt.number(first.totals.active_professors)}
                note={t('mcp.usage.connectedNote', { professors: fmt.number(first.totals.connected_professors), grants: fmt.number(first.totals.active_grants) })}
              />
            </StatGrid>
            <LoadChart from={first.from} to={first.to} hourlyFrom={first.hourly_from} hourly={first.hourly} daily={first.daily} />
            <ProvidersSplit providers={first.providers} />
            <ProfessorsTable rows={professors} />
            {usage.hasNextPage && (
              <div data-testid="mcp-usage-more" className="flex justify-center">
                <Button testId="mcp-usage-load-more" variant="secondary" loading={usage.isFetchingNextPage} onClick={() => void usage.fetchNextPage()}>
                  {t('mcp.loadMore')}
                </Button>
              </div>
            )}
          </>
        )
      )}
    </div>
  )
}

function LoadChart({ from, to, hourlyFrom, hourly, daily }: { from: string; to: string; hourlyFrom: string | null; hourly: HourPoint[]; daily: DayPoint[] }) {
  const { t } = useI18n()
  const fmt = useFormat()
  // Hourly only when the hourly rows cover the whole range (they are kept 14 days).
  const byHour = rangeDays(from, to) <= HOURLY_MAX_DAYS && hourly.length > 0 && hourlyCoversFrom(hourlyFrom, from)
  const title = t(byHour ? 'mcp.usage.chartHourly' : 'mcp.limit.day')
  return (
    <Card testId="mcp-usage-chart-card" as="section">
      <h2 data-testid="mcp-usage-chart-title" className="mb-3 text-heading">
        {title}
      </h2>
      <UsageBars testId={byHour ? 'mcp-usage-chart-hourly' : 'mcp-usage-chart-daily'} label={title} bars={byHour ? hourlyBars(hourly, fmt, t) : dailyBars(daily, fmt, t)} />
    </Card>
  )
}

function ProvidersSplit({ providers }: { providers: ProviderUsage[] }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const columns: TableColumn<ProviderUsage>[] = [
    { key: 'name', header: t('mcp.usage.provider'), cell: (p) => <bdi data-testid={`mcp-usage-provider-${p.id}-name`}>{p.name ?? t('mcp.usage.providerGone')}</bdi> },
    { key: 'calls', header: t('mcp.usage.calls'), align: 'end', cell: (p) => fmt.number(p.calls) },
    { key: 'writes', header: t('mcp.usage.writes'), align: 'end', cell: (p) => fmt.number(p.writes) },
    { key: 'refused', header: t('mcp.usage.refused'), align: 'end', cell: (p) => fmt.number(p.refused) },
    { key: 'professors', header: t('nav.professors'), align: 'end', cell: (p) => fmt.number(p.professors) },
  ]
  return (
    <section data-testid="mcp-usage-providers" className="flex flex-col gap-2">
      <h2 data-testid="mcp-usage-providers-title" className="text-heading">
        {t('mcp.usage.byProvider')}
      </h2>
      <Table
        testId="mcp-usage-providers-table"
        caption={t('mcp.usage.byProvider')}
        columns={columns}
        rows={providers}
        rowKey={(p) => p.id}
        density="sm"
        empty={
          <p data-testid="mcp-usage-providers-empty" className="px-4 py-6 text-center text-sm text-fg-muted">
            {t('mcp.usage.empty')}
          </p>
        }
      />
    </section>
  )
}

function ProfessorsTable({ rows }: { rows: ProfessorLoad[] }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const columns: TableColumn<ProfessorLoad>[] = [
    {
      key: 'name',
      header: t('mcp.usage.professor'),
      cell: (p) => (
        <div data-testid={`mcp-prof-${p.id}-who`} className="flex min-w-0 flex-col">
          <Link data-testid={`mcp-prof-${p.id}-link`} to="/admin/professors/$professorId/mcp" params={{ professorId: p.id }} className="font-medium text-accent hover:underline">
            <bdi data-testid={`mcp-prof-${p.id}-name`}>{p.name}</bdi>
          </Link>
          <AltName name={p.alt_name} testId={`mcp-prof-${p.id}-alt`} />
          <span data-testid={`mcp-prof-${p.id}-orgs`} className="truncate text-xs text-fg-muted">
            {p.orgs.map((o) => o.name).join(', ')}
          </span>
          <span data-testid={`mcp-prof-${p.id}-marks`} className="mt-1 flex flex-wrap gap-1">
            {p.limits.overridden && (
              <Badge testId={`mcp-prof-${p.id}-custom`} tone="accent">
                {t('mcp.limits.custom')}
              </Badge>
            )}
            {!p.limits.enabled && (
              <Badge testId={`mcp-prof-${p.id}-off`} tone="danger">
                {t('mcp.limits.accessOff')}
              </Badge>
            )}
          </span>
        </div>
      ),
    },
    {
      key: 'today',
      header: t('mcp.usage.today'),
      cell: (p) => <QuotaCell testId={`mcp-prof-${p.id}-quota`} used={p.calls_today} limit={p.limits.effective.calls_per_day} percent={p.quota_percent} />,
    },
    { key: 'refused', header: t('mcp.usage.refusedToday'), align: 'end', cell: (p) => fmt.number(p.refused_today) },
    { key: 'writes', header: t('mcp.usage.writesHour'), align: 'end', cell: (p) => fmt.number(p.writes_hour) },
    { key: 'range', header: t('mcp.usage.callsRange'), align: 'end', cell: (p) => fmt.number(p.calls_range) },
    { key: 'providers', header: t('mcp.usage.provider'), cell: (p) => p.providers.map((x) => x.name).join(', ') || '—' },
    { key: 'last', header: t('mcp.usage.lastCall'), cell: (p) => (p.last_call_at ? fmt.relative(p.last_call_at) : '—') },
  ]
  return (
    <section data-testid="mcp-usage-professors" className="flex flex-col gap-2">
      <h2 data-testid="mcp-usage-professors-title" className="text-heading">
        {t('mcp.usage.professorsTitle')}
      </h2>
      <Table
        testId="mcp-usage-professors-table"
        caption={t('mcp.usage.professorsTitle')}
        columns={columns}
        rows={rows}
        rowKey={(p) => p.id}
        tableClassName="min-w-[50rem]"
        empty={
          <p data-testid="mcp-usage-professors-empty" className="px-4 py-6 text-center text-sm text-fg-muted">
            {t('mcp.usage.noProfessors')}
          </p>
        }
      />
    </section>
  )
}
