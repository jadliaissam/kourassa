// The parts the class tab and the global list share (docs/plans/SURVEYS-GLOBAL.md
// §4): the list body (indicators, state filter, search, sort, the rows and the
// templates strip), a survey's row and the new survey dialog. `prefix` is the
// test id root (`surveys` for a class, `global-surveys` for the professor level).
// A class poll has no public link, so its list shows no paused filter and no
// link status.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo, useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { cn } from '../ui/cn'
import { Dialog } from '../ui/Dialog'
import { Icon, type IconName } from '../ui/Icon'
import { Input } from '../ui/Input'
import { ProgressBar } from '../ui/ProgressBar'
import { SearchField } from '../ui/SearchField'
import { SegmentedControl } from '../ui/SegmentedControl'
import { Select } from '../ui/Select'
import { StatCard, StatGrid } from '../ui/StatCard'
import { SURVEY_ERRORS, SURVEY_TITLE_MAX, createSurvey, templatesQuery, type Survey, type SurveyScope, type SurveyState } from '../workspace/surveys-api'
import { STATE_TONE, defaultValidity } from './survey-form'
import { useSurveyT } from './survey-scope'

const DAY_MS = 24 * 60 * 60 * 1000
const SOON_DAYS = 7

type Filter = 'all' | 'open' | 'draft' | 'paused' | 'closed'
type Sort = 'recent' | 'title' | 'responses'

const CLASS_FILTERS: Filter[] = ['all', 'open', 'draft', 'closed']
const GLOBAL_FILTERS: Filter[] = ['all', 'open', 'draft', 'paused', 'closed']
const SORTS: Sort[] = ['recent', 'title', 'responses']

const answersOf = (s: Survey) => s.counts.class + s.counts.public

function matches(s: Survey, f: Filter): boolean {
  switch (f) {
    case 'all':
      return true
    case 'open':
      return s.state === 'open'
    case 'draft':
      return s.state === 'draft' || s.state === 'scheduled'
    case 'paused':
      return Boolean(s.public_link?.paused)
    case 'closed':
      return s.state === 'ended' || s.state === 'closed'
  }
}

/** Open and closing within a week from now. */
function closingSoon(s: Survey, now: number): boolean {
  if (s.state !== 'open' || !s.closes_at) return false
  const end = new Date(s.closes_at).getTime()
  return end >= now && end - now <= SOON_DAYS * DAY_MS
}

const TILE: Record<SurveyState, { icon: IconName; className: string }> = {
  draft: { icon: 'pencil', className: 'bg-neutral-subtle text-fg-secondary' },
  scheduled: { icon: 'scheduled', className: 'bg-accent-subtle text-accent' },
  open: { icon: 'live', className: 'bg-success-subtle text-success-fg' },
  ended: { icon: 'clock', className: 'bg-warning-subtle text-warning-fg' },
  closed: { icon: 'lock', className: 'bg-surface-subtle text-fg-muted' },
}

/**
 * The list once it has surveys: the indicators, the toolbar (state, search,
 * sort), the rows and, when the professor can create, the templates strip.
 */
