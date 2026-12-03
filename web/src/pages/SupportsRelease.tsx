// What the students see, set in one click for a section or chapter on the
// Supports screen (M2-T06, M10-T06b, UX6-T02, redesigned in UX6-T05 after the
// SupportsV2 artboard): a three-way switch (visible now, schedule, hidden), the
// schedule popover (quick dates, a date and time in the org's zone, or "after
// an item") and the undo toast. A phone gets the schedule form in a bottom
// sheet. Test ids: `materials-node-<id>-vis-*` and `-sched-*`.
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { zonedDayStart } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Icon } from '../ui/Icon'
import { Input } from '../ui/Input'
import { Select } from '../ui/Select'
import { SegmentedControl } from '../ui/SegmentedControl'
import { useToast } from '../ui/toast-context'
import { useIsPhone } from '../ui/useIsPhone'
import { wallClock } from '../workspace/attendance-api'
import { setRelease, type Prerequisite, type ReleaseInput, type SupportsNode } from '../workspace/materials-api'
import { quickPicks, RELEASE_ERRORS } from './supports-release'

const SupportsSheet = lazy(() => import('./SupportsSheet'))

/** The release of a node as the input that would save it again (for the undo). */
function inputOf(node: SupportsNode, timeZone: string): ReleaseInput {
  const r = node.release
  return { mode: r.mode, date: r.opens_at ? wallClock(r.opens_at, timeZone) : undefined, prerequisite: r.prerequisite_item_id ?? undefined }
}

/** A local `YYYY-MM-DDTHH:MM` of the org's zone, as the instant to format. */
function instantOf(wall: string, timeZone: string): Date | undefined {
  const [day, time = '00:00'] = wall.split('T')
  const start = day ? zonedDayStart(day, timeZone) : undefined
  const [h = 0, m = 0] = time.split(':').map(Number)
  return start ? new Date(start.getTime() + (h * 60 + m) * 60_000) : undefined
}

/** Saves a node's release, tells what changed and offers to undo it with the same PUT. */
function useReleaseSetter(classId: string, node: SupportsNode, timeZone: string) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const kids = (node.chapters?.length ?? 0) + node.items.length + (node.chapters ?? []).reduce((n, c) => n + c.items.length, 0) > 0
  const save = useMutation({
    // `previous` is read before the save: the refetch it waits for replaces `node` by the new state.
    mutationFn: (v: { input: ReleaseInput; previous: ReleaseInput; prerequisiteTitle?: string; toastError: boolean }) => setRelease(qc, classId, node.id, v.input),
    onSuccess: (_out, v) => {
      const previous = v.previous
      const all = kids && v.input.mode !== 'visible'
      const mode = v.input.mode
      const when = v.input.date ? instantOf(v.input.date, timeZone) : undefined
      const message = t(`materials.toast.${mode}${all ? 'All' : ''}` as 'materials.toast.visible', {
        title: node.title,
        date: when ? fmt.dateTime(when) : '',
        item: v.prerequisiteTitle ?? '',
      })
      toast.push({
        kind: 'success',
        message,
        action: {
          label: t('common.cancel'),
          onClick: () => {
            void setRelease(qc, classId, node.id, previous).then(
              () => toast.push({ kind: 'info', message: t('materials.toast.undone') }),
              (err: unknown) => toast.push({ kind: 'error', message: t(errorMessageKey(err, RELEASE_ERRORS)) }),
            )
          },
        },
      })
    },
    onError: (err, v) => {
      // The schedule form shows its own error and stays open; a click on the switch says it in a toast.
      if (v.toastError) toast.push({ kind: 'error', message: t(errorMessageKey(err, RELEASE_ERRORS)) })
    },
  })
  return save
}

interface VisibilityControlProps {
  classId: string
  node: SupportsNode
  isSection: boolean
  timeZone: string
  readOnly: boolean
  prerequisites: Prerequisite[]
}

const SEG_ON = {
  visible: 'bg-success-subtle text-success-fg ring-1 ring-inset ring-success',
  scheduled: 'bg-warning-subtle text-warning-fg ring-1 ring-inset ring-warning',
  hidden: 'bg-neutral-subtle text-fg ring-1 ring-inset ring-border-strong',
} as const

