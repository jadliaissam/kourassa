// The AI suggestion beside a speed grader's form (M9-T05b; docs/specs/ai.md
// "Suggestion screens"). "Suggérer" asks the chosen provider for a grade of
// the row's text (files are not sent); the row's latest suggestion shows its
// state, then the suggested levels or points and comments. "Appliquer" fills
// the form (an edit, the grader's usual save follows): the AI saves and
// publishes nothing. Live through `ai.request_done`, no polling. Nothing
// while the keys load, when AI is off, for an impersonating admin, or on a
// read-only class.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { errorMessageKey } from '../api/messages'
import { aiKeysQuery, PROVIDER_NAME, PROVIDERS, type Provider } from '../app/ai-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Select } from '../ui/Select'
import { rowIdOf, staleness, startSuggestion, SUGGEST_ERRORS, SUGGESTION_FAILURES, suggestionsQuery, type Suggestion, type SuggestTarget } from './ai-suggest-api'
import type { AttachedRubric } from './rubrics-api'

export interface AiSuggestPanelProps {
  target: SuggestTarget
  /** The grader row (a member, an attempt). */
  rowId: string
  /** The row has text to send (a submission's or an answer's); files alone are not sent. */
  hasText: boolean
  /** The submission's revision shown (an assignment's), to tell a suggestion made on an older one. */
  rev: number | null
  rubric: AttachedRubric | null
  max: number
  /** The class is read-only (archived): no suggestion starts. */
  readOnly: boolean
  /** The row's grade is decided elsewhere (an override): nothing to apply. */
  locked: boolean
  onApply: (s: Suggestion) => void
}

export function AiSuggestPanel(p: AiSuggestPanelProps) {
  const me = useQuery(meQuery).data
  const impersonating = Boolean(me?.impersonator_id)
  const keys = useQuery({ ...aiKeysQuery({ kind: 'own' }), enabled: !impersonating && !p.readOnly })
  const list = useQuery({ ...suggestionsQuery(p.target), enabled: keys.isSuccess })
  // AI off (503), loading or a failing read, impersonation, a read-only class: the grader alone.
  if (impersonating || p.readOnly || !keys.isSuccess) return null
  const own = keys.data.map((k) => k.provider)
  const s = list.data?.find((x) => rowIdOf(p.target, x) === p.rowId)
  return <Panel {...p} own={own} suggestion={s} listError={list.isError ? list.error : null} />
}

function Panel(p: AiSuggestPanelProps & { own: Provider[]; suggestion: Suggestion | undefined; listError: unknown }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const [provider, setProvider] = useState<Provider>(p.own[0] ?? 'openai')
  const start = useMutation({ mutationFn: (rowId: string) => startSuggestion(qc, p.target, rowId, provider) })
  // A start's refusal belongs to the row it was asked for.
  const startError = start.isError && start.variables === p.rowId ? start.error : null
  const s = p.suggestion
  const running = s?.status === 'queued' || s?.status === 'running'
  return (
    <section data-testid="grader-ai" aria-labelledby="grader-ai-title" className="flex flex-col gap-3 rounded-2xl border border-border bg-surface-muted p-4">
      <div data-testid="grader-ai-head" className="flex flex-wrap items-end gap-3">
        <div data-testid="grader-ai-heading" className="min-w-0 flex-1 basis-56">
          <h2 id="grader-ai-title" data-testid="grader-ai-title" className="flex items-center gap-1.5 font-semibold">
            <Icon testId="grader-ai-icon" name="sparkles" className="size-4" />
            {t('aiSuggest.title')}
          </h2>
          <p data-testid="grader-ai-hint" className="text-sm text-fg-muted">
            {p.hasText ? t('aiSuggest.hint') : t('aiSuggest.noText')}
          </p>
        </div>
        <div data-testid="grader-ai-provider-box" className="w-48">
          <Select
            testId="grader-ai-provider"
            label={t('aiGen.provider')}
            value={provider}
            options={PROVIDERS.map((x) => ({ value: x, label: p.own.includes(x) ? t('aiGen.ownKey', { provider: t(PROVIDER_NAME[x]) }) : t(PROVIDER_NAME[x]) }))}
            onChange={(e) => setProvider(e.target.value as Provider)}
          />
        </div>
        <Button testId="grader-ai-suggest" variant="secondary" disabled={!p.hasText || running || (start.isPending && start.variables === p.rowId)} onClick={() => start.mutate(p.rowId)}>
          {s ? t('aiSuggest.again') : t('aiSuggest.suggest')}
        </Button>
      </div>
      {!p.own.includes(provider) && (
        <p data-testid="grader-ai-org-hint" className="text-xs text-fg-muted">
          {t('aiSuggest.orgHint')}
        </p>
      )}
      {startError !== null && (
        <p data-testid="grader-ai-error" role="alert" className="text-sm text-danger-fg">
          {t(errorMessageKey(startError, SUGGEST_ERRORS))}
        </p>
      )}
      {p.listError !== null && (
        <p data-testid="grader-ai-list-error" role="alert" className="text-sm text-danger-fg">
          {t(errorMessageKey(p.listError))}
        </p>
      )}
      {s && <Result {...p} s={s} />}
    </section>
  )
}

