// A quiz's builder (M3-T05): its settings (window in the org's time zone,
// time limit, attempts and scoring, navigation, shuffles, grade category),
// its questions hand-picked from the bank of the class's course with their
// points, its state (publish, back to draft, close), and per-student
// extensions. What attempts rest on is locked once the quiz opens. What
// students see after the publication (M5-T06) changes in any state.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, Link, useNavigate } from '@tanstack/react-router'
import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { BackLink, ConfirmModal, FormError } from '../admin/period-ui'
import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { PageHeader } from '../layouts/PageHeader'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { wallClock } from '../workspace/attendance-api'
import { membersQuery } from '../workspace/class-members-api'
import { classQuery } from '../workspace/classes-api'
import { gradingQuery, ROUNDINGS } from '../workspace/grading-api'
import { ProfessorShell } from '../workspace/ProfessorShell'
import { QuizProgress } from './QuizProgress'
import { excerptText, numberOf } from '../workspace/questions-api'
import { layoutOf, layoutProblem, perAttempt, pointsOk, poolCount, requestOf, takenIds, totalPoints, type Candidate, type Entry, type ItemEntry, type PoolEntry } from '../workspace/quiz-layout'
import { BankPicker } from './QuizBankPicker'
import { PoolBlock } from './QuizPool'
import {
  ATTEMPTS_MAX,
  deleteQuiz,
  EXTENSION_MAX,
  LIMIT_MAX,
  NAVIGATIONS,
  POOLS_MAX,
  QUIZ_ERRORS,
  QUIZ_ITEMS_MAX,
  POOL_QUESTIONS_MAX,
  quizQuery,
  REVIEW_MODES,
  saveItems,
  saveSettings,
  SCORING_POLICIES,
  setExtension,
  setReview,
  STATE_TONE,
  transition,
  type Navigation,
  type Quiz,
  type QuizSettings,
  type ReviewMode,
  type ScoringPolicy,
} from '../workspace/quizzes-api'

const route = getRouteApi('/workspace/$orgId/classes/$classId/quizzes/$quizId')

export function QuizPage() {
  const { t } = useI18n()
  const { orgId, classId, quizId } = route.useParams()
  const cls = useQuery(classQuery(classId))
  const quiz = useQuery(quizQuery(classId, quizId))
  return (
    <ProfessorShell orgId={orgId} active="classes">
      <BackLink testId="quiz-back" to="/workspace/$orgId/classes/$classId" params={{ orgId, classId }} search={{ tab: 'quizzes' }}>
        {t('quizzes.back')}
      </BackLink>
      {quiz.isPending || cls.isPending ? (
        <SkeletonText testId="quiz-loading" lines={6} />
      ) : quiz.isError || cls.isError ? (
        isApiError(quiz.error) && quiz.error.status === 404 ? (
          <EmptyState testId="quiz-missing" icon="inbox" title={t('quizzes.missing')} />
        ) : (
          <FormError testId="quiz-error" message={t(errorMessageKey(quiz.error ?? cls.error, QUIZ_ERRORS))} />
        )
      ) : (
        <Builder key={quiz.data.id} classId={classId} courseId={cls.data.course_id} quiz={quiz.data} readOnly={cls.data.archived_at !== null} />
      )}
    </ProfessorShell>
  )
}

