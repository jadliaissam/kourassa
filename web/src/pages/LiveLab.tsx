// The live lab's room (UX10-T04: LiveLab, MLiveLab), the parts a lab page draws
// while a live lab is open: the KPIs (each released exercise's answers and
// median time, the help queue, the inactive students), the room (one card per
// student, one cell per exercise: handed in, typing, nothing, locked), and the
// side panels (the course of the lab with its next release and the automatic
// threshold, the help queue with "Je viens", the note on what follows). The
// header's message to the room and the projector link live here too. The
// data: the progress grid (LabPage), the room read and its tools
// (workspace/lab-live-api.ts). Spec: docs/specs/labs.md "Live lab tools".
import { useMutation, useQueryClient, type UseQueryResult } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { memo, useEffect, useState } from 'react'
import { FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { useFormat } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { Checkbox } from '../ui/Checkbox'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Modal } from '../ui/Modal'
import { ProgressBar } from '../ui/ProgressBar'
import { RoomCard, RoomCell } from '../ui/RoomCard'
import { Select } from '../ui/Select'
import { Skeleton } from '../ui/Skeleton'
import { StatCard, StatGrid } from '../ui/StatCard'
import { Textarea } from '../ui/Textarea'
import { cn } from '../ui/cn'
import { rowProgress, type GridRowData, type GridStats } from '../workspace/lab-grid-api'
import { closeHelp, MESSAGE_MAX, nextRelease, releasedExercises, sendRoomMessage, setAutoRelease, takeHelp, type HelpRequest, type Room } from '../workspace/lab-live-api'
import { activeMark, LAB_ERRORS, releaseExercise, type Lab, type LabGrid } from '../workspace/labs-api'

/** The API codes the live tools add to the lab's. */
const LIVE_ERRORS: Partial<Record<string, MessageKey>> = {
  ...LAB_ERRORS,
  invalid_text: 'lpage.live.error.text',
  invalid_percent: 'lpage.live.error.percent',
  help_taken: 'lpage.live.error.helpTaken',
  help_closed: 'lpage.live.error.helpClosed',
}

/** The default threshold when the professor turns it on. */
const DEFAULT_PERCENT = 80
const PERCENTS = [50, 60, 70, 75, 80, 90, 100]

/** Now, again every `ms` (relative times, "débloqué depuis 22 min"). */
function useTick(ms = 30_000): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), ms)
    return () => clearInterval(id)
  }, [ms])
  return now
}

/** Whole minutes as the page says them ("18 min", "1 h 05 min"), at least one. */
function minutesText(t: ReturnType<typeof useI18n>['t'], ms: number): string {
  const m = Math.max(1, Math.round(ms / 60_000))
  const h = Math.floor(m / 60)
  return h > 0 ? t('lpage.dur.hm', { h, m: m % 60 }) : t('lpage.dur.m', { m })
}

/* ------------------------------------------------------------------ header */

/** The header's live actions: the projector (a new window) and the message to the room. */
export function LiveHeaderActions({ orgId, classId, lab, readOnly, phone }: { orgId: string; classId: string; lab: Lab; readOnly: boolean; phone: boolean }) {
  const { t } = useI18n()
  const [writing, setWriting] = useState(false)
  return (
    <>
      {!phone && (
        <Link
          data-testid="lab-project"
          to="/workspace/$orgId/classes/$classId/labs/$labId/projector"
          params={{ orgId, classId, labId: lab.id }}
          target="_blank"
          className="inline-flex h-10 items-center gap-2 rounded-lg border border-border-strong bg-surface px-3.5 text-body font-medium text-fg hover:bg-surface-muted pointer-coarse:h-11"
        >
          <Icon testId="lab-project-icon" name="expand" size={16} />
          {t('lpage.live.project')}
        </Link>
      )}
      {!readOnly &&
        (phone ? (
          <IconButton testId="lab-message-open-dialog" label={t('lpage.live.message')} icon="send" onClick={() => setWriting(true)} />
        ) : (
          <Button testId="lab-message-open-dialog" variant="secondary" onClick={() => setWriting(true)}>
            <Icon testId="lab-message-icon" name="send" size={16} />
            {t('lpage.live.message')}
          </Button>
        ))}
      {writing && <MessageDialog classId={classId} lab={lab} onClose={() => setWriting(false)} />}
    </>
  )
}