function Result(p: AiSuggestPanelProps & { s: Suggestion }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (n: number) => fmt.number(n, { maximumFractionDigits: 2 })
  const { s, rubric } = p
  const state = s.status === 'done' ? 'ok' : s.status === 'failed' ? 'failed' : 'running'
  if (state !== 'ok') {
    return (
      <p data-testid="grader-ai-state" data-state={state} role="status" className={state === 'failed' ? 'flex flex-wrap gap-x-2 text-sm text-danger-fg' : 'text-sm text-fg-muted'}>
        {state === 'running' ? t('aiSuggest.running') : <Failure s={s} />}
      </p>
    )
  }
  const stale = staleness(s, rubric, p.max)
  const olderRev = s.submission_rev !== null && p.rev !== null && s.submission_rev !== p.rev
  return (
    <div data-testid="grader-ai-suggestion" data-state="ok" role="status" className="flex flex-col gap-2 text-sm">
      <p data-testid="grader-ai-points" className="font-semibold tabular-nums">
        {s.points === null ? t('aiSuggest.pointsNone') : t('aiSuggest.points', { points: num(s.points), max: num(s.max_points ?? p.max) })}
      </p>
      {s.rubric && (s.criteria ?? []).length > 0 && (
        <ul data-testid="grader-ai-criteria" className="flex flex-col gap-1.5">
          {(s.criteria ?? []).map((c, i) => {
            const crit = rubric?.criteria.find((x) => x.id === c.criterion_id)
            const level = crit?.levels.find((l) => l.id === c.level_id)
            return (
              <li key={c.criterion_id} data-testid={`grader-ai-c${i}`} className="flex flex-col">
                <span data-testid={`grader-ai-c${i}-level`} dir="auto">
                  {t('aiSuggest.level', { criterion: crit?.title ?? '—', level: level ? level.title : '—', points: level ? num(level.points) : '—' })}
                </span>
                {c.comment && (
                  <span data-testid={`grader-ai-c${i}-comment`} dir="auto" className="text-fg-muted">
                    {c.comment}
                  </span>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {s.dropped > 0 && (
        <p data-testid="grader-ai-dropped" className="text-xs text-fg-muted">
          {t('aiSuggest.dropped', { count: s.dropped })}
        </p>
      )}
      {s.comment && (
        <p data-testid="grader-ai-comment" dir="auto" className="whitespace-pre-wrap rounded-lg bg-surface p-2">
          {s.comment}
        </p>
      )}
      {stale && (
        <p data-testid="grader-ai-stale" role="note" className="text-warning-fg">
          {stale === 'rubric' ? t('aiSuggest.staleRubric') : t('aiSuggest.stalePoints')}
        </p>
      )}
      {!stale && olderRev && (
        <p data-testid="grader-ai-older" role="note" className="text-warning-fg">
          {t('aiSuggest.olderRev', { rev: s.submission_rev!, current: p.rev! })}
        </p>
      )}
      <div data-testid="grader-ai-foot" className="flex flex-wrap items-center gap-3">
        {!p.locked && (
          <Button testId="grader-ai-apply" size="sm" disabled={stale !== null} onClick={() => p.onApply(s)}>
            {t('aiSuggest.apply')}
          </Button>
        )}
        <span data-testid="grader-ai-meta" className="text-xs text-fg-muted">
          {t('aiSuggest.meta', { provider: t(PROVIDER_NAME[s.provider]), date: fmt.dateTime(s.expires_at, 'short') })}
        </span>
      </div>
      <p data-testid="grader-ai-note" className="text-xs text-fg-muted">
        {t('aiSuggest.note')}
      </p>
    </div>
  )
}

function Failure({ s }: { s: Suggestion }) {
  const { t } = useI18n()
  return (
    <>
      <span data-testid="grader-ai-failure">{t('aiSuggest.failed', { reason: t(SUGGESTION_FAILURES[s.error_code ?? ''] ?? 'ai.test.error.generic') })}</span>
      {s.provider_code && (
        <span data-testid="grader-ai-provider-code" className="text-xs text-fg-muted">
          {t('ai.test.providerCode')} <bdi data-testid="grader-ai-provider-code-value" dir="ltr">{s.provider_code}</bdi>
        </span>
      )}
    </>
  )
}
