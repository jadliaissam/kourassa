// The student preview of the question editor (UX7-T03, QuestionEditor's
// "Aperçu étudiant" with its Ordinateur / Téléphone switch): the statement
// and the answer part as a student sees them, from the form as typed. The
// kinds with an interactive preview of their own in the form (word bag,
// cloze, matching, ordering) point to it instead of repeating it.
import { lazy, Suspense } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { cn } from '../ui/cn'
import { SkeletonText } from '../ui/Skeleton'
import type { QuestionKind } from '../workspace/questions-api'

const Markdown = lazy(() => import('../markdown/Markdown'))

export type PreviewDevice = 'desktop' | 'phone'

export interface PreviewQuestion {
  kind: QuestionKind
  prompt: string
  /** The choices' texts, as typed (single, multiple). */
  choices: string[]
  points: string
  maxWords: string
  language: string
}

function Row({ testId, children, square }: { testId: string; children: string; square?: boolean }) {
  return (
    <div data-testid={testId} dir="auto" className="flex min-h-10.5 items-center gap-2.5 rounded-lg border border-border bg-surface px-3 text-body">
      <span data-testid={`${testId}-mark`} aria-hidden="true" className={cn('size-4.5 shrink-0 border-2 border-radio-ring', square ? 'rounded-sm' : 'rounded-full')} />
      {children}
    </div>
  )
}

const FIELD = 'flex min-h-10.5 items-center rounded-lg border border-border bg-surface px-3 text-body text-fg-muted'

export function QuestionPreview({ question, device }: { question: PreviewQuestion; device: PreviewDevice }) {
  const { t } = useI18n()
  const { kind } = question
  const points = Number(question.points.replace(',', '.'))
  const shown = question.choices.map((c) => c.trim()).filter(Boolean)
  const interactive = kind === 'word_bag' || kind === 'cloze' || kind === 'matching' || kind === 'ordering'
  const words = /^\d+$/.test(question.maxWords.trim()) ? Number(question.maxWords) : 0
  return (
    <div
      data-testid="question-preview-card"
      data-device={device}
      className={cn('rounded-xl bg-surface p-4.5 shadow-sm', device === 'phone' && 'mx-auto max-w-[20rem] border border-border-strong')}
    >
      <div data-testid="question-preview-meta" className="flex justify-between gap-2 text-caption text-fg-muted">
        <span data-testid="question-preview-kind">{t(`questions.kind.${kind}`)}</span>
        {Number.isFinite(points) && points > 0 && <span data-testid="question-preview-points">{t('qeditor.preview.points', { count: points })}</span>}
      </div>
      <div data-testid="question-preview-prompt" className="mt-2.5">
        {kind === 'cloze' || !question.prompt.trim() ? (
          <p data-testid="question-preview-prompt-empty" className="text-body text-fg-muted">
            {t('qeditor.preview.noPrompt')}
          </p>
        ) : (
          <Suspense fallback={<SkeletonText testId="question-preview-prompt-loading" lines={2} />}>
            <Markdown testId="question-preview-prompt-text" source={question.prompt} />
          </Suspense>
        )}
      </div>
      <div data-testid="question-preview-answer" className="mt-3.5 flex flex-col gap-2">
        {kind === 'single' || kind === 'multiple' ? (
          shown.map((c, i) => (
            <Row key={i} testId={`question-preview-choice-${i}`} square={kind === 'multiple'}>
              {c}
            </Row>
          ))
        ) : kind === 'true_false' ? (
          <>
            <Row testId="question-preview-true">{t('questions.true')}</Row>
            <Row testId="question-preview-false">{t('questions.false')}</Row>
          </>
        ) : kind === 'numeric' ? (
          <div data-testid="question-preview-number" className={FIELD}>
            {t('qeditor.preview.number')}
          </div>
        ) : kind === 'short_text' ? (
          <div data-testid="question-preview-text" className={FIELD}>
            {t('qeditor.preview.text')}
          </div>
        ) : kind === 'essay' ? (
          <>
            <div data-testid="question-preview-essay" className={cn(FIELD, 'min-h-24 items-start py-2')}>
              {t('qeditor.preview.essay')}
            </div>
            {words > 0 && (
              <p data-testid="question-preview-words" className="text-caption text-fg-muted">
                {t('qeditor.preview.maxWords', { count: words })}
              </p>
            )}
          </>
        ) : kind === 'code' ? (
          <div data-testid="question-preview-code" dir="ltr" className="min-h-24 rounded-lg bg-inverse px-3 py-2 font-mono text-caption text-inverse-fg">
            {`// ${question.language || t('questions.language.plaintext')}`}
          </div>
        ) : null}
        {interactive && (
          <p data-testid="question-preview-interactive" className="text-caption text-fg-muted">
            {t('qeditor.preview.interactive')}
          </p>
        )}
      </div>
    </div>
  )
}
