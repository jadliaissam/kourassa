// AI usage (M9-T06b; server: docs/specs/ai.md "Caps and usage"). The
// professor's card on /account: the month's requests against the monthly
// limit, tokens, and a row per provider and key (an estimate in USD for their
// own key when both prices are set). The month picker reaches back to
// 2026-01. Live: `ai.request_done` refetches the card (ai-api), no polling.
// AI off (503) or an impersonating admin (404): the card is hidden.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { Table, type TableColumn } from '../ui/Table'
import { useMonthLabel, useUsd } from './ai-format'
import { aiUsageQuery, isAiOff, monthsUpTo, PROVIDER_NAME, type AiUsageRow, type Month } from './ai-api'

/** The month picker: the current month (from the server's first answer) back to 2026-01. */
export function MonthSelect({ testId, current, value, onChange }: { testId: string; current: string; value: Month; onChange: (m: Month) => void }) {
  const { t } = useI18n()
  const label = useMonthLabel()
  return (
    <Select
      testId={testId}
      label={t('ai.usage.month')}
      className="sm:w-56"
      value={value ?? current}
      options={monthsUpTo(current).map((m) => ({ value: m, label: label(m) }))}
      onChange={(e) => onChange(e.target.value === current ? null : e.target.value)}
    />
  )
}

export function AiUsage({ testId }: { testId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const usd = useUsd()
  const [month, setMonth] = useState<Month>(null)
  // The current month's answer names the month the picker starts from.
  const current = useQuery(aiUsageQuery(null))
  const usage = useQuery(aiUsageQuery(month))

  if (current.isError && (isAiOff(current.error) || (isApiError(current.error) && current.error.status === 404))) return null

  const columns: TableColumn<AiUsageRow>[] = [
    { key: 'provider', header: t('ai.usage.provider'), cell: (r) => t(PROVIDER_NAME[r.provider]) },
    {
      key: 'source',
      header: t('ai.usage.key'),
      cell: (r) => <Badge testId={`${testId}-source-${r.provider}-${r.key_source}`}>{t(r.key_source === 'org' ? 'ai.usage.orgKey' : 'ai.usage.ownKey')}</Badge>,
    },
    { key: 'requests', header: t('ai.usage.requests'), align: 'end', cell: (r) => fmt.number(r.requests) },
    { key: 'tokens-in', header: t('ai.usage.tokensIn'), align: 'end', cell: (r) => fmt.number(r.tokens_in) },
    { key: 'tokens-out', header: t('ai.usage.tokensOut'), align: 'end', cell: (r) => fmt.number(r.tokens_out) },
    {
      key: 'estimate',
      header: t('ai.usage.estimate'),
      align: 'end',
      cell: (r) =>
        r.estimate_usd != null ? (
          <bdi data-testid={`${testId}-estimate-${r.provider}-${r.key_source}`} dir="ltr">
            {usd(r.estimate_usd)}
          </bdi>
        ) : (
          <span data-testid={`${testId}-estimate-${r.provider}-${r.key_source}-none`} className="text-fg-muted">
            —
          </span>
        ),
    },
  ]
  const u = usage.data
  const isCurrent = month === null || month === current.data?.month

  return (
    <section data-testid={testId} className="scroll-mt-4 rounded-2xl border border-border bg-surface px-4 py-3.5 md:rounded-3xl md:px-6 md:py-5.5">
      <div data-testid={`${testId}-heading`} className="mb-4 flex flex-wrap items-end justify-between gap-3">
        <div data-testid={`${testId}-text`}>
          <h2 data-testid={`${testId}-title`} className="text-heading md:text-title-3">
            {t('ai.usage.title')}
          </h2>
          <p data-testid={`${testId}-hint`} className="text-sm text-fg-muted">
            {t('ai.usage.hint')}
          </p>
        </div>
        {current.data && <MonthSelect testId={`${testId}-month`} current={current.data.month} value={month} onChange={setMonth} />}
      </div>
      {usage.isPending ? (
        <SkeletonText testId={`${testId}-loading`} lines={3} />
      ) : usage.isError ? (
        <FormError testId={`${testId}-error`} message={t(errorMessageKey(usage.error))} />
      ) : (
        u && (
          <div data-testid={`${testId}-body`} className="grid gap-4">
            <dl data-testid={`${testId}-totals`} className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <Stat
                testId={`${testId}-requests`}
                label={t('ai.usage.requests')}
                value={isCurrent ? t('ai.usage.ofLimit', { used: fmt.number(u.requests), limit: fmt.number(u.monthly_requests_limit) }) : fmt.number(u.requests)}
                warn={isCurrent && u.requests >= u.monthly_requests_limit}
              />
              <Stat testId={`${testId}-tokens-in`} label={t('ai.usage.tokensIn')} value={fmt.number(u.tokens_in)} />
              <Stat testId={`${testId}-tokens-out`} label={t('ai.usage.tokensOut')} value={fmt.number(u.tokens_out)} />
            </dl>
            {isCurrent && u.requests >= u.monthly_requests_limit && (
              <p data-testid={`${testId}-cap`} role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
                {t('ai.usage.capReached')}
              </p>
            )}
            <Table
              testId={`${testId}-table`}
              caption={t('ai.usage.title')}
              columns={columns}
              rows={u.rows}
              rowKey={(r) => `${r.provider}-${r.key_source}`}
              empty={
                <p data-testid={`${testId}-empty-text`} className="px-4 py-6 text-center text-sm text-fg-muted">
                  {t('ai.usage.empty')}
                </p>
              }
            />
            <p data-testid={`${testId}-limits`} className="text-xs text-fg-muted">
              {t('ai.usage.limits', { month: fmt.number(u.monthly_requests_limit), minute: fmt.number(u.per_minute_limit) })}
            </p>
          </div>
        )
      )}
    </section>
  )
}

export function Stat({ testId, label, value, warn }: { testId: string; label: string; value: string; warn?: boolean }) {
  return (
    <div data-testid={testId} data-state={warn ? 'warn' : undefined} className="rounded-xl bg-surface-muted px-4 py-3">
      <dt data-testid={`${testId}-label`} className="text-xs text-fg-muted">
        {label}
      </dt>
      <dd data-testid={`${testId}-value`} className={warn ? 'text-lg font-semibold text-warning-fg' : 'text-lg font-semibold'}>
        {value}
      </dd>
    </div>
  )
}
