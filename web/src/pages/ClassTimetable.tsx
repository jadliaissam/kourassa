// The class's weekly timetable (M7-T06b), a section of the Présence tab: the
// slots by weekday and start, in the org's zone (named), and their add, edit
// and delete. Each save generates the planned sessions of the next 14 days
// (the server's), so the sessions list is read again and the counts shown.
// Read-only on an archived class and under impersonation (the server refuses
// both). Spec: docs/specs/attendance.md ("Timetable (M7-T06)", Web).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { INTL_EXTENSION, INTL_TAG, type Locale } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { wallClock } from '../workspace/attendance-api'
import { groupsQuery, type ClassGroup } from '../workspace/class-members-api'
import type { SchoolClass } from '../workspace/classes-api'
import {
  createSlot,
  deleteSlot,
  MAX_ROOM,
  MAX_SLOTS,
  slotEnd,
  slotError,
  timetableQuery,
  updateSlot,
  type SlotField,
  type SlotInput,
  type TimetableSlot,
} from '../workspace/timetable-api'

const WEEKDAYS = [1, 2, 3, 4, 5, 6, 7] as const

/** An ISO weekday's name (1 Monday): 2024-01-01 was a Monday. */
function weekdayName(locale: Locale, weekday: number): string {
  return new Intl.DateTimeFormat(INTL_TAG[locale] + INTL_EXTENSION, { weekday: 'long', timeZone: 'UTC' }).format(Date.UTC(2024, 0, weekday))
}

export function TimetableSection({ cls }: { cls: SchoolClass }) {
  const { t, locale } = useI18n()
  const fmt = useFormat()
  const toast = useToast()
  const queryClient = useQueryClient()
  const impersonating = Boolean(useQuery({ ...meQuery, enabled: false }).data?.impersonator_id)
  const readOnly = impersonating || cls.archived_at !== null
  const timetable = useQuery(timetableQuery(cls.id))
  const groups = useQuery(groupsQuery(cls.id)).data ?? []
  const [editing, setEditing] = useState<TimetableSlot | 'new' | null>(null)
  const [deleting, setDeleting] = useState<TimetableSlot | null>(null)
  const remove = useMutation({
    mutationFn: (slot: TimetableSlot) => deleteSlot(queryClient, cls.id, slot.id),
    onSuccess: () => {
      setDeleting(null)
      toast.push({ kind: 'success', message: t('timetable.deleted') })
    },
    onError: (err) => {
      setDeleting(null)
      toast.push({ kind: 'error', message: t(slotError(err)!.key) })
    },
  })

  const slots = [...(timetable.data?.slots ?? [])].sort((a, b) => a.weekday - b.weekday || a.starts_local.localeCompare(b.starts_local))
  const full = slots.length >= MAX_SLOTS
  const groupName = (id: string | null) => {
    if (!id) return t('attendance.wholeClass')
    const g = groups.find((x) => x.id === id)
    return g ? `${t(`students.kind.${g.kind}`)} ${g.name}` : '…'
  }
  const days = WEEKDAYS.filter((d) => slots.some((s) => s.weekday === d))

  return (
    <section data-testid="timetable" aria-labelledby="timetable-title" className="flex flex-col gap-4 rounded-2xl border border-border bg-surface p-5 shadow-sm">
      <div data-testid="timetable-head" className="flex flex-wrap items-start justify-between gap-2">
        <div data-testid="timetable-head-text" className="flex min-w-0 flex-col gap-1">
          <h2 id="timetable-title" data-testid="timetable-title" className="text-base font-semibold">
            {t('timetable.title')}
          </h2>
          {timetable.data && (
            <p data-testid="timetable-zone" className="text-sm text-fg-muted">
              {t('timetable.zone', { zone: timetable.data.timezone })}
            </p>
          )}
        </div>
        {!readOnly && (
          <Button testId="timetable-add" variant="secondary" size="sm" disabled={!timetable.data || full} aria-describedby={full ? 'timetable-full' : undefined} onClick={() => setEditing('new')}>
            <Icon testId="timetable-add-icon" name="plus" className="size-4" />
            {t('timetable.add')}
          </Button>
        )}
      </div>
      {!readOnly && full && (
        <p id="timetable-full" data-testid="timetable-full" className="text-sm text-fg-muted">
          {t('timetable.full', { max: fmt.number(MAX_SLOTS) })}
        </p>
      )}
      {timetable.isPending ? (
        <SkeletonText testId="timetable-loading" lines={2} />
      ) : timetable.isError ? (
        <FormError testId="timetable-error" message={t(errorMessageKey(timetable.error))} />
      ) : slots.length === 0 ? (
        <EmptyState testId="timetable-empty" icon="calendar" title={t('timetable.none')} description={t(readOnly ? 'timetable.noneReadOnly' : 'timetable.noneHint')} />
      ) : (
        <div data-testid="timetable-days" className="flex flex-col gap-3">
          {days.map((d) => (
            <div key={d} data-testid={`timetable-day-${d}`} className="flex flex-col gap-1">
              <h3 data-testid={`timetable-day-${d}-name`} className="text-sm font-semibold capitalize">
                {weekdayName(locale, d)}
              </h3>
              <ul data-testid={`timetable-day-${d}-list`} className="flex flex-col divide-y divide-border">
                {slots
                  .filter((s) => s.weekday === d)
                  .map((s) => (
                    <li key={s.id} data-testid={`timetable-slot-${s.id}`} className="flex flex-wrap items-center justify-between gap-2 py-2.5">
                      <div data-testid={`timetable-slot-${s.id}-text`} className="flex min-w-0 flex-col gap-0.5">
                        <p data-testid={`timetable-slot-${s.id}-when`} className="font-medium">
                          {t('timetable.when', { start: s.starts_local, end: slotEnd(s), minutes: fmt.number(s.minutes) })}
                          {' · '}
                          <span data-testid={`timetable-slot-${s.id}-group`}>{groupName(s.group_id)}</span>
                          {s.room && (
                            <>
                              {' · '}
                              <span data-testid={`timetable-slot-${s.id}-room`}>{t('timetable.room', { room: s.room })}</span>
                            </>
                          )}
                        </p>
                        <p data-testid={`timetable-slot-${s.id}-dates`} className="text-sm text-fg-muted">
                          {s.active_to
                            ? t('timetable.activeBetween', { from: fmt.date(s.active_from), to: fmt.date(s.active_to) })
                            : t('timetable.activeFrom', { from: fmt.date(s.active_from) })}
                        </p>
                      </div>
                      {!readOnly && (
                        <div data-testid={`timetable-slot-${s.id}-actions`} className="flex flex-wrap gap-2">
                          <Button testId={`timetable-slot-${s.id}-edit`} variant="secondary" size="sm" onClick={() => setEditing(s)}>
                            {t('common.edit')}
                          </Button>
                          <Button testId={`timetable-slot-${s.id}-delete`} variant="ghost" size="sm" onClick={() => setDeleting(s)}>
                            {t('common.delete')}
                          </Button>
                        </div>
                      )}
                    </li>
                  ))}
              </ul>
            </div>
          ))}
        </div>
      )}
      <ConfirmModal
        testId="timetable-delete"
        open={deleting !== null}
        title={t('timetable.deleteTitle')}
        body={t('timetable.deleteBody')}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        onConfirm={() => deleting && remove.mutate(deleting)}
        onClose={() => setDeleting(null)}
      />
      {editing && timetable.data && (
        <SlotModal
          cls={cls}
          slot={editing === 'new' ? undefined : editing}
          groups={groups}
          timeZone={timetable.data.timezone}
          onClose={() => setEditing(null)}
        />
      )}
    </section>
  )
}