function MessageDialog({ classId, lab, onClose }: { classId: string; lab: Lab; onClose: () => void }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const [text, setText] = useState('')
  const send = useMutation({
    mutationFn: () => sendRoomMessage(qc, classId, lab.id, text.trim()),
    onSuccess: onClose,
  })
  return (
    <Modal
      testId="lab-message-dialog"
      open
      onClose={onClose}
      title={t('lpage.live.message')}
      description={t('lpage.live.messageHint')}
      closeLabel={t('common.close')}
      busy={send.isPending}
      footer={
        <>
          <Button testId="lab-message-cancel" variant="ghost" onClick={onClose} disabled={send.isPending}>
            {t('common.cancel')}
          </Button>
          <Button testId="lab-message-send" disabled={text.trim() === ''} loading={send.isPending} onClick={() => send.mutate()}>
            <Icon testId="lab-message-send-icon" name="send" size={16} />
            {t('lpage.live.messageSend')}
          </Button>
        </>
      }
    >
      <Textarea
        testId="lab-message-text"
        label={t('lpage.live.messageLabel')}
        dir="auto"
        rows={4}
        maxLength={MESSAGE_MAX}
        counter
        value={text}
        onChange={(e) => setText(e.target.value)}
      />
      {send.isError && <FormError testId="lab-message-error" message={t(errorMessageKey(send.error, LIVE_ERRORS))} />}
    </Modal>
  )
}

/* -------------------------------------------------------------------- KPIs */

interface LiveKpisProps {
  lab: Lab
  stats: GridStats
  grid: LabGrid | undefined
  room: UseQueryResult<Room>
  loading: boolean
}

/** One card per released exercise (handed in over the room, median time) then the help queue and the inactive students. */
export function LiveKpis({ lab, stats, grid, room, loading }: LiveKpisProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const now = useTick()
  if (loading) {
    return (
      <div data-testid="lab-kpis-loading" aria-hidden="true" className="grid grid-cols-2 gap-2.5 md:grid-cols-[repeat(auto-fit,minmax(10.625rem,1fr))] md:gap-3">
        {[0, 1, 2, 3].map((i) => (
          <Skeleton key={i} testId={`lab-kpis-loading-${i}`} className="h-24 rounded-xl" />
        ))}
      </div>
    )
  }
  const size = room.data?.room ?? stats.students
  const medians = new Map((grid?.stats?.per_exercise ?? []).map((x) => [x.exercise_id, x.median_seconds]))
  const helping = room.data?.help.length
  const idle = room.data?.inactive.length
  return (
    <StatGrid testId="lab-kpis" label={t('lpage.kpi.label')}>
      {releasedExercises(lab).map(({ e, n }) => {
        const answers = stats.perExercise.find((x) => x.id === e.id)?.answers ?? 0
        const median = medians.get(e.id)
        return (
          <StatCard
            key={e.id}
            testId={`lab-kpi-ex-${e.id}`}
            label={t('labs.exerciseNumber', { n })}
            value={
              <span data-testid={`lab-kpi-ex-${e.id}-figure`} dir="ltr">
                {fmt.number(answers)} / {fmt.number(size)}
              </span>
            }
            note={
              median != null
                ? t('lpage.live.kpi.median', {
                    value: minutesText(t, median * 1000),
                  })
                : t('lpage.live.kpi.since', {
                    value: minutesText(t, now - Date.parse(e.released_at!)),
                  })
            }
          />
        )
      })}
      <StatCard
        testId="lab-kpi-help"
        label={t('lpage.live.help.title')}
        value={helping === undefined ? '—' : fmt.number(helping)}
        tone={helping ? 'todo' : 'default'}
        note={t('lpage.live.kpi.queue')}
      />
      <StatCard
        testId="lab-kpi-idle"
        label={t('lpage.live.kpi.idle')}
        value={idle === undefined ? '—' : fmt.number(idle)}
        note={t('lpage.live.kpi.idleNote', {
          min: Math.round((room.data?.inactive_after_seconds ?? 600) / 60),
        })}
      />
    </StatGrid>
  )
}

/* -------------------------------------------------------------------- room */

interface RoomGridProps {
  rows: GridRowData[]
  exercises: Lab['exercises_list']
  /** Per exercise: released (a live lab's). */
  openEx: boolean[]
  help: Set<string>
  idle: Set<string>
  /** The answer open beside the room (its submission id). */
  open: string | null
  onOpen: (submissionId: string) => void
  /** A phone's cell opens the student's sheet. */
  onSheet: ((memberId: string) => void) | null
  onExtend: ((memberId: string) => void) | null
  now: number
  phone: boolean
}

