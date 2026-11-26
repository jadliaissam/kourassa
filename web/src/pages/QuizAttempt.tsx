// The quiz screen (M3-T07): one question per screen with large targets, a
// sticky timer that follows the server's clock, Previous / Next, a question
// map (free navigation only), a renderer for each of the six kinds, and a
// submit confirmation. Each answer is saved as it changes (M3-T08,
// quiz/autosave.ts) and the submit waits for every save. Spec:
// docs/specs/attempts.md (Student screens).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { isUnsaved, useAutosave } from '../quiz/autosave'
import { useSocketState } from '../realtime/socket-context'
import { useToast } from '../ui/toast-context'
import { errorMessageKey } from '../api/messages'
import { StudentShell } from '../app/StudentShell'
import {
  answered,
  attemptQuery,
  ESSAY_WORDS_MAX,
  LONG_ANSWER_MAX,
  myQuizzesQuery,
  submitAttempt,
  wordCount,
  type Answer,
  type Attempt,
  type AttemptQuestion,
} from '../auth/student-quizzes-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { PageHeader } from '../layouts/PageHeader'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { fenced } from '../markdown/fence'

// Lazy chunks: the Markdown renderer and the word bag (which renders Markdown).
const Markdown = lazy(() => import('../markdown/Markdown'))
const WordBagAnswer = lazy(() => import('../quiz/WordBagAnswer'))
const MatchingAnswer = lazy(() => import('../quiz/MatchingAnswer'))
const OrderingAnswer = lazy(() => import('../quiz/OrderingAnswer'))
const ClozeAnswer = lazy(() => import('../quiz/ClozeAnswer'))

export function QuizAttemptPage() {
  const { t } = useI18n()
  const { attemptId } = useParams({ from: '/home/attempts/$attemptId' })
  const attempt = useQuery(attemptQuery(attemptId))
  return (
    <StudentShell testId="attempt-shell" activeId="classes">
      {attempt.isPending ? (
        <SkeletonText testId="attempt-loading" lines={6} />
      ) : attempt.isError ? (
        isApiError(attempt.error) && attempt.error.status === 404 ? (
          <PageHeader testId="attempt-missing" title={t('take.missing')} description={t('take.missingHint')} />
        ) : (
          <FormError testId="attempt-error" message={t(errorMessageKey(attempt.error))} />
        )
      ) : attempt.data.questions.length === 0 ? (
        <PageHeader testId="attempt-missing" title={t('take.missing')} description={t('take.missingHint')} />
      ) : (
        // In the account's zone (M7-T09): a student account belongs to one org, the class's.
        <AttemptScreen key={attempt.data.id} attempt={attempt.data} receivedAt={attempt.dataUpdatedAt} />
      )}
    </StudentShell>
  )
}

/**
 * The server's clock: its time when it answered, plus the time since this
 * device received the answer (`receivedAt`, the device's clock). The phone's
 * own clock may be off; only its passing time counts.
 */
function useServerNow(serverTime: string, receivedAt: number): number {
  const offset = Date.parse(serverTime) - receivedAt
  // From the first render: cached data shown again must not show its old time.
  const [now, setNow] = useState(() => Date.now() + offset)
  useEffect(() => {
    const tick = () => setNow(Date.now() + offset)
    const first = window.setTimeout(tick, 0)
    const id = window.setInterval(tick, 1000)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(id)
    }
  }, [offset])
  return now
}

/** `12:05` or `1:02:05`, in Latin digits (a timer reads the same in both languages). */
function clock(ms: number): string {
  const s = Math.max(0, Math.ceil(ms / 1000))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const sec = s % 60
  const mm = String(m).padStart(h > 0 ? 2 : 1, '0')
  return `${h > 0 ? `${h}:` : ''}${mm}:${String(sec).padStart(2, '0')}`
}

const positionKey = (attemptId: string) => `kourassa.attempt.${attemptId}.at`

function loadPosition(attemptId: string, count: number): number {
  try {
    const n = Number(sessionStorage.getItem(positionKey(attemptId)))
    return Number.isInteger(n) && n >= 0 && n < count ? n : 0
  } catch {
    return 0
  }
}