interface Draft {
  weekday: string
  start: string
  minutes: string
  group: string // '' = the whole class
  room: string
  from: string
  to: string // '' = open-ended
}

/** Adds a slot (no slot) or edits one; mounted only while open, so each opening starts from the current values. */
function SlotModal({ cls, slot, groups, timeZone, onClose }: { cls: SchoolClass; slot?: TimetableSlot; groups: ClassGroup[]; timeZone: string; onClose: () => void }) {
  const { t, locale } = useI18n()
  const fmt = useFormat()
  const toast = useToast()
  const queryClient = useQueryClient()
  // The org's today: the default first day (the server's default too).
  const blank = (): Draft =>
    slot
      ? {
          weekday: String(slot.weekday),
          start: slot.starts_local,
          minutes: String(slot.minutes),
          group: slot.group_id ?? '',
          room: slot.room,
          from: slot.active_from,
          to: slot.active_to ?? '',
        }
      : { weekday: '1', start: '', minutes: String(cls.default_session_minutes), group: '', room: '', from: wallClock(new Date(), timeZone).slice(0, 10), to: '' }
  const [draft, setDraft] = useState<Draft>(blank)
  const [local, setLocal] = useState<SlotField | null>(null)
  const save = useMutation({
    mutationFn: () => {
      const full: SlotInput = {
        weekday: Number(draft.weekday),
        starts_local: draft.start,
        minutes: Number(draft.minutes),
        group_id: draft.group || null,
        room: draft.room.trim(),
        active_from: draft.from,
        active_to: draft.to || null,
      }
      if (!slot) return createSlot(queryClient, cls.id, full)
      // Only what changed (a room-only change regenerates nothing).
      const was = blank()
      const input: SlotInput = {}
      if (draft.weekday !== was.weekday) input.weekday = full.weekday
      if (draft.start !== was.start) input.starts_local = full.starts_local
      if (draft.minutes !== was.minutes) input.minutes = full.minutes
      if (draft.group !== was.group) input.group_id = full.group_id
      if (draft.room.trim() !== was.room) input.room = full.room
      if (draft.from !== was.from) input.active_from = full.active_from
      if (draft.to !== was.to) input.active_to = full.active_to
      return updateSlot(queryClient, cls.id, slot.id, input)
    },
    onSuccess: ({ created, removed }) => {
      const what = t(slot ? 'timetable.saved' : 'timetable.added')
      const counts = removed > 0 ? t('timetable.countsRemoved', { created: fmt.number(created), removed: fmt.number(removed) }) : t('timetable.counts', { created: fmt.number(created) })
      toast.push({ kind: 'success', message: `${what} ${counts}` })
      close()
    },
  })
  const err = slotError(save.error)

  function close() {
    save.reset()
    onClose()
  }

  const fieldError = (f: SlotField) => (local === f ? t(LOCAL_ERRORS[f]) : err?.field === f ? t(err.key) : undefined)

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const bad: SlotField | null = !/^([01]\d|2[0-3]):[0-5]\d$/.test(draft.start)
      ? 'starts_local'
      : !/^\d+$/.test(draft.minutes) || Number(draft.minutes) < 10 || Number(draft.minutes) > 480
        ? 'minutes'
        : [...draft.room.trim()].length > MAX_ROOM
          ? 'room'
          : !/^\d{4}-\d{2}-\d{2}$/.test(draft.from)
            ? 'active_from'
            : draft.to !== '' && draft.to < draft.from
              ? 'active_to'
              : null
    setLocal(bad)
    if (!bad && !save.isPending) save.mutate()
  }

  const groupOptions = [{ value: '', label: t('attendance.wholeClass') }, ...groups.map((g) => ({ value: g.id, label: `${t(`students.kind.${g.kind}`)} · ${g.name}` }))]
  return (
    <Modal
      testId="timetable-modal"
      open
      onClose={close}
      title={t(slot ? 'timetable.editTitle' : 'timetable.addTitle')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="timetable-modal-cancel" variant="ghost" onClick={close}>
            {t('common.cancel')}
          </Button>
          <Button testId="timetable-modal-submit" type="submit" form="timetable-form" loading={save.isPending}>
            {slot ? t('common.save') : t('timetable.add')}
          </Button>
        </>
      }
    >
      <form id="timetable-form" data-testid="timetable-form" onSubmit={submit} noValidate className="flex flex-col gap-4">
        <p data-testid="timetable-form-zone" className="text-sm text-fg-muted">
          {t('timetable.zone', { zone: timeZone })}
        </p>
        <div data-testid="timetable-form-when" className="grid gap-4 sm:grid-cols-3">
          <Select
            testId="timetable-weekday"
            label={t('timetable.weekday')}
            value={draft.weekday}
            error={fieldError('weekday')}
            onChange={(e) => setDraft({ ...draft, weekday: e.target.value })}
            options={WEEKDAYS.map((d) => ({ value: String(d), label: weekdayName(locale, d) }))}
          />
          <Input
            testId="timetable-start"
            label={t('timetable.start')}
            type="time"
            required
            value={draft.start}
            error={fieldError('starts_local')}
            onChange={(e) => setDraft({ ...draft, start: e.target.value })}
          />
          <Input
            testId="timetable-minutes"
            label={t('attendance.minutes')}
            type="number"
            inputMode="numeric"
            min={10}
            max={480}
            required
            value={draft.minutes}
            error={fieldError('minutes')}
            onChange={(e) => setDraft({ ...draft, minutes: e.target.value })}
          />
        </div>
        <div data-testid="timetable-form-where" className="grid gap-4 sm:grid-cols-2">
          <Select
            testId="timetable-group"
            label={t('attendance.group')}
            value={draft.group}
            error={fieldError('group_id')}
            onChange={(e) => setDraft({ ...draft, group: e.target.value })}
            options={groupOptions}
          />
          <Input
            testId="timetable-room"
            label={t('timetable.roomLabel')}
            hint={t('timetable.roomHint', { max: fmt.number(MAX_ROOM) })}
            value={draft.room}
            error={fieldError('room')}
            onChange={(e) => setDraft({ ...draft, room: e.target.value })}
          />
        </div>
        <div data-testid="timetable-form-dates" className="grid gap-4 sm:grid-cols-2">
          <Input
            testId="timetable-from"
            label={t('timetable.from')}
            type="date"
            required
            value={draft.from}
            error={fieldError('active_from')}
            onChange={(e) => setDraft({ ...draft, from: e.target.value })}
          />
          <Input
            testId="timetable-to"
            label={t('timetable.to')}
            hint={t('timetable.toHint')}
            type="date"
            value={draft.to}
            error={fieldError('active_to')}
            onChange={(e) => setDraft({ ...draft, to: e.target.value })}
          />
        </div>
        {err && err.field === null && <FormError testId="timetable-form-error" message={t(err.key)} />}
      </form>
    </Modal>
  )
}

const LOCAL_ERRORS = {
  weekday: 'timetable.error.weekday',
  starts_local: 'timetable.error.startsLocal',
  minutes: 'attendance.error.minutes',
  group_id: 'attendance.error.group',
  room: 'timetable.error.room',
  active_from: 'timetable.error.activeFrom',
  active_to: 'timetable.error.activeTo',
} as const
