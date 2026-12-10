// The survey form a respondent fills (SV-T04), page by page: the signed-in
// student's and the public link's. It owns the answers, the page, the checks
// (mirroring the server, docs/specs/surveys.md §4) and the refusals the
// server sends back; the caller sends the answers (a draft, a submit, an
// edit, or the public submit with its guards).
import { useRef, useState, type ReactNode } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { InfoBanner } from '../ui/InfoBanner'
import type { SurveyForm } from '../workspace/surveys-api'
import { QuestionField } from './SurveyFields'
import { ANSWER_ERRORS, check, issueParams, nowIn, payload, refused, visibleQuestions, type Answers, type Issue } from './survey-answers'
import { shown, toDraft, allQuestions, type DForm, type DQuestion } from './survey-form'

interface Props {
  testId: string
  form: SurveyForm
  title: string
  description?: string
  /** The anonymity notice, told before the first question. */
  notice?: string
  /** The values the form starts with (a draft, a response, the defaults). */
  initial: Answers
  /** The survey's zone, for a date that may not be past or future (unknown on the public form: the server decides). */
  timeZone?: string
  /** Sends the answers; a refusal is thrown. */
  onSubmit: (answers: Answers) => Promise<void>
  submitLabel: string
  /** A draft is kept (the student's form only). */
  onDraft?: (answers: Answers) => Promise<void>
  onCancel?: () => void
  /** The messages of the codes the caller's requests answer. */
  errorKeys: Partial<Record<string, MessageKey>>
  /** Nothing is saved: an archived class, or an impersonation. */
  readOnly?: boolean
  /** Below the questions (the public form's honeypot). */
  children?: ReactNode
  /** Starts a new fill (the public form's clock). */
  disabled?: boolean
}

