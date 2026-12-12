// A survey's detail, the professor's side (SV-T03): a header with its state,
// open and close, its settings (a dialog), and duplicate and delete in a menu;
// then tabs for the form builder (SurveyBuilder), the access and sharing
// (SurveyAccess: a global survey's public link, or an older class poll made
// public), the results (SurveyResults, SV-T07) and the export studio.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Dialog } from '../ui/Dialog'
import { cn } from '../ui/cn'
import { Icon, type IconName } from '../ui/Icon'
import { InfoBanner } from '../ui/InfoBanner'
import { Input } from '../ui/Input'
import { Menu, MenuItem, MenuSeparator } from '../ui/Menu'
import { Skeleton } from '../ui/Skeleton'
import { Switch } from '../ui/Switch'
import { Textarea } from '../ui/Textarea'
import { useToast } from '../ui/toast-context'
import { groupsQuery } from '../workspace/class-members-api'
import {
  SURVEY_DESCRIPTION_MAX,
  SURVEY_ERRORS,
  SURVEY_THANKS_MAX,
  SURVEY_TITLE_MAX,
  closeSurvey,
  deleteSurvey,
  duplicateSurvey,
  openSurvey,
  surveyQuery,
  updateSurvey,
  type Survey,
  type SurveyScope,
} from '../workspace/surveys-api'
import { SurveyAccess } from './SurveyAccess'
import { SurveyBuilder } from './SurveyBuilder'
import { SurveyExport } from './SurveyExport'
import { SurveyResults } from './SurveyResults'
import { useSurveyT } from './survey-scope'
import { STATE_TONE, allQuestions, inputOf, toDraft } from './survey-form'

type Tab = 'form' | 'access' | 'results' | 'export'

interface Props {
  scope: SurveyScope
  surveyId: string
  readOnly: boolean
  onBack: () => void
}