/** The live room: one card per student, one cell per exercise; a pushed cell re-renders its card only. */
export function RoomGrid(props: RoomGridProps) {
  const { t } = useI18n()
  return (
    <ul data-testid="lab-grid" aria-label={t('lpage.grid.label')} className="grid grid-cols-2 gap-2.5 px-4 pb-1 md:grid-cols-[repeat(auto-fill,minmax(13.125rem,1fr))] md:px-4.5">
      {props.rows.map((row) => (
        <li key={row.member_id} data-testid={`lab-grid-item-${row.member_id}`} className="min-w-0">
          <StudentCard
            row={row}
            exercises={props.exercises}
            openEx={props.openEx}
            asking={props.help.has(row.member_id)}
            idle={props.idle.has(row.member_id)}
            open={props.open !== null && row.cells.some((c) => c?.id === props.open) ? props.open : null}
            onOpen={props.onOpen}
            onSheet={props.onSheet}
            onExtend={props.onExtend}
            now={props.now}
            phone={props.phone}
          />
        </li>
      ))}
    </ul>
  )
}

interface StudentCardProps {
  row: GridRowData
  exercises: Lab['exercises_list']
  openEx: boolean[]
  asking: boolean
  idle: boolean
  open: string | null
  onOpen: (submissionId: string) => void
  onSheet: ((memberId: string) => void) | null
  onExtend: ((memberId: string) => void) | null
  now: number
  phone: boolean
}

