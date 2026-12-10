// The class's "Sondages" tab, the professor's side (SV-T03;
// docs/specs/surveys.md): the class's surveys with their state, access and
// response counts; a new one is made blank or from a template in a dialog and
// opens in its detail (SurveyDetail), where the settings, the access mode and
// the form builder live. Read only on an archived class and under impersonation.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { Skeleton } from '../ui/Skeleton'
import { SURVEY_ERRORS, SURVEY_TITLE_MAX, classScope, createSurvey, surveysQuery, templatesQuery, type Survey } from '../workspace/surveys-api'
import { SurveyDetail } from './SurveyDetail'
import { STATE_TONE } from './survey-form'

export function SurveysTab({ classId, readOnly: archived }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const scope = classScope(classId)
  const list = useQuery(surveysQuery(scope))
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  const [openId, setOpenId] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const items = list.data?.surveys
  return (
    <section data-testid="surveys" aria-label={t('class.tab.surveys')} aria-busy={list.isFetching} className="flex flex-col gap-4">
      {openId ? (
        <SurveyDetail scope={scope} surveyId={openId} readOnly={readOnly} onBack={() => setOpenId(null)} />
      ) : (
        <>
          <div data-testid="surveys-heading" className="flex flex-wrap items-end justify-between gap-3">
            <div data-testid="surveys-heading-text" className="min-w-0">
              <h2 data-testid="surveys-title" className="text-title-root md:text-title-1">
                {t('surveys.title')}
              </h2>
              {items && items.length > 0 && (
                <p data-testid="surveys-summary" className="text-body-sm text-fg-muted md:text-body">
                  {t('surveys.summary', { count: items.length })}
                </p>
              )}
            </div>
            {!readOnly && (
              <Button testId="surveys-new" variant="dark" className="max-md:w-full" size="lg" icon="plus" onClick={() => setCreating(true)}>
                {t('surveys.new')}
              </Button>
            )}
          </div>
          {readOnly && (
            <p data-testid="surveys-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
              {t('surveys.readOnly')}
            </p>
          )}
          {list.isPending ? (
            <div data-testid="surveys-loading" aria-hidden="true" className="flex flex-col gap-3">
              {[0, 1, 2].map((i) => (
                <Skeleton key={i} testId={`surveys-loading-row-${i}`} className="h-24 rounded-2xl" />
              ))}
            </div>
          ) : list.isError ? (
            <div data-testid="surveys-failed" className="flex flex-wrap items-center gap-3">
              <FormError testId="surveys-error" message={t(errorMessageKey(list.error, SURVEY_ERRORS))} />
              <Button testId="surveys-retry" size="sm" variant="secondary" onClick={() => void list.refetch()}>
                {t('surveys.retry')}
              </Button>
            </div>
          ) : items!.length === 0 ? (
            <EmptyState
              testId="surveys-empty"
              icon="clipboardCheck"
              title={t('surveys.empty')}
              description={readOnly ? undefined : t('surveys.emptyHint')}
              action={
                readOnly ? undefined : (
                  <Button testId="surveys-empty-new" icon="plus" onClick={() => setCreating(true)}>
                    {t('surveys.new')}
                  </Button>
                )
              }
            />
          ) : (
            <ul data-testid="surveys-list" aria-label={t('surveys.listLabel')} className="flex flex-col gap-3">
              {items!.map((s) => (
                <SurveyRow key={s.id} s={s} onOpen={() => setOpenId(s.id)} />
              ))}
            </ul>
          )}
        </>
      )}
      {!readOnly && creating && (
        <NewSurvey
          classId={classId}
          onClose={() => setCreating(false)}
          onSaved={(s) => {
            setCreating(false)
            setOpenId(s.id)
          }}
        />
      )}
    </section>
  )
}