export function SurveyListBody({
  scope,
  prefix,
  items,
  canCreate,
  onOpen,
  onCreate,
}: {
  scope: SurveyScope
  prefix: string
  items: Survey[]
  canCreate: boolean
  onOpen: (id: string) => void
  onCreate: (template: string) => void
}) {
  const t = useSurveyT(scope)
  const { locale } = useI18n()
  const global = scope.kind === 'global'
  const [filter, setFilter] = useState<Filter>('all')
  const [query, setQuery] = useState('')
  const [sort, setSort] = useState<Sort>('recent')
  const [now] = useState(() => Date.now())
  const templates = useQuery({ ...templatesQuery(locale), enabled: canCreate })

  const filters = global ? GLOBAL_FILTERS : CLASS_FILTERS
  const counts = useMemo(() => Object.fromEntries(filters.map((f) => [f, items.filter((s) => matches(s, f)).length])) as Record<Filter, number>, [items, filters])
  const shown = useMemo(() => {
    const q = query.trim().toLocaleLowerCase()
    const list = items.filter((s) => matches(s, filter) && (q === '' || s.title.toLocaleLowerCase().includes(q)))
    const by: Record<Sort, (a: Survey, b: Survey) => number> = {
      recent: (a, b) => b.updated_at.localeCompare(a.updated_at),
      title: (a, b) => a.title.localeCompare(b.title, locale),
      responses: (a, b) => answersOf(b) - answersOf(a),
    }
    return [...list].sort(by[sort])
  }, [items, filter, query, sort, locale])

  const open = items.filter((s) => s.state === 'open').length
  const drafts = items.filter((s) => s.state === 'draft' || s.state === 'scheduled').length
  const responses = items.reduce((n, s) => n + answersOf(s), 0)
  const soon = items.filter((s) => closingSoon(s, now)).length

  return (
    <div data-testid={`${prefix}-body`} className="flex flex-col gap-4">
      <StatGrid testId={`${prefix}-kpis`} label={t('surveys.kpi.label')}>
        <StatCard testId={`${prefix}-kpi-open`} label={t('surveys.kpi.open')} value={open} tone={open > 0 ? 'success' : 'default'} />
        <StatCard testId={`${prefix}-kpi-drafts`} label={t('surveys.kpi.drafts')} value={drafts} />
        <StatCard testId={`${prefix}-kpi-responses`} label={t('surveys.kpi.responses')} value={responses} tone="accent" />
        <StatCard testId={`${prefix}-kpi-soon`} label={t('surveys.kpi.closingSoon')} value={soon} tone={soon > 0 ? 'warning' : 'default'} />
      </StatGrid>

      <div data-testid={`${prefix}-toolbar`} className="flex flex-wrap items-center gap-2.5">
        <SegmentedControl
          testId={`${prefix}-filter`}
          label={t('surveys.filter.label')}
          size="sm"
          className="max-md:w-full max-md:overflow-x-auto"
          options={filters.map((f) => ({ value: f, label: t(`surveys.filter.${f}`), count: { text: String(counts[f]), label: t('surveys.summary', { count: counts[f] }), tone: 'muted' as const } }))}
          value={filter}
          onChange={(v) => setFilter(v as Filter)}
        />
        <SearchField
          testId={`${prefix}-search`}
          label={t('surveys.search')}
          variant="bordered"
          value={query}
          onChange={setQuery}
          clearLabel={t('surveys.searchClear')}
          className="min-w-48 flex-1"
        />
        <div data-testid={`${prefix}-sort-wrap`} className="w-48 max-md:w-full">
          <Select
            testId={`${prefix}-sort`}
            label={t('surveys.sort.label')}
            variant="chip"
            value={sort}
            onChange={(e) => setSort(e.target.value as Sort)}
            options={SORTS.map((v) => ({ value: v, label: t(`surveys.sort.${v}`) }))}
          />
        </div>
      </div>

      {shown.length === 0 ? (
        <p data-testid={`${prefix}-no-match`} role="status" className="rounded-2xl border border-dashed border-border px-4 py-6 text-center text-body-sm text-fg-muted">
          {t('surveys.noMatch')}
        </p>
      ) : (
        <ul data-testid={`${prefix}-list`} aria-label={t('surveys.listLabel')} className="flex flex-col gap-3">
          {shown.map((s) => (
            <SurveyRow key={s.id} scope={scope} prefix={prefix} s={s} onOpen={() => onOpen(s.id)} />
          ))}
        </ul>
      )}

      {canCreate && (
        <section data-testid={`${prefix}-templates`} aria-labelledby={`${prefix}-templates-title`} className="flex flex-col gap-2.5">
          <h2 id={`${prefix}-templates-title`} data-testid={`${prefix}-templates-title`} className="text-body font-semibold">
            {t('surveys.templates.title')}
          </h2>
          <ul data-testid={`${prefix}-templates-list`} className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
            <TemplateTile prefix={prefix} id="blank" icon="plus" title={t('surveys.form.blank')} description={t('surveys.templates.blankHint')} onPick={() => onCreate('')} />
            {(templates.data ?? []).slice(0, 3).map((x) => (
              <TemplateTile
                key={x.key}
                prefix={prefix}
                id={x.key}
                icon="fileText"
                title={x.title}
                description={t('surveys.questionsCount', { count: x.questions })}
                onPick={() => onCreate(x.key)}
              />
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}

function TemplateTile({ prefix, id, icon, title, description, onPick }: { prefix: string; id: string; icon: IconName; title: string; description: string; onPick: () => void }) {
  const tid = `${prefix}-template-${id}`
  return (
    <li data-testid={tid} className="list-none">
      <button
        type="button"
        data-testid={`${tid}-pick`}
        onClick={onPick}
        className="flex h-full min-h-11 w-full items-start gap-3 rounded-2xl border border-dashed border-border bg-surface p-3.5 text-start hover:border-border-strong hover:bg-surface-subtle"
      >
        <span data-testid={`${tid}-tile`} className="grid size-9 shrink-0 place-items-center rounded-xl bg-accent-subtle text-accent">
          <Icon testId={`${tid}-icon`} name={icon} className="size-4" />
        </span>
        <span data-testid={`${tid}-text`} className="flex min-w-0 flex-col gap-0.5">
          <span data-testid={`${tid}-title`} dir="auto" className="text-body-sm font-semibold">
            {title}
          </span>
          <span data-testid={`${tid}-description`} className="text-caption text-fg-muted">
            {description}
          </span>
        </span>
      </button>
    </li>
  )
}

export function SurveyRow({ scope, prefix, s, onOpen }: { scope: SurveyScope; prefix: string; s: Survey; onOpen: () => void }) {
  const t = useSurveyT(scope)
  const fmt = useFormat()
  const global = scope.kind === 'global'
  const id = `${prefix}-s-${s.id}`
  const answers = answersOf(s)
  const link = s.public_link
  const cap = global && link && link.cap > 0 ? link.cap : null
  const tile = TILE[s.state]
  return (
    <li data-testid={id} className="list-none">
      <Card testId={`${id}-card`} variant="section" className="relative flex items-center gap-3.5 hover:border-border-strong max-sm:flex-wrap">
        <span data-testid={`${id}-tile`} aria-hidden="true" className={cn('grid size-10 shrink-0 place-items-center rounded-xl', tile.className)}>
          <Icon testId={`${id}-tile-icon`} name={tile.icon} className="size-4.5" />
        </span>
        <div data-testid={`${id}-main`} className="flex min-w-0 flex-1 flex-col gap-1.5">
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
            <span data-testid={`${id}-closes`} className="inline-flex items-center gap-1.5 tabular-nums text-fg-muted">
              <Icon testId={`${id}-closes-icon`} name="calendar" className="size-3.5" />
              {s.closes_at ? t('surveys.closesAt', { date: fmt.dateTime(s.closes_at, 'short') }) : t('surveys.noClosing')}
            </span>
            <span data-testid={`${id}-updated`} className="inline-flex items-center gap-1.5 tabular-nums text-fg-muted">
              <Icon testId={`${id}-updated-icon`} name="clock" className="size-3.5" />
              {t('surveys.updated', { date: fmt.dateTime(s.updated_at, 'short') })}
            </span>
            {!global && s.anonymous && (
              <Badge testId={`${id}-anonymous`} tone="neutral">
                {t('surveys.anonymousBadge')}
              </Badge>
            )}
          </div>
        </div>
        <div data-testid={`${id}-answers`} className="flex w-36 shrink-0 flex-col gap-1.5 max-sm:w-full">
          <span data-testid={`${id}-responses`} className="inline-flex items-center gap-1.5 text-body-sm font-semibold tabular-nums">
            <Icon testId={`${id}-responses-icon`} name="users" className="size-3.5 text-fg-muted" />
            {t('surveys.responsesCount', { count: answers })}
          </span>
          {cap !== null && (
            <ProgressBar
              testId={`${id}-cap`}
              value={Math.min(100, Math.round((answers / cap) * 100))}
              tone={answers >= cap ? 'warning' : 'accent'}
              label={t('surveys.responsesLabel')}
              valueText={t('surveys.responsesOfCap', { count: answers, cap })}
            />
          )}
        </div>
      </Card>
    </li>
  )
}

/**
 * The new survey dialog: a title and a starting point (blank or a template,
 * whose form comes with it), with a preview of what the template brings. A
 * global survey is made anonymous with the default validity date.
 */
export function NewSurvey({
  scope,
  prefix,
  initialTemplate = '',
  onClose,
  onSaved,
}: {
  scope: SurveyScope
  prefix: string
  initialTemplate?: string
  onClose: () => void
  onSaved: (s: Survey) => void
}) {
  const t = useSurveyT(scope)
  const { locale } = useI18n()
  const qc = useQueryClient()
  const global = scope.kind === 'global'
  const templates = useQuery(templatesQuery(locale))
  const [title, setTitle] = useState('')
  const [template, setTemplate] = useState(initialTemplate)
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
  const options = [
    { key: '', title: t('surveys.form.blank'), meta: t('surveys.templates.blankHint') },
    ...(templates.data ?? []).map((x) => ({ key: x.key, title: x.title, meta: t('surveys.questionsCount', { count: x.questions }) })),
  ]
  return (
    <Dialog
      testId={`${prefix}-form`}
      open
      onClose={onClose}
      busy={save.isPending}
      size="xl"
      icon="clipboardCheck"
      title={t('surveys.form.createTitle')}
      description={t('surveys.form.intro')}
      closeLabel={t('common.close')}
      footerNote={t('surveys.form.note')}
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
      <form id={`${prefix}-form-fields`} data-testid={`${prefix}-form-fields`} noValidate onSubmit={submit} className="flex flex-col gap-4">
        <Input testId={`${prefix}-form-name`} label={t('surveys.form.title')} dir="auto" value={title} maxLength={SURVEY_TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />
        <div data-testid={`${prefix}-form-start`} className="grid gap-4 md:grid-cols-[minmax(0,1fr)_15rem]">
          <div data-testid={`${prefix}-form-template-set`} className="flex min-w-0 flex-col gap-2">
            <p id={`${prefix}-form-template-label`} data-testid={`${prefix}-form-template-label`} className="text-body-sm font-semibold">
              {t('surveys.form.startFrom')}
            </p>
            <div data-testid={`${prefix}-form-template`} role="radiogroup" aria-labelledby={`${prefix}-form-template-label`} className="grid grid-cols-1 gap-2 sm:grid-cols-2">
              {options.map((o) => {
                const on = o.key === template
                const tid = `${prefix}-form-template-option-${o.key || 'blank'}`
                return (
                  <button
                    key={o.key || 'blank'}
                    type="button"
                    role="radio"
                    aria-checked={on}
                    data-testid={tid}
                    onClick={() => setTemplate(o.key)}
                    className={cn('flex min-h-11 items-start gap-2.5 rounded-xl border p-3 text-start', on ? 'border-accent bg-accent-subtle' : 'border-border bg-surface hover:border-border-strong')}
                  >
                    <Icon testId={`${tid}-icon`} name={o.key ? 'fileText' : 'plus'} className={cn('mt-0.5 size-4 shrink-0', on ? 'text-accent' : 'text-fg-muted')} />
                    <span data-testid={`${tid}-text`} className="flex min-w-0 flex-col gap-0.5">
                      <span data-testid={`${tid}-title`} dir="auto" className="text-body-sm font-semibold">
                        {o.title}
                      </span>
                      <span data-testid={`${tid}-meta`} className="text-caption text-fg-muted">
                        {o.meta}
                      </span>
                    </span>
                  </button>
                )
              })}
            </div>
          </div>
          <aside data-testid={`${prefix}-form-preview`} aria-label={t('surveys.form.preview')} className="flex flex-col gap-2 rounded-2xl bg-surface-subtle p-4">
            <p data-testid={`${prefix}-form-preview-label`} className="text-caption font-semibold text-fg-muted">
              {t('surveys.form.preview')}
            </p>
            <p data-testid={`${prefix}-form-preview-title`} dir="auto" className="break-words text-body font-semibold">
              {title.trim() || (chosen ? chosen.title : t('surveys.form.blank'))}
            </p>
            <p data-testid={`${prefix}-form-preview-description`} dir="auto" className="text-body-sm text-fg-secondary">
              {chosen ? chosen.description : t('surveys.form.blankPreview')}
            </p>
            {chosen && (
              <Badge testId={`${prefix}-form-preview-count`} tone="accent">
                {t('surveys.questionsCount', { count: chosen.questions })}
              </Badge>
            )}
          </aside>
        </div>
        {save.isError && (
          <div data-testid={`${prefix}-form-failed`}>
            <FormError testId={`${prefix}-form-error`} message={t(errorMessageKey(save.error, SURVEY_ERRORS))} />
          </div>
        )}
      </form>
    </Dialog>
  )
}
