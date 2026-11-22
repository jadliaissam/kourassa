// The class's weekly timetable (M7-T06b, UX5-T02), a card of the Présence
// tab: the slots as a week grid (Monday to Saturday, 8h to 20h, the org's
// zone named), the selected slot's details, and slot add, edit and delete.
// Each save generates the planned sessions of the next 14 days (the
// server's), so the sessions list is read again and the counts shown.
// Read-only on an archived class and under impersonation (the server refuses
// both). Spec: docs/specs/attendance.md ("Timetable (M7-T06)", Web).
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo, useState, type FormEvent } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useAttendanceReadOnly } from '../attendance/useReadOnly'
import { useI18n } from '../i18n/i18n-context'
import { INTL_EXTENSION, INTL_TAG, type Locale } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { BottomSheet } from '../ui/BottomSheet'
import { Button } from '../ui/Button'
import { Card, CardHeader } from '../ui/Card'
import { Icon } from '../ui/Icon'
import { cn } from '../ui/cn'
import { EmptyState } from '../ui/EmptyState'
import { IconButton } from '../ui/IconButton'
import { Input } from '../ui/Input'
import { Modal } from '../ui/Modal'
import { Select } from '../ui/Select'
import { SkeletonText } from '../ui/Skeleton'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { currentSessionsQuery, wallClock } from '../workspace/attendance-api'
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
/** The grid's default hours; a slot outside them widens it. */
const FIRST_HOUR = 8
const LAST_HOUR = 20
/** Drawn height of an hour, in rem (a two-hour row is 2.5rem: the mockup's 34px rows, a little taller for three lines). */
const HOUR_REM = 1.25

/** An ISO weekday's name (1 Monday): 2024-01-01 was a Monday. */
function weekdayName(locale: Locale, weekday: number, style: 'long' | 'short' = 'long'): string {
  return new Intl.DateTimeFormat(INTL_TAG[locale] + INTL_EXTENSION, { weekday: style, timeZone: 'UTC' }).format(Date.UTC(2024, 0, weekday))
}

const minutesOf = (hhmm: string) => Number(hhmm.slice(0, 2)) * 60 + Number(hhmm.slice(3, 5))

/** Side-by-side lanes for the slots of one day that overlap (a group's TD beside the whole class's lecture). */
function lanesOf(daySlots: TimetableSlot[]): Map<string, { lane: number; lanes: number }> {
  const sorted = [...daySlots].sort((a, b) => minutesOf(a.starts_local) - minutesOf(b.starts_local))
  const laneEnds: number[] = []
  const lane = new Map<string, number>()
  for (const s of sorted) {
    const start = minutesOf(s.starts_local)
    let l = laneEnds.findIndex((end) => end <= start)
    if (l < 0) l = laneEnds.length
    laneEnds[l] = start + s.minutes
    lane.set(s.id, l)
  }
  return new Map(sorted.map((s) => [s.id, { lane: lane.get(s.id)!, lanes: laneEnds.length }]))
}