function AttemptScreen({ attempt, receivedAt }: { attempt: Attempt; receivedAt: number }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const questions = attempt.questions
  const count = questions.length
  const save = useAutosave(attempt)
  const { status } = useSocketState()
  const answerOf = (id: string) => save.entries[id]?.answer ?? undefined
  const free = attempt.navigation === 'free'
  // Sequential: never before the last answered question (another device may have gone further).
  const [at, setAt] = useState(() => {
    const lastAnswered = free ? -1 : questions.findLastIndex((q) => save.entries[q.question_id] !== undefined)
    return Math.max(loadPosition(attempt.id, count), lastAnswered)
  })
  const [confirm, setConfirm] = useState(false)
  const now = useServerNow(attempt.server_time, receivedAt)
  const left = Date.parse(attempt.deadline_at) - now
  const over = attempt.state !== 'in_progress' || left <= 0 || save.closed
  // Never empty: the server starts no attempt without questions (QuizAttemptPage checks).
  const question = questions[at]!
  const done = questions.filter((q) => answered(answerOf(q.question_id), q)).length
  useEffect(() => {
    try {
      sessionStorage.setItem(positionKey(attempt.id), String(at))
    } catch {
      // No storage: the position stays in memory.
    }
  }, [attempt.id, at])

  // A new question: the reader starts at its top (the timer bar stays in view).
  const top = useRef<HTMLDivElement>(null)
  const first = useRef(true)
  useEffect(() => {
    if (first.current) {
      first.current = false
      return
    }
    top.current?.scrollIntoView?.({ block: 'start' })
    top.current?.focus({ preventScroll: true })
  }, [at])

  const set = (value: Answer | null) => save.set(question.question_id, value)
  const last = at === count - 1

  const qc = useQueryClient()
  const navigate = useNavigate()
  const toast = useToast()
  const submit = useMutation({
    mutationFn: async () => {
      // Over (the deadline, or closed on the server): no save is taken any
      // more, and the server submits what it has.
      if (over) return submitAttempt(attempt.id, {})
      // Every save first; the server checks the revisions too and says if one is missing.
      for (let tries = 0; ; tries++) {
        await save.flush(15_000).catch(() => {
          throw new Error('unsaved')
        })
        try {
          return await submitAttempt(attempt.id, save.revs())
        } catch (err) {
          if (!isUnsaved(err) || tries >= 2) throw err
        }
      }
    },
    onSuccess: async () => {
      save.forget()
      await qc.invalidateQueries({ queryKey: myQuizzesQuery(attempt.class_id).queryKey })
      toast.push({ kind: 'success', message: t('take.done') })
      void navigate({ to: '/home/classes/$classId', params: { classId: attempt.class_id }, search: { tab: 'quizzes' } })
    },
  })
  const saveState = save.unsaved === 0 ? 'saved' : status === 'offline' ? 'offline' : 'saving'

  return (
    <div data-testid="attempt" className="mx-auto flex w-full max-w-3xl flex-col gap-4">
      <div
        data-testid="attempt-bar"
        className="sticky top-[calc(var(--banner-h,0px)+3.5rem)] z-10 -mx-4 flex items-center gap-3 border-b border-border bg-canvas/90 px-4 py-2 backdrop-blur sm:mx-0 sm:rounded-b-xl"
      >
        <div data-testid="attempt-bar-info" className="flex min-w-0 flex-1 flex-col">
          <span data-testid="attempt-title" dir="auto" className="truncate text-sm font-semibold">
            {attempt.title}
          </span>
          <span data-testid="attempt-progress" className="text-xs text-fg-muted">
            {t('take.progress', { n: at + 1, count, done })}
          </span>
          <span
            data-testid="attempt-save-state"
            data-state={saveState}
            role="status"
            className={cn('flex items-center gap-1 text-xs', saveState === 'saved' ? 'text-success-fg' : 'text-warning-fg')}
          >
            {saveState === 'saved' && <Icon testId="attempt-save-state-icon" name="check" className="size-3.5" />}
            {t(`take.save.${saveState}`)}
          </span>
        </div>
        <div
          data-testid="attempt-timer"
          role="timer"
          aria-label={t('take.timeLeft')}
          className={cn(
            'flex shrink-0 items-center gap-1.5 rounded-lg px-3 py-1.5 font-mono text-base font-semibold tabular-nums',
            over ? 'bg-danger-subtle text-danger-fg' : left <= 60_000 ? 'bg-warning-subtle text-warning-fg' : 'bg-surface-muted',
          )}
        >
          <Icon testId="attempt-timer-icon" name="clock" className="size-4" />
          <span data-testid="attempt-timer-value" dir="ltr" className="inline-block min-w-[7ch] text-center">
            {clock(left)}
          </span>
        </div>
      </div>

      {save.refused && !over && (
        <FormError testId="attempt-save-refused" message={t(save.refused === 'sequential_locked' ? 'take.error.sequentialLocked' : 'take.error.invalidAnswer')} />
      )}
      {over && (
        <p data-testid="attempt-over" role="status" className="rounded-lg bg-danger-subtle px-3 py-2 text-sm text-danger-fg">
          {attempt.state === 'in_progress' ? t('take.timeUp') : t('take.submitted', { date: fmt.dateTime(attempt.submitted_at ?? attempt.deadline_at) })}
        </p>
      )}

      {free && (
        <nav data-testid="attempt-map" aria-label={t('take.map')} className="flex flex-wrap gap-2">
          {questions.map((q, i) => {
            const isDone = answered(answerOf(q.question_id), q)
            return (
              <button
                key={q.question_id}
                type="button"
                data-testid={`attempt-map-${i + 1}`}
                aria-current={i === at ? 'step' : undefined}
                aria-label={t(isDone ? 'take.mapDone' : 'take.mapTodo', { n: i + 1 })}
                onClick={() => setAt(i)}
                className={cn(
                  'grid size-11 place-items-center rounded-lg border text-sm font-medium tabular-nums transition-colors duration-150 motion-reduce:transition-none',
                  i === at ? 'border-brand ring-2 ring-ring' : 'border-border-strong',
                  isDone ? 'bg-brand-subtle text-accent' : 'bg-surface',
                )}
              >
                {fmt.number(i + 1)}
              </button>
            )
          })}
        </nav>
      )}

      <section
        ref={top}
        tabIndex={-1}
        data-testid="attempt-question"
        data-kind={question.kind}
        aria-labelledby="attempt-question-title"
        className="flex scroll-mt-32 flex-col gap-4 rounded-2xl border border-border bg-surface p-4 shadow-sm outline-none sm:p-6"
      >
        <div data-testid="attempt-question-head" className="flex items-baseline justify-between gap-3">
          <h2 id="attempt-question-title" data-testid="attempt-question-title" className="text-sm font-semibold text-fg-muted">
            {t('take.question', { n: at + 1, count })}
          </h2>
          <span data-testid="attempt-question-points" className="text-sm text-fg-muted">
            {t('take.points', { points: fmt.number(question.points) })}
          </span>
        </div>
        <QuestionAnswer key={question.question_id} question={question} value={answerOf(question.question_id)} onChange={set} disabled={over} />
      </section>

      <div data-testid="attempt-nav" className="flex items-center gap-3">
        {free && (
          <Button testId="attempt-previous" variant="secondary" className="min-h-12 flex-1 sm:flex-none" disabled={at === 0} onClick={() => setAt(at - 1)}>
            {t('take.previous')}
          </Button>
        )}
        <span data-testid="attempt-nav-gap" className="hidden flex-1 sm:block" />
        {last ? (
          <Button testId="attempt-finish" className="min-h-12 flex-1 sm:flex-none" disabled={over} onClick={() => setConfirm(true)}>
            {t('take.finish')}
          </Button>
        ) : (
          <Button testId="attempt-next" className="min-h-12 flex-1 sm:flex-none" onClick={() => setAt(at + 1)}>
            {t('take.next')}
          </Button>
        )}
      </div>
      {free && !last && !over && (
        <div data-testid="attempt-finish-early-row" className="flex justify-center">
          <Button testId="attempt-finish-early" variant="ghost" onClick={() => setConfirm(true)}>
            {t('take.finish')}
          </Button>
        </div>
      )}

      <Link
        data-testid="attempt-back"
        to="/home/classes/$classId"
        params={{ classId: attempt.class_id }}
        search={{ tab: 'quizzes' }}
        className="inline-flex items-center gap-1 self-start text-sm text-fg-muted hover:text-fg"
      >
        <Icon testId="attempt-back-icon" name="arrowBack" className="size-4 rtl:-scale-x-100" />
        {t('take.back')}
      </Link>

      <Modal
        testId="attempt-confirm"
        open={confirm}
        onClose={() => setConfirm(false)}
        title={t('take.confirmTitle')}
        closeLabel={t('common.close')}
        footer={
          <>
            <Button testId="attempt-confirm-cancel" variant="ghost" onClick={() => setConfirm(false)}>
              {t('take.keepGoing')}
            </Button>
            <Button testId="attempt-confirm-submit" loading={submit.isPending} onClick={() => submit.mutate()}>
              {t('take.submit')}
            </Button>
          </>
        }
      >
        <p data-testid="attempt-confirm-message" className="text-sm">
          {done === count ? t('take.confirmAll', { count }) : t('take.confirmMissing', { missing: count - done, count })}
        </p>
        <p data-testid="attempt-confirm-final" className="text-sm text-fg-muted">
          {t('take.confirmFinal')}
        </p>
        {save.unsaved > 0 && (
          <p data-testid="attempt-confirm-unsaved" className="text-sm text-warning-fg">
            {t('take.confirmUnsaved')}
          </p>
        )}
        {submit.isError && (
          <FormError
            testId="attempt-confirm-error"
            message={t(submit.error instanceof Error && submit.error.message === 'unsaved' ? 'take.error.unsaved' : errorMessageKey(submit.error, SUBMIT_ERRORS))}
          />
        )}
      </Modal>
    </div>
  )
}

