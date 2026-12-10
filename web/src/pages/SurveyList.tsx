// The parts the class tab and the global list share (docs/plans/SURVEYS-GLOBAL.md
// §4): a survey's row and the new survey dialog. `prefix` is the test id root
// (`surveys` for a class, `global-surveys` for the professor level).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { SURVEY_ERRORS, SURVEY_TITLE_MAX, createSurvey, templatesQuery, type Survey, type SurveyScope } from '../workspace/surveys-api'
import { STATE_TONE, defaultValidity } from './survey-form'
import { useSurveyT } from './survey-scope'

export function SurveyRow({ scope, prefix, s, onOpen }: { scope: SurveyScope; prefix: string; s: Survey; onOpen: () => void }) {
  const t = useSurveyT(scope)
  const fmt = useFormat()
  const global = scope.kind === 'global'
  const id = `${prefix}-s-${s.id}`
  const answers = s.counts.class + s.counts.public
  const link = s.public_link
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
          {!global && s.access !== 'signin' && (
            <Badge testId={`${id}-access`} tone="blue">
              {t(`surveys.access.${s.access}`)}
            </Badge>
          )}
          {global && link && (
            <Badge testId={`${id}-link`} tone={link.paused ? 'warning' : link.answering ? 'success' : 'neutral'}>
              {link.paused ? t('surveys.link.paused') : link.answering ? t('surveys.link.answering') : t('surveys.link.idle')}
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
          {!global && s.anonymous && (
            <Badge testId={`${id}-anonymous`} tone="neutral">
              {t('surveys.anonymousBadge')}
            </Badge>
          )}
        </div>
      </Card>
    </li>
  )
}

/** The new survey dialog: a title and, optionally, a template (the form comes with it). A global survey is made with the default validity date. */
export function NewSurvey({ scope, prefix, onClose, onSaved }: { scope: SurveyScope; prefix: string; onClose: () => void; onSaved: (s: Survey) => void }) {
  const t = useSurveyT(scope)
  const { locale } = useI18n()
  const qc = useQueryClient()
  const global = scope.kind === 'global'
  const templates = useQuery(templatesQuery(locale))
  const [title, setTitle] = useState('')
  const [template, setTemplate] = useState('')
  const chosen = templates.data?.find((x) => x.key === template)
  const save = useMutation({
    mutationFn: () =>
      createSurvey(qc, scope, {
        title: title.trim(),
        description: chosen?.description ?? '',
        thanks_message: '',
        opens_at: null,
        closes_at: global ? defaultValidity() : null,
        anonymous: global,
        max_responses: 1,
        allow_edit: false,
        allow_draft: !global,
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
      testId={`${prefix}-form`}
      open
      onClose={onClose}
      busy={save.isPending}
      size="lg"
      icon="clipboardCheck"
      title={t('surveys.form.createTitle')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${prefix}-form-cancel`} variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${prefix}-form-submit`} type="submit" form={`${prefix}-form-fields`} disabled={!ready} loading={save.isPending}>
            {t('surveys.form.create')}
          </Button>
        </>
      }
    >
      <form id={`${prefix}-form-fields`} data-testid={`${prefix}-form-fields`} noValidate onSubmit={submit} className="flex flex-col gap-3.5">
        <Input testId={`${prefix}-form-name`} label={t('surveys.form.title')} dir="auto" value={title} maxLength={SURVEY_TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />
        <Select
          testId={`${prefix}-form-template`}
          label={t('surveys.form.template')}
          hint={chosen ? `${chosen.description} (${t('surveys.questionsCount', { count: chosen.questions })})` : t('surveys.form.templateHint')}
          value={template}
          onChange={(e) => setTemplate(e.target.value)}
          options={[{ value: '', label: t('surveys.form.blank') }, ...(templates.data ?? []).map((x) => ({ value: x.key, label: x.title }))]}
        />
        {save.isError && (
          <div data-testid={`${prefix}-form-failed`}>
            <FormError testId={`${prefix}-form-error`} message={t(errorMessageKey(save.error, SURVEY_ERRORS))} />
          </div>
        )}
      </form>
    </Dialog>
  )
}
