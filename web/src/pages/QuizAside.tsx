// The builder's side panels (M3-T05, M5-T06, restyled in UX8-T03): "Avant de
// publier" (what is missing before the quiz can be published), the settings
// summary, the correction (what students see after the publication) and the
// extra time per student. On a phone each one is a tab or a banner.
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { RadioCardGroup } from '../ui/RadioCard'
import { Select } from '../ui/Select'
import { gradingQuery } from '../workspace/grading-api'
import { membersQuery } from '../workspace/class-members-api'
import { isManualKind, numberOf } from '../workspace/questions-api'
import { EXTENSION_MAX, QUIZ_ERRORS, REVIEW_MODES, setExtension, setReview, type Quiz, type ReviewMode } from '../workspace/quizzes-api'

const PANEL = 'rounded-2xl border border-border bg-surface p-4.5 shadow-sm'

/** One line of the checklist: done (green check) or to do (amber mark), with an optional action. */
function CheckRow({ id, ok, children, action }: { id: string; ok: boolean; children: ReactNode; action?: ReactNode }) {
  return (
    <li data-testid={id} data-ok={ok} className="flex items-center gap-2.5 py-2 text-body-sm">
      <span
        data-testid={`${id}-mark`}
        aria-hidden="true"
        className={cn('flex size-5 shrink-0 items-center justify-center rounded-full text-brand-fg', ok ? 'bg-success' : 'bg-warning text-micro font-extrabold')}
      >
        {ok ? <Icon testId={`${id}-mark-icon`} name="check" size={12} /> : '!'}
      </span>
      <span data-testid={`${id}-text`} className="min-w-0 flex-1">
        {children}
      </span>
      {action}
    </li>
  )
}

/**
 * "Avant de publier": read off the stored quiz (publishing acts on what is
 * stored), plus a line when a section holds unsaved changes. `onEditSettings`
 * opens the settings from the lines that need them.
 */