const StudentCard = memo(
  function StudentCard({ row, exercises, openEx, asking, idle, open, onOpen, onSheet, onExtend, now, phone }: StudentCardProps) {
    const { t } = useI18n()
    const fmt = useFormat()
    const id = `lab-grid-row-${row.member_id}`
    const running = row.extension !== null && Date.parse(row.extension) > now
    const until = row.extension
      ? t(running ? 'labs.extension.until' : 'labs.extension.expired', {
          date: fmt.dateTime(row.extension, 'short'),
        })
      : null
    const reopenable = !row.former || row.extension !== null
    const { answered, total } = rowProgress(row, openEx)
    return (
      <RoomCard
        testId={id}
        attention={asking}
        avatar={<Avatar testId={`${id}-avatar`} name={row.name} toneKey={row.member_id} size={26} />}
        name={phone ? (row.name.split(' ')[0] ?? row.name) : row.name}
        flags={
          <>
            {asking && (
              <span data-testid={`${id}-asking`} role="img" aria-label={t('lpage.live.flag.help')} className="text-todo-fg">
                <Icon testId={`${id}-asking-icon`} name="hand" size={13} />
              </span>
            )}
            {idle && (
              <span data-testid={`${id}-idle`} role="img" aria-label={t('lpage.live.flag.idle')} className="text-warning-fg">
                <Icon testId={`${id}-idle-icon`} name="clock" size={13} />
              </span>
            )}
            {reopenable && !phone && onExtend && row.extension === null && (
              <IconButton testId={`${id}-extension`} label={t('labs.extension.label', { name: row.name })} icon="rotateCcw" size="sm" onClick={() => onExtend(row.member_id)} />
            )}
            {row.former && (
              <span data-testid={`${id}-former`} title={t('labs.gridFormerHint')}>
                <Badge testId={`${id}-former-badge`} tone="warning">
                  {t('labs.gridFormer')}
                </Badge>
              </span>
            )}
          </>
        }
        footer={
          <>
            <p data-testid={`${id}-progress`} dir="ltr" className="mt-1.5 text-caption tabular-nums text-fg-muted">
              {answered} / {total}
            </p>
            {reopenable &&
              !phone &&
              row.extension !== null &&
              (onExtend ? (
                <button
                  type="button"
                  data-testid={`${id}-extension`}
                  aria-label={t(row.former ? 'labs.extension.removeLabel' : 'labs.extension.label', { name: row.name }) + (until ? ` · ${until}` : '')}
                  className={cn(
                    'mt-1 inline-flex min-h-6 items-center gap-1 rounded-xs text-caption font-medium hover:underline pointer-coarse:min-h-11',
                    running ? 'text-success-fg' : 'text-accent',
                  )}
                  onClick={() => onExtend(row.member_id)}
                >
                  <Icon testId={`${id}-extension-icon`} name="rotateCcw" size={12} />
                  {until ?? t('labs.extension.grant')}
                </button>
              ) : (
                until && (
                  <p data-testid={`${id}-extension-text`} className={cn('mt-1 text-caption', running ? 'text-success-fg' : 'text-fg-muted')}>
                    {until}
                  </p>
                )
              ))}
          </>
        }
      >
        {exercises.map((e, i) => {
          const s = row.cells[i]
          const cell = `lab-grid-cell-${row.member_id}-${e.id}`
          const n = t('labs.exerciseNumber', { n: i + 1 })
          if (!openEx[i]) return <RoomCell key={e.id} testId={`${cell}-locked`} tone="locked" label={`${n} : ${t('labs.notReleased')}`} />
          if (s) {
            const mark = activeMark(s)
            const typing = row.drafting[i] !== null && Date.parse(row.drafting[i]!) > now
            return (
              <RoomCell
                key={e.id}
                testId={`${cell}-open`}
                tone="done"
                selected={open === s.id}
                label={
                  t('labs.gridCell', {
                    name: row.name,
                    n: i + 1,
                    rev: s.rev,
                    date: fmt.dateTime(s.updated_at, 'short'),
                  }) +
                  (mark ? ` · ${t(`labs.feedback.${mark.status}`)}` : '') +
                  (typing ? ` · ${t('lpage.grid.typing')}` : '')
                }
                onClick={() => (onSheet ? onSheet(row.member_id) : onOpen(s.id))}
              >
                <span data-testid={`${cell}-rev`} className="sr-only">
                  {t('lpage.grid.rev', { rev: s.rev })}
                </span>
                <span data-testid={`${cell}-at`} className="sr-only">
                  {fmt.dateTime(s.updated_at, 'short')}
                </span>
                {mark && (
                  <span data-testid={`${cell}-mark`} className="sr-only">
                    {t(`labs.feedback.${mark.status}`)}
                  </span>
                )}
              </RoomCell>
            )
          }
          const typing = row.drafting[i] !== null && Date.parse(row.drafting[i]!) > now
          return typing ? (
            <RoomCell key={e.id} testId={`${cell}-typing`} tone="typing" label={`${n} : ${t('lpage.grid.typing')}`} />
          ) : (
            <RoomCell key={e.id} testId={`${cell}-none`} tone="none" label={`${n} : ${t('labs.gridNoAnswer')}`} />
          )
        })}
      </RoomCard>
    )
  },
  (a, b) =>
    a.exercises === b.exercises &&
    a.openEx === b.openEx &&
    a.asking === b.asking &&
    a.idle === b.idle &&
    a.open === b.open &&
    a.onOpen === b.onOpen &&
    a.onSheet === b.onSheet &&
    a.onExtend === b.onExtend &&
    a.now === b.now &&
    a.phone === b.phone &&
    a.row.member_id === b.row.member_id &&
    a.row.name === b.row.name &&
    a.row.former === b.row.former &&
    a.row.extension === b.row.extension &&
    a.row.cells.length === b.row.cells.length &&
    a.row.cells.every((c, i) => c === b.row.cells[i]) &&
    a.row.drafting.every((d, i) => d === b.row.drafting[i]),
)

/** The room's legend (rendu, en cours, verrouillé). */
export function RoomLegend() {
  const { t } = useI18n()
  return (
    <ul data-testid="lab-room-legend" className="flex flex-wrap gap-x-3 gap-y-1 text-caption text-fg-muted">
      {(['done', 'typing', 'locked'] as const).map((k) => (
        <li key={k} data-testid={`lab-room-legend-${k}`} className="inline-flex items-center gap-1.5">
          <span
            data-testid={`lab-room-legend-${k}-key`}
            aria-hidden="true"
            className={cn(
              'size-2.5 rounded-xs border',
              k === 'done' && 'border-success bg-success-soft',
              k === 'typing' && 'border-accent bg-accent-subtle',
              k === 'locked' && 'border-border-strong bg-surface-subtle',
            )}
          />
          {t(`lpage.live.legend.${k}`)}
        </li>
      ))}
    </ul>
  )
}

/* --------------------------------------------------------------- side panels */

