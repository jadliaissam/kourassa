// The builder's questions (M3-T05, M10-T01c; restyled in UX8-T03): the quiz's
// hand-picked questions and draws in one ordered list, each question with its
// kind tile, inline points, preview and removal, then the course bank to add
// from (a bottom sheet on a phone). The professor edits the layout, then the
// save replaces the stored one as a whole.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { BottomSheet } from '../ui/BottomSheet'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { StackedProgressBar } from '../ui/ProgressBar'
import { useToast } from '../ui/toast-context'
import { excerptText, isManualKind, numberOf } from '../workspace/questions-api'
import { layoutOf, layoutProblem, perAttempt, pickOf, pointsOk, poolCount, requestOf, takenIds, totalPoints, type Candidate, type Entry, type ItemEntry, type PoolEntry } from '../workspace/quiz-layout'
import { POOL_QUESTIONS_MAX, POOLS_MAX, QUIZ_ERRORS, QUIZ_ITEMS_MAX, saveItems, type Quiz } from '../workspace/quizzes-api'
import { KIND_ICON, KIND_TONE, TILE_TONE } from './question-kind-ui'
import { QuizBankPanel } from './QuizBankPanel'
import { QuizPreviewDialog, type PreviewEntry } from './QuizPreviewDialog'
import { PoolBlock } from './QuizPool'

/** The points of the questions graded by hand: essay and code questions, and draws made only of them. */
function manualPoints(entries: Entry[]): number {
  let sum = 0
  for (const e of entries) {
    if (e.type === 'item') {
      if (isManualKind(e.kind) && pointsOk(e.points)) sum += numberOf(e.points)!
    } else if (e.candidates.length > 0 && e.candidates.every((c) => isManualKind(c.kind)) && pointsOk(e.points)) {
      sum += (pickOf(e.pick) ?? 0) * numberOf(e.points)!
    }
  }
  return sum
}