function Builder({ classId, courseId, quiz, readOnly }: { classId: string; courseId: string; quiz: Quiz; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const { orgId } = route.useParams()
  const [deleting, setDeleting] = useState(false)
  // Publishing acts on what is stored: not while a section holds unsaved changes.
  const [unsaved, setUnsaved] = useState({ settings: false, questions: false })
  const pending = unsaved.settings || unsaved.questions
  const setSettingsDirty = useCallback((d: boolean) => setUnsaved((u) => (u.settings === d ? u : { ...u, settings: d })), [])
  const setQuestionsDirty = useCallback((d: boolean) => setUnsaved((u) => (u.questions === d ? u : { ...u, questions: d })), [])
  const act = useMutation({ mutationFn: (action: 'publish' | 'unpublish' | 'close') => transition(qc, classId, quiz.id, action) })
  const remove = useMutation({
    mutationFn: () => deleteQuiz(qc, classId, quiz.id),
    onSuccess: () => void navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId, classId }, search: { tab: 'quizzes' } }),
  })
  const editable = !readOnly && (quiz.state === 'draft' || quiz.state === 'scheduled')
  return (
    <>
      <PageHeader
        testId="quiz-header"
        title={quiz.title}
        description={t('quizzes.summary', { count: quiz.questions, points: fmt.number(quiz.max_points) })}
        actions={
          !readOnly && (
            <div data-testid="quiz-actions" className="flex flex-wrap items-center gap-2">
              <Badge testId="quiz-state" tone={STATE_TONE[quiz.state]}>
                {t(`quizzes.state.${quiz.state}`)}
              </Badge>
              {quiz.state === 'draft' && (
                <Button testId="quiz-publish" disabled={pending} loading={act.isPending && act.variables === 'publish'} onClick={() => act.mutate('publish')}>
                  {t('quizzes.publish')}
                </Button>
              )}
              {quiz.state === 'scheduled' && (
                <Button testId="quiz-unpublish" variant="secondary" loading={act.isPending} onClick={() => act.mutate('unpublish')}>
                  {t('quizzes.unpublish')}
                </Button>
              )}
              {quiz.state === 'open' && (
                <Button testId="quiz-close" variant="danger" loading={act.isPending} onClick={() => act.mutate('close')}>
                  {t('quizzes.close')}
                </Button>
              )}
              {editable && (
                <Button testId="quiz-delete" variant="ghost" size="icon" aria-label={t('quizzes.delete')} onClick={() => setDeleting(true)}>
                  <Icon testId="quiz-delete-icon" name="trash" className="size-4" />
                </Button>
              )}
            </div>
          )
        }
      />
      {act.isError && <FormError testId="quiz-action-error" message={t(errorMessageKey(act.error, QUIZ_ERRORS))} />}
      {quiz.state === 'draft' && pending && !readOnly && (
        <p data-testid="quiz-save-first" className="mb-4 text-sm text-fg-muted">
          {t('quizzes.saveFirst')}
        </p>
      )}
      {(quiz.state === 'open' || quiz.state === 'closed') && (
        <p data-testid="quiz-locked" className="mb-4 text-sm text-fg-muted">
          {t(quiz.state === 'open' ? 'quizzes.lockedOpen' : 'quizzes.lockedClosed')}
        </p>
      )}
      <div data-testid="quiz-sections" className="flex flex-col gap-6">
        {(quiz.state === 'open' || quiz.state === 'closed') && <QuizProgress classId={classId} quiz={quiz} readOnly={readOnly} />}
        <Settings classId={classId} quiz={quiz} readOnly={readOnly} onDirty={setSettingsDirty} />
        <Review classId={classId} quiz={quiz} readOnly={readOnly} />
        <Questions classId={classId} courseId={courseId} quiz={quiz} editable={editable} onDirty={setQuestionsDirty} />
        {quiz.state !== 'closed' && !readOnly && <Extensions classId={classId} quiz={quiz} />}
      </div>
      <ConfirmModal
        testId="quiz-delete-confirm"
        open={deleting}
        title={t('quizzes.deleteTitle', { title: quiz.title })}
        body={t('quizzes.deleteBody')}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        error={remove.isError ? t(errorMessageKey(remove.error, QUIZ_ERRORS)) : undefined}
        onConfirm={() => remove.mutate()}
        onClose={() => {
          setDeleting(false)
          remove.reset()
        }}
      />
    </>
  )
}

interface SettingsDraft {
  title: string
  category: string
  opens: string
  closes: string
  limit: string
  attempts: string
  policy: ScoringPolicy
  navigation: Navigation
  shuffleQuestions: boolean
  shuffleChoices: boolean
  rounding: number
}

