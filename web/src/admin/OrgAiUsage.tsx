// The admin's AI budget and usage on an org's page (M9-T06b; server:
// docs/specs/ai.md "Caps and usage"). The org key serves a request only while
// the org's tokens this month (the org's zone) stay below the budget; 0, the
// default, means the org key serves nothing. The table shows the org key's
// requests by professor and provider for a month, with an estimate in USD when
// both prices are set on the org's key. Not live: the admin is on no
// professor's topic, so it reads again on mount, focus and a budget save.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from './period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { westernDigits, orgAiUsageQuery, PROVIDER_NAME, setOrgAiBudget, type Month, type OrgAiUsageRow } from '../app/ai-api'
import { MonthSelect, Stat } from '../app/AiUsage'
import { useUsd } from '../app/ai-format'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Input } from '../ui/Input'
import { SkeletonText } from '../ui/Skeleton'
import { Table, type TableColumn } from '../ui/Table'
import { useToast } from '../ui/toast-context'

const MAX_BUDGET = 1_000_000_000_000

export function OrgAiUsage({ orgId }: { orgId: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const usd = useUsd()
  const [month, setMonth] = useState<Month>(null)
  const current = useQuery(orgAiUsageQuery(orgId, null))
  const usage = useQuery(orgAiUsageQuery(orgId, month))
  const testId = 'org-ai-usage'

  const columns: TableColumn<OrgAiUsageRow>[] = [
    { key: 'professor', header: t('ai.usage.professor'), cell: (r) => <bdi data-testid={`${testId}-name-${r.professor_id}-${r.provider}`}>{r.professor_name}</bdi> },
    { key: 'provider', header: t('ai.usage.provider'), cell: (r) => t(PROVIDER_NAME[r.provider]) },
    { key: 'requests', header: t('ai.usage.requests'), align: 'end', cell: (r) => fmt.number(r.requests) },
    { key: 'tokens-in', header: t('ai.usage.tokensIn'), align: 'end', cell: (r) => fmt.number(r.tokens_in) },
    { key: 'tokens-out', header: t('ai.usage.tokensOut'), align: 'end', cell: (r) => fmt.number(r.tokens_out) },
    {
      key: 'estimate',
      header: t('ai.usage.estimate'),
      align: 'end',
      cell: (r) =>
        r.estimate_usd != null ? (
          <bdi data-testid={`${testId}-estimate-${r.professor_id}-${r.provider}`} dir="ltr">
            {usd(r.estimate_usd)}
          </bdi>
        ) : (
          <span data-testid={`${testId}-estimate-${r.professor_id}-${r.provider}-none`} className="text-fg-muted">
            —
          </span>
        ),
    },
  ]
  const u = usage.data
  const used = u ? u.tokens_in + u.tokens_out : 0
  const isCurrent = month === null || month === current.data?.month

  return (
    <section data-testid={testId} className="rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid={`${testId}-heading`} className="mb-4 flex flex-wrap items-end justify-between gap-3">
        <div data-testid={`${testId}-text`}>
          <h2 data-testid={`${testId}-title`} className="text-base font-semibold">
            {t('ai.usage.orgTitle')}
          </h2>
          <p data-testid={`${testId}-hint`} className="text-sm text-fg-muted">
            {t('ai.usage.orgHint')}
          </p>
        </div>
        {current.data && <MonthSelect testId={`${testId}-month`} current={current.data.month} value={month} onChange={setMonth} />}
      </div>
      {current.data && <BudgetForm key={current.data.monthly_tokens} orgId={orgId} budget={current.data.monthly_tokens} />}
      {usage.isPending ? (
        <SkeletonText testId={`${testId}-loading`} lines={3} />
      ) : usage.isError ? (
        <FormError testId={`${testId}-error`} message={t(errorMessageKey(usage.error))} />
      ) : (
        u && (
          <div data-testid={`${testId}-body`} className="mt-4 grid gap-4">
            <dl data-testid={`${testId}-totals`} className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <Stat
                testId={`${testId}-tokens`}
                label={t('ai.usage.tokens')}
                value={isCurrent ? t('ai.usage.ofLimit', { used: fmt.number(used), limit: fmt.number(u.monthly_tokens) }) : fmt.number(used)}
                warn={isCurrent && used >= u.monthly_tokens}
              />
              <Stat testId={`${testId}-requests`} label={t('ai.usage.requests')} value={fmt.number(u.requests)} />
              <Stat testId={`${testId}-professors`} label={t('ai.usage.professors')} value={fmt.number(new Set(u.rows.map((r) => r.professor_id)).size)} />
            </dl>
            {isCurrent && used >= u.monthly_tokens && (
              <p data-testid={`${testId}-budget-reached`} role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-sm text-warning-fg">
                {t(u.monthly_tokens === 0 ? 'ai.usage.budgetZero' : 'ai.usage.budgetReached')}
              </p>
            )}
            <Table
              testId={`${testId}-table`}
              caption={t('ai.usage.orgTitle')}
              columns={columns}
              rows={u.rows}
              rowKey={(r) => `${r.professor_id}-${r.provider}`}
              empty={
                <p data-testid={`${testId}-empty-text`} className="px-4 py-6 text-center text-sm text-fg-muted">
                  {t('ai.usage.orgEmpty')}
                </p>
              }
            />
          </div>
        )
      )}
    </section>
  )
}

/** The org key's monthly token budget (a whole number; 0: the org key serves nothing). */
function BudgetForm({ orgId, budget }: { orgId: string; budget: number }) {
  const { t } = useI18n()
  const toast = useToast()
  const qc = useQueryClient()
  const [value, setValue] = useState(String(budget))
  const [local, setLocal] = useState(false)
  const save = useMutation({
    mutationFn: (n: number) => setOrgAiBudget(orgId, n),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('ai.usage.budgetSaved') })
      void qc.invalidateQueries({ queryKey: ['admin', 'ai', orgId, 'usage'] })
    },
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (save.isPending) return
    const v = westernDigits(value.trim()).replace(/\s/g, '')
    const n = /^\d{1,13}$/.test(v) ? Number(v) : NaN
    if (!Number.isSafeInteger(n) || n > MAX_BUDGET) return setLocal(true)
    setLocal(false)
    save.mutate(n)
  }
  const serverInvalid = isApiError(save.error) && save.error.code === 'invalid_monthly_tokens'
  return (
    <form data-testid="org-ai-budget" noValidate onSubmit={submit} className="flex flex-wrap items-end gap-3">
      <div data-testid="org-ai-budget-field-wrap" className="min-w-0 grow sm:max-w-xs">
        <Input
          testId="org-ai-budget-input"
          label={t('ai.usage.budget')}
          hint={t('ai.usage.budgetHint')}
          error={local || serverInvalid ? t('ai.usage.budgetInvalid') : undefined}
          inputMode="numeric"
          dir="ltr"
          autoComplete="off"
          maxLength={17}
          value={value}
          onChange={(e) => {
            setValue(e.target.value)
            if (local) setLocal(false)
            if (save.error) save.reset()
          }}
        />
      </div>
      <Button testId="org-ai-budget-save" type="submit" variant="secondary" loading={save.isPending}>
        {t('ai.usage.budgetSave')}
      </Button>
      {save.error && !serverInvalid && <FormError testId="org-ai-budget-error" message={t(errorMessageKey(save.error))} />}
    </form>
  )
}
