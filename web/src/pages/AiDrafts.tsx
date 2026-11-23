// AI question generation in the bank (M9-T04b; docs/specs/ai.md "Generation
// screens"). Above the bank's list: "Générer des questions" opens the generate
// dialog (AiGenerateDialog, UX7-T07); the course's recent generations show
// their state (progress and a stop button while running, the auto-discard
// summary once done); the drafts wait for the professor: accept as is, edit
// then accept (the draft's form page), or discard. Live through
// `ai.request_done` (app/ai-api), no polling. Hidden when AI is off on the
// server and for an impersonating admin. The drafts' review screen is UX7-T08.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { lazy, Suspense, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { aiKeysQuery } from '../app/ai-api'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { Icon } from '../ui/Icon'
import { ProgressBar } from '../ui/ProgressBar'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import {
  acceptDraft,
  cancelGeneration,
  discardDraft,
  DRAFT_ERRORS,
  draftsQuery,
  CANCEL_ERRORS,
  GENERATION_FAILURES,
  generationsQuery,
  type AiDraft,
  type Generation,
} from '../workspace/ai-drafts-api'
import { AiGenerateDialog } from './AiGenerateDialog'

const Markdown = lazy(() => import('../markdown/Markdown'))

/** The bank's AI part; nothing while the keys load, when AI is off, or for an impersonating admin. */
export function AiBankPanel({ orgId, courseId, courseLanguage }: { orgId: string; courseId: string; courseLanguage?: string }) {
  const { t } = useI18n()
  const me = useQuery(meQuery).data
  const impersonating = Boolean(me?.impersonator_id)
  const keys = useQuery({ ...aiKeysQuery({ kind: 'own' }), enabled: !impersonating })
  const generations = useQuery({ ...generationsQuery(courseId), enabled: keys.isSuccess })
  const drafts = useQuery({ ...draftsQuery(courseId), enabled: keys.isSuccess })
  const [open, setOpen] = useState(false)
  // Loading, AI off (503) or a failing read: the bank alone (the AI part is an extra, never in the way).
  if (impersonating || !keys.isSuccess) return null
  const ownProviders = keys.data.map((k) => k.provider)
  const recent = (generations.data ?? []).slice(0, 5)
  const list = drafts.data ?? []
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
        <ul data-testid="bank-ai-drafts" aria-label={t('aiGen.drafts')} className="flex flex-col gap-3">
          {list.map((d, i) => (
            <DraftCard key={d.id} orgId={orgId} courseId={courseId} draft={d} index={i} />
          ))}
        </ul>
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

function DraftCard({ orgId, courseId, draft, index }: { orgId: string; courseId: string; draft: AiDraft; index: number }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const accept = useMutation({
    mutationFn: () => acceptDraft(qc, courseId, draft.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('aiGen.accepted') }),
  })
  const discard = useMutation({
    mutationFn: () => discardDraft(qc, courseId, draft.id),
    onSuccess: () => toast.push({ kind: 'success', message: t('aiGen.discarded') }),
  })
  const busy = accept.isPending || discard.isPending
  const failure = accept.error ?? discard.error
  const id = `bank-ai-draft-${draft.id}`
  const n = index + 1
  return (
    <li data-testid={id} className="flex flex-col gap-3 rounded-xl border border-border bg-surface p-4 shadow-xs motion-safe:animate-fade-in">
      <div data-testid={`${id}-meta`} className="flex flex-wrap items-center gap-1.5">
        <Badge testId={`${id}-kind`} tone="brand">
          {t(`questions.kind.${draft.kind}`)}
        </Badge>
        <span data-testid={`${id}-points`} className="text-xs tabular-nums text-fg-muted">
          {t('questions.pointsValue', { points: fmt.number(draft.points) })}
        </span>
        <span data-testid={`${id}-expires`} className="text-xs text-fg-muted">
          {t('aiGen.expires', { when: fmt.dateTime(draft.expires_at, 'short') })}
        </span>
      </div>
      <Suspense fallback={<SkeletonText testId={`${id}-prompt-loading`} lines={2} />}>
        <Markdown testId={`${id}-prompt`} source={draft.prompt_md} className="text-sm" />
      </Suspense>
      <DraftAnswer id={id} draft={draft} />
      {failure && <FormError testId={`${id}-error`} message={t(errorMessageKey(failure, DRAFT_ERRORS))} />}
      <div data-testid={`${id}-actions`} className="flex flex-wrap justify-end gap-2">
        <Button
          testId={`${id}-discard`}
          variant="ghost"
          size="sm"
          disabled={busy}
          loading={discard.isPending}
          aria-label={t('aiGen.discardOf', { n: fmt.number(n) })}
          onClick={() => {
            accept.reset()
            discard.reset()
            discard.mutate()
          }}
        >
          <Icon testId={`${id}-discard-icon`} name="trash" className="size-4" />
          {t('aiGen.discard')}
        </Button>
        <Link
          data-testid={`${id}-edit`}
          to="/workspace/$orgId/courses/$courseId/ai-drafts/$draftId"
          params={{ orgId, courseId, draftId: draft.id }}
          aria-label={t('aiGen.editOf', { n: fmt.number(n) })}
          className={buttonClasses('secondary', 'sm')}
        >
          <Icon testId={`${id}-edit-icon`} name="pencil" className="size-4" />
          {t('aiGen.edit')}
        </Link>
        <Button
          testId={`${id}-accept`}
          size="sm"
          disabled={busy}
          loading={accept.isPending}
          aria-label={t('aiGen.acceptOf', { n: fmt.number(n) })}
          onClick={() => {
            accept.reset()
            discard.reset()
            accept.mutate()
          }}
        >
          <Icon testId={`${id}-accept-icon`} name="check" className="size-4" />
          {t('aiGen.accept')}
        </Button>
      </div>
    </li>
  )
}