export function SurveyRunner({ testId, form, title, description, notice, initial, timeZone, onSubmit, submitLabel, onDraft, onCancel, errorKeys, readOnly, children, disabled }: Props) {
  const { t } = useI18n()
  const d: DForm = useState(() => toDraft(form))[0]
  const [answers, setAnswers] = useState<Answers>(initial)
  const [page, setPage] = useState(0)
  const [issues, setIssues] = useState<Issue[]>([])
  const [busy, setBusy] = useState<'submit' | 'draft' | null>(null)
  const [error, setError] = useState<MessageKey | null>(null)
  const [saved, setSaved] = useState(false)
  const summary = useRef<HTMLDivElement>(null)
  const top = useRef<HTMLDivElement>(null)

  const types = Object.fromEntries(allQuestions(d).map((q) => [q.key, q.type]))
  const pages = d.pages.map((p, i) => ({ p, i })).filter(({ p }) => shown(p.logic, answers, types))
  const at = Math.min(page, Math.max(pages.length - 1, 0))
  const current = pages[at]
  const last = at >= pages.length - 1
  const now = nowIn(timeZone)
  const pageOf = new Map<string, number>()
  pages.forEach(({ p }, n) => p.questions.forEach((q) => pageOf.set(q.key, n)))

  const put = (key: string, value: unknown) => {
    setAnswers((a) => ({ ...a, [key]: value }))
    setSaved(false)
    // A refusal goes away when the answer changes.
    setIssues((l) => (l.some((i) => i.key === key) ? l.filter((i) => i.key !== key) : l))
  }

  const wording = (q: DQuestion, i: Issue) => t((ANSWER_ERRORS[i.code] ?? 'surveys.answer.invalid') as MessageKey, issueParams(q, i.code))
  const questions = new Map(allQuestions(d).map((q) => [q.key, q]))
  const errorOf = (q: DQuestion): string | undefined => {
    const own = issues.filter((i) => i.key === q.key && !i.item)
    if (own[0]) return wording(q, own[0])
    return issues.some((i) => i.key === q.key && i.item) ? t('surveys.answer.invalid_choice') : undefined
  }
  const rowErrors = (q: DQuestion) => Object.fromEntries(issues.filter((i) => i.key === q.key && i.item).map((i) => [i.item!, wording(q, i)]))

  const show = (list: Issue[]) => {
    setIssues(list)
    const first = list.map((i) => pageOf.get(i.key)).filter((n): n is number => n !== undefined)
    if (first.length > 0) setPage(Math.min(...first))
    requestAnimationFrame(() => summary.current?.focus())
  }

  const fail = (err: unknown) => {
    const fields = refused(err)
    if (fields) {
      setError('surveys.form.invalidAnswers')
      show(fields.filter((f) => questions.has(f.key)))
    } else setError(errorMessageKey(err, errorKeys))
  }

  const run = async (kind: 'submit' | 'draft', send: (a: Answers) => Promise<void>) => {
    setError(null)
    const found = check(d, answers, kind === 'submit', now)
    if (found.length > 0) {
      setError('surveys.form.fixAnswers')
      return show(found)
    }
    setIssues([])
    setBusy(kind)
    try {
      await send(payload(d, answers))
      if (kind === 'draft') setSaved(true)
    } catch (err) {
      fail(err)
    } finally {
      setBusy(null)
    }
  }

  const next = () => {
    // Required questions of this page are asked before the next one.
    const keys = new Set(current?.p.questions.map((q) => q.key))
    const found = check(d, answers, true, now).filter((i) => keys.has(i.key))
    if (found.length > 0) {
      setError('surveys.form.fixAnswers')
      return show(found)
    }
    setError(null)
    setPage(at + 1)
    requestAnimationFrame(() => top.current?.scrollIntoView?.({ block: 'start' }))
  }

  const refusedCount = new Set(issues.map((i) => i.key)).size
  const inert = disabled || readOnly || busy !== null
  return (
    <form
      data-testid={testId}
      noValidate
      aria-busy={busy !== null}
      onSubmit={(e) => {
        e.preventDefault()
        if (inert) return
        if (last) void run('submit', onSubmit)
        else next()
      }}
      className="flex min-w-0 flex-col gap-5"
    >
      <div ref={top} data-testid={`${testId}-head`} className="flex min-w-0 flex-col gap-2">
        <h2 data-testid={`${testId}-title`} dir="auto" className="break-words text-title-root md:text-title-1">
          {title}
        </h2>
        {description && (
          <p data-testid={`${testId}-description`} dir="auto" className="whitespace-pre-line break-words text-body text-fg-secondary">
            {description}
          </p>
        )}
        {notice && (
          <InfoBanner testId={`${testId}-notice`} tone="info" live="none">
            {notice}
          </InfoBanner>
        )}
      </div>
      {readOnly && (
        <InfoBanner testId={`${testId}-readonly`} tone="info" live="none">
          {t('surveys.form.readOnly')}
        </InfoBanner>
      )}
      {refusedCount > 0 && (
        <div ref={summary} tabIndex={-1} data-testid={`${testId}-errors`} role="alert" className="rounded-xl border border-danger-border bg-danger-subtle p-3 text-body-sm text-danger-fg">
          {t('surveys.form.refused', { count: refusedCount })}
        </div>
      )}
      {!current ? (
        <p data-testid={`${testId}-empty`} className="text-body-sm text-fg-muted">
          {t('surveys.preview.empty')}
        </p>
      ) : (
        <section data-testid={`${testId}-page-${current.i}`} aria-label={current.p.title || undefined} className="flex flex-col gap-5">
          {pages.length > 1 && (
            <p data-testid={`${testId}-step`} className="text-caption text-fg-muted tabular-nums">
              {t('surveys.preview.step', { page: at + 1, total: pages.length })}
            </p>
          )}
          {current.p.title && (
            <h3 data-testid={`${testId}-page-title`} dir="auto" className="break-words text-title-2">
              {current.p.title}
            </h3>
          )}
          {current.p.description && (
            <p data-testid={`${testId}-page-description`} dir="auto" className="whitespace-pre-line break-words text-body-sm text-fg-secondary">
              {current.p.description}
            </p>
          )}
          {visibleQuestions(d, answers)
            .filter((q) => current.p.questions.includes(q))
            .map((q) => (
              <QuestionField key={q.uid} q={q} id={`${testId}-q-${q.key}`} value={answers[q.key]} onChange={(v) => put(q.key, v)} error={errorOf(q)} rowErrors={rowErrors(q)} disabled={inert} shuffle />
            ))}
        </section>
      )}
      {children}
      {error && <FormError testId={`${testId}-error`} message={t(error)} />}
      <div data-testid={`${testId}-actions`} className="flex flex-wrap items-center gap-2">
        {at > 0 && (
          <Button testId={`${testId}-prev`} variant="ghost" disabled={busy !== null} onClick={() => setPage(at - 1)}>
            {t('surveys.preview.prev')}
          </Button>
        )}
        {onCancel && (
          <Button testId={`${testId}-cancel`} variant="ghost" disabled={busy !== null} onClick={onCancel}>
            {t('common.cancel')}
          </Button>
        )}
        {onDraft && !readOnly && (
          <Button testId={`${testId}-draft`} variant="secondary" loading={busy === 'draft'} disabled={inert} onClick={() => void run('draft', onDraft)}>
            {t('surveys.form.saveDraft')}
          </Button>
        )}
        <span data-testid={`${testId}-spacer`} className="flex-1" />
        {saved && (
          <span data-testid={`${testId}-saved`} role="status" className="text-caption text-fg-muted">
            {t('surveys.form.draftSaved')}
          </span>
        )}
        {last ? (
          <Button testId={`${testId}-submit`} type="submit" loading={busy === 'submit'} disabled={inert || !current}>
            {submitLabel}
          </Button>
        ) : (
          <Button testId={`${testId}-next`} type="submit" disabled={inert}>
            {t('surveys.preview.next')}
          </Button>
        )}
      </div>
    </form>
  )
}
