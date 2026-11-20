// A draw ("tirage") in the quiz builder's layout (M10-T01c): its title, how
// many questions an attempt picks among its candidates, the points of each
// drawn question, its candidates (picked from the bank, or all of a tag) and
// the advice when there are too few. `n` is the draw's number among the
// draws, `place` its place in the layout.
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { excerptText } from '../workspace/questions-api'
import { candidatesFull, pickOf, poolAdvice, poolProblem, type Candidate, type PoolEntry } from '../workspace/quiz-layout'
import { POOL_QUESTIONS_MAX, POOL_TITLE_MAX } from '../workspace/quizzes-api'
import { BankPicker, type BankRow } from './QuizBankPicker'

const FIELD =
  'min-h-9 rounded-lg border border-border-strong bg-surface px-2 text-sm tabular-nums max-sm:min-h-12 max-sm:text-base aria-invalid:border-danger disabled:opacity-60'

export function PoolBlock({
  n,
  place,
  pool,
  editable,
  courseId,
  taken,
  graded,
  link,
  onChange,
  onAddCandidates,
  onMove,
  onRemove,
  canUp,
  canDown,
}: {
  n: number
  place: number
  pool: PoolEntry
  editable: boolean
  courseId: string
  taken: string[]
  /** Candidates of the stored draw that are essay or code questions: where their answers are graded. */
  graded: Set<string>
  link: (questionId: string) => { orgId: string; classId: string; quizId: string; questionId: string }
  onChange: (patch: Partial<PoolEntry>) => void
  /** Adds bank questions against the layout as it stands when applied. */
  onAddCandidates: (fresh: Candidate[]) => void
  onMove: (by: -1 | 1) => void
  onRemove: () => void
  canUp: boolean
  canDown: boolean
}) {
  const { t } = useI18n()
  const id = `quiz-pool-${n}`
  const [picking, setPicking] = useState(false)
  const problem = poolProblem(pool)
  const addRows = (rows: BankRow[]) => {
    const room = POOL_QUESTIONS_MAX - pool.candidates.length
    const fresh: Candidate[] = rows.slice(0, Math.max(room, 0)).map((r) => ({ question_id: r.id, kind: r.kind, excerpt: r.excerpt }))
    if (fresh.length > 0) onAddCandidates(fresh)
    return fresh.length
  }
  return (
    <li data-testid={id} className="my-2 flex flex-col gap-3 rounded-xl border border-border bg-canvas p-3 sm:p-4">
      <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
        <span data-testid={`${id}-number`} className="w-6 shrink-0 text-sm tabular-nums text-fg-muted">
          {place + 1}.
        </span>
        <Badge testId={`${id}-badge`} tone="brand">
          {t('quizzes.pool.badge')}
        </Badge>
        <span data-testid={`${id}-spacer`} className="min-w-0 flex-1" />
        {editable && (
          <div data-testid={`${id}-actions`} className="flex items-center pointer-coarse:gap-3">
            <Button testId={`${id}-up`} variant="ghost" size="icon" className="size-9" disabled={!canUp} aria-label={t('quizzes.pool.up', { n: place + 1 })} onClick={() => onMove(-1)}>
              <Icon testId={`${id}-up-icon`} name="chevronUp" className="size-4" />
            </Button>
            <Button testId={`${id}-down`} variant="ghost" size="icon" className="size-9" disabled={!canDown} aria-label={t('quizzes.pool.down', { n: place + 1 })} onClick={() => onMove(1)}>
              <Icon testId={`${id}-down-icon`} name="chevronDown" className="size-4" />
            </Button>
            <Button testId={`${id}-remove`} variant="ghost" size="icon" className="size-9" aria-label={t('quizzes.pool.remove', { n: place + 1 })} onClick={onRemove}>
              <Icon testId={`${id}-remove-icon`} name="trash" className="size-4" />
            </Button>
          </div>
        )}
      </div>
      <div data-testid={`${id}-fields`} className="flex flex-wrap items-end gap-3">
        <div data-testid={`${id}-title-field`} className="flex min-w-0 flex-1 basis-48 flex-col gap-1">
          <label data-testid={`${id}-title-label`} htmlFor={`${id}-title`} className="text-sm font-medium">
            {t('quizzes.pool.title')}
          </label>
          <input
            id={`${id}-title`}
            data-testid={`${id}-title`}
            dir="auto"
            maxLength={POOL_TITLE_MAX}
            value={pool.title}
            disabled={!editable}
            placeholder={t('quizzes.pool.titlePlaceholder')}
            onChange={(e) => onChange({ title: e.target.value.replace(/[\r\n]+/g, ' ') })}
            className={`${FIELD} w-full`}
          />
        </div>
        <div data-testid={`${id}-pick-field`} className="flex flex-col gap-1">
          <label data-testid={`${id}-pick-label`} htmlFor={`${id}-pick`} className="text-sm font-medium">
            {t('quizzes.pool.pick')}
          </label>
          <div data-testid={`${id}-pick-row`} className="flex items-center gap-2">
            <input
              id={`${id}-pick`}
              data-testid={`${id}-pick`}
              inputMode="numeric"
              dir="ltr"
              maxLength={3}
              value={pool.pick}
              disabled={!editable}
              aria-invalid={problem === 'pick' || problem === 'empty' || undefined}
              aria-describedby={problem === 'pick' || problem === 'empty' ? `${id}-error` : poolAdvice(pool) ? `${id}-advice` : undefined}
              onChange={(e) => onChange({ pick: e.target.value })}
              className={`${FIELD} w-16 text-end`}
            />
            <span data-testid={`${id}-among`} className="text-sm text-fg-muted">
              {t('quizzes.pool.among', { count: pickOf(pool.pick) ?? 1, total: pool.candidates.length })}
            </span>
          </div>
        </div>
        <div data-testid={`${id}-points-field`} className="flex flex-col gap-1">
          <label data-testid={`${id}-points-label`} htmlFor={`${id}-points`} className="text-sm font-medium">
            {t('quizzes.pool.points')}
          </label>
          <input
            id={`${id}-points`}
            data-testid={`${id}-points`}
            inputMode="decimal"
            dir="ltr"
            maxLength={6}
            value={pool.points}
            disabled={!editable}
            aria-invalid={problem === 'points' || undefined}
            onChange={(e) => onChange({ points: e.target.value })}
            className={`${FIELD} w-20 text-end`}
          />
        </div>
      </div>
      {editable && (problem === 'pick' || problem === 'empty') && (
        <p data-testid={`${id}-error`} id={`${id}-error`} role="alert" className="text-sm text-danger">
          {problem === 'empty' ? t('quizzes.pool.error.empty') : t('quizzes.pool.error.pick', { count: pool.candidates.length })}
        </p>
      )}
      {poolAdvice(pool) && (
        <p data-testid={`${id}-advice`} id={`${id}-advice`} className="text-sm text-fg-muted">
          {t('quizzes.pool.advice')}
        </p>
      )}
      {pool.candidates.length === 0 ? (
        <p data-testid={`${id}-candidates-empty`} className="text-sm text-fg-muted">
          {t('quizzes.pool.candidatesEmpty')}
        </p>
      ) : (
        <ul data-testid={`${id}-candidates`} aria-label={t('quizzes.pool.candidates')} className="flex flex-col divide-y divide-border">
          {pool.candidates.map((c, k) => {
            const cid = `${id}-c-${k}`
            const text = excerptText(c.excerpt) || t('questions.untitled')
            return (
              <li key={c.question_id} data-testid={cid} className="flex flex-wrap items-center gap-2 py-2">
                <span data-testid={`${cid}-text`} dir="auto" className="min-w-0 flex-1 basis-48 truncate text-sm">
                  {text}
                </span>
                <Badge testId={`${cid}-kind`}>{t(`questions.kind.${c.kind}`)}</Badge>
                {graded.has(c.question_id) && (
                  <Link
                    data-testid={`${cid}-grade`}
                    to="/workspace/$orgId/classes/$classId/quizzes/$quizId/questions/$questionId/grade"
                    params={link(c.question_id)}
                    aria-label={t('quizzes.pool.gradeLabel', { title: text })}
                    className="text-sm font-medium text-accent hover:underline"
                  >
                    {t('qgrader.open')}
                  </Link>
                )}
                {editable && (
                  <Button
                    testId={`${cid}-remove`}
                    variant="ghost"
                    size="icon"
                    className="size-9"
                    aria-label={t('quizzes.pool.removeCandidate', { title: text })}
                    onClick={() => onChange({ candidates: pool.candidates.filter((x) => x.question_id !== c.question_id) })}
                  >
                    <Icon testId={`${cid}-remove-icon`} name="trash" className="size-4" />
                  </Button>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {editable && (
        <>
          <div data-testid={`${id}-picker-bar`} className="flex justify-start">
            <Button testId={`${id}-picker-toggle`} variant="secondary" size="sm" aria-expanded={picking} aria-controls={`${id}-bank`} onClick={() => setPicking((v) => !v)}>
              <Icon testId={`${id}-picker-toggle-icon`} name={picking ? 'chevronUp' : 'plus'} className="size-4" />
              {picking ? t('quizzes.pool.closePicker') : t('quizzes.pool.openPicker')}
            </Button>
          </div>
          {picking && (
            <div data-testid={`${id}-picker`} id={`${id}-bank`}>
              <BankPicker
                testPrefix={`${id}-bank`}
                courseId={courseId}
                taken={taken}
                full={candidatesFull(pool)}
                onAdd={(row) => addRows([row])}
                onAddAll={addRows}
                addAllTestId={`${id}-add-tag`}
              />
            </div>
          )}
        </>
      )}
    </li>
  )
}
