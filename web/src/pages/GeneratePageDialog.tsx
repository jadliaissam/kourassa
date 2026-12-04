// "Générer avec l'IA" on an empty course page (AI-T02; docs/specs/ai.md "Page
// content generation (AI-T02s)", courses.md "UX6-T08 artboards"). The form: an
// optional prompt (empty on every opening, never stored) and the provider among
// the professor's own keys, no class. The run is asynchronous (no token
// streaming): "Rédaction en cours…" with an indeterminate bar and "Arrêter";
// `ai.request_done` refetches the request, and its `markdown` is handed to
// `onDone`. Closing while it runs is a Stop, so nothing is pasted by surprise.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { aiRequestQuery, PROVIDER_NAME, PROVIDERS, type Provider } from '../app/ai-api'
import { useI18n } from '../i18n/i18n-context'
import { BottomSheet } from '../ui/BottomSheet'
import { Button } from '../ui/Button'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { Textarea } from '../ui/Textarea'
import { useIsPhone } from '../ui/useIsPhone'
import { api } from '../api/client'
import { GENERATE_ERRORS, GENERATION_FAILURES } from '../workspace/ai-drafts-api'
import type { MessageKey } from '../i18n/messages'

export const PAGE_PROMPT_MAX = 4000

const START_ERRORS: Partial<Record<string, MessageKey>> = {
  ...GENERATE_ERRORS,
  invalid_provider: 'aiGen.error.provider',
 
  not_found: 'pageAi.error.pageGone',
}
const FAILURES: Partial<Record<string, MessageKey>> = {
  ...GENERATION_FAILURES,
  ai_target_gone: 'pageAi.failure.gone',
}
// The codes the start route and the pipeline answer with that read as a whole sentence.
const WHOLE: Partial<Record<string, MessageKey>> = {
  ai_busy: 'ai.test.busy',
  ai_rate_limited: 'ai.usage.rateLimited',
  ai_cap_reached: 'ai.usage.capReached',
  ai_unavailable: 'ai.keys.unavailable',
}