const SUBMIT_ERRORS = { unsaved_answers: 'take.error.unsaved', not_found: 'take.error.notFound' } as const

const CHOICE =
  'flex min-h-12 cursor-pointer items-center gap-3 rounded-xl border px-4 py-3 text-base transition-colors duration-150 has-[:checked]:border-brand has-[:checked]:bg-brand-subtle has-[:disabled]:cursor-default has-[:disabled]:opacity-70 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring motion-reduce:transition-none'

/** The prompt and the answer input of one question, by kind. */
function QuestionAnswer({
  question,
  value,
  onChange,
  disabled,
}: {
  question: AttemptQuestion
  value: Answer | undefined
  onChange: (v: Answer | null) => void
  disabled: boolean
}) {
  const { t } = useI18n()
  const id = 'attempt-answer'
  if (question.kind === 'word_bag') {
    const words = question.words ?? []
    return (
      <Suspense fallback={<SkeletonText testId={`${id}-loading`} lines={3} />}>
        <WordBagAnswer
          testId={`${id}-wordbag`}
          prompt={question.prompt_md}
          words={words}
          value={Array.isArray(value) ? value : []}
          onChange={onChange}
          disabled={disabled}
        />
      </Suspense>
    )
  }
  if (question.kind === 'cloze') {
    return (
      <Suspense fallback={<SkeletonText testId={`${id}-loading`} lines={3} />}>
        <ClozeAnswer testId="answer-cloze" prompt={question.prompt_md} blanks={question.cloze ?? []} value={Array.isArray(value) ? value : []} onChange={onChange} disabled={disabled} />
      </Suspense>
    )
  }
  if (question.kind === 'matching' || question.kind === 'ordering') {
    const matching = question.kind === 'matching'
    return (
      <>
        <Suspense fallback={<SkeletonText testId={`${id}-prompt-loading`} lines={2} />}>
          <Markdown testId={`${id}-prompt`} source={question.prompt_md} className="text-base" />
        </Suspense>
        <Suspense fallback={<SkeletonText testId={`${id}-loading`} lines={3} />}>
          {matching ? (
            <MatchingAnswer
              testId="answer-match"
              premises={question.premises ?? []}
              responses={question.responses ?? []}
              value={value && typeof value === 'object' && !Array.isArray(value) ? value : {}}
              onChange={onChange}
              disabled={disabled}
            />
          ) : (
            <OrderingAnswer testId="answer-order" items={question.items ?? []} value={Array.isArray(value) ? value : undefined} onChange={onChange} disabled={disabled} />
          )}
        </Suspense>
      </>
    )
  }
  const prompt = (
    <Suspense fallback={<SkeletonText testId={`${id}-prompt-loading`} lines={2} />}>
      <Markdown testId={`${id}-prompt`} source={question.prompt_md} className="text-base" />
    </Suspense>
  )
  const single = (choices: { id: string; text: string }[]) => (
    <div data-testid={`${id}-choices`} role="radiogroup" aria-labelledby="attempt-question-title" className="flex flex-col gap-2">
      {choices.map((c) => (
        <label key={c.id} data-testid={`${id}-choice-${c.id}`} className={cn(CHOICE, 'border-border-strong bg-surface')}>
          <input
            data-testid={`${id}-choice-${c.id}-input`}
            type="radio"
            name={question.question_id}
            className="size-5 shrink-0 accent-[var(--color-brand)]"
            checked={value === c.id}
            disabled={disabled}
            onChange={() => onChange(c.id)}
          />
          <span data-testid={`${id}-choice-${c.id}-text`} dir="auto" className="min-w-0 break-words">
            {c.text}
          </span>
        </label>
      ))}
    </div>
  )
  switch (question.kind) {
    case 'single':
      return (
        <>
          {prompt}
          {single(question.choices ?? [])}
        </>
      )
    case 'true_false':
      return (
        <>
          {prompt}
          {single([
            { id: 'true', text: t('take.true') },
            { id: 'false', text: t('take.false') },
          ])}
        </>
      )
    case 'multiple': {
      const picked = Array.isArray(value) ? value : []
      return (
        <>
          {prompt}
          <p data-testid={`${id}-multiple-hint`} className="text-sm text-fg-muted">
            {t('take.multipleHint')}
          </p>
          <div data-testid={`${id}-choices`} role="group" aria-labelledby="attempt-question-title" className="flex flex-col gap-2">
            {(question.choices ?? []).map((c) => (
              <label key={c.id} data-testid={`${id}-choice-${c.id}`} className={cn(CHOICE, 'border-border-strong bg-surface')}>
                <input
                  data-testid={`${id}-choice-${c.id}-input`}
                  type="checkbox"
                  className="size-5 shrink-0 accent-[var(--color-brand)]"
                  checked={picked.includes(c.id)}
                  disabled={disabled}
                  onChange={(e) => onChange(e.target.checked ? [...picked, c.id] : picked.filter((p) => p !== c.id))}
                />
                <span data-testid={`${id}-choice-${c.id}-text`} dir="auto" className="min-w-0 break-words">
                  {c.text}
                </span>
              </label>
            ))}
          </div>
        </>
      )
    }
    case 'numeric':
      return (
        <>
          {prompt}
          <Input
            testId={`${id}-number`}
            label={t('take.yourAnswer')}
            hint={t('take.numericHint')}
            inputMode="decimal"
            dir="ltr"
            autoComplete="off"
            maxLength={40}
            className="min-h-12 text-lg max-sm:text-lg"
            value={typeof value === 'string' ? value : ''}
            disabled={disabled}
            onChange={(e) => onChange(e.target.value)}
          />
        </>
      )
    case 'essay':
      return (
        <>
          {prompt}
          <EssayAnswer key={question.question_id} testId={`${id}-essay`} maxWords={question.max_words ?? 0} value={typeof value === 'string' ? value : ''} onChange={onChange} disabled={disabled} />
        </>
      )
    case 'code':
      return (
        <>
          {prompt}
          <CodeAnswer testId={`${id}-code`} language={question.language ?? 'plaintext'} value={typeof value === 'string' ? value : ''} onChange={onChange} disabled={disabled} />
        </>
      )
    case 'short_text':
      return (
        <>
          {prompt}
          <Input
            testId={`${id}-text`}
            label={t('take.yourAnswer')}
            dir="auto"
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            maxLength={200}
            className="min-h-12 text-lg max-sm:text-lg"
            value={typeof value === 'string' ? value : ''}
            disabled={disabled}
            onChange={(e) => onChange(e.target.value)}
          />
        </>
      )
  }
}

