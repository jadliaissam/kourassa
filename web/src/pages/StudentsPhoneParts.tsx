import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { formatPercent, gradeParts, PLACEHOLDER } from '../i18n/format'
import { useFormat } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { BottomSheet } from '../ui/BottomSheet'
import { cn } from '../ui/cn'
import { Icon, type IconName } from '../ui/Icon'
import { IconButton } from '../ui/IconButton'
import { ListRowContent } from '../ui/ListRow'
import { listRowClasses } from '../ui/list-row-styles'
import { ProgressBar } from '../ui/ProgressBar'
import type { MemberRisk } from '../workspace/risk-api'
import type { StudentRow } from '../workspace/students-api'
import { RiskCell } from './StudentsShared'
import { KIND_BADGE, useLongPress } from './students-phone-hooks'
import { ATTENDANCE_LOW, attendanceTone } from './students-actions'

// The phone Students list's pieces (UX4-T07; artboards MobileStudents and
// MobileStudentActions): a row, the long press that starts a selection, and
// the action sheet.

/** The tags under a student's name: the groups, then the muted and unmatched pills. */
export function RowTags({ row, prefix }: { row: StudentRow; prefix: string }) {
  const { t } = useI18n()
  return (
    <>
      {row.groups.map((g) => (
        <Badge key={g.id} testId={`${prefix}-chip-${g.id}`} shape="tag" tone={KIND_BADGE[g.kind]}>
          {g.name}
        </Badge>
      ))}
      {row.muted && (
        <Badge testId={`${prefix}-muted`} icon="volumeOff" tone="neutral">
          {t('students.status.muted')}
        </Badge>
      )}
      {row.matched === false && (
        <Badge testId={`${prefix}-unmatched`} tone="todo">
          {t('students.status.unmatched')}
        </Badge>
      )}
    </>
  )
}

interface PhoneRowProps {
  row: StudentRow
  orgId: string
  classId: string
  risk: MemberRisk | undefined
  showAverage: boolean
  /** The class points, where the class has them on: the figure ('' while they load, a dash for a student they do not list); undefined when off. */
  points?: string
  selecting: boolean
  checked: boolean
  onToggle: () => void
  onLongPress: () => void
  onActions: () => void
}

/** One student: the row opens the profile (or toggles the selection while selecting); its own 44 px button opens the actions. */
export function PhoneRow({ row, orgId, classId, risk, showAverage, points, selecting, checked, onToggle, onLongPress, onActions }: PhoneRowProps) {
  const { t } = useI18n()
  const fmt = useFormat()
  const press = useLongPress(onLongPress)
  const id = `students-phone-row-${row.id}`
  const rate = row.attendance.rate
  const avg = row.average === null ? null : gradeParts(fmt, row.average)
  const leading = (
    <span data-testid={`${id}-lead`} className="flex items-center gap-2.5">
      {selecting && (
        <span
          data-testid={`${id}-check`}
          aria-hidden="true"
          className={cn('grid size-5.5 shrink-0 place-items-center rounded-full border-2', checked ? 'border-accent bg-accent text-inverse-fg' : 'border-border-strong bg-surface')}
        >
          {checked && <Icon testId={`${id}-check-icon`} name="check" size={12} />}
        </span>
      )}
      <Avatar testId={`students-avatar-${row.id}`} name={row.display_name} toneKey={row.id} size={40} />
    </span>
  )
  const content = (
    <ListRowContent
      testId={id}
      leading={leading}
      title={<span data-testid={`students-name-${row.id}`}>{row.display_name}</span>}
      badges={<RowTags row={row} prefix={`students-phone-${row.id}`} />}
      trailing={
        <span data-testid={`students-attendance-${row.id}`} className="flex w-14 flex-col items-end gap-1">
          {rate === null ? (
            <span data-testid={`students-attendance-${row.id}-value`} className="text-fg-muted">
              {PLACEHOLDER}
            </span>
          ) : (
            <>
              <span data-testid={`students-attendance-${row.id}-value`} className={cn('text-body font-semibold', rate < ATTENDANCE_LOW && 'text-danger-fg')}>
                {formatPercent(fmt, rate, 0)}
              </span>
              <ProgressBar
                testId={`students-attendance-${row.id}-bar`}
                value={rate}
                tone={attendanceTone(rate)}
                label={t('students.attendanceBar', { name: row.display_name })}
                className="w-11"
              />
            </>
          )}
          {points !== undefined && (
            <span data-testid={`students-phone-points-${row.id}`} className="text-caption font-normal text-fg-muted tabular-nums">
              <bdi data-testid={`students-points-${row.id}`} dir="ltr">
                {points}
              </bdi>
              {points !== '' && <span data-testid={`students-points-${row.id}-unit`}>{` ${t('students.pts')}`}</span>}
            </span>
          )}
          {showAverage && (
            <span data-testid={`students-average-${row.id}`} className="text-caption font-normal text-fg-muted">
              {avg ? `${avg.value}${avg.suffix}` : PLACEHOLDER}
            </span>
          )}
        </span>
      }
    />
  )
  const classes = listRowClasses('entity', true, 'min-w-0 flex-1 border-t-0 select-none [-webkit-touch-callout:none]')
  return (
    <li data-testid={`students-phone-item-${row.id}`} {...press} className="flex flex-wrap items-center border-t border-divider pe-1 first:border-t-0">
      {selecting ? (
        <button
          type="button"
          data-testid={`students-select-${row.id}`}
          aria-pressed={checked}
          aria-label={t('students.select', { name: row.display_name })}
          onClick={onToggle}
          className={classes}
        >
          {content}
        </button>
      ) : (
        <Link
          data-testid={id}
          to="/workspace/$orgId/classes/$classId/students/$memberId"
          params={{ orgId, classId, memberId: row.id }}
          draggable={false}
          className={classes}
        >
          {content}
        </Link>
      )}
      <IconButton
        data-press-ignore
        testId={`students-phone-actions-${row.id}`}
        label={t('students.rowActions', { name: row.display_name })}
        icon="more"
        size="lg"
        variant="ghost"
        onClick={onActions}
      />
      {/* Beside the row, not inside it: each flag is a button with its own tooltip. */}
      <div data-testid={`students-phone-risk-wrap-${row.id}`} data-press-ignore className="basis-full pb-2 ps-[4.25rem] empty:hidden">
        <RiskCell member={row} risk={risk} />
      </div>
    </li>
  )
}

