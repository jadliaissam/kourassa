// The class's "Exposés" tab, the professor's side (PR-T02;
// docs/specs/presentations.md): the class's presentations with their date,
// room, group, status, files and marks state; a new one is created in a
// dialog and opens in its detail (PresentationDetail), where the group, the
// mark categories, the marks, the status and the files are managed. Read
// only on an archived class and under impersonation.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Skeleton } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { wallClock } from '../workspace/attendance-api'
import {
  PRESENTATION_DESCRIPTION_MAX,
  PRESENTATION_DURATION_MAX,
  PRESENTATION_ERRORS,
  PRESENTATION_ROOM_MAX,
  PRESENTATION_TITLE_MAX,
  createPresentation,
  presentationsQuery,
  updatePresentation,
  type Presentation,
  type PresentationInput,
} from '../workspace/presentations-api'
import { PresentationDetail } from './PresentationDetail'
import { STATUS_TONE, whenText } from './presentation-shared'

export function PresentationsTab({ classId, readOnly: archived }: { classId: string; readOnly: boolean }) {
  const { t } = useI18n()
  const list = useQuery(presentationsQuery(classId))
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = archived || impersonating
  const [openId, setOpenId] = useState<string | null>(null)
  const [form, setForm] = useState<'new' | Presentation | null>(null)
  const items = list.data
  const open = items?.find((p) => p.id === openId)
  return (
    <section data-testid="presentations" aria-label={t('class.tab.presentations')} aria-busy={list.isFetching} className="flex flex-col gap-4">
      {open ? (
        <PresentationDetail classId={classId} p={open} readOnly={readOnly} onBack={() => setOpenId(null)} onEdit={() => setForm(open)} />
      ) : (
        <>
          <div data-testid="presentations-heading" className="flex flex-wrap items-end justify-between gap-3">
            <div data-testid="presentations-heading-text" className="min-w-0">
              <h2 data-testid="presentations-title" className="text-title-root md:text-title-1">
                {t('presentations.title')}
              </h2>
              {items && items.length > 0 && (
                <p data-testid="presentations-summary" className="text-body-sm text-fg-muted md:text-body">
                  {t('presentations.summary', { count: items.length })}
                </p>
              )}
            </div>
            {!readOnly && (
              <Button testId="presentations-new" variant="dark" className="max-md:w-full" size="lg" icon="plus" onClick={() => setForm('new')}>
                {t('presentations.new')}
              </Button>
            )}
          </div>
          {readOnly && (
            <p data-testid="presentations-read-only" role="status" className="rounded-xl bg-neutral-subtle px-3 py-2 text-body-sm text-fg-secondary">
              {t('presentations.readOnly')}
            </p>
          )}
          {list.isPending ? (
            <div data-testid="presentations-loading" aria-hidden="true" className="flex flex-col gap-3">
              {[0, 1, 2].map((i) => (
                <Skeleton key={i} testId={`presentations-loading-row-${i}`} className="h-24 rounded-2xl" />
              ))}
            </div>
          ) : list.isError ? (
            <div data-testid="presentations-failed" className="flex flex-wrap items-center gap-3">
              <FormError testId="presentations-error" message={t(errorMessageKey(list.error, PRESENTATION_ERRORS))} />
              <Button testId="presentations-retry" size="sm" variant="secondary" onClick={() => void list.refetch()}>
                {t('presentations.retry')}
              </Button>
            </div>
          ) : items!.length === 0 ? (
            <EmptyState
              testId="presentations-empty"
              icon="monitor"
              title={t('presentations.empty')}
              description={readOnly ? undefined : t('presentations.emptyHint')}
              action={
                readOnly ? undefined : (
                  <Button testId="presentations-empty-new" icon="plus" onClick={() => setForm('new')}>
                    {t('presentations.new')}
                  </Button>
                )
              }
            />
          ) : (
            <ul data-testid="presentations-list" aria-label={t('presentations.listLabel')} className="flex flex-col gap-3">
              {items!.map((p) => (
                <PresentationRow key={p.id} p={p} onOpen={() => setOpenId(p.id)} />
              ))}
            </ul>
          )}
        </>
      )}
      {!readOnly && form !== null && (
        <PresentationForm
          key={form === 'new' ? 'new' : form.id}
          classId={classId}
          editing={form === 'new' ? null : form}
          onClose={() => setForm(null)}
          onSaved={(p) => {
            setForm(null)
            setOpenId(p.id)
          }}
        />
      )}
    </section>
  )
}

