// The cloze part of the question form (M10-T03b): a legend of the {{…}} syntax,
// a live summary of the blanks the prompt holds (a malformed one is named
// before any request), the partial-credit switch, and the question as a
// student will answer it ("Aperçu côté étudiant") with the share it would earn.
// The prompt itself is the form's Markdown editor.
import { lazy, Suspense, useMemo, useState } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { Checkbox } from '../ui/Checkbox'
import { Icon } from '../ui/Icon'
import { SkeletonText } from '../ui/Skeleton'
import { blankRight, parseCloze, previewOf, type ClozeBlankInfo } from '../workspace/cloze'
import { clozeProblemText, ESCAPED, EXAMPLE_LIST, EXAMPLE_TYPED, OPEN } from './cloze-problem'

const ClozeAnswer = lazy(() => import('../quiz/ClozeAnswer'))

/** One blank of the summary: "Trou 1 : à saisir — Rabat, الرباط" or "Trou 2 : liste — Rabat ✓, Fès, Tanger". */
function BlankSummary({ b }: { b: ClozeBlankInfo }) {
  const { t } = useI18n()
  const id = `question-cloze-blank-${b.n}`
  if (b.error) {
    return (
      <li data-testid={id} data-state="error" className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-warning-fg">
        <Icon testId={`${id}-icon`} name="close" className="size-4 shrink-0" />
        <span data-testid={`${id}-text`}>{t('questions.cloze.badBlank', { n: b.n, reason: t(`questions.cloze.problem.${b.error}`) })}</span>
        <bdi data-testid={`${id}-raw`} dir="auto" className="rounded bg-surface-muted px-1 font-mono text-xs text-fg">
          {`{{${b.raw}}}`}
        </bdi>
      </li>
    )
  }
  const items = b.kind === 'text' ? b.accepted.map((text) => ({ text, right: false })) : [{ text: b.right, right: true }, ...b.wrong.map((text) => ({ text, right: false }))]
  return (
    <li data-testid={id} data-state="ok" data-kind={b.kind} className="text-sm">
      <span data-testid={`${id}-label`}>{t(b.kind === 'text' ? 'questions.cloze.typed' : 'questions.cloze.list', { n: b.n })}</span>{' '}
      {items.map((x, i) => (
        <span key={i} data-testid={`${id}-answer-${i}`}>
          {i > 0 && ', '}
          <bdi data-testid={`${id}-answer-${i}-text`} dir="auto" className="font-medium">
            {x.text}
          </bdi>
          {x.right && (
            <>
              {' '}
              <span data-testid={`${id}-answer-${i}-mark`} aria-hidden="true">
                ✓
              </span>
              <span data-testid={`${id}-answer-${i}-mark-label`} className="sr-only">
                {t('questions.cloze.rightOption')}
              </span>
            </>
          )}
        </span>
      ))}
    </li>
  )
}

interface ClozeFieldsProps {
  prompt: string
  partial: boolean
  onPartial: (v: boolean) => void
}