/** The three-way switch of a section or chapter, with its schedule popover (a bottom sheet on a phone). */
export function VisibilityControl({ classId, node, isSection, timeZone, readOnly, prerequisites }: VisibilityControlProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const phone = useIsPhone()
  const id = `materials-node-${node.id}`
  const [open, setOpen] = useState(false)
  const save = useReleaseSetter(classId, node, timeZone)
  const wrap = useRef<HTMLDivElement>(null)
  const mode = node.release.mode
  const on = mode === 'visible' ? 'visible' : mode === 'hidden' ? 'hidden' : 'scheduled'
  // The date of a node that opens on one, or of an after-item rule with a "not before".
  const schedTip =
    mode === 'scheduled' && node.release.opens_at
      ? t('materials.vis.scheduledEdit', { date: fmt.dateTime(node.release.opens_at) })
      : mode === 'after_item'
        ? t('materials.vis.afterItemEdit')
        : t('materials.vis.schedule')

  // The desktop popover closes on a click outside it and on Escape (the phone's sheet closes itself).
  useEffect(() => {
    if (!open || phone) return
    const away = (e: PointerEvent) => {
      if (wrap.current && !wrap.current.contains(e.target as Node)) setOpen(false)
    }
    const esc = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    document.addEventListener('pointerdown', away)
    document.addEventListener('keydown', esc)
    return () => {
      document.removeEventListener('pointerdown', away)
      document.removeEventListener('keydown', esc)
    }
  }, [open, phone])

  const set = (next: 'visible' | 'hidden') => {
    if (mode === next || save.isPending) return
    setOpen(false)
    save.reset()
    save.mutate({ input: { mode: next }, previous: inputOf(node, timeZone), toastError: true })
  }
  const submit = (input: ReleaseInput, prerequisiteTitle?: string) => {
    save.mutate(
      { input, previous: inputOf(node, timeZone), prerequisiteTitle, toastError: false },
      { onSuccess: () => setOpen(false) },
    )
  }
  const cell = 'flex h-8 w-9 items-center justify-center rounded-lg text-fg-muted transition-colors enabled:hover:text-fg disabled:opacity-50 motion-reduce:transition-none max-md:h-10 max-md:w-11'
  const panel = (
    <SchedulePanel
      key={`${node.id}:${mode}:${node.release.opens_at ?? ''}:${node.release.prerequisite_item_id ?? ''}`}
      node={node}
      timeZone={timeZone}
      prerequisites={prerequisites}
      pending={save.isPending}
      error={save.isError ? t(errorMessageKey(save.error, RELEASE_ERRORS)) : undefined}
      onSubmit={submit}
      onCancel={() => setOpen(false)}
    />
  )
  return (
    <div ref={wrap} data-testid={`${id}-vis`} className="relative">
      <div data-testid={`${id}-vis-group`} role="group" aria-label={t(isSection ? 'materials.vis.section' : 'materials.vis.chapter')} className="inline-flex gap-0.5 rounded-xl bg-surface-muted p-0.75">
        <button
          type="button"
          data-testid={`${id}-vis-visible`}
          title={t('materials.vis.visible')}
          aria-label={t('materials.vis.visible')}
          aria-pressed={on === 'visible'}
          disabled={readOnly}
          onClick={() => set('visible')}
          className={cn(cell, on === 'visible' && SEG_ON.visible)}
        >
          <Icon testId={`${id}-vis-visible-icon`} name="eye" size={17} />
        </button>
        <button
          type="button"
          data-testid={`${id}-vis-scheduled`}
          title={schedTip}
          aria-label={schedTip}
          aria-pressed={on === 'scheduled'}
          aria-expanded={open}
          disabled={readOnly}
          onClick={() => {
            save.reset()
            setOpen((v) => !v)
          }}
          className={cn(cell, on === 'scheduled' && SEG_ON.scheduled)}
        >
          <Icon testId={`${id}-vis-scheduled-icon`} name="clock" size={17} />
        </button>
        <button
          type="button"
          data-testid={`${id}-vis-hidden`}
          title={t('materials.vis.hidden')}
          aria-label={t('materials.vis.hidden')}
          aria-pressed={on === 'hidden'}
          disabled={readOnly}
          onClick={() => set('hidden')}
          className={cn(cell, on === 'hidden' && SEG_ON.hidden)}
        >
          <Icon testId={`${id}-vis-hidden-icon`} name="eyeOff" size={17} />
        </button>
      </div>
      {open && !phone && (
        <div data-testid={`${id}-sched`} role="dialog" aria-label={t('materials.sched.title')} className="absolute end-0 top-full z-40 mt-2.5 w-80 max-w-[calc(100vw-2rem)] animate-pop-in rounded-2xl border border-border bg-surface p-4 shadow-lg motion-reduce:animate-none">
          {panel}
        </div>
      )}
      {open && phone && (
        <Suspense fallback={null}>
          <SupportsSheet testId={`${id}-sched`} title={node.title} onClose={() => setOpen(false)}>
            {panel}
          </SupportsSheet>
        </Suspense>
      )}
    </div>
  )
}

interface SchedulePanelProps {
  node: SupportsNode
  timeZone: string
  prerequisites: Prerequisite[]
  pending: boolean
  error?: string
  onSubmit: (input: ReleaseInput, prerequisiteTitle?: string) => void
  onCancel: () => void
}