function Settings(props: { classId: string; quiz: Quiz; readOnly: boolean; onDirty: (dirty: boolean) => void }) {
  // The window is the org's wall clock: the form waits for its zone (M7-T09).
  return <WithTimeZone testId="quiz-settings">{(tz) => <SettingsForm {...props} tz={tz} />}</WithTimeZone>
}

function SettingsForm({ classId, quiz, readOnly, onDirty, tz }: { classId: string; quiz: Quiz; readOnly: boolean; onDirty: (dirty: boolean) => void; tz: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const grading = useQuery(gradingQuery(classId))
  const draftOf = (q: Quiz): SettingsDraft => ({
    title: q.title,
    category: q.category_id ?? '',
    opens: q.opens_at ? wallClock(q.opens_at, tz) : '',
    closes: q.closes_at ? wallClock(q.closes_at, tz) : '',
    limit: q.time_limit_minutes === null ? '' : String(q.time_limit_minutes),
    attempts: String(q.max_attempts),
    policy: q.scoring_policy,
    navigation: q.navigation,
    shuffleQuestions: q.shuffle_questions,
    shuffleChoices: q.shuffle_choices,
    rounding: q.score_rounding,
  })
  const [saved, setSaved] = useState(() => draftOf(quiz))
  const [draft, setDraft] = useState(saved)
  // The stored quiz changed elsewhere (a publish, a close by hand): an untouched form follows it.
  const fresh = draftOf(quiz)
  if (JSON.stringify(fresh) !== JSON.stringify(saved) && JSON.stringify(draft) === JSON.stringify(saved)) {
    setSaved(fresh)
    setDraft(fresh)
  }
  const set = (patch: Partial<SettingsDraft>) => setDraft((d) => ({ ...d, ...patch }))
  const limit = draft.limit.trim() === '' ? null : numberOf(draft.limit)
  const attempts = numberOf(draft.attempts)
  const limitOk = draft.limit.trim() === '' || (limit !== null && Number.isInteger(limit) && limit >= 1 && limit <= LIMIT_MAX)
  const attemptsOk = attempts !== null && Number.isInteger(attempts) && attempts >= 1 && attempts <= ATTEMPTS_MAX
  const windowOk = !draft.opens || !draft.closes || draft.closes > draft.opens
  const dirty = JSON.stringify(draft) !== JSON.stringify(saved)
  useEffect(() => onDirty(dirty), [dirty, onDirty])
  // Once open, only the title, the category and a later close may change; once closed, the title and the category.
  const rulesLocked = quiz.state === 'open' || quiz.state === 'closed'
  const save = useMutation({
    mutationFn: () => {
      const s: QuizSettings = {
        title: draft.title,
        category_id: draft.category || null,
        opens_at: draft.opens,
        closes_at: draft.closes,
        time_limit_minutes: limit,
        max_attempts: attempts!,
        scoring_policy: draft.policy,
        navigation: draft.navigation,
        shuffle_questions: draft.shuffleQuestions,
        shuffle_choices: draft.shuffleChoices,
        score_rounding: draft.rounding,
      }
      return saveSettings(qc, classId, quiz.id, s)
    },
    onSuccess: (q) => {
      const next = draftOf(q)
      setSaved(next)
      setDraft(next)
      toast.push({ kind: 'success', message: t('quizzes.saved') })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (dirty && limitOk && attemptsOk && windowOk && draft.title.trim() && !save.isPending) save.mutate()
  }
  const off = readOnly
  return (
    <form data-testid="quiz-settings" noValidate onSubmit={submit} aria-labelledby="quiz-settings-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <h2 id="quiz-settings-title" data-testid="quiz-settings-title" className="text-base font-semibold">
        {t('quizzes.settings')}
      </h2>
      <div data-testid="quiz-settings-fields" className="grid gap-4 sm:grid-cols-2">
        <Input testId="quiz-title" label={t('quizzes.field.title')} dir="auto" value={draft.title} maxLength={200} disabled={off} onChange={(e) => set({ title: e.target.value })} />
        <Select
          testId="quiz-category"
          label={t('quizzes.field.category')}
          hint={grading.data && grading.data.categories.length === 0 ? t('quizzes.field.categoryNone') : undefined}
          placeholder={t('quizzes.field.categoryUnset')}
          value={draft.category}
          disabled={off}
          options={(grading.data?.categories ?? []).map((c) => ({ value: c.id, label: c.name }))}
          onChange={(e) => set({ category: e.target.value })}
        />
        <Input
          testId="quiz-opens"
          label={t('quizzes.field.opens', { zone: tz })}
          type="datetime-local"
          value={draft.opens}
          disabled={off || rulesLocked}
          onChange={(e) => set({ opens: e.target.value })}
        />
        <Input
          testId="quiz-closes"
          label={t('quizzes.field.closes', { zone: tz })}
          type="datetime-local"
          value={draft.closes}
          disabled={off || quiz.state === 'closed'}
          error={windowOk ? undefined : t('quizzes.error.window')}
          onChange={(e) => set({ closes: e.target.value })}
        />
        <Input
          testId="quiz-limit"
          label={t('quizzes.field.limit')}
          hint={t('quizzes.field.limitHint')}
          inputMode="numeric"
          dir="ltr"
          value={draft.limit}
          maxLength={3}
          disabled={off || rulesLocked}
          error={limitOk ? undefined : t('quizzes.error.timeLimit')}
          onChange={(e) => set({ limit: e.target.value })}
        />
        <Input
          testId="quiz-attempts"
          label={t('quizzes.field.attempts')}
          inputMode="numeric"
          dir="ltr"
          value={draft.attempts}
          maxLength={2}
          disabled={off || rulesLocked}
          error={attemptsOk ? undefined : t('quizzes.error.attempts')}
          onChange={(e) => set({ attempts: e.target.value })}
        />
        <Select
          testId="quiz-policy"
          label={t('quizzes.field.policy')}
          value={draft.policy}
          disabled={off || rulesLocked || attempts === 1}
          options={SCORING_POLICIES.map((p) => ({ value: p, label: t(`quizzes.policy.${p}`) }))}
          onChange={(e) => set({ policy: e.target.value as ScoringPolicy })}
        />
        <Select
          testId="quiz-navigation"
          label={t('quizzes.field.navigation')}
          hint={t(`quizzes.navigationHint.${draft.navigation}`)}
          value={draft.navigation}
          disabled={off || rulesLocked}
          options={NAVIGATIONS.map((n) => ({ value: n, label: t(`quizzes.navigation.${n}`) }))}
          onChange={(e) => set({ navigation: e.target.value as Navigation })}
        />
        <Select
          testId="quiz-rounding"
          label={t('quizzes.field.rounding')}
          hint={t('quizzes.field.roundingHint')}
          value={String(draft.rounding)}
          disabled={off || rulesLocked}
          options={ROUNDINGS.map((r) => ({ value: String(r), label: r === 0 ? t('grading.rounding.none') : t('grading.rounding.step', { step: fmt.number(r) }) }))}
          onChange={(e) => set({ rounding: Number(e.target.value) })}
        />
      </div>
      <div data-testid="quiz-shuffles" className="flex flex-col gap-3 sm:flex-row sm:gap-8">
        <Checkbox
          testId="quiz-shuffle-questions"
          label={t('quizzes.field.shuffleQuestions')}
          checked={draft.shuffleQuestions}
          disabled={off || rulesLocked}
          onChange={(e) => set({ shuffleQuestions: e.target.checked })}
        />
        <Checkbox
          testId="quiz-shuffle-choices"
          label={t('quizzes.field.shuffleChoices')}
          checked={draft.shuffleChoices}
          disabled={off || rulesLocked}
          onChange={(e) => set({ shuffleChoices: e.target.checked })}
        />
      </div>
      {save.isError && <FormError testId="quiz-settings-error" message={t(errorMessageKey(save.error, QUIZ_ERRORS))} />}
      {!off && (
        <div data-testid="quiz-settings-actions" className="flex justify-end gap-2">
          <Button testId="quiz-settings-reset" variant="ghost" disabled={!dirty || save.isPending} onClick={() => setDraft(saved)}>
            {t('common.cancel')}
          </Button>
          <Button testId="quiz-settings-save" type="submit" disabled={!dirty || !limitOk || !attemptsOk || !windowOk || !draft.title.trim()} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      )}
    </form>
  )
}

function Questions({ classId, courseId, quiz, editable, onDirty }: { classId: string; courseId: string; quiz: Quiz; editable: boolean; onDirty: (dirty: boolean) => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const { orgId } = route.useParams()
  const [saved, setSaved] = useState(() => layoutOf(quiz))
  const [entries, setEntries] = useState(saved)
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
  // Essay and code questions of the stored quiz: their answers' speed grader (M5-T04c).
  const stored = new Set([...quiz.items, ...quiz.pools.flatMap((p) => p.questions)].filter((q) => q.kind === 'essay' || q.kind === 'code').map((q) => q.question_id))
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
  const pools = poolCount(entries)
  let itemNo = -1
  let poolNo = -1
  return (
    <section data-testid="quiz-questions" aria-labelledby="quiz-questions-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="quiz-questions-heading" className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id="quiz-questions-title" data-testid="quiz-questions-title" className="text-base font-semibold">
          {t('quizzes.questions')}
        </h2>
        <span data-testid="quiz-total" className="text-sm tabular-nums text-fg-muted">
          {t('quizzes.totalPerAttempt', { count: attempt, points: fmt.number(totalPoints(entries)) })}
        </span>
      </div>
      {entries.length === 0 ? (
        <p data-testid="quiz-questions-empty" className="text-sm text-fg-muted">
          {t('quizzes.questionsEmpty')}
        </p>
      ) : (
        <ol data-testid="quiz-questions-list" className="flex flex-col divide-y divide-border">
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
              <li key={it.key} data-testid={id} className="flex flex-wrap items-center gap-2 py-2">
                <span data-testid={`${id}-number`} className="w-6 shrink-0 text-sm tabular-nums text-fg-muted">
                  {i + 1}.
                </span>
                <span data-testid={`${id}-text`} dir="auto" className="min-w-0 flex-1 basis-48 truncate text-sm">
                  {text}
                </span>
                <Badge testId={`${id}-kind`}>{t(`questions.kind.${it.kind}`)}</Badge>
                {(it.kind === 'essay' || it.kind === 'code') && quiz.items.some((x) => x.question_id === it.question_id) && (
                  <Link
                    data-testid={`${id}-grade`}
                    to="/workspace/$orgId/classes/$classId/quizzes/$quizId/questions/$questionId/grade"
                    params={{ orgId, classId, quizId: quiz.id, questionId: it.question_id }}
                    aria-label={t('qgrader.openLabel', { n: i + 1 })}
                    className="text-sm font-medium text-accent hover:underline"
                  >
                    {t('qgrader.open')}
                  </Link>
                )}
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
                  className="min-h-9 w-20 rounded-lg border border-border-strong bg-surface px-2 text-end text-sm tabular-nums max-sm:min-h-12 max-sm:text-base aria-invalid:border-danger disabled:opacity-60"
                />
                {editable && (
                  <div data-testid={`${id}-actions`} className="flex items-center pointer-coarse:gap-3">
                    <Button testId={`${id}-up`} variant="ghost" size="icon" className="size-9" disabled={i === 0} aria-label={t('quizzes.up', { n: i + 1 })} onClick={() => move(i, -1)}>
                      <Icon testId={`${id}-up-icon`} name="chevronUp" className="size-4" />
                    </Button>
                    <Button
                      testId={`${id}-down`}
                      variant="ghost"
                      size="icon"
                      className="size-9"
                      disabled={i === entries.length - 1}
                      aria-label={t('quizzes.down', { n: i + 1 })}
                      onClick={() => move(i, 1)}
                    >
                      <Icon testId={`${id}-down-icon`} name="chevronDown" className="size-4" />
                    </Button>
                    <Button testId={`${id}-remove`} variant="ghost" size="icon" className="size-9" aria-label={t('quizzes.remove', { n: i + 1 })} onClick={() => remove(i)}>
                      <Icon testId={`${id}-remove-icon`} name="trash" className="size-4" />
                    </Button>
                  </div>
                )}
              </li>
            )
          })}
        </ol>
      )}
      {editable && (
        <>
          {problem === 'points' && <FormError testId="quiz-questions-points-error" message={t('quizzes.error.points')} />}
          {problem === 'tooMany' && <FormError testId="quiz-questions-too-many" message={t(pools > POOLS_MAX ? 'quizzes.pool.error.tooManyPools' : 'quizzes.error.tooManyItems')} />}
          {save.isError && <FormError testId="quiz-questions-error" message={t(errorMessageKey(save.error, QUIZ_ERRORS))} />}
          <div data-testid="quiz-questions-actions" className="flex flex-wrap justify-end gap-2">
            <Button testId="quiz-pool-add" variant="secondary" className="me-auto" disabled={pools >= POOLS_MAX} onClick={addPool}>
              <Icon testId="quiz-pool-add-icon" name="plus" className="size-4" />
              {t('quizzes.pool.add')}
            </Button>
            <Button testId="quiz-questions-reset" variant="ghost" disabled={!dirty || save.isPending} onClick={() => setEntries(saved)}>
              {t('common.cancel')}
            </Button>
            <Button testId="quiz-questions-save" disabled={!dirty || problem !== null} loading={save.isPending} onClick={() => save.mutate()}>
              {t('quizzes.saveQuestions')}
            </Button>
          </div>
          <BankPicker
            courseId={courseId}
            taken={taken}
            full={attempt >= QUIZ_ITEMS_MAX}
            onAdd={(row) => setEntries((list) => [...list, { type: 'item', key: row.id, question_id: row.id, kind: row.kind, excerpt: row.excerpt, points: String(row.points) }])}
          />
        </>
      )}
    </section>
  )
}