export function TimetableSection({ cls }: { cls: SchoolClass }) {
  const { t, locale } = useI18n()
  const fmt = useFormat()
  const toast = useToast()
  const queryClient = useQueryClient()
  const readOnly = useAttendanceReadOnly(cls)
  const phone = useIsPhone()
  const timetable = useQuery(timetableQuery(cls.id))
  const groups = useQuery(groupsQuery(cls.id)).data ?? []
  const current = useQuery(currentSessionsQuery(cls.id)).data
  const [editing, setEditing] = useState<TimetableSlot | 'new' | null>(null)
  const [deleting, setDeleting] = useState<TimetableSlot | null>(null)
  const [pick, setPick] = useState<string | null>(null)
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

  const slots = useMemo(() => [...(timetable.data?.slots ?? [])].sort((a, b) => a.weekday - b.weekday || a.starts_local.localeCompare(b.starts_local)), [timetable.data])
  const full = slots.length >= MAX_SLOTS
  const groupName = (id: string | null) => {
    if (!id) return t('attendance.wholeClass')
    const g = groups.find((x) => x.id === id)
    return g ? `${t(`students.kind.${g.kind}`)} ${g.name}` : '…'
  }
  const days = WEEKDAYS.filter((d) => d <= 6 || slots.some((s) => s.weekday === d))
  const first = Math.min(FIRST_HOUR, ...slots.map((s) => Math.floor(minutesOf(s.starts_local) / 60)))
  const last = Math.min(24, Math.max(LAST_HOUR, ...slots.map((s) => Math.ceil((minutesOf(s.starts_local) + s.minutes) / 60))))
  const hours = Array.from({ length: Math.ceil((last - first) / 2) }, (_, i) => first + i * 2)
  const height = (last - first) * HOUR_REM
  const selected = slots.find((s) => s.id === pick) ?? slots[0]
  const generated = current && selected ? current.filter((x) => x.status === 'planned' && x.slot_id === selected.id).length : null
  const columns = `2.5rem repeat(${days.length}, minmax(0, 1fr))`

  return (
    <Card testId="timetable" as="section" variant="panel" aria-labelledby="timetable-title" className="flex flex-col gap-3">
      <CardHeader
        testId="timetable-head"
        titleId="timetable-title"
        size="lg"
        title={t('timetable.title')}
        action={
          !readOnly && (
            <Button testId="timetable-add" variant="secondary" size="sm" icon="plus" disabled={!timetable.data || full} aria-describedby={full ? 'timetable-full' : undefined} onClick={() => setEditing('new')}>
              {t('timetable.add')}
            </Button>
          )
        }
      />
      {timetable.data && (
        <p data-testid="timetable-zone" className="-mt-2 text-caption text-fg-muted">
          {t('timetable.zone', { zone: timetable.data.timezone })}
        </p>
      )}
      {!readOnly && full && (
        <p id="timetable-full" data-testid="timetable-full" className="text-body-sm text-fg-muted">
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
        <>
          {phone ? (
            <div data-testid="timetable-phone-week" role="group" aria-label={t('timetable.weekLabel')} className="grid gap-1.5" style={{ gridTemplateColumns: `repeat(${days.length}, minmax(0, 1fr))` }}>
              {days.map((d) => {
                const daySlots = slots.filter((s) => s.weekday === d)
                return (
                  <div key={d} data-testid={`timetable-day-${d}`} className="flex min-w-0 flex-col gap-1.5">
                    <span data-testid={`timetable-day-${d}-name`} className="text-center text-caption font-semibold text-fg-muted capitalize">
                      {weekdayName(locale, d, 'short')}
                    </span>
                    <ul data-testid={`timetable-day-${d}-list`} aria-label={weekdayName(locale, d)} className="flex flex-col gap-1.5">
                      {daySlots.length === 0 && <li data-testid={`timetable-day-${d}-empty`} aria-hidden="true" className="min-h-11 rounded-lg bg-surface-subtle" />}
                      {daySlots.map((s) => {
                        const on = s.id === selected?.id
                        return (
                          <li key={s.id} data-testid={`timetable-slot-${s.id}`}>
                            <button
                              type="button"
                              data-testid={`timetable-slot-${s.id}-select`}
                              aria-pressed={on}
                              aria-label={t('timetable.slotLabel', { day: weekdayName(locale, d), start: s.starts_local, end: slotEnd(s), group: groupName(s.group_id) })}
                              onClick={() => setPick(s.id)}
                              className={cn(
                                'flex min-h-11 w-full flex-col items-center justify-center rounded-lg border px-0.5 py-1 text-micro leading-tight font-semibold tabular-nums focus-visible:shadow-glow focus-visible:outline-hidden',
                                on ? 'border-accent bg-accent-subtle text-accent-fg-strong' : 'border-border bg-surface text-fg',
                              )}
                            >
                              <span data-testid={`timetable-slot-${s.id}-time`}>{s.starts_local}</span>
                              <span data-testid={`timetable-slot-${s.id}-end`}>{slotEnd(s)}</span>
                            </button>
                          </li>
                        )
                      })}
                    </ul>
                  </div>
                )
              })}
            </div>
          ) : (
          <div data-testid="timetable-scroll" className="overflow-x-auto">
            <div data-testid="timetable-week" role="group" aria-label={t('timetable.weekLabel')} className="min-w-[22rem] text-caption text-fg-muted">
              <div data-testid="timetable-week-head" className="grid" style={{ gridTemplateColumns: columns }}>
                <span data-testid="timetable-week-corner" />
                {days.map((d) => (
                  <span key={d} data-testid={`timetable-day-${d}-name`} className="pb-1.5 text-center font-semibold capitalize">
                    {weekdayName(locale, d, 'short')}
                  </span>
                ))}
              </div>
              <div data-testid="timetable-week-body" className="grid border-t border-divider" style={{ gridTemplateColumns: columns }}>
                <div data-testid="timetable-hours" aria-hidden="true" className="relative" style={{ blockSize: `${height}rem` }}>
                  {hours.map((h) => (
                    <span key={h} data-testid={`timetable-hour-${h}`} className="absolute pt-0.5 text-micro tabular-nums" style={{ insetBlockStart: `${(h - first) * HOUR_REM}rem` }}>
                      {String(h).padStart(2, '0')}:00
                    </span>
                  ))}
                </div>
                {days.map((d) => {
                  const daySlots = slots.filter((s) => s.weekday === d)
                  const lanes = lanesOf(daySlots)
                  return (
                    <ul key={d} data-testid={`timetable-day-${d}-list`} aria-label={weekdayName(locale, d)} className="relative border-s border-divider" style={{ blockSize: `${height}rem` }}>
                      {hours.map((h) => (
                        <li key={h} data-testid={`timetable-day-${d}-line-${h}`} aria-hidden="true" className="pointer-events-none absolute inset-x-0 border-b border-divider" style={{ insetBlockStart: `${(h - first) * HOUR_REM}rem`, blockSize: `${2 * HOUR_REM}rem` }} />
                      ))}
                      {daySlots.map((s) => {
                        const { lane, lanes: n } = lanes.get(s.id)!
                        const top = ((minutesOf(s.starts_local) - first * 60) / 60) * HOUR_REM
                        const on = s.id === selected?.id
                        return (
                          <li
                            key={s.id}
                            data-testid={`timetable-slot-${s.id}`}
                            className="absolute p-0.5"
                            style={{ insetBlockStart: `${top}rem`, blockSize: `${Math.max((s.minutes / 60) * HOUR_REM, 1.25)}rem`, insetInlineStart: `${(lane / n) * 100}%`, inlineSize: `${100 / n}%` }}
                          >
                            <button
                              type="button"
                              data-testid={`timetable-slot-${s.id}-select`}
                              aria-pressed={on}
                              aria-label={t('timetable.slotLabel', { day: weekdayName(locale, d), start: s.starts_local, end: slotEnd(s), group: groupName(s.group_id) })}
                              onClick={() => setPick(s.id)}
                              className={cn(
                                'block size-full overflow-hidden rounded-tile-sm border-s-3 border-accent px-1 py-0.5 text-start text-[0.625rem] leading-tight focus-visible:shadow-glow focus-visible:outline-hidden',
                                on ? 'bg-accent text-brand-fg' : 'bg-accent-subtle text-accent-fg-strong hover:bg-accent-soft-strong',
                              )}
                            >
                              <strong data-testid={`timetable-slot-${s.id}-time`} className="block tabular-nums">
                                {s.starts_local}–{slotEnd(s)}
                              </strong>
                              <span data-testid={`timetable-slot-${s.id}-label`} className="block truncate">{groupName(s.group_id)}</span>
                              {s.room && <span data-testid={`timetable-slot-${s.id}-room-label`} className="block truncate">{s.room}</span>}
                            </button>
                          </li>
                        )
                      })}
                    </ul>
                  )
                })}
              </div>
            </div>
          </div>
          )}
          {selected && (
            <div data-testid="timetable-selected" className="flex items-center gap-3 rounded-lg bg-surface-subtle p-3">
              <span data-testid="timetable-selected-bar" aria-hidden="true" className="w-1 self-stretch rounded-4xs bg-accent" />
              <div data-testid={`timetable-slot-${selected.id}-text`} className="flex min-w-0 flex-1 flex-col gap-0.5">
                <p data-testid={`timetable-slot-${selected.id}-when`} className="text-body font-semibold">
                  <span data-testid={`timetable-slot-${selected.id}-day`} className="capitalize">{weekdayName(locale, selected.weekday)}</span> · {t('timetable.when', { start: selected.starts_local, end: slotEnd(selected), minutes: fmt.number(selected.minutes) })}
                </p>
                <p data-testid={`timetable-slot-${selected.id}-meta`} className="text-caption text-fg-muted">
                  <span data-testid={`timetable-slot-${selected.id}-group`}>{groupName(selected.group_id)}</span>
                  {selected.room && (
                    <>
                      {' · '}
                      <span data-testid={`timetable-slot-${selected.id}-room`}>{t('timetable.room', { room: selected.room })}</span>
                    </>
                  )}
                  {generated !== null && generated < CAP && (
                    <>
                      {' · '}
                      <span data-testid={`timetable-slot-${selected.id}-generated`}>{t('timetable.generated', { count: generated })}</span>
                    </>
                  )}
                </p>
                <p data-testid={`timetable-slot-${selected.id}-dates`} className="text-caption text-fg-muted">
                  {selected.active_to
                    ? t('timetable.activeBetween', { from: fmt.date(selected.active_from), to: fmt.date(selected.active_to) })
                    : t('timetable.activeFrom', { from: fmt.date(selected.active_from) })}
                </p>
              </div>
              {!readOnly && phone && (
                <IconButton testId={`timetable-slot-${selected.id}-edit`} label={t('timetable.editSlot')} icon="chevronRight" mirror variant="ghost" size="lg" onClick={() => setEditing(selected)} />
              )}
              {!readOnly && !phone && (
                <div data-testid={`timetable-slot-${selected.id}-actions`} className="flex items-center gap-1.5">
                  <IconButton testId={`timetable-slot-${selected.id}-edit`} label={t('timetable.editSlot')} icon="pencil" variant="secondary" size="sm" onClick={() => setEditing(selected)} />
                  <IconButton testId={`timetable-slot-${selected.id}-delete`} label={t('timetable.deleteSlot')} icon="trash" variant="secondary" size="sm" tone="danger" onClick={() => setDeleting(selected)} />
                </div>
              )}
            </div>
          )}
        </>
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
          phone={phone}
          onDelete={(slot) => {
            setEditing(null)
            setDeleting(slot)
          }}
          onClose={() => setEditing(null)}
        />
      )}
    </Card>
  )
}

