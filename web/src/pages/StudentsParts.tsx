import { useState, type DragEvent } from 'react'
import { useI18n } from '../i18n/i18n-context'
import type { MessageKey } from '../i18n/messages'
import { Button } from '../ui/Button'
import { cn } from '../ui/cn'
import { Dialog } from '../ui/Dialog'
import { Icon } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { Select } from '../ui/Select'
import { SegmentedControl } from '../ui/SegmentedControl'
import { SkeletonText } from '../ui/Skeleton'
import { Textarea } from '../ui/Textarea'
import { GROUP_KINDS, type BulkMessageResult, type StudentList, type ClassGroup, type GroupKind } from '../workspace/class-members-api'
import { DRAG_TYPE, type GroupFilter } from '../workspace/students-api'

const KIND_DOT: Record<GroupKind, string> = { cours: 'bg-accent', td: 'bg-success', tp: 'bg-orange' }

/**
 * The groups sidebar (Students artboard): "Tous les étudiants", "Sans groupe
 * TP" and "Muets", then the groups by kind with their counts; each group is a
 * drop target for dragged students (the keyboard way is the row menu and the
 * selection bar's "Ajouter au groupe").
 */
export function StudentsSidebar({
  groups,
  loading,
  counts,
  group,
  onGroup,
  muted,
  onMuted,
  writable,
  onNew,
  onEdit,
  onDropStudents,
}: {
  groups: ClassGroup[]
  loading: boolean
  counts: StudentList['counts'] | undefined
  group: GroupFilter
  onGroup: (g: GroupFilter) => void
  muted: boolean
  onMuted: () => void
  writable: boolean
  onNew: () => void
  onEdit: (g: ClassGroup) => void
  onDropStudents: (ids: string[], group: ClassGroup) => void
}) {
  const { t } = useI18n()
  const [over, setOver] = useState<string | null>(null)
  const item = (testId: string, label: string, count: number, on: boolean, onClick: () => void) => (
    <button
      key={testId}
      type="button"
      data-testid={testId}
      aria-pressed={on}
      onClick={onClick}
      className={cn(
        'flex min-h-9.5 w-full items-center justify-between gap-2 rounded-control-sm px-3 text-start text-body-sm transition-colors duration-150 motion-reduce:transition-none',
        on ? 'bg-accent-subtle font-semibold text-accent-fg-strong' : 'text-fg hover:bg-surface-muted',
      )}
    >
      <span data-testid={`${testId}-label`} className="truncate">
        {label}
      </span>
      <span data-testid={`${testId}-count`} className="text-caption font-normal text-fg-muted tabular-nums">
        {count}
      </span>
    </button>
  )
  const drop = (e: DragEvent, g: ClassGroup) => {
    e.preventDefault()
    setOver(null)
    if (!writable) return
    try {
      const ids = JSON.parse(e.dataTransfer.getData(DRAG_TYPE)) as unknown
      if (Array.isArray(ids) && ids.length > 0 && ids.every((i) => typeof i === 'string')) onDropStudents(ids as string[], g)
    } catch {
      // Something else was dropped: nothing to do.
    }
  }
  const hasTp = groups.some((g) => g.kind === 'tp')
  return (
    <aside data-testid="students-groups" aria-labelledby="students-groups-title" className="flex flex-col gap-3 self-start rounded-3xl border border-border bg-surface p-3">
      <div data-testid="students-groups-header" className="flex items-center justify-between gap-2 ps-3">
        <h2 id="students-groups-title" data-testid="students-groups-title" className="text-heading text-fg">
          {t('students.groupsTitle')}
        </h2>
        {writable && <IconButton testId="students-group-new" label={t('students.newGroup')} icon="plus" variant="secondary" className="rounded-control-sm" onClick={onNew} />}
      </div>
      {loading ? (
        <SkeletonText testId="students-groups-loading" lines={3} />
      ) : (
        <nav data-testid="students-filters" aria-label={t('students.filter')} className="flex flex-col gap-0.5">
          {item('students-filter-all', t('students.all'), (counts?.all ?? 0), group === 'all', () => onGroup('all'))}
          {GROUP_KINDS.filter((k) => (k === 'tp' ? hasTp : (counts?.no_group[k] ?? 0) > 0 && groups.some((g) => g.kind === k))).map((k) =>
            item(`students-filter-no-${k}`, t('students.noKind', { kind: t(`students.kind.${k}`) }), counts?.no_group[k] ?? 0, group === `no-kind:${k}`, () => onGroup(`no-kind:${k}`)),
          )}
          {item('students-filter-muted', t('students.chip.muted'), counts?.muted ?? 0, muted, onMuted)}
          {GROUP_KINDS.map((kind) => {
            const ofKind = groups.filter((g) => g.kind === kind)
            if (ofKind.length === 0) return null
            return (
              <div key={kind} data-testid={`students-kind-${kind}`} className="mt-2 flex flex-col gap-0.5">
                <h3 data-testid={`students-kind-${kind}-title`} className="px-3 py-1.5 text-micro font-semibold tracking-wide text-fg-muted uppercase">
                  {t(`students.kind.${kind}`)}
                </h3>
                {ofKind.map((g) => (
                  <div
                    key={g.id}
                    data-testid={`students-group-${g.id}`}
                    onDragOver={(e) => {
                      if (!writable || !e.dataTransfer.types.includes(DRAG_TYPE)) return
                      e.preventDefault()
                      setOver(g.id)
                    }}
                    onDragLeave={() => setOver((o) => (o === g.id ? null : o))}
                    onDrop={(e) => drop(e, g)}
                    className={cn('group/row flex items-center rounded-control-sm', over === g.id && 'bg-accent-subtle ring-2 ring-accent')}
                  >
                    <button
                      type="button"
                      data-testid={`students-filter-${g.id}`}
                      aria-pressed={group === g.id}
                      onClick={() => onGroup(g.id)}
                      className={cn(
                        'flex min-h-9.5 min-w-0 flex-1 items-center gap-2 rounded-control-sm px-3 text-start text-body-sm transition-colors duration-150 motion-reduce:transition-none',
                        group === g.id ? 'bg-accent-subtle font-semibold text-accent-fg-strong' : 'text-fg hover:bg-surface-muted',
                      )}
                    >
                      <span data-testid={`students-filter-${g.id}-dot`} aria-hidden="true" className={cn('size-2 shrink-0 rounded-3xs', KIND_DOT[g.kind])} />
                      <span data-testid={`students-filter-${g.id}-label`} className="flex-1 truncate">
                        {g.name}
                      </span>
                      <span data-testid={`students-filter-${g.id}-count`} className="text-caption font-normal text-fg-muted tabular-nums">
                        {g.members}
                      </span>
                    </button>
                    {writable && (
                      <IconButton
                        testId={`students-group-edit-${g.id}`}
                        label={`${t('students.editGroup')} ${g.name}`}
                        icon="pencil"
                        iconSize={15}
                        variant="ghost"
                        size="sm"
                        className="opacity-0 transition-opacity motion-reduce:transition-none focus-visible:opacity-100 group-focus-within/row:opacity-100 group-hover/row:opacity-100 pointer-coarse:opacity-100"
                        onClick={() => onEdit(g)}
                      />
                    )}
                  </div>
                ))}
              </div>
            )
          })}
        </nav>
      )}
      {writable && (
        <p data-testid="students-drag-hint" className="px-3 pb-1 text-caption text-fg-muted">
          {t('students.dragHint')}
        </p>
      )}
    </aside>
  )
}

