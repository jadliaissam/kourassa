// A student's "Sondages" tab (SV-T04; docs/specs/surveys.md): the surveys open
// to them with their closing date and what they gave, and the form (page by
// page, all question types, a draft, a submit, an edit while the survey allows
// it). Read only on an archived class and under impersonation.
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { MY_SURVEY_ERRORS, editResponse, mySurveyQuery, saveDraft, submitResponse, type MyResponse, type StudentSurvey } from '../auth/student-surveys-api'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { InfoBanner } from '../ui/InfoBanner'
import { Skeleton } from '../ui/Skeleton'
import { SurveyRunner } from './SurveyRunner'
import { defaults, fromServer, type Answers } from './survey-answers'
import { toDraft } from './survey-form'

export function StudentSurveysTab({ classId, data: list, readOnly: archived }: { classId: string; data: UseQueryResult<StudentSurvey[]>; readOnly: boolean }) {
  const { t } = useI18n()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  const [openId, setOpenId] = useState<string | null>(null)
  const items = list.data
  return (
    <section data-testid="student-surveys" aria-label={t('class.tab.surveys')} aria-busy={list.isFetching} className="flex min-w-0 flex-col gap-4">
      {openId ? (
        <Detail classId={classId} id={openId} readOnly={readOnly} onBack={() => setOpenId(null)} />
      ) : (
        <>
          <h2 data-testid="student-surveys-title" className="text-title-root md:text-title-1">
            {t('class.tab.surveys')}
          </h2>
          {list.isPending ? (
            <div data-testid="student-surveys-loading" aria-hidden="true" className="flex flex-col gap-3">
              {[0, 1].map((i) => (
                <Skeleton key={i} testId={`student-surveys-loading-${i}`} className="h-20 rounded-xl" />
              ))}
            </div>
          ) : list.isError ? (
            <div data-testid="student-surveys-failed" className="flex flex-wrap items-center gap-3">
              <FormError testId="student-surveys-error" message={t(errorMessageKey(list.error, MY_SURVEY_ERRORS))} />
              <Button testId="student-surveys-retry" size="sm" variant="secondary" onClick={() => void list.refetch()}>
                {t('presentations.retry')}
              </Button>
            </div>
          ) : items!.length === 0 ? (
            <EmptyState testId="student-surveys-empty" icon="clipboardCheck" title={t('surveys.form.empty')} description={t('surveys.form.emptyHint')} />
          ) : (
            <ul data-testid="student-surveys-list" aria-label={t('surveys.form.listLabel')} className="flex flex-col gap-3">
              {items!.map((s) => (
                <Row key={s.id} s={s} onOpen={() => setOpenId(s.id)} />
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  )
}

function Row({ s, onOpen }: { s: StudentSurvey; onOpen: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `student-survey-${s.id}`
  return (
    <li data-testid={id} className="min-w-0">
      <Card testId={`${id}-card`} className="flex flex-col gap-2">
        <div data-testid={`${id}-head`} className="flex flex-wrap items-start justify-between gap-2">
          <button type="button" data-testid={`${id}-open`} dir="auto" onClick={onOpen} className="min-h-11 min-w-0 flex-1 basis-48 break-words text-start text-title-3 text-fg hover:underline">
            {s.title}
          </button>
          {s.submitted > 0 ? (
            <Badge testId={`${id}-status`} tone="success">
              {t('surveys.form.answered')}
            </Badge>
          ) : s.has_draft ? (
            <Badge testId={`${id}-status`} tone="warning">
              {t('surveys.form.draft')}
            </Badge>
          ) : (
            <Badge testId={`${id}-status`} tone="accent">
              {t('surveys.form.toAnswer')}
            </Badge>
          )}
        </div>
        <p data-testid={`${id}-closes`} className="flex items-center gap-1.5 text-caption text-fg-muted tabular-nums">
          <Icon testId={`${id}-closes-icon`} name="calendar" className="size-3.5" />
          {s.closes_at ? t('surveys.closesAt', { date: fmt.dateTime(s.closes_at, 'short') }) : t('surveys.noClosing')}
        </p>
        {s.anonymous && (
          <p data-testid={`${id}-anonymous`} className="text-caption text-fg-muted">
            {t('surveys.form.anonymousShort')}
          </p>
        )}
      </Card>
    </li>
  )
}

type Mode = { kind: 'new' } | { kind: 'edit'; response: MyResponse } | { kind: 'thanks'; message: string } | null

function Detail({ classId, id, readOnly, onBack }: { classId: string; id: string; readOnly: boolean; onBack: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const q = useQuery(mySurveyQuery(classId, id))
  const [mode, setMode] = useState<Mode>(null)
  const s = q.data
  const draft = useMutation({ mutationFn: (a: Answers) => saveDraft(qc, classId, id, a) })
  const submit = useMutation({ mutationFn: (a: Answers) => submitResponse(qc, classId, id, a) })
  const edit = useMutation({ mutationFn: (v: { rid: string; answers: Answers }) => editResponse(qc, classId, id, v.rid, v.answers) })

  const back = (
    <button type="button" data-testid="student-survey-back" onClick={onBack} className="inline-flex min-h-11 items-center gap-1.5 self-start text-body-sm font-medium text-accent">
      <Icon testId="student-survey-back-icon" name="chevronLeft" className="size-4 rtl:-scale-x-100" />
      {t('surveys.form.back')}
    </button>
  )
  if (q.isPending) return <Skeleton testId="student-survey-loading" className="h-40 rounded-xl" />
  if (q.isError || !s?.form) {
    return (
      <div data-testid="student-survey-failed" className="flex flex-col gap-3">
        {back}
        <FormError testId="student-survey-error" message={t(errorMessageKey(q.error, MY_SURVEY_ERRORS))} />
      </div>
    )
  }
  const form = s.form
  // A survey not answered yet opens on its form.
  const active: Mode = mode ?? (s.can_submit && s.submitted === 0 && !readOnly ? { kind: 'new' } : null)
  const notice = s.anonymous ? t('surveys.preview.anonymous') : undefined

  if (active?.kind === 'thanks') {
    return (
      <div data-testid="student-survey-done" className="flex flex-col gap-4">
        {back}
        <Card testId="student-survey-thanks" className="flex flex-col gap-2">
          <Icon testId="student-survey-thanks-icon" name="check" className="size-6 text-success-fg" />
          <h2 data-testid="student-survey-thanks-title" className="text-title-2">
            {t('surveys.form.thanks')}
          </h2>
          <p data-testid="student-survey-thanks-message" dir="auto" className="whitespace-pre-line break-words text-body text-fg-secondary">
            {active.message || s.thanks_message || t('surveys.form.thanksDefault')}
          </p>
        </Card>
      </div>
    )
  }
  if (active?.kind === 'new') {
    return (
      <div data-testid="student-survey-fill" className="flex flex-col gap-4">
        {back}
        <SurveyRunner
          key="new"
          testId="student-survey-form"
          form={form}
          title={s.title}
          description={s.description}
          notice={notice}
          initial={s.draft ? fromServer(toDraft(form), s.draft.answers) : defaults(toDraft(form))}
          timeZone={s.timezone}
          readOnly={readOnly}
          errorKeys={MY_SURVEY_ERRORS}
          submitLabel={t('surveys.form.submit')}
          onDraft={s.allow_draft ? async (a) => void (await draft.mutateAsync(a)) : undefined}
          onSubmit={async (a) => {
            const done = await submit.mutateAsync(a)
            setMode({ kind: 'thanks', message: done.thanks_message })
          }}
          onCancel={s.submitted > 0 ? () => setMode(null) : undefined}
        />
      </div>
    )
  }
  if (active?.kind === 'edit') {
    const r = active.response
    return (
      <div data-testid="student-survey-edit" className="flex flex-col gap-4">
        {back}
        <SurveyRunner
          key={r.id}
          testId="student-survey-form"
          form={form}
          title={s.title}
          description={s.description}
          initial={fromServer(toDraft(form), r.answers)}
          timeZone={s.timezone}
          readOnly={readOnly}
          errorKeys={MY_SURVEY_ERRORS}
          submitLabel={t('surveys.form.saveChanges')}
          onSubmit={async (a) => {
            const done = await edit.mutateAsync({ rid: r.id, answers: a })
            setMode({ kind: 'thanks', message: done.thanks_message })
          }}
          onCancel={() => setMode(null)}
        />
      </div>
    )
  }
  return (
    <div data-testid="student-survey" className="flex min-w-0 flex-col gap-4">
      {back}
      <div data-testid="student-survey-head" className="min-w-0">
        <h2 data-testid="student-survey-title" dir="auto" className="break-words text-title-root md:text-title-1">
          {s.title}
        </h2>
        {s.description && (
          <p data-testid="student-survey-description" dir="auto" className="mt-1 whitespace-pre-line break-words text-body text-fg-secondary">
            {s.description}
          </p>
        )}
        <p data-testid="student-survey-closes" className="mt-1 text-body-sm text-fg-muted tabular-nums">
          {s.closes_at ? t('surveys.closesAt', { date: fmt.dateTime(s.closes_at, 'short') }) : t('surveys.noClosing')}
        </p>
      </div>
      {s.anonymous && (
        <InfoBanner testId="student-survey-anonymous" tone="info" live="none">
          {t('surveys.preview.anonymous')}
        </InfoBanner>
      )}
      <p data-testid="student-survey-status" className="text-body-sm text-fg-secondary">
        {s.submitted > 0 ? t('surveys.form.youAnswered', { count: s.submitted }) : t('surveys.form.toAnswer')}
      </p>
      {s.can_submit && !readOnly && (
        <Button testId="student-survey-answer" className="self-start" onClick={() => setMode({ kind: 'new' })}>
          {s.has_draft ? t('surveys.form.continueDraft') : t('surveys.form.answerAgain')}
        </Button>
      )}
      {s.responses && s.responses.length > 0 && (
        <ul data-testid="student-survey-responses" aria-label={t('surveys.form.myResponses')} className="flex flex-col gap-2">
          {s.responses.map((r) => (
            <li key={r.id} data-testid={`student-survey-response-${r.id}`} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border px-3 py-2">
              <span data-testid={`student-survey-response-${r.id}-when`} className="text-body-sm tabular-nums">
                {t('surveys.form.sentOn', { date: fmt.dateTime(r.submitted_at, 'short') })}
              </span>
              {r.editable && !readOnly && (
                <Button testId={`student-survey-response-${r.id}-edit`} size="sm" variant="secondary" onClick={() => setMode({ kind: 'edit', response: r })}>
                  {t('surveys.form.edit')}
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