function SurveyRow({ s, onOpen }: { s: Survey; onOpen: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `surveys-s-${s.id}`
  const answers = s.counts.class + s.counts.public
  return (
    <li data-testid={id} className="list-none">
      <Card testId={`${id}-card`} variant="section" className="relative flex flex-col gap-2.5 hover:border-border-strong">
        <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
          <button type="button" data-testid={`${id}-open`} onClick={onOpen} dir="auto" className="min-h-11 min-w-0 break-words text-start text-body font-semibold hover:text-accent after:absolute after:inset-0">
            {s.title}
          </button>
          <Badge testId={`${id}-state`} tone={STATE_TONE[s.state]}>
            {t(`surveys.state.${s.state}`)}
          </Badge>
          {s.access !== 'signin' && (
            <Badge testId={`${id}-access`} tone="blue">
              {t(`surveys.access.${s.access}`)}
            </Badge>
          )}
        </div>
        <div data-testid={`${id}-meta`} className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-body-sm text-fg-secondary">
          <span data-testid={`${id}-questions`} className="inline-flex items-center gap-1.5">
            <Icon testId={`${id}-questions-icon`} name="list" className="size-3.5" />
            {t('surveys.questionsCount', { count: s.counts.questions })}
          </span>
          <span data-testid={`${id}-responses`} className="inline-flex items-center gap-1.5">
            <Icon testId={`${id}-responses-icon`} name="users" className="size-3.5" />
            {t('surveys.responsesCount', { count: answers })}
          </span>
          <span data-testid={`${id}-closes`} className="inline-flex items-center gap-1.5 tabular-nums text-fg-muted">
            <Icon testId={`${id}-closes-icon`} name="calendar" className="size-3.5" />
            {s.closes_at ? t('surveys.closesAt', { date: fmt.dateTime(s.closes_at, 'short') }) : t('surveys.noClosing')}
          </span>
          {s.anonymous && (
            <Badge testId={`${id}-anonymous`} tone="neutral">
              {t('surveys.anonymousBadge')}
            </Badge>
          )}
        </div>
      </Card>
    </li>
  )
}

/** The new survey dialog: a title and, optionally, a template (the form comes with it). */
function NewSurvey({ classId, onClose, onSaved }: { classId: string; onClose: () => void; onSaved: (s: Survey) => void }) {
  const { t, locale } = useI18n()
  const qc = useQueryClient()
  const templates = useQuery(templatesQuery(locale))
  const [title, setTitle] = useState('')
  const [template, setTemplate] = useState('')
  const chosen = templates.data?.find((x) => x.key === template)
  const save = useMutation({
    mutationFn: () =>
      createSurvey(qc, classScope(classId), {
        title: title.trim(),
        description: chosen?.description ?? '',
        thanks_message: '',
        opens_at: null,
        closes_at: null,
        anonymous: false,
        max_responses: 1,
        allow_edit: false,
        allow_draft: true,
        group_ids: [],
        reminder_hours: null,
        ...(template ? { template, locale } : {}),
      }),
    onSuccess: onSaved,
  })
  const ready = title.trim() !== ''
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !save.isPending) save.mutate()
  }
  return (
    <Dialog
      testId="surveys-form"
      open
      onClose={onClose}
      busy={save.isPending}
      size="lg"
      icon="clipboardCheck"
      title={t('surveys.form.createTitle')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="surveys-form-cancel" variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="surveys-form-submit" type="submit" form="surveys-form-fields" disabled={!ready} loading={save.isPending}>
            {t('surveys.form.create')}
          </Button>
        </>
      }
    >
      <form id="surveys-form-fields" data-testid="surveys-form-fields" noValidate onSubmit={submit} className="flex flex-col gap-3.5">
        <Input testId="surveys-form-name" label={t('surveys.form.title')} dir="auto" value={title} maxLength={SURVEY_TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />
        <Select
          testId="surveys-form-template"
          label={t('surveys.form.template')}
          hint={chosen ? `${chosen.description} (${t('surveys.questionsCount', { count: chosen.questions })})` : t('surveys.form.templateHint')}
          value={template}
          onChange={(e) => setTemplate(e.target.value)}
          options={[{ value: '', label: t('surveys.form.blank') }, ...(templates.data ?? []).map((x) => ({ value: x.key, label: x.title }))]}
        />
        {save.isError && (
          <div data-testid="surveys-form-failed">
            <FormError testId="surveys-form-error" message={t(errorMessageKey(save.error, SURVEY_ERRORS))} />
          </div>
        )}
      </form>
    </Dialog>
  )
}