function SheetTile({ testId, icon, label, disabled, onClick }: { testId: string; icon: IconName; label: string; disabled?: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      data-testid={testId}
      disabled={disabled}
      onClick={onClick}
      className="flex min-h-18 flex-col items-center justify-center gap-1.5 rounded-2xl bg-surface-muted px-2 py-3 text-body-sm font-semibold text-fg transition-colors hover:bg-surface-subtle focus-visible:outline-offset-2 disabled:opacity-50 motion-reduce:transition-none"
    >
      <Icon testId={`${testId}-icon`} name={icon} size={20} />
      {label}
    </button>
  )
}

function SheetRow({ testId, icon, title, hint, danger, onClick }: { testId: string; icon: IconName; title: string; hint?: ReactNode; danger?: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      data-testid={testId}
      onClick={onClick}
      className={cn('flex min-h-14 w-full items-center gap-3 border-t border-divider px-1 py-2 text-start first:border-t-0', danger ? 'text-danger-fg' : 'text-fg')}
    >
      <Icon testId={`${testId}-icon`} name={icon} size={20} className={danger ? undefined : 'text-fg-muted'} />
      <span data-testid={`${testId}-text`} className="flex min-w-0 flex-col">
        <span data-testid={`${testId}-title`} className="text-body font-medium">
          {title}
        </span>
        {hint && (
          <span data-testid={`${testId}-hint`} className="text-caption font-normal text-fg-muted">
            {hint}
          </span>
        )}
      </span>
    </button>
  )
}

/** The row's actions (MobileStudentActions): Profil, Message, +1 point, then group, mute and removal. "Justifier" has no professor-side path to open, so it is not drawn. */
export function StudentSheet({
  row,
  writable,
  canMute,
  onClose,
  onProfile,
  onMessage,
  onPlusOne,
  onMove,
  onMute,
  onRemove,
}: {
  /** The student whose sheet is open; null while none is. */
  row: StudentRow | null
  writable: boolean
  canMute: boolean
  onClose: () => void
  onProfile: () => void
  onMessage: () => void
  onPlusOne: () => void
  onMove: () => void
  onMute: () => void
  onRemove: () => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const r = row
  if (!r) return null
  const rate = r.attendance.rate
  return (
    <BottomSheet
      testId="students-phone-sheet"
      open
      onClose={onClose}
      title={r.display_name}
      closeLabel={t('common.close')}
      leading={<Avatar testId="students-phone-sheet-avatar" name={r.display_name} toneKey={r.id} size={40} />}
      description={
        <span data-testid="students-phone-sheet-tags" className="flex flex-wrap items-center gap-1">
          <RowTags row={r} prefix="students-phone-sheet" />
          {rate !== null && rate < ATTENDANCE_LOW && (
            <Badge testId="students-phone-sheet-low" tone="danger">
              {formatPercent(fmt, rate, 0)}
            </Badge>
          )}
        </span>
      }
    >
      <div data-testid="students-phone-sheet-tiles" className="grid grid-cols-3 gap-2">
        <SheetTile testId="students-phone-sheet-profile" icon="users" label={t('students.sheet.profile')} onClick={onProfile} />
        <SheetTile testId="students-phone-sheet-message" icon="lock" label={t('students.sheet.message')} disabled={!writable} onClick={onMessage} />
        <SheetTile testId="students-phone-sheet-plus" icon="star" label={t('students.pointsDialog.plus')} disabled={!writable} onClick={onPlusOne} />
      </div>
      {writable && (
        <div data-testid="students-phone-sheet-list" className="mt-3 flex flex-col">
          <SheetRow
            testId="students-phone-sheet-move"
            icon="swap"
            title={t('students.menu.move')}
            hint={r.groups.length ? r.groups.map((g) => g.name).join(' · ') : t('students.unassigned')}
            onClick={onMove}
          />
          {canMute && (
            <SheetRow
              testId="students-phone-sheet-mute"
              icon="volumeOff"
              title={r.muted ? t('students.menu.unmute') : t('students.menu.mute')}
              hint={r.muted ? t('students.sheet.unmuteHint') : t('students.sheet.muteHint')}
              onClick={onMute}
            />
          )}
          <SheetRow testId="students-phone-sheet-remove" icon="trash" danger title={t('students.menu.remove')} hint={t('students.sheet.removeHint')} onClick={onRemove} />
        </div>
      )}
    </BottomSheet>
  )
}