interface LiveAsideProps {
  classId: string
  lab: Lab
  stats: GridStats
  room: UseQueryResult<Room>
  readOnly: boolean
}

/** The side panels, in the artboards' order: the course of the lab, the help queue, what follows. */
export function LiveAside(props: LiveAsideProps) {
  const { t } = useI18n()
  return (
    <>
      <Steps {...props} />
      <HelpQueue classId={props.classId} lab={props.lab} room={props.room} readOnly={props.readOnly} />
      <section
        data-testid="lab-live-after"
        aria-labelledby="lab-live-after-title"
        className="flex flex-col gap-1.5 rounded-2xl border border-border bg-surface p-4.5 shadow-sm max-md:p-4"
      >
        <h2 id="lab-live-after-title" data-testid="lab-live-after-title" className="text-heading font-semibold">
          {t('lpage.live.after.title')}
        </h2>
        <p data-testid="lab-live-after-text" className="text-body-sm text-fg-secondary">
          {t(props.lab.grade ? 'lpage.live.after.graded' : 'lpage.live.after.notGraded')}
        </p>
      </section>
    </>
  )
}

/** "Déroulé": the exercises and who handed each in, the next one to unlock, the automatic threshold. */
function Steps({ classId, lab, stats, room, readOnly }: LiveAsideProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const release = useMutation({
    mutationFn: (id: string) => releaseExercise(qc, classId, lab.id, id),
  })
  const threshold = useMutation({
    mutationFn: (percent: number | null) => setAutoRelease(qc, classId, lab.id, percent),
  })
  const size = room.data?.room ?? stats.students
  const next = nextRelease(lab)
  const auto = room.data?.auto_release ?? null
  const percent = lab.auto_release_percent ?? auto?.percent ?? null
  const on = percent !== null
  const autoNext = auto?.next_exercise_id ? lab.exercises_list.findIndex((e) => e.id === auto.next_exercise_id) + 1 : (next?.n ?? 0)
  const autoPrev = auto?.previous_exercise_id ? lab.exercises_list.findIndex((e) => e.id === auto.previous_exercise_id) + 1 : (next?.prevN ?? 0)
  const options = [...new Set([...PERCENTS, ...(percent === null ? [] : [percent])])].sort((a, b) => a - b)
  return (
    <section
      data-testid="lab-live-steps"
      aria-labelledby="lab-live-steps-title"
      className="flex flex-col gap-1 rounded-2xl border border-border bg-surface p-4.5 shadow-sm max-md:p-4"
    >
      <h2 id="lab-live-steps-title" data-testid="lab-live-steps-title" className="text-heading font-semibold">
        {t('lpage.live.steps.title')}
      </h2>
      <p data-testid="lab-live-steps-hint" className="text-caption text-fg-muted max-md:hidden">
        {t('lpage.live.steps.hint')}
      </p>
      {lab.exercises_list.length === 0 ? (
        <p data-testid="lab-live-steps-empty" className="py-2 text-body-sm text-fg-muted">
          {t('labs.exercisesEmpty')}
        </p>
      ) : (
        <ol data-testid="lab-live-steps-list" className="mt-1 flex flex-col">
          {lab.exercises_list.map((e, i) => {
            const answers = stats.perExercise.find((x) => x.id === e.id)?.answers ?? 0
            const released = e.released_at !== null
            return (
              <li key={e.id} data-testid={`lab-live-step-${e.id}`} className="flex flex-col gap-1.5 border-t border-border py-3 first:border-t-0 max-md:py-2">
                <div data-testid={`lab-live-step-${e.id}-head`} className="flex items-center gap-2.5">
                  <span
                    data-testid={`lab-live-step-${e.id}-n`}
                    aria-hidden="true"
                    className={cn(
                      'flex size-7 shrink-0 items-center justify-center rounded-sm text-body-sm font-bold max-md:size-6.5',
                      released ? 'bg-inverse text-inverse-fg' : 'bg-neutral-subtle text-fg-muted',
                    )}
                  >
                    {i + 1}
                  </span>
                  <span data-testid={`lab-live-step-${e.id}-title`} dir="auto" className="min-w-0 flex-1 text-body font-semibold max-md:text-body-sm">
                    {e.title}
                  </span>
                  {released && (
                    <span data-testid={`lab-live-step-${e.id}-count`} dir="ltr" className="hidden shrink-0 text-body-sm tabular-nums text-fg-muted max-md:inline">
                      <strong data-testid={`lab-live-step-${e.id}-answers`} className="text-fg">
                        {answers}
                      </strong>{' '}
                      / {size}
                    </span>
                  )}
                </div>
                <div data-testid={`lab-live-step-${e.id}-state`} className="max-md:hidden">
                  <Badge testId={`lab-live-step-${e.id}-badge`} tone={released ? 'success' : 'neutral'} icon={released ? 'unlock' : 'lock'}>
                    {released
                      ? t('lpage.live.steps.releasedAt', {
                          time: fmt.time(e.released_at!),
                        })
                      : t('lpage.live.steps.locked')}
                  </Badge>
                </div>
                {released && (
                  <div data-testid={`lab-live-step-${e.id}-bar`} className="flex items-center gap-2 max-md:hidden">
                    <ProgressBar
                      testId={`lab-live-step-${e.id}-progress`}
                      label={t('lpage.live.steps.progressLabel', { n: i + 1 })}
                      valueText={t('lpage.live.steps.progressText', {
                        done: answers,
                        total: size,
                      })}
                      value={size > 0 ? (answers / size) * 100 : 0}
                      tone="success"
                      className="flex-1"
                    />
                    <span dir="ltr" data-testid={`lab-live-step-${e.id}-figure`} className="text-body-sm tabular-nums text-fg-muted">
                      <strong data-testid={`lab-live-step-${e.id}-figure-answers`} className="text-fg">
                        {answers}
                      </strong>{' '}
                      / {size}
                    </span>
                  </div>
                )}
              </li>
            )
          })}
        </ol>
      )}
      {!readOnly && next && (
        <Button testId="lab-live-release-next" className="mt-2 w-full" loading={release.isPending} onClick={() => release.mutate(next.next.id)}>
          <Icon testId="lab-live-release-next-icon" name="unlock" size={16} />
          {t('lpage.live.steps.releaseNext', { n: next.n })}
        </Button>
      )}
      {(on || next) && lab.exercises_list.length > 0 && (
        <div data-testid="lab-live-auto" className="mt-2 flex flex-col gap-1.5">
          <div data-testid="lab-live-auto-row" className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <Checkbox
              testId="lab-live-auto-on"
              label={
                autoNext > 0 && autoPrev > 0
                  ? t('lpage.live.auto.label', {
                      next: autoNext,
                      percent: percent ?? DEFAULT_PERCENT,
                      prev: autoPrev,
                    })
                  : t('lpage.live.auto.allDone', {
                      percent: percent ?? DEFAULT_PERCENT,
                    })
              }
              checked={on}
              disabled={readOnly || threshold.isPending}
              onChange={(e) => threshold.mutate(e.target.checked ? DEFAULT_PERCENT : null)}
            />
            {on && !readOnly && (
              <Select
                testId="lab-live-auto-percent"
                label={t('lpage.live.auto.percent')}
                variant="chip"
                value={String(percent)}
                disabled={threshold.isPending}
                options={options.map((p) => ({
                  value: String(p),
                  label: `${p} %`,
                }))}
                onChange={(e) => threshold.mutate(Number(e.target.value))}
              />
            )}
          </div>
          {on && auto && auto.next_exercise_id && (
            <p data-testid="lab-live-auto-progress" className="text-caption text-fg-muted">
              <span data-testid="lab-live-auto-figure" dir="ltr">
                {auto.answered} / {auto.room}
              </span>{' '}
              {t('lpage.live.auto.progress', { prev: autoPrev })}
            </p>
          )}
        </div>
      )}
      {(release.isError || threshold.isError) && <FormError testId="lab-live-steps-error" message={t(errorMessageKey(release.error ?? threshold.error, LIVE_ERRORS))} />}
    </section>
  )
}

