// A quiz's settings form (M3-T05, moved out of the builder page in UX8-T03): its
// window in the org's time zone, time limit, attempts and scoring, navigation,
// shuffles, grade category and rounding. The title is edited in the header
// (QuizPage). On a desktop it opens in a dialog from the settings summary; on a
// phone it is the "Réglages" tab. Once the quiz opens, only the category and a
// later close may change; once closed, only the category.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { useToast } from '../ui/toast-context'
import { gradingQuery, ROUNDINGS } from '../workspace/grading-api'
import { numberOf } from '../workspace/questions-api'
import { settingsOf } from '../workspace/quiz-settings'
import { ATTEMPTS_MAX, LIMIT_MAX, NAVIGATIONS, QUIZ_ERRORS, saveSettings, SCORING_POLICIES, type Navigation, type Quiz, type QuizSettings, type ScoringPolicy } from '../workspace/quizzes-api'

interface SettingsDraft {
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

export function QuizSettingsForm(props: { classId: string; quiz: Quiz; readOnly: boolean; bare?: boolean; onDirty: (dirty: boolean) => void; onSaved?: () => void; onCancel?: () => void }) {
  // The window is the org's wall clock: the form waits for its zone (M7-T09).
  return <WithTimeZone testId="quiz-settings">{(tz) => <SettingsFields {...props} tz={tz} />}</WithTimeZone>
}

function SettingsFields({
  classId,
  quiz,
  readOnly,
  bare = false,
  onDirty,
  onSaved,
  onCancel,
  tz,
}: {
  classId: string
  quiz: Quiz
  readOnly: boolean
  bare?: boolean
  onDirty: (dirty: boolean) => void
  onSaved?: () => void
  onCancel?: () => void
  tz: string
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const grading = useQuery(gradingQuery(classId))
  const draftOf = (q: Quiz): SettingsDraft => {
    const s = settingsOf(q, tz)
    return {
      category: s.category_id ?? '',
      opens: s.opens_at,
      closes: s.closes_at,
      limit: s.time_limit_minutes === null ? '' : String(s.time_limit_minutes),
      attempts: String(s.max_attempts),
      policy: s.scoring_policy,
      navigation: s.navigation,
      shuffleQuestions: s.shuffle_questions,
      shuffleChoices: s.shuffle_choices,
      rounding: s.score_rounding,
    }
  }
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
  // A form that goes away (the dialog closes) leaves nothing unsaved behind.
  useEffect(() => () => onDirty(false), [onDirty])
  // Once open, only the category and a later close may change; once closed, only the category.
  const rulesLocked = quiz.state === 'open' || quiz.state === 'closed'
  const save = useMutation({
    mutationFn: () => {
      const s: QuizSettings = {
        title: quiz.title,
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
      onSaved?.()
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (dirty && limitOk && attemptsOk && windowOk && !save.isPending) save.mutate()
  }
  const off = readOnly
  return (
    <form
      data-testid="quiz-settings"
      noValidate
      onSubmit={submit}
      aria-labelledby={bare ? undefined : 'quiz-settings-title'}
      aria-label={bare ? t('quizzes.settings') : undefined}
      className={bare ? 'flex flex-col gap-4' : 'flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm sm:p-6'}
    >
      {!bare && (
        <h2 id="quiz-settings-title" data-testid="quiz-settings-title" className="text-base font-semibold">
          {t('quizzes.settings')}
        </h2>
      )}
      <div data-testid="quiz-settings-fields" className="grid gap-4 sm:grid-cols-2">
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
          <Button
            testId="quiz-settings-reset"
            variant="ghost"
            disabled={save.isPending || (!dirty && !onCancel)}
            onClick={() => {
              setDraft(saved)
              onCancel?.()
            }}
          >
            {t('common.cancel')}
          </Button>
          <Button testId="quiz-settings-save" type="submit" disabled={!dirty || !limitOk || !attemptsOk || !windowOk} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </div>
      )}
    </form>
  )
}