/** The draft's answer, as the bank's form would hold it. */
function DraftAnswer({ id, draft }: { id: string; draft: AiDraft }) {
  const { t } = useI18n()
  const fmt = useFormat()
  if (draft.kind === 'single' || draft.kind === 'multiple') {
    return (
      <ul data-testid={`${id}-choices`} className="flex flex-col gap-1 text-sm">
        {draft.choices.map((c, i) => (
          <li key={c.id} data-testid={`${id}-choice-${i}`} data-correct={c.correct ? 'true' : 'false'} className="flex items-start gap-2">
            <span data-testid={`${id}-choice-${i}-mark`} className={c.correct ? 'text-success-fg' : 'text-fg-muted'} aria-hidden="true">
              {c.correct ? <Icon testId={`${id}-choice-${i}-icon`} name="check" className="mt-0.5 size-4" /> : <span data-testid={`${id}-choice-${i}-blank`} className="inline-block size-4" />}
            </span>
            <span data-testid={`${id}-choice-${i}-text`} dir="auto" className={c.correct ? 'font-medium' : ''}>
              {c.text}
              {c.correct && <span data-testid={`${id}-choice-${i}-right`} className="sr-only"> ({t('aiGen.rightAnswer')})</span>}
            </span>
          </li>
        ))}
      </ul>
    )
  }
  if (draft.kind === 'cloze') {
    return (
      <ul data-testid={`${id}-blanks`} className="flex flex-col gap-1 text-sm">
        {draft.blanks.map((b, i) => (
          <li key={i} data-testid={`${id}-blank-${i}`} dir="auto">
            {t('aiGen.blank', {
              n: fmt.number(i + 1),
              answers: b.kind === 'list' ? (b.options ?? []).filter((o) => o.correct).map((o) => o.text).join(' · ') : (b.accepted ?? []).join(' · '),
            })}
          </li>
        ))}
      </ul>
    )
  }
  if (draft.kind === 'essay' || draft.kind === 'code') {
    return (
      <div data-testid={`${id}-manual`} className="flex flex-col gap-1 text-sm">
        {draft.kind === 'code' && draft.language && (
          <p data-testid={`${id}-language`}>{t('aiGen.codeLanguage', { language: draft.language })}</p>
        )}
        {draft.kind === 'essay' && draft.max_words > 0 && <p data-testid={`${id}-max-words`}>{t('aiGen.wordLimit', { n: fmt.number(draft.max_words) })}</p>}
        {draft.guidance && (
          <p data-testid={`${id}-guidance`} dir="auto">
            {t('aiGen.notes', { notes: draft.guidance })}
          </p>
        )}
      </div>
    )
  }
  const text =
    draft.kind === 'true_false'
      ? t('aiGen.answer', { answer: t(draft.value ? 'questions.true' : 'questions.false') })
      : draft.kind === 'numeric'
        ? t(draft.tolerance ? 'aiGen.answerTolerance' : 'aiGen.answer', {
            answer: draft.number === null ? '—' : fmt.number(draft.number),
            tolerance: fmt.number(draft.tolerance),
          })
        : t('aiGen.acceptedAnswers', { answers: draft.accepted.join(' · ') })
  return (
    <p data-testid={`${id}-answer`} dir="auto" className="text-sm">
      {text}
    </p>
  )
}