export function QuizQuestions({
  classId,
  courseId,
  orgId,
  quiz,
  editable,
  phone,
  onDirty,
}: {
  classId: string
  courseId: string
  orgId: string
  quiz: Quiz
  editable: boolean
  phone: boolean
  onDirty: (dirty: boolean) => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [saved, setSaved] = useState(() => layoutOf(quiz))
  const [entries, setEntries] = useState(saved)
  const [preview, setPreview] = useState<number | null>(null)
  const [bankOpen, setBankOpen] = useState(false)
  // The stored layout changed elsewhere: an untouched list follows it.
  const fresh = layoutOf(quiz)
  if (JSON.stringify(fresh) !== JSON.stringify(saved) && JSON.stringify(entries) === JSON.stringify(saved)) {
    setSaved(fresh)
    setEntries(fresh)
  }
  const dirty = JSON.stringify(entries) !== JSON.stringify(saved)
  useEffect(() => onDirty(dirty), [dirty, onDirty])
  const problem = layoutProblem(entries)
  const taken = takenIds(entries)
  const attempt = perAttempt(entries)
  const pools = poolCount(entries)
  const total = totalPoints(entries)
  const manual = manualPoints(entries)
  // Essay and code questions of the stored quiz: their answers' speed grader (M5-T04c).
  const stored = new Set([...quiz.items, ...quiz.pools.flatMap((p) => p.questions)].filter((q) => isManualKind(q.kind)).map((q) => q.question_id))
  const save = useMutation({
    mutationFn: () => saveItems(qc, classId, quiz.id, requestOf(entries)),
    onSuccess: (q) => {
      const next = layoutOf(q)
      setSaved(next)
      setEntries(next)
      toast.push({ kind: 'success', message: t('quizzes.questionsSaved') })
    },
  })
  const move = (i: number, by: -1 | 1) =>
    setEntries((list) => {
      const next = [...list]
      const j = i + by
      if (j < 0 || j >= next.length) return list
      ;[next[i], next[j]] = [next[j]!, next[i]!]
      return next
    })
  // By key, not place: a change that lands late (a whole tag loading) still reaches its own entry.
  const patch = (key: string, p: Partial<ItemEntry> | Partial<PoolEntry>) => setEntries((list) => list.map((x) => (x.key === key ? ({ ...x, ...p } as Entry) : x)))
  // Candidates join a draw against the layout as it is then, so none is taken twice.
  const addCandidates = (key: string, fresh: Candidate[]) =>
    setEntries((list) => {
      const used = new Set(takenIds(list))
      return list.map((x) => {
        if (x.type !== 'pool' || x.key !== key) return x
        const add = fresh.filter((c) => !used.has(c.question_id) && used.add(c.question_id))
        return { ...x, candidates: [...x.candidates, ...add].slice(0, POOL_QUESTIONS_MAX) }
      })
    })
  const remove = (i: number) => setEntries((list) => list.filter((_, k) => k !== i))
  const addPool = () => setEntries((list) => [...list, { type: 'pool', key: `new-${crypto.randomUUID()}`, title: '', pick: '1', points: '1', candidates: [] }])
  // "Tirer N au hasard": a draw of the tag's questions, three of them per attempt.
  const drawFrom = (rows: { id: string; kind: Candidate['kind']; excerpt: string; points: number }[], tag: string) => {
    const candidates = rows.slice(0, POOL_QUESTIONS_MAX).map((r) => ({ question_id: r.id, kind: r.kind, excerpt: r.excerpt }))
    setEntries((list) => [
      ...list,
      { type: 'pool', key: `new-${crypto.randomUUID()}`, title: [...tag].slice(0, 60).join(''), pick: String(Math.min(3, candidates.length)), points: String(rows[0]?.points ?? 1), candidates },
    ])
    return candidates.length
  }
  const previewEntries: PreviewEntry[] = entries.map((e) => (e.type === 'item' ? { question_id: e.question_id, kind: e.kind, points: e.points } : { question_id: null, kind: null, points: e.points }))
  const full = attempt >= QUIZ_ITEMS_MAX
  const bank = (heading: boolean, onAddDone?: () => void) => (
    <QuizBankPanel
      courseId={courseId}
      taken={taken}
      full={full}
      drawFull={pools >= POOLS_MAX}
      heading={heading}
      onAdd={(row) => {
        setEntries((list) => [...list, { type: 'item', key: row.id, question_id: row.id, kind: row.kind, excerpt: row.excerpt, points: String(row.points) }])
        onAddDone?.()
      }}
      onDraw={(rows, tag) => {
        const n = drawFrom(rows, tag)
        onAddDone?.()
        return n
      }}
    />
  )
  let itemNo = -1
  let poolNo = -1
  return (
    <>
      <section data-testid="quiz-questions" aria-labelledby="quiz-questions-title" className="overflow-hidden rounded-2xl border border-border bg-surface shadow-sm">
        <div data-testid="quiz-questions-heading" className="flex flex-wrap items-center gap-2.5 px-4 py-3.5">
          <h2 id="quiz-questions-title" data-testid="quiz-questions-title" className="text-title-3">
            {t('quizzes.questions')}
          </h2>
          <span data-testid="quiz-questions-count" className="text-body-sm text-fg-muted tabular-nums">
            {t('qbuild.countPts', { count: entries.length, points: fmt.number(total) })}
          </span>
          <span data-testid="quiz-questions-spacer" className="flex-1" />
          {total > 0 && !phone && (
            <>
              <StackedProgressBar
                testId="quiz-points-bar"
                label={t('qbuild.pointsBar')}
                className="w-45"
                segments={[
                  { value: ((total - manual) / total) * 100, tone: 'accent' },
                  { value: (manual / total) * 100, tone: 'warning' },
                ]}
              />
              {manual > 0 && (
                <span data-testid="quiz-points-manual" className="text-micro text-fg-muted">
                  {t('qbuild.manualPoints', { points: fmt.number(manual) })}
                </span>
              )}
            </>
          )}
        </div>
        {entries.length === 0 ? (
          <p data-testid="quiz-questions-empty" className="border-t border-divider px-4 py-4 text-body-sm text-fg-muted">
            {t('quizzes.questionsEmpty')}
          </p>
        ) : (
          <ol data-testid="quiz-questions-list" className="flex flex-col">
            {entries.map((it, i) => {
              if (it.type === 'pool') {
                poolNo++
                return (
                  <PoolBlock
                    key={it.key}
                    n={poolNo}
                    place={i}
                    pool={it}
                    editable={editable}
                    courseId={courseId}
                    taken={taken}
                    graded={stored}
                    link={(questionId) => ({ orgId, classId, quizId: quiz.id, questionId })}
                    onChange={(p) => patch(it.key, p)}
                    onAddCandidates={(fresh) => addCandidates(it.key, fresh)}
                    onMove={(by) => move(i, by)}
                    onRemove={() => remove(i)}
                    canUp={i > 0}
                    canDown={i < entries.length - 1}
                  />
                )
              }
              itemNo++
              const id = `quiz-item-${itemNo}`
              const text = excerptText(it.excerpt) || t('questions.untitled')
              return (
                <li key={it.key} data-testid={id} className="flex flex-wrap items-center gap-x-2.5 gap-y-1 border-t border-divider px-3.5 py-1.5 md:min-h-14.5 md:flex-nowrap">
                  <span data-testid={`${id}-number`} className="w-6 shrink-0 text-body-sm font-semibold text-fg-muted tabular-nums">
                    {i + 1}.
                  </span>
                  <span data-testid={`${id}-tile`} title={t(`questions.kind.${it.kind}`)} className={cn('flex size-7.5 shrink-0 items-center justify-center rounded-lg', TILE_TONE[KIND_TONE[it.kind]])}>
                    <Icon testId={`${id}-tile-icon`} name={KIND_ICON[it.kind]} size={15} />
                  </span>
                  <span data-testid={`${id}-main`} className="flex min-w-0 flex-1 basis-40 flex-col">
                    <span data-testid={`${id}-text`} dir="auto" className="truncate text-body">
                      {text}
                    </span>
                    <span data-testid={`${id}-sub`} className="flex flex-wrap items-center gap-1.5 text-micro text-fg-muted">
                      <span data-testid={`${id}-kind`}>{t(`questions.kind.${it.kind}`)}</span>
                      {isManualKind(it.kind) && (
                        <Badge testId={`${id}-manual`} tone="todo">
                          {t('qbuild.row.manual')}
                        </Badge>
                      )}
                      {isManualKind(it.kind) && quiz.items.some((x) => x.question_id === it.question_id) && (
                        <Link
                          data-testid={`${id}-grade`}
                          to="/workspace/$orgId/classes/$classId/quizzes/$quizId/questions/$questionId/grade"
                          params={{ orgId, classId, quizId: quiz.id, questionId: it.question_id }}
                          aria-label={t('qgrader.openLabel', { n: i + 1 })}
                          className="text-body-sm font-medium text-accent hover:underline"
                        >
                          {t('qgrader.open')}
                        </Link>
                      )}
                    </span>
                  </span>
                  <label data-testid={`${id}-points-field`} className="flex min-h-8.5 items-center gap-1 rounded-md border border-border px-2 text-body-sm has-aria-invalid:border-danger has-disabled:opacity-60">
                    <input
                      data-testid={`${id}-points`}
                      aria-label={t('quizzes.pointsOf', { n: i + 1 })}
                      inputMode="decimal"
                      dir="ltr"
                      maxLength={6}
                      value={it.points}
                      disabled={!editable}
                      aria-invalid={!pointsOk(it.points) || undefined}
                      onChange={(e) => patch(it.key, { points: e.target.value })}
                      className="w-9 bg-transparent text-end font-semibold tabular-nums outline-none max-sm:text-base"
                    />
                    <span data-testid={`${id}-points-unit`} aria-hidden="true" className="text-fg-muted">
                      {t('qbuild.row.pt')}
                    </span>
                  </label>
                  <div data-testid={`${id}-actions`} className="flex items-center">
                    {editable && (
                      <>
                        <IconButton testId={`${id}-up`} label={t('quizzes.up', { n: i + 1 })} icon="chevronUp" size="sm" disabled={i === 0} onClick={() => move(i, -1)} />
                        <IconButton testId={`${id}-down`} label={t('quizzes.down', { n: i + 1 })} icon="chevronDown" size="sm" disabled={i === entries.length - 1} onClick={() => move(i, 1)} />
                      </>
                    )}
                    <IconButton testId={`${id}-preview`} label={t('qbuild.row.preview', { n: i + 1 })} icon="eye" size="sm" onClick={() => setPreview(i)} />
                    {editable && <IconButton testId={`${id}-remove`} label={t('quizzes.remove', { n: i + 1 })} icon="close" size="sm" onClick={() => remove(i)} />}
                  </div>
                </li>
              )
            })}
          </ol>
        )}
        {(editable || entries.length > 0) && (
          <p data-testid="quiz-total" className="border-t border-divider px-4 py-2.5 text-body-sm tabular-nums text-fg-muted">
            {t('quizzes.totalPerAttempt', { count: attempt, points: fmt.number(total) })}
          </p>
        )}
        {editable && (
          <div data-testid="quiz-questions-footer" className="flex flex-col gap-3 border-t border-divider bg-surface-subtle px-4 py-3">
            {problem === 'points' && <FormError testId="quiz-questions-points-error" message={t('quizzes.error.points')} />}
            {problem === 'tooMany' && <FormError testId="quiz-questions-too-many" message={t(pools > POOLS_MAX ? 'quizzes.pool.error.tooManyPools' : 'quizzes.error.tooManyItems')} />}
            {save.isError && <FormError testId="quiz-questions-error" message={t(errorMessageKey(save.error, QUIZ_ERRORS))} />}
            <div data-testid="quiz-questions-actions" className="flex flex-wrap items-center gap-2">
              {phone ? (
                <>
                  <Button testId="quiz-bank-open" variant="secondary" size="lg" className="flex-1" disabled={full} onClick={() => setBankOpen(true)}>
                    {t('qbuild.phone.fromBank')}
                  </Button>
                  <Link
                    data-testid="quiz-question-create-phone"
                    to="/workspace/$orgId/courses/$courseId/questions/new"
                    params={{ orgId, courseId }}
                    className={cn(buttonClasses('secondary', 'lg'), 'flex-1')}
                  >
                    {t('qbuild.phone.create')}
                  </Link>
                </>
              ) : (
                <>
                  <Link data-testid="quiz-question-create" to="/workspace/$orgId/courses/$courseId/questions/new" params={{ orgId, courseId }} className={buttonClasses('secondary', 'md')}>
                    <Icon testId="quiz-question-create-icon" name="plus" className="size-4" />
                    {t('qbuild.createQuestion')}
                  </Link>
                  <span data-testid="quiz-questions-hint" className="text-caption text-fg-muted">
                    {t('qbuild.orBank')}
                  </span>
                </>
              )}
              <Button testId="quiz-pool-add" variant="secondary" size={phone ? 'lg' : 'md'} className={cn(phone && 'basis-full')} disabled={pools >= POOLS_MAX} onClick={addPool}>
                <Icon testId="quiz-pool-add-icon" name="plus" className="size-4" />
                {t('quizzes.pool.add')}
              </Button>
              <span data-testid="quiz-questions-actions-spacer" className="flex-1" />
              <Button testId="quiz-questions-reset" variant="ghost" disabled={!dirty || save.isPending} onClick={() => setEntries(saved)}>
                {t('common.cancel')}
              </Button>
              <Button testId="quiz-questions-save" disabled={!dirty || problem !== null} loading={save.isPending} onClick={() => save.mutate()}>
                {t('quizzes.saveQuestions')}
              </Button>
            </div>
          </div>
        )}
      </section>
      {editable && !phone && bank(true)}
      {editable && phone && (
        <BottomSheet testId="quiz-bank-sheet" open={bankOpen} onClose={() => setBankOpen(false)} title={t('quizzes.fromBank')} closeLabel={t('common.close')}>
          {bankOpen && bank(false)}
        </BottomSheet>
      )}
      <QuizPreviewDialog testId="quiz-row-preview" courseId={courseId} entries={previewEntries} index={preview} onIndex={setPreview} onClose={() => setPreview(null)} />
    </>
  )
}