export function SurveyDetail({ scope, surveyId, readOnly, onBack }: Props) {
  const t = useSurveyT(scope)
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const q = useQuery(surveyQuery(scope, surveyId))
  const [editing, setEditing] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [dirty, setDirty] = useState(false)
  const [tab, setTab] = useState<Tab>('form')
  const s = q.data
  const toggle = useMutation({
    mutationFn: (open: boolean) => (open ? openSurvey(qc, scope, surveyId) : closeSurvey(qc, scope, surveyId)),
    onSuccess: (r) => toast.push({ kind: 'success', message: t(r.status === 'open' ? 'surveys.opened' : 'surveys.closed') }),
  })
  const copy = useMutation({
    mutationFn: () => duplicateSurvey(qc, scope, surveyId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('surveys.duplicated') })
      onBack()
    },
  })
  const del = useMutation({
    mutationFn: () => deleteSurvey(qc, scope, surveyId),
    onSuccess: () => {
      toast.push({ kind: 'success', message: t('surveys.deleted') })
      onBack()
    },
  })
  const back = (
    <button type="button" data-testid="survey-back" onClick={onBack} className="inline-flex min-h-11 items-center gap-1.5 self-start text-body-sm font-medium text-accent">
      <Icon testId="survey-back-icon" name="chevronLeft" className="size-4 rtl:-scale-x-100" />
      {t('surveys.back')}
    </button>
  )
  if (q.isPending) {
    return (
      <div data-testid="survey-loading" aria-hidden="true" className="flex flex-col gap-3">
        <Skeleton testId="survey-loading-head" className="h-16 rounded-2xl" />
        <Skeleton testId="survey-loading-body" className="h-48 rounded-2xl" />
      </div>
    )
  }
  if (!s) {
    return (
      <div data-testid="survey-failed" className="flex flex-col items-start gap-3">
        {back}
        <FormError testId="survey-error" message={t(errorMessageKey(q.error, SURVEY_ERRORS))} />
        <Button testId="survey-retry" size="sm" variant="secondary" onClick={() => void q.refetch()}>
          {t('surveys.retry')}
        </Button>
      </div>
    )
  }
  const isOpen = s.status === 'open'
  const questions = s.counts.questions
  const global = scope.kind === 'global'
  // A global survey opens only with a saved validity date, and while the org allows public surveys.
  const needsValidity = global && !isOpen && !s.closes_at
  const orgOff = global && !s.public_allowed
  // A class poll answers with the student's account: no sharing. Only an older
  // poll that was made public keeps its access tab, so it can be turned back.
  const hasAccess = global || s.access !== 'signin'
  const tabs: Tab[] = hasAccess ? ['form', 'access', 'results', 'export'] : ['form', 'results', 'export']
  const current: Tab = tabs.includes(tab) ? tab : 'form'
  const tabId = (x: Tab) => (x === 'results' ? 'survey-results' : x === 'export' ? 'survey-export' : `survey-tab-${x}`)
  const tabIcon: Record<Tab, IconName> = { form: 'list', access: global ? 'share' : 'lock', results: 'stats', export: 'download' }
  const tabLabel: Record<Tab, string> = {
    form: t('surveys.tabs.form'),
    access: t('surveys.tabs.access'),
    results: t('surveys.tabs.results'),
    export: t('surveys.tabs.export'),
  }
  return (
    <div data-testid="survey" className="flex min-w-0 flex-col gap-4">
      {back}
      <div data-testid="survey-head" className="flex flex-wrap items-start justify-between gap-3">
        <div data-testid="survey-head-text" className="min-w-0 flex-1 basis-64">
          <h2 data-testid="survey-title" dir="auto" className="break-words text-title-root md:text-title-1">
            {s.title}
          </h2>
          <p data-testid="survey-line" className="mt-1 flex flex-wrap items-center gap-2 text-body-sm text-fg-muted">
            <Badge testId="survey-state" tone={STATE_TONE[s.state]}>
              {t(`surveys.state.${s.state}`)}
            </Badge>
            <span data-testid="survey-counts">{t('surveys.responsesCount', { count: s.counts.class + s.counts.public })}</span>
            <span data-testid="survey-window" className="tabular-nums">
              {s.closes_at ? t('surveys.closesAt', { date: fmt.dateTime(s.closes_at, 'short') }) : t('surveys.noClosing')}
            </span>
          </p>
          {s.description && (
            <p data-testid="survey-description" dir="auto" className="mt-2 whitespace-pre-line break-words text-body text-fg-secondary">
              {s.description}
            </p>
          )}
        </div>
        {!readOnly && (
          <div data-testid="survey-actions" className="flex flex-wrap items-center gap-2 max-md:w-full">
            <Button testId="survey-edit" variant="secondary" icon="settings" className="max-md:flex-1" onClick={() => setEditing(true)}>
              {t('surveys.settingsButton')}
            </Button>
            <Menu
              testId="survey-more"
              label={t('surveys.more')}
              trigger={<Icon testId="survey-more-icon" name="more" className="size-4.5" />}
              triggerClassName="grid size-11 place-items-center rounded-control border border-border bg-surface text-fg-secondary hover:border-border-strong"
            >
              {(close) => (
                <>
                  <MenuItem testId="survey-duplicate" icon="copy" close={close} onSelect={() => copy.mutate()}>
                    {t('surveys.duplicate')}
                  </MenuItem>
                  <MenuSeparator testId="survey-more-separator" />
                  <MenuItem testId="survey-delete" icon="trash" tone="danger" close={close} onSelect={() => setConfirming(true)}>
                    {t('common.delete')}
                  </MenuItem>
                </>
              )}
            </Menu>
            {isOpen ? (
              <Button testId="survey-close" variant="secondary" icon="stop" className="max-md:flex-1" loading={toggle.isPending} onClick={() => toggle.mutate(false)}>
                {t('surveys.close')}
              </Button>
            ) : (
              <Button testId="survey-open" variant="primary" icon="play" className="max-md:flex-1" disabled={dirty || questions === 0 || needsValidity || orgOff} loading={toggle.isPending} onClick={() => toggle.mutate(true)}>
                {s.status === 'closed' ? t('surveys.reopen') : t('surveys.open')}
              </Button>
            )}
          </div>
        )}
      </div>
      {!readOnly && !isOpen && dirty && (
        <p data-testid="survey-open-hint" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('surveys.openNeedsSave')}
        </p>
      )}
      {!readOnly && needsValidity && (
        <div data-testid="survey-open-needs-validity" role="status" className="flex flex-wrap items-center gap-2 rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          <span data-testid="survey-open-needs-validity-text">{t('gsurveys.validity.openNeeds')}</span>
          {current !== 'access' && (
            <Button testId="survey-open-needs-validity-go" variant="ghost" size="sm" icon="calendar" onClick={() => setTab('access')}>
              {t('surveys.tabs.access')}
            </Button>
          )}
        </div>
      )}
      {(toggle.isError || copy.isError) && (
        <div data-testid="survey-action-failed">
          <FormError testId="survey-action-error" message={t(errorMessageKey(toggle.error ?? copy.error, SURVEY_ERRORS))} />
        </div>
      )}
      {readOnly && (
        <p data-testid="survey-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
          {t('surveys.readOnly')}
        </p>
      )}
      <nav data-testid="survey-tabs" aria-label={t('surveys.tabs.label')} className="-mx-1 flex gap-1 overflow-x-auto border-b border-border px-1">
        {tabs.map((x) => {
          const on = x === current
          return (
            <button
              key={x}
              type="button"
              data-testid={tabId(x)}
              aria-current={on ? 'page' : undefined}
              onClick={() => setTab(x)}
              className={cn(
                '-mb-px inline-flex min-h-11 shrink-0 items-center gap-1.5 border-b-2 px-3 text-body-sm font-medium',
                on ? 'border-accent text-fg' : 'border-transparent text-fg-muted hover:text-fg',
              )}
            >
              <Icon testId={`${tabId(x)}-icon`} name={tabIcon[x]} className="size-4" />
              {tabLabel[x]}
              {x === 'form' && dirty && <span data-testid="survey-tab-form-dirty" aria-hidden="true" className="size-1.5 rounded-full bg-warning" />}
            </button>
          )
        })}
      </nav>
      {/* The builder stays mounted while another tab shows: an unsaved draft is kept. */}
      <div data-testid="survey-panel-form" hidden={current !== 'form'} className="flex min-w-0 flex-col gap-4">
        {s.locked && (
          <InfoBanner testId="survey-locked" tone="info" live="none">
            {t('surveys.locked')}
          </InfoBanner>
        )}
        <SurveyBuilder key={s.id} scope={scope} s={s} readOnly={readOnly} onDirty={setDirty} />
      </div>
      {current === 'access' && (
        <div data-testid="survey-panel-access" className="min-w-0">
          <SurveyAccess scope={scope} s={s} readOnly={readOnly} />
        </div>
      )}
      {current === 'results' && (
        <div data-testid="survey-panel-results" className="min-w-0">
          <SurveyResults scope={scope} s={s} onExport={() => setTab('export')} />
        </div>
      )}
      {current === 'export' && (
        <div data-testid="survey-panel-export" className="min-w-0">
          <SurveyExport scope={scope} s={s} readOnly={readOnly} />
        </div>
      )}
      {editing && <SettingsDialog scope={scope} s={s} onClose={() => setEditing(false)} />}
      <ConfirmModal
        testId="survey-delete-confirm"
        open={confirming}
        title={t('surveys.deleteTitle')}
        body={t('surveys.deleteBody', { title: s.title })}
        confirmLabel={t('common.delete')}
        pending={del.isPending}
        error={del.isError ? t(errorMessageKey(del.error, SURVEY_ERRORS)) : undefined}
        onConfirm={() => del.mutate()}
        onClose={() => setConfirming(false)}
      />
    </div>
  )
}

