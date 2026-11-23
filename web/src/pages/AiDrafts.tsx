// AI question generation in the bank (M9-T04b; docs/specs/ai.md "Generation
// screens"). Above the bank's list: "Générer des questions" opens the generate
// dialog (AiGenerateDialog, UX7-T07); the course's recent generations show
// their state (progress and a stop button while running, the auto-discard
// summary once done); the drafts wait for the professor: a count and a link to
// their review screen (AiDraftsReview, UX7-T08). Live through
// `ai.request_done` (app/ai-api), no polling. Hidden when AI is off on the
// server and for an impersonating admin.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { aiKeysQuery } from '../app/ai-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { Icon } from '../ui/Icon'
import { ProgressBar } from '../ui/ProgressBar'
import { SkeletonText } from '../ui/Skeleton'
import {
  cancelGeneration,
  draftsWithCountsQuery,
  CANCEL_ERRORS,
  GENERATION_FAILURES,
  generationsQuery,
  type Generation,
} from '../workspace/ai-drafts-api'
import { AiGenerateDialog } from './AiGenerateDialog'

/** The bank's AI part; nothing while the keys load, when AI is off, or for an impersonating admin. */
export function AiBankPanel({ orgId, courseId, courseLanguage }: { orgId: string; courseId: string; courseLanguage?: string }) {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  const impersonating = Boolean(me?.impersonator_id)
  const keys = useQuery({ ...aiKeysQuery({ kind: 'own' }), enabled: !impersonating })
  const generations = useQuery({ ...generationsQuery(courseId), enabled: keys.isSuccess })
  const drafts = useQuery({ ...draftsWithCountsQuery(courseId), enabled: keys.isSuccess })
  const [open, setOpen] = useState(false)
  // Loading, AI off (503) or a failing read: the bank alone (the AI part is an extra, never in the way).
  if (impersonating || !keys.isSuccess) return null
  const ownProviders = keys.data.map((k) => k.provider)
  const recent = (generations.data ?? []).slice(0, 5)
  const list = drafts.data?.drafts ?? []
  const ready = drafts.data?.counts.ready ?? 0
  return (
    <section data-testid="bank-ai" aria-labelledby="bank-ai-title" className="flex flex-col gap-3 rounded-xl border border-border bg-surface-muted p-4">
      <div data-testid="bank-ai-head" className="flex flex-wrap items-start gap-3">
        <div data-testid="bank-ai-heading" className="min-w-0 flex-1 basis-60">
          <h2 id="bank-ai-title" data-testid="bank-ai-title" className="text-base font-semibold">
            {t('aiGen.title')}
          </h2>
          <p data-testid="bank-ai-hint" className="text-sm text-fg-muted">
            {t('aiGen.hint')}
          </p>
        </div>
        <Button testId="bank-ai-generate" variant="secondary" onClick={() => setOpen(true)}>
          <Icon testId="bank-ai-generate-icon" name="sparkles" className="size-4" />
          {t('aiGen.generate')}
        </Button>
      </div>
      {generations.isError && <FormError testId="bank-ai-generations-error" message={t(errorMessageKey(generations.error))} />}
      {recent.length > 0 && (
        <ul data-testid="bank-ai-generations" aria-label={t('aiGen.recent')} className="flex flex-col gap-1.5">
          {recent.map((g) => (
            <GenerationRow key={g.id} courseId={courseId} g={g} />
          ))}
        </ul>
      )}
      {drafts.isPending ? (
        <SkeletonText testId="bank-ai-drafts-loading" lines={2} />
      ) : drafts.isError ? (
        <FormError testId="bank-ai-drafts-error" message={t(errorMessageKey(drafts.error))} />
      ) : list.length === 0 ? (
        <p data-testid="bank-ai-drafts-empty" className="text-sm text-fg-muted">
          {t('aiGen.noDrafts')}
        </p>
      ) : (
        <div data-testid="bank-ai-drafts" className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg bg-surface px-3 py-2">
          <p data-testid="bank-ai-drafts-count" className="min-w-0 flex-1 basis-48 text-sm font-medium">
            {[t('aiDrafts.pending', { count: list.length }), ready > 0 ? t('aiDrafts.readyN', { count: ready }) : null].filter(Boolean).join(' · ')}
          </p>
          <Link
            data-testid="bank-ai-review"
            to="/workspace/$orgId/courses/$courseId/ai-drafts"
            params={{ orgId, courseId }}
            search={{}}
            className={buttonClasses('primary', 'sm')}
          >
            {t('aiDrafts.review')}
          </Link>
        </div>
      )}
      {open && <AiGenerateDialog courseId={courseId} ownProviders={ownProviders} courseLanguage={courseLanguage} onClose={() => setOpen(false)} />}
    </section>
  )
}