/** The options of the move choice: each group, then "leave the kind's group". */
function moveOptions(groups: ClassGroup[], t: ReturnType<typeof useI18n>['t']) {
  return [
    ...GROUP_KINDS.flatMap((k) => groups.filter((g) => g.kind === k).map((g) => ({ value: g.id, label: t('students.moveTo', { name: g.name }) }))),
    ...GROUP_KINDS.filter((k) => groups.some((g) => g.kind === k)).map((k) => ({ value: `leave:${k}`, label: t('students.leaveKind', { kind: t(`students.kind.${k}`) }) })),
  ]
}

/** "Ajouter au groupe" / "Changer de groupe": one choice, applied to every student. */
export function MoveDialog({
  open,
  count,
  groups,
  pending,
  onClose,
  onApply,
}: {
  open: boolean
  count: number
  groups: ClassGroup[]
  pending: boolean
  onClose: () => void
  onApply: (to: { group: ClassGroup } | { leave: GroupKind }) => void
}) {
  const { t } = useI18n()
  const [target, setTarget] = useState('')
  const options = moveOptions(groups, t)
  const value = options.some((o) => o.value === target) ? target : ''
  const apply = () => {
    if (value.startsWith('leave:')) onApply({ leave: value.slice(6) as GroupKind })
    else {
      const group = groups.find((g) => g.id === value)
      if (group) onApply({ group })
    }
  }
  return (
    <Dialog
      testId="students-move"
      open={open}
      onClose={onClose}
      busy={pending}
      title={t('students.moveDialog.title')}
      description={t('students.dialog.for', { count })}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="students-move-cancel" variant="ghost" onClick={onClose} disabled={pending}>
            {t('common.cancel')}
          </Button>
          <Button testId="students-move-apply" disabled={!value} loading={pending} onClick={apply}>
            {t('students.apply')}
          </Button>
        </>
      }
    >
      {options.length === 0 ? (
        <p data-testid="students-move-none" className="text-body-sm text-fg-muted">
          {t('students.noGroups')}
        </p>
      ) : (
        <Select testId="students-move-target" label={t('students.moveLabel')} placeholder={t('students.movePlaceholder')} value={value} onChange={(e) => setTarget(e.target.value)} options={options} />
      )}
    </Dialog>
  )
}