/** The settings dialog: wording, dates, anonymity, answers per student, drafts, reminder and groups. */
function SettingsDialog({ scope, s, onClose }: { scope: SurveyScope; s: Survey; onClose: () => void }) {
  const t = useSurveyT(scope)
  const qc = useQueryClient()
  const global = scope.kind === 'global'
  const groups = useQuery({ ...groupsQuery(scope.kind === 'class' ? scope.classId : ''), enabled: !global })
  const start = inputOf(s)
  const [title, setTitle] = useState(start.title)
  const [description, setDescription] = useState(start.description)
  const [thanks, setThanks] = useState(start.thanks_message)
  const [opens, setOpens] = useState(start.opens_at ?? '')
  const [closes, setCloses] = useState(start.closes_at ?? '')
  const [anonymous, setAnonymous] = useState(global ? true : s.anonymous)
  const [max, setMax] = useState(String(s.max_responses))
  const [edit, setEdit] = useState(s.allow_edit)
  const [draft, setDraft] = useState(s.allow_draft)
  const [reminder, setReminder] = useState(s.reminder_hours === null ? '' : String(s.reminder_hours))
  const [chosen, setChosen] = useState<string[]>(s.group_ids)
  const maxN = Number(max)
  const maxOk = Number.isInteger(maxN) && maxN >= 1 && maxN <= 20
  const remindN = reminder.trim() === '' ? null : Number(reminder)
  const remindOk = remindN === null || (Number.isInteger(remindN) && remindN >= 1 && remindN <= 168)
  const publicLink = s.access !== 'signin'
  const idQuestion = allQuestions(toDraft(s.form)).some((q) => q.institutional_id)
  const idBlocked = anonymous && idQuestion
  const dates = opens !== '' && closes !== '' && closes <= opens
  const missingClose = publicLink && s.status === 'open' && closes === ''
  const ready = title.trim() !== '' && (global || (maxOk && remindOk)) && !idBlocked && !dates && !missingClose
  const save = useMutation({
    mutationFn: () =>
      updateSurvey(qc, scope, s.id, {
        title: title.trim(),
        description: description.trim(),
        thanks_message: thanks.trim(),
        opens_at: opens === '' ? null : opens,
        closes_at: closes === '' ? null : closes,
        // A global survey is anonymous by construction: the server refuses any other value.
        anonymous,
        max_responses: global ? 1 : maxN,
        allow_edit: global || anonymous ? false : edit,
        allow_draft: global ? false : draft,
        group_ids: global ? [] : chosen,
        reminder_hours: global ? null : remindN,
      }),
    onSuccess: onClose,
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !save.isPending) save.mutate()
  }
  return (
    <Dialog
      testId="survey-settings"
      open
      onClose={onClose}
      busy={save.isPending}
      size="xl"
      icon="settings"
      title={t('surveys.settings.title')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="survey-settings-cancel" variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="survey-settings-submit" type="submit" form="survey-settings-fields" disabled={!ready} loading={save.isPending}>
            {t('common.save')}
          </Button>
        </>
      }
    >
      <form id="survey-settings-fields" data-testid="survey-settings-fields" noValidate onSubmit={submit} className="flex flex-col gap-3.5">
        <Input testId="survey-settings-name" label={t('surveys.form.title')} dir="auto" value={title} maxLength={SURVEY_TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />
        <Textarea
          testId="survey-settings-about"
          label={t('surveys.settings.description')}
          dir="auto"
          rows={3}
          value={description}
          maxLength={SURVEY_DESCRIPTION_MAX}
          onChange={(e) => setDescription(e.target.value)}
        />
        <Textarea testId="survey-settings-thanks" label={t('surveys.settings.thanks')} dir="auto" rows={2} value={thanks} maxLength={SURVEY_THANKS_MAX} onChange={(e) => setThanks(e.target.value)} />
        <div data-testid="survey-settings-dates" className="grid gap-3.5 sm:grid-cols-2">
          <Input
            testId="survey-settings-opens"
            type="datetime-local"
            label={t('surveys.settings.opens', { zone: s.timezone })}
            hint={t('surveys.settings.opensHint')}
            value={opens}
            onChange={(e) => setOpens(e.target.value)}
          />
          <Input
            testId="survey-settings-closes"
            type="datetime-local"
            label={t('surveys.settings.closes', { zone: s.timezone })}
            hint={publicLink ? t('surveys.settings.closesPublicHint') : undefined}
            error={dates ? t('surveys.settings.datesError') : missingClose ? t('surveys.error.closesRequired') : undefined}
            value={closes}
            onChange={(e) => setCloses(e.target.value)}
          />
        </div>
        {global ? (
          <p data-testid="survey-settings-anonymous-fixed" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
            {t('gsurveys.settings.anonymousFixed')}
          </p>
        ) : (
          <Switch
            testId="survey-settings-anonymous"
            label={t('surveys.settings.anonymous')}
            hint={s.locked ? t('surveys.settings.anonymousLocked') : t('surveys.settings.anonymousHint')}
            checked={anonymous}
            disabled={s.locked}
            onChange={(e) => setAnonymous(e.target.checked)}
          />
        )}
        {idBlocked && (
          <p data-testid="survey-settings-id-blocked" role="alert" className="rounded-lg bg-danger-subtle px-3 py-2 text-body-sm text-danger-fg">
            {t('surveys.settings.idBlocked')}
          </p>
        )}
        {!global && (
          <>
            <div data-testid="survey-settings-answers" className="grid gap-3.5 sm:grid-cols-2">
              <Input
                testId="survey-settings-max"
                type="number"
                inputMode="numeric"
                min={1}
                max={20}
                label={t('surveys.settings.max')}
                hint={t('surveys.settings.maxHint')}
                error={maxOk ? undefined : t('surveys.settings.maxError')}
                value={max}
                onChange={(e) => setMax(e.target.value)}
              />
              <Input
                testId="survey-settings-reminder"
                type="number"
                inputMode="numeric"
                min={1}
                max={168}
                label={t('surveys.settings.reminder')}
                hint={t('surveys.settings.reminderHint')}
                error={remindOk ? undefined : t('surveys.settings.reminderError')}
                value={reminder}
                onChange={(e) => setReminder(e.target.value)}
              />
            </div>
            <Switch
              testId="survey-settings-edit"
              label={t('surveys.settings.allowEdit')}
              hint={anonymous ? t('surveys.settings.allowEditAnonymous') : t('surveys.settings.allowEditHint')}
              checked={anonymous ? false : edit}
              disabled={anonymous}
              onChange={(e) => setEdit(e.target.checked)}
            />
            <Switch testId="survey-settings-draft" label={t('surveys.settings.allowDraft')} hint={t('surveys.settings.allowDraftHint')} checked={draft} onChange={(e) => setDraft(e.target.checked)} />
            {groups.data && groups.data.length > 0 && (
              <fieldset data-testid="survey-settings-groups" className="flex flex-col gap-2">
                <legend data-testid="survey-settings-groups-legend" className="text-body-sm font-semibold">
                  {t('surveys.settings.groups')}
                </legend>
                <p data-testid="survey-settings-groups-hint" className="text-caption text-fg-muted">
                  {t('surveys.settings.groupsHint')}
                </p>
                {groups.data.map((g) => (
                  <Checkbox
                    key={g.id}
                    testId={`survey-settings-group-${g.id}`}
                    label={g.name}
                    checked={chosen.includes(g.id)}
                    onChange={(e) => setChosen(e.target.checked ? [...chosen, g.id] : chosen.filter((x) => x !== g.id))}
                  />
                ))}
              </fieldset>
            )}
          </>
        )}
        {save.isError && (
          <div data-testid="survey-settings-failed">
            <FormError testId="survey-settings-error" message={t(errorMessageKey(save.error, SURVEY_ERRORS))} />
          </div>
        )}
      </form>
    </Dialog>
  )
}