export function GeneratePageDialog({
  courseId,
  itemId,
  pageTitle,
  ownProviders,
  onDone,
  onClose,
}: {
  courseId: string
  itemId: string
  pageTitle: string
  ownProviders: Provider[]
  /** The generated Markdown; the caller pastes it and the dialog is closed after. */
  onDone: (markdown: string) => void
  onClose: () => void
}) {
  const { t } = useI18n()
  const phone = useIsPhone()
  const qc = useQueryClient()
  const [prompt, setPrompt] = useState('')
  const [provider, setProvider] = useState<Provider>(ownProviders[0] ?? 'openai')
  const [runId, setRunId] = useState<string | null>(null)
  // The run whose Stop was accepted: it reads as canceled at once, before the event.
  const [stopped, setStopped] = useState<string | null>(null)
  const handled = useRef<string | null>(null)
  const noKey = ownProviders.length === 0

  const start = useMutation({
    mutationFn: () =>
      api.post<{ id: string }>(`/app/courses/${encodeURIComponent(courseId)}/items/${encodeURIComponent(itemId)}/ai/generate`, { provider, ...(prompt.trim() ? { prompt: prompt.trim() } : {}) }),
    onSuccess: (r) => {
      handled.current = null
      setRunId(r.id)
      void qc.invalidateQueries({ queryKey: ['ai', 'usage'] })
    },
  })
  const request = useQuery({
    ...aiRequestQuery(runId ?? ''),
    enabled: runId !== null,
  })
  const cancel = useMutation({
    mutationFn: (id: string) => api.post(`/app/courses/${encodeURIComponent(courseId)}/ai/generations/${encodeURIComponent(id)}/cancel`),
  })
  // What the run came to, read from the request (derived, no state to keep in step).
  const r = request.data?.id === runId ? request.data : undefined
  const canceled = runId !== null && (stopped === runId || r?.status === 'canceled')
  const expired = r?.status === 'done' && typeof r.markdown !== 'string'
  const failed = r?.status === 'failed' || expired
  const running = runId !== null && !canceled && !failed
  const notice = canceled ? t('pageAi.canceled') : null
  let failure: string | null = null
  if (failed) {
    const code = r?.error_code ?? ''
    const whole = WHOLE[code]
    const part = expired ? 'pageAi.failure.expired' : FAILURES[code]
    failure = whole ? t(whole) : part ? t('pageAi.failed', { reason: t(part) }) : t('pageAi.failedGeneric')
  }

  // Done with its text: handed over once (the caller pastes and closes).
  const markdown = r?.status === 'done' ? r.markdown : undefined
  useEffect(() => {
    if (runId === null || typeof markdown !== 'string' || handled.current === runId) return
    handled.current = runId
    onDone(markdown)
  }, [markdown, runId, onDone])

  const stop = async () => {
    if (runId === null || cancel.isPending) return
    try {
      await cancel.mutateAsync(runId)
      handled.current = runId
      setStopped(runId)
    } catch {
      // 409 not_cancelable: it just finished, the event pastes it. Another failure: keep waiting.
    }
  }
  // Closing while it runs is a Stop (nothing may be pasted behind the professor's back).
  const close = () => {
    if (runId !== null) cancel.mutate(runId)
    handled.current = runId
    onClose()
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (noKey || start.isPending) return
    start.mutate()
  }
  const startError = start.isError ? t(errorMessageKey(start.error, START_ERRORS)) : null

  const footer = running ? (
    <Button testId="page-ai-stop" variant="secondary" size={phone ? 'lg' : 'md'} loading={cancel.isPending} onClick={() => void stop()} className={phone ? 'flex-1' : undefined}>
      {t('pageAi.stop')}
    </Button>
  ) : (
    <>
      <Button testId="page-ai-cancel" variant="ghost" size={phone ? 'lg' : 'md'} disabled={start.isPending} onClick={close} className={phone ? 'flex-1' : undefined}>
        {t('common.cancel')}
      </Button>
      <Button
        testId="page-ai-submit"
        type="submit"
        form="page-ai-form"
        icon="sparkles"
        size={phone ? 'lg' : 'md'}
        loading={start.isPending}
        disabled={noKey}
        className={phone ? 'flex-[2]' : undefined}
      >
        {t('pageAi.submit')}
      </Button>
    </>
  )

  const body = running ? (
    <div data-testid="page-ai-running" className="flex flex-col gap-3">
      <p data-testid="page-ai-running-label" role="status" className="text-body-sm font-semibold">
        {t('pageAi.running')}
      </p>
      <div data-testid="page-ai-progress" role="progressbar" aria-label={t('pageAi.running')} className="h-1.5 overflow-hidden rounded-pill bg-accent-subtle">
        <div data-testid="page-ai-progress-fill" className="h-full w-2/5 rounded-pill bg-brand motion-safe:animate-pulse" />
      </div>
      <p data-testid="page-ai-running-hint" className="text-caption text-fg-muted">
        {t('pageAi.runningHint')}
      </p>
    </div>
  ) : (
    <form id="page-ai-form" data-testid="page-ai-form" noValidate onSubmit={submit} className="flex flex-col gap-4">
      {notice && (
        <p data-testid="page-ai-notice" role="status" className="rounded-lg bg-warning-subtle px-3 py-2 text-body-sm text-warning-fg">
          {notice}
        </p>
      )}
      {noKey && (
        <div data-testid="page-ai-nokey" className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg bg-warning-subtle px-3 py-2 text-body-sm text-warning-fg">
          <span data-testid="page-ai-nokey-text">{t('pageAi.noKey')}</span>
          <Link data-testid="page-ai-nokey-link" to="/account" className="font-semibold underline">
            {t('pageAi.noKeyLink')}
          </Link>
        </div>
      )}
      <Textarea
        testId="page-ai-prompt"
        label={t('pageAi.prompt')}
        hint={t('pageAi.promptHint')}
        counter
        maxLength={PAGE_PROMPT_MAX}
        dir="auto"
        rows={5}
        value={prompt}
        onChange={(e) => setPrompt(e.target.value)}
      />
      <Select
        testId="page-ai-provider"
        label={t('aiGen.provider')}
        value={provider}
        disabled={noKey}
        onChange={(e) => setProvider(e.target.value as Provider)}
        options={PROVIDERS.map((p) => ({
          value: p,
          label: ownProviders.includes(p) ? t('aiGen.ownKey', { provider: t(PROVIDER_NAME[p]) }) : t(PROVIDER_NAME[p]),
          disabled: !ownProviders.includes(p),
        }))}
        hint={t('pageAi.ownKeyHint')}
      />
      {failure && <FormError testId="page-ai-failure" message={failure} />}
      {startError && <FormError testId="page-ai-error" message={startError} />}
    </form>
  )

  if (phone) {
    return (
      <BottomSheet
        testId="page-ai"
        open
        onClose={close}
        busy={start.isPending}
        title={t('pageAi.title')}
        closeLabel={t('common.close')}
        description={t('pageAi.desc', { page: pageTitle })}
        footer={
          <div data-testid="page-ai-footer-actions" className="flex w-full gap-2">
            {footer}
          </div>
        }
      >
        {body}
      </BottomSheet>
    )
  }
  return (
    <Modal
      testId="page-ai"
      open
      size="lg"
      onClose={close}
      busy={start.isPending}
      title={t('pageAi.title')}
      closeLabel={t('common.close')}
      description={t('pageAi.desc', { page: pageTitle })}
      footer={footer}
    >
      {body}
    </Modal>
  )
}

export default GeneratePageDialog
