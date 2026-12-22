// The AI connector's "Alertes" tab (MCP-T04; spec docs/specs/mcp.md "Usage
// dashboard and alerts", "As built (MCP-T03)"): warnings, reached quotas,
// the weekly suggestions and the capacity alerts, unread ones first among
// those loaded (the API pages newest first), a filter for the unread, and
// "mark read" for one or all.
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { SkeletonText } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
import { useToast } from '../ui/toast-context'
import { markMcpAlertsRead, mcpAdminKeys, mcpAlertsQuery, unreadFirst, type McpAlert } from './mcp-api'
import { FormError } from './period-ui'

const KIND_TEXT: Record<string, MessageKey> = {
  warning: 'mcp.alerts.kind.warning',
  reached: 'mcp.alerts.kind.reached',
  repeated: 'mcp.alerts.kind.repeated',
  global_capacity: 'mcp.alerts.kind.capacity',
}

const LIMIT_TEXT: Record<string, MessageKey> = {
  minute: 'mcp.limit.minute',
  day: 'mcp.limit.day',
  writes_hour: 'mcp.limit.writesHour',
  capacity_day: 'mcp.limit.capacityDay',
}

export function McpAlertsTab() {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const [unreadOnly, setUnreadOnly] = useState(false)
  const list = useInfiniteQuery(mcpAlertsQuery(unreadOnly))
  const alerts = useMemo(() => unreadFirst(list.data?.pages.flatMap((p) => p.alerts) ?? []), [list.data])
  const refresh = () => Promise.all([qc.invalidateQueries({ queryKey: mcpAdminKeys.alertsAll }), qc.invalidateQueries({ queryKey: mcpAdminKeys.alertCount })])
  const mark = useMutation({
    mutationFn: (body: { ids: string[] } | { all: true }) => markMcpAlertsRead(body),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err)) }),
    onSettled: refresh,
  })
  const anyUnread = alerts.some((a) => !a.read_at)

  return (
    <div data-testid="mcp-alerts" className="flex flex-col gap-4">
      <div data-testid="mcp-alerts-bar" className="flex flex-wrap items-center justify-between gap-3">
        <div data-testid="mcp-alerts-filter-wrap" className="min-w-60">
          <Switch testId="mcp-alerts-unread" label={t('mcp.alerts.unreadOnly')} checked={unreadOnly} onChange={(e) => setUnreadOnly(e.target.checked)} />
        </div>
        <Button testId="mcp-alerts-read-all" variant="secondary" disabled={!anyUnread} loading={mark.isPending && mark.variables !== undefined && 'all' in mark.variables} onClick={() => mark.mutate({ all: true })}>
          {t('mcp.alerts.markAll')}
        </Button>
      </div>
      {list.isPending ? (
        <SkeletonText testId="mcp-alerts-loading" lines={4} />
      ) : list.isError ? (
        <FormError testId="mcp-alerts-error" message={t(errorMessageKey(list.error))} />
      ) : alerts.length === 0 ? (
        <EmptyState testId="mcp-alerts-empty" icon="bell" title={t(unreadOnly ? 'mcp.alerts.emptyUnread' : 'mcp.alerts.empty')} />
      ) : (
        <ul data-testid="mcp-alerts-list" className="flex flex-col gap-2">
          {alerts.map((a) => (
            <AlertRow
              key={a.id}
              alert={a}
              pending={mark.isPending && mark.variables !== undefined && 'ids' in mark.variables && mark.variables.ids.includes(a.id)}
              onRead={() => mark.mutate({ ids: [a.id] })}
            />
          ))}
        </ul>
      )}
      {list.hasNextPage && (
        <div data-testid="mcp-alerts-more" className="flex justify-center">
          <Button testId="mcp-alerts-load-more" variant="secondary" loading={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>
            {t('mcp.loadMore')}
          </Button>
        </div>
      )}
    </div>
  )
}

function AlertRow({ alert: a, pending, onRead }: { alert: McpAlert; pending: boolean; onRead: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `mcp-alert-${a.id}`
  const unread = !a.read_at
  const tone = a.kind === 'reached' ? 'danger' : a.kind === 'warning' ? 'warning' : 'accent'
  const limit = t(LIMIT_TEXT[a.limit] ?? 'mcp.limit.day')
  return (
    <li
      data-testid={id}
      data-unread={unread ? 'true' : 'false'}
      className={`flex flex-wrap items-start gap-3 rounded-2xl border px-4 py-3 ${unread ? 'border-accent/40 bg-accent/5' : 'border-border bg-surface'}`}
    >
      <div data-testid={`${id}-text`} className="min-w-0 flex-1">
        <p data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
          <Badge testId={`${id}-kind`} tone={tone}>
            {t(KIND_TEXT[a.kind] ?? 'mcp.alerts.kind.warning')}
          </Badge>
          {unread && (
            <Badge testId={`${id}-new`} tone="brand" dot>
              {t('mcp.alerts.new')}
            </Badge>
          )}
          {a.professor ? (
            <Link
              data-testid={`${id}-professor`}
              to="/admin/professors/$professorId/mcp"
              params={{ professorId: a.professor.id }}
              className="font-medium text-accent hover:underline"
            >
              <bdi data-testid={`${id}-professor-name`}>{a.professor.name}</bdi>
            </Link>
          ) : (
            <span data-testid={`${id}-global`} className="font-medium">
              {t('mcp.alerts.global')}
            </span>
          )}
        </p>
        <p data-testid={`${id}-body`} className="mt-1 text-sm">
          {t('mcp.alerts.body', { limit, value: fmt.number(a.limit_value) })}
        </p>
        <p data-testid={`${id}-when`} className="text-xs text-fg-muted">
          {t('mcp.alerts.when', { window: fmt.dateTime(a.window_start), created: fmt.relative(a.created_at) })}
        </p>
      </div>
      {unread && (
        <Button testId={`${id}-read`} variant="ghost" size="sm" loading={pending} onClick={onRead}>
          {t('mcp.alerts.markRead')}
        </Button>
      )}
    </li>
  )
}