/**
 * An essay (M5-T01b): typed in a text area, with its words counted. Over the
 * word limit the text stays here, marked, and is not saved (the server
 * would refuse it) until it is back under the limit.
 */
function EssayAnswer({ testId, maxWords: set, value, onChange, disabled }: { testId: string; maxWords: number; value: string; onChange: (v: Answer) => void; disabled: boolean }) {
  // 1,500 words when the question sets no lower limit (the server's rule).
  const maxWords = set > 0 ? set : ESSAY_WORDS_MAX
  const { t } = useI18n()
  const fmt = useFormat()
  const [draft, setDraft] = useState(value)
  // The last text handed to the autosave: a value that differs from it came
  // from elsewhere (a refusal put the server's answer back, another device)
  // and replaces the draft, so the screen never shows text that is not kept.
  const sent = useRef(value)
  useEffect(() => {
    if (value !== sent.current) {
      sent.current = value
      setDraft(value)
    }
  }, [value])
  const words = wordCount(draft)
  const over = words > maxWords
  return (
    <div data-testid={testId} className="flex flex-col gap-2">
      <Textarea
        testId={`${testId}-text`}
        label={t('take.yourAnswer')}
        dir="auto"
        rows={10}
        maxLength={LONG_ANSWER_MAX}
        value={draft}
        disabled={disabled}
        error={over ? t('take.overWords') : undefined}
        onChange={(e) => {
          const text = e.target.value
          setDraft(text)
          if (wordCount(text) <= maxWords) {
            sent.current = text
            onChange(text)
          }
        }}
      />
      <p data-testid={`${testId}-count`} aria-live="polite" className={cn('text-sm tabular-nums', over ? 'text-danger-fg' : 'text-fg-muted')}>
        {t('take.wordsOf', { count: words, max: fmt.number(maxWords) })}
      </p>
    </div>
  )
}