/** The sessions list holds this many at most: a count at the cap would be a lower bound. */
const CAP = 100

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
function SlotModal({ cls, slot, groups, timeZone, phone, onDelete, onClose }: { cls: SchoolClass; slot?: TimetableSlot; groups: ClassGroup[]; timeZone: string; phone: boolean; onDelete: (s: TimetableSlot) => void; onClose: () => void }) {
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
  const cancelLabel = t('common.cancel')
  const submitLabel = slot ? t('common.save') : t('timetable.add')
  const when = phone ? 'grid grid-cols-2 gap-3' : 'grid gap-4 sm:grid-cols-3'
  const pair = phone ? 'grid grid-cols-2 gap-3' : 'grid gap-4 sm:grid-cols-2'
  const weekdayError = fieldError('weekday')
  const form = (
    <form id="timetable-form" data-testid="timetable-form" onSubmit={submit} noValidate className={cn('flex flex-col', phone ? 'gap-3.5 pt-1' : 'gap-4')}>
      <p data-testid="timetable-form-zone" className="text-sm text-fg-muted">
        {t('timetable.zone', { zone: timeZone })}
      </p>
      <div data-testid="timetable-form-when" className={when}>
        {phone ? (
          <div data-testid="timetable-weekday-field" className="col-span-2 flex flex-col gap-1.5">
            <span id="timetable-weekday-label" data-testid="timetable-weekday-label" className="text-body-sm font-medium text-fg-secondary">
              {t('timetable.weekday')}
            </span>
            <div data-testid="timetable-weekday" role="radiogroup" aria-labelledby="timetable-weekday-label" aria-invalid={weekdayError ? true : undefined} className="grid grid-cols-[repeat(auto-fit,minmax(2.5rem,1fr))] gap-1.5">
              {WEEKDAYS.map((d) => {
                const on = draft.weekday === String(d)
                return (
                  <button
                    key={d}
                    type="button"
                    role="radio"
                    aria-checked={on}
                    aria-label={weekdayName(locale, d)}
                    data-testid={`timetable-weekday-${d}`}
                    onClick={() => setDraft({ ...draft, weekday: String(d) })}
                    className={cn(
                      'min-h-11 rounded-control border px-1 text-body-sm font-semibold capitalize focus-visible:shadow-glow focus-visible:outline-hidden',
                      on ? 'border-accent bg-accent-subtle text-accent-fg-strong' : 'border-border bg-surface text-fg',
                    )}
                  >
                    {weekdayName(locale, d, 'short')}
                  </button>
                )
              })}
            </div>
            {weekdayError && (
              <p data-testid="timetable-weekday-error" role="alert" className="text-body-sm text-danger-fg">
                {weekdayError}
              </p>
            )}
          </div>
        ) : (
          <Select
            testId="timetable-weekday"
            label={t('timetable.weekday')}
            value={draft.weekday}
            error={weekdayError}
            onChange={(e) => setDraft({ ...draft, weekday: e.target.value })}
            options={WEEKDAYS.map((d) => ({ value: String(d), label: weekdayName(locale, d) }))}
          />
        )}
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
      <div data-testid="timetable-form-where" className={pair}>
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
      <div data-testid="timetable-form-dates" className={pair}>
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
  )
  const title = t(slot ? 'timetable.editTitle' : 'timetable.addTitle')
  // A phone gets the artboard's bottom sheet (MobileSlot), the rest a dialog; one form and one set of rules.
  if (phone) {
    return (
      <BottomSheet
        testId="timetable-modal"
        open
        onClose={close}
        busy={save.isPending}
        title={title}
        closeLabel={t('common.close')}
        footer={
          <>
            {slot && (
              <Button testId="timetable-modal-delete" size="lg" variant="danger-outline" disabled={save.isPending} onClick={() => onDelete(slot)}>
                <Icon testId="timetable-modal-delete-icon" name="trash" size={16} />
                {t('common.delete')}
              </Button>
            )}
            <Button testId="timetable-modal-submit" size="lg" type="submit" form="timetable-form" loading={save.isPending}>
              {submitLabel}
            </Button>
          </>
        }
      >
        {form}
      </BottomSheet>
    )
  }
  return (
    <Modal
      testId="timetable-modal"
      open
      onClose={close}
      title={title}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="timetable-modal-cancel" variant="ghost" onClick={close}>
            {cancelLabel}
          </Button>
          <Button testId="timetable-modal-submit" type="submit" form="timetable-form" loading={save.isPending}>
            {submitLabel}
          </Button>
        </>
      }
    >
      {form}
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