function PresentationRow({ p, onOpen }: { p: Presentation; onOpen: () => void }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `presentations-p-${p.id}`
  const marks = p.marks_published_at ? 'published' : p.marks.length > 0 ? 'draft' : 'none'
  const shown = p.assignees.slice(0, 4)
  return (
    <li data-testid={id} className="list-none">
      <Card testId={`${id}-card`} variant="section" className="relative flex flex-col gap-2.5 hover:border-border-strong">
        <div data-testid={`${id}-head`} className="flex flex-wrap items-center gap-2">
          <button type="button" data-testid={`${id}-open`} onClick={onOpen} dir="auto" className="min-h-11 min-w-0 break-words text-start text-body font-semibold hover:text-accent after:absolute after:inset-0">
            {p.title}
          </button>
          <Badge testId={`${id}-status`} tone={STATUS_TONE[p.status]}>
            {t(`presentations.status.${p.status}`)}
          </Badge>
        </div>
        <p data-testid={`${id}-when`} className="flex items-center gap-1.5 text-caption text-fg-muted tabular-nums">
          <Icon testId={`${id}-when-icon`} name="calendar" className="size-3.5" />
          {whenText(t, fmt, p)}
        </p>
        <div data-testid={`${id}-meta`} className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-body-sm text-fg-secondary">
          <span data-testid={`${id}-group`} className="inline-flex min-w-0 items-center gap-1.5">
            {shown.length > 0 && (
              <span data-testid={`${id}-avatars`} className="flex">
                {shown.map((a, i) => (
                  <Avatar key={a.member_id} testId={`${id}-avatar-${a.member_id}`} name={a.name} toneKey={a.member_id} size={26} className={i > 0 ? 'ring-2 ring-surface -ms-2' : 'ring-2 ring-surface'} />
                ))}
              </span>
            )}
            <span data-testid={`${id}-names`} dir="auto" className="min-w-0 break-words">
              {p.assignees.length === 0 ? t('presentations.noAssignees') : p.assignees.map((a) => a.name).join(', ')}
            </span>
          </span>
          <span data-testid={`${id}-resources`} className="inline-flex items-center gap-1.5 text-fg-muted">
            <Icon testId={`${id}-resources-icon`} name="paperclip" className="size-3.5" />
            {t('presentations.resourcesCount', { count: p.resources.length })}
          </span>
          <Badge testId={`${id}-marks`} tone={marks === 'published' ? 'success' : 'neutral'}>
            {t(`presentations.marksState.${marks}`)}
          </Badge>
        </div>
      </Card>
    </li>
  )
}

/** The create and edit dialog: title, description, the org's wall clock date, duration and room. */
function PresentationForm({ classId, editing, onClose, onSaved }: { classId: string; editing: Presentation | null; onClose: () => void; onSaved: (p: Presentation) => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const tz = useTimeZone()
  const [title, setTitle] = useState(editing?.title ?? '')
  const [description, setDescription] = useState(editing?.description ?? '')
  // The date as typed; untouched (null), an edited one's date is read in the org's zone once it is known.
  const [typed, setTyped] = useState<string | null>(null)
  const when = typed ?? (editing?.scheduled_at && tz !== null ? wallClock(editing.scheduled_at, tz) : '')
  const setWhen = setTyped
  const [duration, setDuration] = useState(editing?.duration_minutes ? String(editing.duration_minutes) : '')
  const [room, setRoom] = useState(editing?.room ?? '')
  const minutes = duration.trim() === '' ? null : Number(duration)
  const durationOk = minutes === null || (Number.isInteger(minutes) && minutes >= 1 && minutes <= PRESENTATION_DURATION_MAX)
  const ready = tz !== null && title.trim() !== '' && durationOk
  const save = useMutation({
    mutationFn: () => {
      const input: PresentationInput = {
        title: title.trim(),
        description: description.trim(),
        scheduled_at: when === '' ? null : when,
        duration_minutes: minutes,
        room: room.trim() === '' ? null : room.trim(),
      }
      return editing ? updatePresentation(qc, classId, editing.id, input) : createPresentation(qc, classId, input)
    },
    onSuccess: onSaved,
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !save.isPending) save.mutate()
  }
  return (
    <Dialog
      testId="presentations-form"
      open
      onClose={onClose}
      busy={save.isPending}
      size="lg"
      icon="monitor"
      title={editing ? t('presentations.form.editTitle') : t('presentations.form.createTitle')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="presentations-form-cancel" variant="ghost" disabled={save.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId="presentations-form-submit" type="submit" form="presentations-form-fields" disabled={!ready} loading={save.isPending}>
            {editing ? t('common.save') : t('presentations.form.create')}
          </Button>
        </>
      }
    >
      <form id="presentations-form-fields" data-testid="presentations-form-fields" noValidate onSubmit={submit} className="flex flex-col gap-3.5">
        <Input testId="presentations-form-name" label={t('presentations.form.title')} dir="auto" value={title} maxLength={PRESENTATION_TITLE_MAX} onChange={(e) => setTitle(e.target.value)} />
        <Textarea
          testId="presentations-form-about"
          label={t('presentations.form.description')}
          dir="auto"
          rows={3}
          value={description}
          maxLength={PRESENTATION_DESCRIPTION_MAX}
          onChange={(e) => setDescription(e.target.value)}
        />
        {tz === null ? (
          <Skeleton testId="presentations-form-zone-loading" className="h-16 rounded-xl" />
        ) : (
          <div data-testid="presentations-form-schedule" className="grid gap-3.5 sm:grid-cols-2">
            <Input testId="presentations-form-date" type="datetime-local" label={t('presentations.form.date', { zone: tz })} hint={t('presentations.form.dateHint')} value={when} onChange={(e) => setWhen(e.target.value)} />
            <Input
              testId="presentations-form-duration"
              type="number"
              inputMode="numeric"
              min={1}
              max={PRESENTATION_DURATION_MAX}
              label={t('presentations.form.duration')}
              error={durationOk ? undefined : t('presentations.form.durationError', { max: PRESENTATION_DURATION_MAX })}
              value={duration}
              onChange={(e) => setDuration(e.target.value)}
            />
          </div>
        )}
        <Input testId="presentations-form-room" label={t('presentations.form.room')} dir="auto" value={room} maxLength={PRESENTATION_ROOM_MAX} onChange={(e) => setRoom(e.target.value)} />
        {save.isError && (
          <div data-testid="presentations-form-failed">
            <FormError testId="presentations-form-error" message={t(errorMessageKey(save.error, PRESENTATION_ERRORS))} />
          </div>
        )}
      </form>
    </Dialog>
  )
}