/** "Demandes d'aide": the queue, oldest first; "Je viens" takes one, "Terminé" closes it. */
function HelpQueue({ classId, lab, room, readOnly }: { classId: string; lab: Lab; room: UseQueryResult<Room>; readOnly: boolean }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const now = useTick()
  const take = useMutation({
    mutationFn: (id: string) => takeHelp(qc, classId, lab.id, id),
  })
  const close = useMutation({
    mutationFn: (id: string) => closeHelp(qc, classId, lab.id, id),
  })
  const help = room.data?.help ?? []
  const asking = help.some((h) => h.state === 'open')
  return (
    <section
      data-testid="lab-live-help"
      aria-labelledby="lab-live-help-title"
      className={cn('flex flex-col gap-1 rounded-2xl border bg-surface p-4.5 shadow-sm max-md:p-4', asking ? 'border-orange' : 'border-border')}
    >
      <div data-testid="lab-live-help-head" className="flex items-center gap-2">
        <span data-testid="lab-live-help-mark" className="flex text-todo-fg">
          <Icon testId="lab-live-help-icon" name="hand" size={18} />
        </span>
        <h2 id="lab-live-help-title" data-testid="lab-live-help-title" className="text-heading font-semibold">
          {t('lpage.live.help.title')}
        </h2>
        {help.length > 0 && (
          <span data-testid="lab-live-help-count" className="inline-flex min-w-4.5 items-center justify-center rounded-pill bg-todo-fg px-1.5 text-micro font-bold text-inverse-fg">
            {help.length}
          </span>
        )}
      </div>
      {room.isPending ? (
        <Skeleton testId="lab-live-help-loading" className="mt-2 h-14 rounded-xl" />
      ) : room.isError ? (
        <div data-testid="lab-live-help-failed" className="flex flex-wrap items-center gap-3 pt-2">
          <FormError testId="lab-live-help-load-error" message={t(errorMessageKey(room.error, LIVE_ERRORS))} />
          <Button testId="lab-live-help-retry" size="sm" variant="secondary" onClick={() => void room.refetch()}>
            {t('lpage.retry')}
          </Button>
        </div>
      ) : help.length === 0 ? (
        <p data-testid="lab-live-help-empty" className="py-2 text-body-sm text-fg-muted">
          {t('lpage.live.help.empty')}
        </p>
      ) : (
        <ul data-testid="lab-live-help-list" className="mt-1 flex flex-col">
          {help.map((h) => (
            <HelpItem
              key={h.id}
              h={h}
              lab={lab}
              readOnly={readOnly}
              busy={take.isPending || close.isPending}
              onTake={() => take.mutate(h.id)}
              onClose={() => close.mutate(h.id)}
              when={fmt.relative(h.created_at, now)}
            />
          ))}
        </ul>
      )}
      {(take.isError || close.isError) && <FormError testId="lab-live-help-error" message={t(errorMessageKey(take.error ?? close.error, LIVE_ERRORS))} />}
    </section>
  )
}