/**
 * What students see of their attempts after the publication (M5-T06): the
 * score, their answers, or their answers and the key; and, for an essay or
 * code question graded with a rubric, its detail ("Montrer la grille").
 * Saved on change, in any state of the quiz.
 */
function Review({ classId, quiz, readOnly }: { classId: string; quiz: Quiz; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const set = useMutation({ mutationFn: (body: { review_mode?: ReviewMode; show_rubric?: boolean }) => setReview(qc, classId, quiz.id, body) })
  const mode = set.isPending && set.variables.review_mode ? set.variables.review_mode : quiz.review_mode
  const show = set.isPending && set.variables.show_rubric !== undefined ? set.variables.show_rubric : quiz.show_rubric
  const rubric = [...quiz.items, ...quiz.pools.flatMap((p) => p.questions)].some((i) => i.has_rubric)
  return (
    <section data-testid="quiz-review-settings" aria-labelledby="quiz-review-settings-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="quiz-review-settings-heading">
        <h2 id="quiz-review-settings-title" data-testid="quiz-review-settings-title" className="text-base font-semibold">
          {t('quizzes.review.title')}
        </h2>
        <p data-testid="quiz-review-settings-hint" className="text-sm text-fg-muted">
          {t('quizzes.review.hint')}
        </p>
      </div>
      <Select
        testId="quiz-review-settings-mode"
        label={t('quizzes.review.modeLabel')}
        value={mode}
        disabled={readOnly || set.isPending}
        options={REVIEW_MODES.map((m) => ({ value: m, label: t(`quizzes.review.mode.${m}`) }))}
        onChange={(e) => set.mutate({ review_mode: e.target.value as ReviewMode })}
      />
      {(rubric || quiz.show_rubric) && (
        <Checkbox
          testId="quiz-review-settings-rubric"
          label={t('assignments.showRubric')}
          hint={t('quizzes.review.rubricHint')}
          checked={show}
          disabled={readOnly || set.isPending}
          onChange={(e) => set.mutate({ show_rubric: e.currentTarget.checked })}
        />
      )}
      {set.isError && <FormError testId="quiz-review-settings-error" message={t(errorMessageKey(set.error, QUIZ_ERRORS))} />}
    </section>
  )
}

function Extensions({ classId, quiz }: { classId: string; quiz: Quiz }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const members = useInfiniteQuery(membersQuery(classId, 'all'))
  // Every page, in turn: a class's members are bounded (an amphitheatre is a few hundred).
  const { hasNextPage, isFetchingNextPage, fetchNextPage } = members
  useEffect(() => {
    if (hasNextPage && !isFetchingNextPage) void fetchNextPage()
  }, [hasNextPage, isFetchingNextPage, fetchNextPage])
  const [member, setMember] = useState('')
  const [minutes, setMinutes] = useState('')
  const parsed = numberOf(minutes)
  const ok = parsed !== null && Number.isInteger(parsed) && parsed >= 1 && parsed <= EXTENSION_MAX
  const set = useMutation({
    mutationFn: ({ id, m }: { id: string; m: number }) => setExtension(qc, classId, quiz.id, id, m),
    onSuccess: () => {
      setMember('')
      setMinutes('')
    },
  })
  const has = new Set(quiz.extensions.map((e) => e.member_id))
  const active = (members.data?.pages.flatMap((p) => p.members) ?? []).filter((m) => m.status === 'active' && !has.has(m.id))
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (member && ok && !set.isPending) set.mutate({ id: member, m: parsed! })
  }
  return (
    <section data-testid="quiz-extensions" aria-labelledby="quiz-extensions-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6">
      <div data-testid="quiz-extensions-heading">
        <h2 id="quiz-extensions-title" data-testid="quiz-extensions-title" className="text-base font-semibold">
          {t('quizzes.extensions')}
        </h2>
        <p data-testid="quiz-extensions-hint" className="text-sm text-fg-muted">
          {t('quizzes.extensionsHint')}
        </p>
      </div>
      {quiz.extensions.length > 0 && (
        <ul data-testid="quiz-extensions-list" className="flex flex-col divide-y divide-border">
          {quiz.extensions.map((e) => {
            const id = `quiz-extension-${e.member_id}`
            return (
              <li key={e.member_id} data-testid={id} className="flex items-center gap-3 py-2">
                <span data-testid={`${id}-name`} dir="auto" className="min-w-0 flex-1 truncate text-sm">
                  {e.name}
                </span>
                <span data-testid={`${id}-minutes`} className="text-sm tabular-nums">
                  {t('quizzes.extensionValue', { minutes: e.minutes })}
                </span>
                <Button
                  testId={`${id}-remove`}
                  variant="ghost"
                  size="icon"
                  className="size-9"
                  aria-label={t('quizzes.extensionRemove', { name: e.name })}
                  onClick={() => set.mutate({ id: e.member_id, m: 0 })}
                >
                  <Icon testId={`${id}-remove-icon`} name="trash" className="size-4" />
                </Button>
              </li>
            )
          })}
        </ul>
      )}
      <form data-testid="quiz-extension-add" noValidate onSubmit={submit} className="grid gap-2 sm:grid-cols-[2fr_1fr_auto] sm:items-end">
        <Select
          testId="quiz-extension-member"
          label={t('quizzes.field.student')}
          placeholder={t('quizzes.field.studentPick')}
          value={member}
          options={active.map((m) => ({ value: m.id, label: m.display_name }))}
          onChange={(e) => setMember(e.target.value)}
        />
        <Input testId="quiz-extension-minutes" label={t('quizzes.field.minutes')} inputMode="numeric" dir="ltr" value={minutes} maxLength={3} onChange={(e) => setMinutes(e.target.value)} />
        <Button testId="quiz-extension-submit" type="submit" disabled={!member || !ok} loading={set.isPending}>
          {t('quizzes.grant')}
        </Button>
      </form>
      {set.isError && <FormError testId="quiz-extension-error" message={t(errorMessageKey(set.error, QUIZ_ERRORS))} />}
    </section>
  )
}