export function QuizChecklist({ testId = 'quiz-checklist', classId, quiz, pending, readOnly, compact = false, onEditSettings }: { testId?: string; classId: string; quiz: Quiz; pending: boolean; readOnly: boolean; compact?: boolean; onEditSettings: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const grading = useQuery(gradingQuery(classId))
  const category = grading.data?.categories.find((c) => c.id === quiz.category_id)
  const stored = [...quiz.items]
  const manual = stored.filter((i) => isManualKind(i.kind))
  const manualPoints = manual.reduce((s, i) => s + i.points, 0)
  const shortPool = quiz.pools.some((p) => p.questions.length < p.pick_count)
  const windowOk = quiz.opens_at !== null && quiz.closes_at !== null
  const link = (label: string, id: string) =>
    readOnly ? null : (
      <Button testId={id} variant="ghost" size="sm" className="text-accent" onClick={onEditSettings}>
        {label}
      </Button>
    )
  return (
    <section data-testid={testId} aria-labelledby={`${testId}-title`} className={cn('rounded-2xl border border-warning-banner-border bg-warning-banner text-warning-banner-fg', compact ? 'px-3.5 py-2' : 'p-4.5')}>
      {!compact && (
        <h2 id={`${testId}-title`} data-testid={`${testId}-title`} className="mb-1 text-title-3">
          {t('qbuild.check.title')}
        </h2>
      )}
      {compact && (
        <h2 id={`${testId}-title`} data-testid={`${testId}-title`} className="sr-only">
          {t('qbuild.check.title')}
        </h2>
      )}
      <ul data-testid={`${testId}-list`} className="flex flex-col">
        {quiz.questions > 0 ? (
          <CheckRow id={`${testId}-questions`} ok>
            {t('qbuild.check.questions', { count: quiz.questions })}
          </CheckRow>
        ) : (
          <CheckRow id={`${testId}-questions`} ok={false}>
            {t('qbuild.check.noQuestions')}
          </CheckRow>
        )}
        {shortPool && (
          <CheckRow id={`${testId}-pool`} ok={false}>
            {t('qbuild.check.pool')}
          </CheckRow>
        )}
        <CheckRow id={`${testId}-window`} ok={windowOk} action={windowOk ? undefined : link(t('qbuild.check.define'), `${testId}-window-action`)}>
          {t(windowOk ? 'qbuild.check.windowOk' : 'qbuild.check.window')}
        </CheckRow>
        <CheckRow id={`${testId}-category`} ok={category !== undefined} action={category ? undefined : link(t('qbuild.check.choose'), `${testId}-category-action`)}>
          {category ? t('qbuild.check.categoryOk', { name: category.name }) : t(compact ? 'qbuild.check.categoryShort' : 'qbuild.check.category')}
        </CheckRow>
        {manual.length > 0 && (
          <CheckRow id={`${testId}-manual`} ok>
            {t('qbuild.check.manual', { count: manual.length, points: fmt.number(manualPoints) })}
          </CheckRow>
        )}
        {pending && (
          <CheckRow id={`${testId}-unsaved`} ok={false}>
            {t('qbuild.check.unsaved')}
          </CheckRow>
        )}
      </ul>
    </section>
  )
}

function SummaryRow({ id, label, value, todo }: { id: string; label: string; value: string; todo?: boolean }) {
  return (
    <div data-testid={id} className="flex justify-between gap-3 border-t border-divider py-2.25 text-body-sm">
      <dt data-testid={`${id}-label`} className="text-fg-muted">
        {label}
      </dt>
      <dd data-testid={`${id}-value`} className={cn('text-end font-medium', todo ? 'text-todo-fg' : 'text-fg')}>
        {value}
      </dd>
    </div>
  )
}

/** The stored settings at a glance; "Modifier" opens the form. */
export function QuizSettingsSummary({ classId, quiz, readOnly, onEdit }: { classId: string; quiz: Quiz; readOnly: boolean; onEdit: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const grading = useQuery(gradingQuery(classId))
  const category = grading.data?.categories.find((c) => c.id === quiz.category_id)
  const when = (iso: string | null) => (iso ? fmt.dateTime(iso, 'short') : t('qbuild.settings.toDefine'))
  const shuffle = quiz.shuffle_questions && quiz.shuffle_choices ? 'both' : quiz.shuffle_questions ? 'questions' : quiz.shuffle_choices ? 'choices' : 'none'
  return (
    <section data-testid="quiz-summary" aria-labelledby="quiz-summary-title" className={PANEL}>
      <div data-testid="quiz-summary-heading" className="flex items-center justify-between gap-2">
        <h2 id="quiz-summary-title" data-testid="quiz-summary-title" className="text-title-3">
          {t('quizzes.settings')}
        </h2>
        {!readOnly && (
          <Button testId="quiz-settings-edit" variant="ghost" size="sm" className="text-accent" onClick={onEdit}>
            {t('qbuild.settings.edit')}
          </Button>
        )}
      </div>
      <dl data-testid="quiz-summary-list" className="mt-2">
        <SummaryRow id="quiz-summary-opens" label={t('qbuild.settings.opens')} value={when(quiz.opens_at)} todo={quiz.opens_at === null} />
        <SummaryRow id="quiz-summary-closes" label={t('qbuild.settings.closes')} value={when(quiz.closes_at)} todo={quiz.closes_at === null} />
        <SummaryRow id="quiz-summary-duration" label={t('qbuild.settings.duration')} value={quiz.time_limit_minutes === null ? t('qlist.noLimit') : t('qlist.minutes', { count: quiz.time_limit_minutes })} />
        <SummaryRow
          id="quiz-summary-attempts"
          label={t('qbuild.settings.attempts')}
          value={quiz.max_attempts === 1 ? t('qbuild.settings.single') : t('qbuild.settings.attemptsValue', { count: quiz.max_attempts, policy: t(`qbuild.settings.policy.${quiz.scoring_policy}`) })}
        />
        <SummaryRow id="quiz-summary-navigation" label={t('qbuild.settings.navigation')} value={t(`qbuild.settings.nav.${quiz.navigation}`)} />
        <SummaryRow id="quiz-summary-shuffle" label={t('qbuild.settings.shuffle')} value={t(`qbuild.settings.shuffle.${shuffle}`)} />
        <SummaryRow id="quiz-summary-category" label={t('qbuild.settings.category')} value={category ? category.name : t('qbuild.settings.none')} todo={!category} />
        <SummaryRow
          id="quiz-summary-rounding"
          label={t('qbuild.settings.rounding')}
          value={quiz.score_rounding === 0 ? t('qbuild.settings.rounding.none') : t('grading.rounding.step', { step: fmt.number(quiz.score_rounding) })}
        />
      </dl>
    </section>
  )
}

/**
 * What students see of their attempts after the publication (M5-T06): the
 * score, their answers, or their answers and the key; and, for an essay or
 * code question graded with a rubric, its detail ("Montrer la grille").
 * Saved on change, in any state of the quiz.
 */
export function QuizReview({ classId, quiz, readOnly }: { classId: string; quiz: Quiz; readOnly: boolean }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const set = useMutation({ mutationFn: (body: { review_mode?: ReviewMode; show_rubric?: boolean }) => setReview(qc, classId, quiz.id, body) })
  const mode = set.isPending && set.variables.review_mode ? set.variables.review_mode : quiz.review_mode
  const show = set.isPending && set.variables.show_rubric !== undefined ? set.variables.show_rubric : quiz.show_rubric
  const rubric = [...quiz.items, ...quiz.pools.flatMap((p) => p.questions)].some((i) => i.has_rubric)
  const off = readOnly || set.isPending
  return (
    <section data-testid="quiz-review-settings" aria-labelledby="quiz-review-settings-title" className={cn(PANEL, 'flex flex-col gap-3')}>
      <div data-testid="quiz-review-settings-heading">
        <h2 id="quiz-review-settings-title" data-testid="quiz-review-settings-title" className="text-title-3">
          {t('quizzes.review.title')}
        </h2>
        <p data-testid="quiz-review-settings-hint" className="text-caption text-fg-muted">
          {t('qbuild.review.hint')}
        </p>
      </div>
      <RadioCardGroup
        testId="quiz-review-settings-mode"
        legend={t('quizzes.review.modeLabel')}
        hideLegend
        name="quiz-review-mode"
        value={mode}
        onChange={(v) => set.mutate({ review_mode: v as ReviewMode })}
        options={REVIEW_MODES.map((m) => ({ value: m, title: t(`qbuild.review.${m}`), description: t(`qbuild.review.${m}Hint`), disabled: off }))}
      />
      {(rubric || quiz.show_rubric) && (
        <Checkbox
          testId="quiz-review-settings-rubric"
          label={t('assignments.showRubric')}
          hint={t('quizzes.review.rubricHint')}
          checked={show}
          disabled={off}
          onChange={(e) => set.mutate({ show_rubric: e.currentTarget.checked })}
        />
      )}
      {set.isError && <FormError testId="quiz-review-settings-error" message={t(errorMessageKey(set.error, QUIZ_ERRORS))} />}
    </section>
  )
}

/** Extra time for a student: their time limit and start deadline are extended, even past the closing. */
export function QuizExtensions({ classId, quiz }: { classId: string; quiz: Quiz }) {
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
    <section data-testid="quiz-extensions" aria-labelledby="quiz-extensions-title" className={cn(PANEL, 'flex flex-col gap-3')}>
      <div data-testid="quiz-extensions-heading">
        <h2 id="quiz-extensions-title" data-testid="quiz-extensions-title" className="text-title-3">
          {t('quizzes.extensions')}
        </h2>
        <p data-testid="quiz-extensions-hint" className="text-caption text-fg-muted">
          {t('qbuild.ext.hint')}
        </p>
      </div>
      {quiz.extensions.length > 0 && (
        <ul data-testid="quiz-extensions-list" className="flex flex-col gap-2">
          {quiz.extensions.map((e) => {
            const id = `quiz-extension-${e.member_id}`
            return (
              <li key={e.member_id} data-testid={id} className="flex items-center gap-2.5 rounded-xl bg-canvas p-2.5">
                <Avatar testId={`${id}-avatar`} name={e.name} toneKey={e.member_id} size={30} />
                <span data-testid={`${id}-name`} dir="auto" className="min-w-0 flex-1 truncate text-body-sm font-semibold">
                  {e.name}
                </span>
                <Badge testId={`${id}-minutes`} tone="accent">
                  {t('quizzes.extensionValue', { minutes: e.minutes })}
                </Badge>
                <IconButton testId={`${id}-remove`} label={t('quizzes.extensionRemove', { name: e.name })} icon="close" size="sm" onClick={() => set.mutate({ id: e.member_id, m: 0 })} />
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
        <Input testId="quiz-extension-minutes" label={t('quizzes.field.minutes')} placeholder={t('qbuild.ext.minutes')} inputMode="numeric" dir="ltr" value={minutes} maxLength={3} onChange={(e) => setMinutes(e.target.value)} />
        <Button testId="quiz-extension-submit" type="submit" disabled={!member || !ok} loading={set.isPending}>
          {t('quizzes.grant')}
        </Button>
      </form>
      {set.isError && <FormError testId="quiz-extension-error" message={t(errorMessageKey(set.error, QUIZ_ERRORS))} />}
    </section>
  )
}