/** The schedule form: a date and time (quick picks), or "after an item" with an optional "not before". */
export function SchedulePanel({ node, timeZone, prerequisites, pending, error, onSubmit, onCancel }: SchedulePanelProps) {
  const { t } = useI18n()
  const id = `materials-node-${node.id}-sched`
  const r = node.release
  const saved = r.opens_at ? wallClock(r.opens_at, timeZone) : ''
  const picks = quickPicks(wallClock(new Date(), timeZone).slice(0, 10))
  const [tab, setTab] = useState<'date' | 'after'>(r.mode === 'after_item' ? 'after' : 'date')
  // A scheduled date never becomes an after-item "not before", and the other way round.
  const [date, setDate] = useState(r.mode === 'scheduled' && saved ? saved.slice(0, 10) : picks[0]!.date)
  const [time, setTime] = useState(r.mode === 'scheduled' && saved ? saved.slice(11) : picks[0]!.time)
  const [notBefore, setNotBefore] = useState(r.mode === 'after_item' ? saved : '')
  const [prereq, setPrereq] = useState(r.prerequisite_item_id ?? '')
  const options = prerequisites.map((p) => ({ value: p.id, label: p.title, group: p.group as string | undefined }))
  // The saved prerequisite stays choosable even if its section is not listed now.
  if (r.prerequisite_item_id && !options.some((o) => o.value === r.prerequisite_item_id)) {
    options.unshift({ value: r.prerequisite_item_id, label: r.prerequisite_title ?? '', group: undefined })
  }
  const ready = tab === 'date' ? Boolean(date && time) : Boolean(prereq)
  const confirm = () => {
    if (tab === 'date') onSubmit({ mode: 'scheduled', date: `${date}T${time}` })
    else onSubmit({ mode: 'after_item', prerequisite: prereq, date: notBefore }, options.find((o) => o.value === prereq)?.label)
  }
  return (
    <div data-testid={`${id}-panel`} className="flex flex-col gap-3">
      <div data-testid={`${id}-head`} className="flex items-center gap-2 text-heading text-fg">
        <Icon testId={`${id}-head-icon`} name="clock" size={18} className="text-warning" />
        <span data-testid={`${id}-title`}>{t('materials.sched.title')}</span>
      </div>
      <p data-testid={`${id}-hint`} dir="auto" className="text-body-sm text-fg-secondary">
        {t('materials.sched.hint', { title: node.title })}
      </p>
      <SegmentedControl
        testId={`${id}-mode`}
        label={t('materials.sched.mode')}
        size="sm"
        fill
        options={[
          { value: 'date', label: t('materials.sched.byDate') },
          { value: 'after', label: t('materials.mode.afterItem') },
        ]}
        value={tab}
        onChange={(v) => setTab(v as 'date' | 'after')}
      />
      {tab === 'date' ? (
        <>
          <div data-testid={`${id}-quick`} className="flex flex-wrap gap-1.5">
            {picks.map((q) => {
              const picked = date === q.date && time === q.time
              return (
                <button
                  key={q.key}
                  type="button"
                  data-testid={`${id}-quick-${q.key}`}
                  aria-pressed={picked}
                  onClick={() => {
                    setDate(q.date)
                    setTime(q.time)
                  }}
                  className={cn(
                    'min-h-8 rounded-full border px-3 text-caption font-medium transition-colors motion-reduce:transition-none max-md:min-h-10',
                    picked ? 'border-warning bg-warning-subtle text-warning-fg' : 'border-border bg-surface text-fg-secondary hover:border-border-strong',
                  )}
                >
                  {t(`materials.sched.quick.${q.key}` as 'materials.sched.quick.tomorrow')}
                </button>
              )
            })}
          </div>
          <div data-testid={`${id}-fields`} className="grid grid-cols-[minmax(0,1fr)_7rem] gap-2">
            <Input testId={`${id}-date`} label={t('materials.sched.date')} type="date" value={date} onChange={(e) => setDate(e.target.value)} />
            <Input testId={`${id}-time`} label={t('materials.sched.time')} type="time" value={time} onChange={(e) => setTime(e.target.value)} />
          </div>
          <p data-testid={`${id}-zone`} className="text-caption text-fg-muted">
            {t('materials.sched.zone', { zone: timeZone })}
          </p>
        </>
      ) : (
        <>
          <Select
            testId={`${id}-prerequisite`}
            label={t('materials.prerequisite')}
            value={prereq}
            disabled={pending}
            placeholder={t('materials.prerequisite.placeholder')}
            hint={options.length === 0 ? t('materials.prerequisite.none') : undefined}
            onChange={(e) => setPrereq(e.target.value)}
            options={options}
          />
          <Input testId={`${id}-notbefore`} label={t('materials.notBefore', { zone: timeZone })} type="datetime-local" value={notBefore} disabled={pending} onChange={(e) => setNotBefore(e.target.value)} />
        </>
      )}
      {error && <FormError testId={`${id}-error`} message={error} />}
      <div data-testid={`${id}-actions`} className="flex justify-end gap-2">
        <Button testId={`${id}-cancel`} size="sm" variant="secondary" disabled={pending} onClick={onCancel}>
          {t('common.cancel')}
        </Button>
        <Button testId={`${id}-confirm`} size="sm" disabled={!ready} loading={pending} onClick={confirm}>
          {t(tab === 'date' ? 'materials.sched.confirm' : 'common.save')}
        </Button>
      </div>
    </div>
  )
}