/** A cloze question's part of the form, under the prompt editor. */
export function ClozeFields({ prompt, partial, onPartial }: ClozeFieldsProps) {
  const { t } = useI18n()
  const draft = useMemo(() => parseCloze(prompt), [prompt])
  const problemText = clozeProblemText(t, draft.problem)
  return (
    <fieldset data-testid="question-cloze" className="flex flex-col gap-4">
      <legend data-testid="question-cloze-title" className="text-sm font-medium">
        {t('questions.cloze.legend')}
      </legend>
      <div data-testid="question-cloze-legend" className="flex flex-col gap-1.5 rounded-xl border border-border bg-canvas p-3 text-sm">
        <p data-testid="question-cloze-intro" className="text-fg-muted">
          {t('questions.cloze.intro')}
        </p>
        <ul data-testid="question-cloze-syntax" className="flex list-disc flex-col gap-1 ps-5">
          <li data-testid="question-cloze-syntax-typed">{t('questions.cloze.syntaxTyped', { example: EXAMPLE_TYPED })}</li>
          <li data-testid="question-cloze-syntax-list">{t('questions.cloze.syntaxList', { example: EXAMPLE_LIST })}</li>
          <li data-testid="question-cloze-syntax-limits">{t('questions.cloze.syntaxLimits')}</li>
          <li data-testid="question-cloze-syntax-escape">{t('questions.cloze.syntaxEscape', { open: OPEN, escaped: ESCAPED })}</li>
          <li data-testid="question-cloze-syntax-compare">{t('questions.cloze.syntaxCompare')}</li>
        </ul>
      </div>
      <section data-testid="question-cloze-summary" aria-label={t('questions.cloze.summaryTitle')} className="flex flex-col gap-2">
        <h2 data-testid="question-cloze-summary-title" className="text-sm font-semibold">
          {t('questions.cloze.summaryTitle')}
        </h2>
        {draft.blanks.length === 0 ? (
          <p data-testid="question-cloze-summary-empty" className="text-sm text-fg-muted">
            {t('questions.cloze.none', { example: '{{Rabat}}' })}
          </p>
        ) : (
          <ol data-testid="question-cloze-summary-list" className="flex flex-col gap-1">
            {draft.blanks.map((b) => (
              <BlankSummary key={b.n} b={b} />
            ))}
          </ol>
        )}
        {(draft.problem?.code === 'unclosed' || draft.problem?.code === 'tooMany') && (
          <p data-testid="question-cloze-summary-problem" className="flex items-center gap-2 text-sm text-warning-fg">
            <Icon testId="question-cloze-summary-problem-icon" name="close" className="size-4 shrink-0" />
            {problemText}
          </p>
        )}
      </section>
      <div data-testid="question-cloze-partial-row">
        <Checkbox testId="question-partial" label={t('questions.field.partial')} hint={t('questions.field.partialClozeHint')} checked={partial} onChange={(e) => onPartial(e.target.checked)} />
      </div>
      <ClozePreview key={JSON.stringify(draft.blanks.map((b) => [b.kind, b.error, b.accepted, b.right, b.wrong]))} draft={draft} />
    </fieldset>
  )
}

/** The question as a student will answer it; its answer is forgotten when the blanks change (the key says so). */
function ClozePreview({ draft }: { draft: ReturnType<typeof parseCloze> }) {
  const { t } = useI18n()
  const [answer, setAnswer] = useState<string[]>([])
  const ready = draft.problem === null
  const { view, key } = useMemo(() => previewOf(draft.blanks), [draft.blanks])
  const filled = answer.filter((x) => x.trim() !== '').length
  const right = view.filter((b, i) => blankRight(b.kind, answer[i] ?? '', key[i])).length
  return (
    <section data-testid="question-cloze-preview" aria-label={t('questions.field.studentPreview')} className="flex flex-col gap-3 rounded-xl border border-border p-4">
      <div data-testid="question-cloze-preview-heading" className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 data-testid="question-cloze-preview-title" className="text-sm font-semibold">
          {t('questions.field.studentPreview')}
        </h2>
        {ready && filled > 0 && (
          <span data-testid="question-cloze-preview-score" className="text-sm tabular-nums text-fg-muted">
            {t('questions.cloze.previewScore', { right, total: view.length })}
          </span>
        )}
      </div>
      {!ready ? (
        <p data-testid="question-cloze-preview-empty" className="text-sm text-fg-muted">
          {t('questions.cloze.previewBlocked')}
        </p>
      ) : (
        <Suspense fallback={<SkeletonText testId="question-cloze-preview-loading" lines={3} />}>
          <ClozeAnswer testId="preview-cloze" prompt={draft.prompt} blanks={view} value={answer} onChange={(v) => setAnswer(v ?? [])} />
        </Suspense>
      )}
    </section>
  )
}