function GenerationRow({ courseId, g }: { courseId: string; g: Generation }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const id = `bank-ai-generation-${g.id}`
  const state = g.status === 'done' ? 'ok' : g.status === 'failed' ? 'failed' : g.status === 'canceled' ? 'canceled' : 'running'
  const cancel = useMutation({ mutationFn: () => cancelGeneration(qc, courseId, g.id) })
  const topic = g.topic || t('aiGen.untitled')
  const stage = g.stage === 'queued' ? 'aiGen.stage.queued' : 'aiGen.stage.calling'
  return (
    <li data-testid={id} data-state={state} data-stage={g.stage} role="status" className="flex flex-col gap-1.5 text-sm">
      <div data-testid={`${id}-line`} className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
        <span data-testid={`${id}-topic`} dir="auto" className="min-w-0 max-w-full truncate font-medium">
          {topic}
        </span>
        <span data-testid={`${id}-when`} className="text-xs text-fg-muted">
          {fmt.relative(g.created_at)}
        </span>
        <span data-testid={`${id}-state`} className={state === 'failed' ? 'text-danger' : state === 'ok' ? 'text-success-fg' : 'text-fg-muted'}>
          {state === 'running'
            ? t(stage)
            : state === 'canceled'
              ? t('aiGen.canceled')
              : state === 'ok'
                ? [
                    t('aiGen.done', { drafts: fmt.number(g.drafts) }),
                    g.dropped_invalid > 0 ? t('aiGen.doneInvalid', { n: fmt.number(g.dropped_invalid) }) : null,
                    g.dropped_duplicate > 0 ? t('aiGen.doneDuplicate', { n: fmt.number(g.dropped_duplicate) }) : null,
                  ]
                    .filter(Boolean)
                    .join(' · ')
                : t('aiGen.failed', { reason: t(GENERATION_FAILURES[g.error_code ?? ''] ?? 'ai.test.error.generic') })}
        </span>
        {state === 'failed' && g.provider_code && (
          <span data-testid={`${id}-provider-code`} className="text-xs text-fg-muted">
            {t('ai.test.providerCode')} <bdi data-testid={`${id}-provider-code-value`} dir="ltr">{g.provider_code}</bdi>
          </span>
        )}
        {state === 'running' && (
          <Button
            testId={`${id}-cancel`}
            variant="ghost"
            size="sm"
            loading={cancel.isPending}
            aria-label={t('aiGen.stopOf', { topic })}
            onClick={() => {
              cancel.reset()
              cancel.mutate()
            }}
          >
            {t('aiGen.stop')}
          </Button>
        )}
      </div>
      {state === 'running' && (
        // No count of drafts so far (the answer is checked and stored at once when the call returns): the bar shows the stage.
        <ProgressBar testId={`${id}-progress`} value={g.stage === 'queued' ? 15 : 60} label={t('aiGen.progress')} valueText={t(stage)} />
      )}
      {cancel.isError && <FormError testId={`${id}-cancel-error`} message={t(errorMessageKey(cancel.error, CANCEL_ERRORS))} />}
    </li>
  )
}