/**
 * Code (M5-T01b): typed in a monospace text area, left to right, without
 * spelling or capitals; a highlighted preview below it. Never run.
 */
function CodeAnswer({ testId, language, value, onChange, disabled }: { testId: string; language: string; value: string; onChange: (v: Answer) => void; disabled: boolean }) {
  const { t } = useI18n()
  // The preview is rendered only while open: highlighting 10,000 characters on every key would lag a phone.
  const [preview, setPreview] = useState(false)
  return (
    <div data-testid={testId} className="flex flex-col gap-2">
      <Textarea
        testId={`${testId}-text`}
        label={t('take.yourCode')}
        hint={t('take.codeHint')}
        dir="ltr"
        rows={12}
        spellCheck={false}
        autoCapitalize="off"
        autoCorrect="off"
        maxLength={LONG_ANSWER_MAX}
        className="font-mono text-sm"
        value={value}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
      />
      {value.trim() !== '' && (
        <details data-testid={`${testId}-preview`} className="rounded-lg border border-border" onToggle={(e) => setPreview(e.currentTarget.open)}>
          <summary data-testid={`${testId}-preview-toggle`} className="cursor-pointer px-3 py-2 text-sm font-medium">
            {t('take.codePreview')}
          </summary>
          {preview && (
            <div data-testid={`${testId}-preview-body`} dir="ltr" className="border-t border-border px-3 py-2">
              <Suspense fallback={<SkeletonText testId={`${testId}-preview-loading`} lines={3} />}>
                <Markdown testId={`${testId}-preview-code`} source={fenced(value, language)} />
              </Suspense>
            </div>
          )}
        </details>
      )}
    </div>
  )
}