function HelpItem({
  h,
  lab,
  readOnly,
  busy,
  onTake,
  onClose,
  when,
}: {
  h: HelpRequest
  lab: Lab
  readOnly: boolean
  busy: boolean
  onTake: () => void
  onClose: () => void
  when: string
}) {
  const { t } = useI18n()
  const id = `lab-live-help-${h.id}`
  const n = h.exercise_id ? lab.exercises_list.findIndex((e) => e.id === h.exercise_id) + 1 : 0
  const about = [n > 0 ? t('lpage.sheet.exercise', { n }) : '', h.note].filter(Boolean).join(' · ')
  return (
    <li data-testid={id} className="flex flex-wrap items-center gap-x-2.5 gap-y-1.5 border-t border-border py-2.5 first:border-t-0">
      <Avatar testId={`${id}-avatar`} name={h.name} toneKey={h.member_id} size={30} />
      <span data-testid={`${id}-text`} className="flex min-w-0 flex-1 basis-32 flex-col">
        <span data-testid={`${id}-name`} dir="auto" className="truncate text-body-sm font-semibold">
          {h.name}
        </span>
        {about && (
          <span data-testid={`${id}-about`} dir="auto" className="text-caption text-fg-muted">
            {about}
          </span>
        )}
      </span>
      <span data-testid={`${id}-when`} className="text-micro text-fg-muted">
        {when}
      </span>
      {h.state === 'taken' ? (
        <>
          <Badge testId={`${id}-taken`} tone="success">
            {t('lpage.live.help.taken')}
          </Badge>
          {!readOnly && (
            <Button testId={`${id}-close`} size="sm" variant="secondary" disabled={busy} onClick={onClose}>
              {t('lpage.live.help.done')}
            </Button>
          )}
        </>
      ) : (
        !readOnly && (
          <Button testId={`${id}-take`} size="sm" variant="secondary" disabled={busy} onClick={onTake}>
            {t('lpage.live.help.take')}
          </Button>
        )
      )}
    </li>
  )
}