/** Participation marks: +1 or -1 with an optional note, one per student. */
export function PointsDialog({
  open,
  count,
  pending,
  onClose,
  onApply,
}: {
  open: boolean
  count: number
  pending: boolean
  onClose: () => void
  onApply: (value: 1 | -1, note: string) => void
}) {
  const { t } = useI18n()
  const [value, setValue] = useState<'1' | '-1'>('1')
  const [note, setNote] = useState('')
  return (
    <Dialog
      testId="students-points"
      open={open}
      onClose={onClose}
      busy={pending}
      title={t('students.pointsDialog.title')}
      description={t('students.dialog.for', { count })}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId="students-points-cancel" variant="ghost" onClick={onClose} disabled={pending}>
            {t('common.cancel')}
          </Button>
          <Button testId="students-points-submit" loading={pending} onClick={() => onApply(value === '1' ? 1 : -1, note)}>
            {t('students.pointsDialog.submit')}
          </Button>
        </>
      }
    >
      <div data-testid="students-points-form" className="flex flex-col gap-4">
        <SegmentedControl
          testId="students-points-value"
          label={t('students.pointsDialog.value')}
          value={value}
          onChange={(v) => setValue(v as '1' | '-1')}
          options={[
            { value: '1', label: t('students.pointsDialog.plus') },
            { value: '-1', label: t('students.pointsDialog.minus') },
          ]}
        />
        <Textarea testId="students-points-note" label={t('students.pointsDialog.note')} value={note} maxLength={200} rows={2} onChange={(e) => setNote(e.target.value)} />
      </div>
    </Dialog>
  )
}

const SKIP_REASONS: Record<string, MessageKey> = {
  not_active: 'students.skip.not_active',
  account_disabled: 'students.skip.account_disabled',
  unavailable: 'students.skip.unavailable',
}

/** A private message sent to each student. */
export function MessageDialog({
  open,
  count,
  pending,
  offReason,
  result,
  onClose,
  onSend,
}: {
  open: boolean
  count: number
  pending: boolean
  /** Why DMs cannot be sent now (off, read only), or null. */
  offReason: string | null
  /** The partial result (some students skipped), shown instead of the form; `names` is by member id. */
  result: (BulkMessageResult & { names: Map<string, string> }) | null
  onClose: () => void
  onSend: (body: string) => void
}) {
  const { t } = useI18n()
  const [body, setBody] = useState('')
  return (
    <Dialog
      testId="students-message"
      open={open}
      onClose={onClose}
      busy={pending}
      title={t('students.messageDialog.title')}
      description={t('students.dialog.for', { count })}
      closeLabel={t('common.close')}
      footer={
        result ? (
          <Button testId="students-message-done" onClick={onClose}>
            {t('common.close')}
          </Button>
        ) : (
          <>
            <Button testId="students-message-cancel" variant="ghost" onClick={onClose} disabled={pending}>
              {t('common.cancel')}
            </Button>
            <Button testId="students-message-submit" disabled={offReason !== null || body.trim() === ''} loading={pending} onClick={() => onSend(body.trim())}>
              <Icon testId="students-message-submit-icon" name="send" size={15} />
              {t('students.messageDialog.submit')}
            </Button>
          </>
        )
      }
    >
      {result ? (
        <div data-testid="students-message-result" role="status" className="flex flex-col gap-2 text-body-sm">
          <p data-testid="students-message-result-summary" className="font-semibold text-fg">
            {t('students.bulk.messageResult', { sent: t('students.bulk.sent', { count: result.sent + result.already }), skipped: t('students.bulk.skipped', { count: result.skipped.length }) })}
          </p>
          <ul data-testid="students-message-result-skipped" className="flex flex-col gap-1 text-fg-muted">
            {result.skipped.map((k) => (
              <li key={k.member_id} data-testid={`students-message-skipped-${k.member_id}`}>
                {t('students.bulk.skippedLine', { name: result.names.get(k.member_id) ?? t('students.skip.unknownStudent'), reason: SKIP_REASONS[k.reason] ? t(SKIP_REASONS[k.reason]!) : t('students.skip.other') })}
              </li>
            ))}
          </ul>
        </div>
      ) : offReason !== null ? (
        <p data-testid="students-message-off" role="status" className="rounded-lg bg-surface-muted px-3 py-2 text-body-sm text-fg-muted">
          {offReason}
        </p>
      ) : (
        <Textarea testId="students-message-text" label={t('students.messageDialog.label')} hint={t('students.messageDialog.hint')} value={body} rows={4} maxLength={2000} onChange={(e) => setBody(e.target.value)} />
      )}
    </Dialog>
  )
}
