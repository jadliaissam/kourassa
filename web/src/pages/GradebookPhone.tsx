// The gradebook on a phone (UX11-T04, MGradebook): the grid does not fit, so
// the professor picks one evaluation and enters its grades student by
// student; the full table stays on larger screens. A manual column's grade
// is typed in the row's field and saved when the field is left (or on Enter);
// a quiz's cell, an override or an excusal is shown, not edited here.
import { FinalSwitch } from '../workspace/FinalSwitch'
import { useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type ReactNode } from 'react'
import { errorMessageKey } from '../api/messages'
import { useI18n } from '../i18n/i18n-context'
import { useFormat } from '../i18n/time-zone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { BottomSheet } from '../ui/BottomSheet'
import { Button } from '../ui/Button'
import { Icon } from '../ui/Icon'
import { Menu } from '../ui/Menu'
import { menuItemClass } from '../ui/menu-styles'
import { cn } from '../ui/cn'
import { useToast } from '../ui/toast-context'
import { entryOf, GRADEBOOK_ERRORS, gradebookExportUrl, gradebookKey, setGrade, type BookCell, type BookColumn, type BookStudent, type Gradebook } from '../workspace/gradebook-api'

/** The grade as typed, in the locale's decimal sign. */
const shown = (points: number | undefined, decimal: string) => (points === undefined ? '' : String(points).replace('.', decimal))

/** The heading's actions on a phone: the group, and one menu (export, add a column, publish). */
export function PhoneTools({
  classId,
  readOnly,
  hasColumns,
  drafts,
  provisional,
  group,
  onAdd,
  onPublish,
  onFinalize,
}: {
  classId: string
  readOnly: boolean
  hasColumns: boolean
  drafts: number
  /** The columns not counted in the gradebook yet (GF-T01). */
  provisional: number
  group: ReactNode
  onAdd: () => void
  onPublish: () => void
  onFinalize: () => void
}) {
  const { t, locale } = useI18n()
  return (
    <div data-testid="gradebook-phone-tools" className="flex items-center gap-2">
      {group}
      <Menu
        testId="gradebook-phone-more"
        label={t('gradebook.phone.more')}
        trigger={<Icon testId="gradebook-phone-more-icon" name="more" size={20} />}
        triggerClassName="inline-flex size-11 items-center justify-center rounded-xl hover:bg-surface-muted focus-visible:outline-2 focus-visible:outline-ring"
      >
        {(close) => (
          <>
            {hasColumns && (
              <>
                <a data-testid="gradebook-phone-export" role="menuitem" tabIndex={-1} href={gradebookExportUrl(classId, 'xlsx', locale)} download onClick={() => close()} className={menuItemClass}>
                  {t('gradebook.export')}
                </a>
                <a data-testid="gradebook-phone-export-csv" role="menuitem" tabIndex={-1} href={gradebookExportUrl(classId, 'csv', locale)} download onClick={() => close()} className={menuItemClass}>
                  {t('gradebook.exportCsv')}
                </a>
              </>
            )}
            {!readOnly && (
              <button
                type="button"
                data-testid="gradebook-phone-add-column"
                role="menuitem"
                tabIndex={-1}
                className={menuItemClass}
                onClick={() => {
                  close()
                  onAdd()
                }}
              >
                {t('gradebook.addColumn')}
              </button>
            )}
            {!readOnly && hasColumns && provisional > 0 && (
              <button
                type="button"
                data-testid="gradebook-phone-finalize-all"
                role="menuitem"
                tabIndex={-1}
                className={menuItemClass}
                onClick={() => {
                  close()
                  onFinalize()
                }}
              >
                {t('gradebook.final.open')} ({provisional})
              </button>
            )}
            {!readOnly && hasColumns && drafts > 0 && (
              <button
                type="button"
                data-testid="gradebook-phone-publish-all"
                role="menuitem"
                tabIndex={-1}
                className={menuItemClass}
                onClick={() => {
                  close()
                  onPublish()
                }}
              >
                {t('gradebook.publish.open')} ({drafts})
              </button>
            )}
          </>
        )}
      </Menu>
    </div>
  )
}

function GradeField({ classId, student, column, cell, decimal }: { classId: string; student: BookStudent; column: BookColumn; cell: BookCell; decimal: string }) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const server = shown(cell.points, decimal)
  // What is typed while the field is in use; null: the server's value shows.
  const [draft, setDraft] = useState<string | null>(null)
  const [invalid, setInvalid] = useState(false)
  const commit = async () => {
    const text = draft ?? server
    setDraft(null)
    const value = entryOf(text, column.max_points)
    if (value === undefined) {
      setInvalid(true)
      setDraft(text)
      return
    }
    setInvalid(false)
    if (value === (cell.points ?? null)) return
    try {
      await setGrade(qc, classId, column.id, student.member_id, value)
    } catch (err) {
      toast.push({ kind: 'error', message: t(errorMessageKey(err, GRADEBOOK_ERRORS)) })
      void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
    }
  }
  return (
    <input
      data-testid={`gradebook-phone-input-${student.member_id}`}
      aria-label={t('gradebook.entry', { name: student.name, column: column.title, max: column.max_points })}
      aria-invalid={invalid || undefined}
      inputMode="decimal"
      dir="ltr"
      enterKeyHint="next"
      value={draft ?? server}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => {
        if (draft !== null) void commit()
      }}
      onKeyDown={(e) => {
        if (e.key === 'Enter') e.currentTarget.blur()
      }}
      className={cn('h-11 w-20 shrink-0 rounded-lg border bg-surface px-2.5 text-end font-semibold tabular-nums focus-visible:outline-2 focus-visible:outline-ring', invalid ? 'border-danger' : 'border-border')}
    />
  )
}

export function PhoneBook({
  classId,
  readOnly,
  data,
  students,
  onEditColumn,
  onPublish,
}: {
  classId: string
  readOnly: boolean
  data: Gradebook
  students: BookStudent[]
  onEditColumn: (c: BookColumn) => void
  onPublish: (c: BookColumn) => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const num = (n: number) => fmt.number(n, { maximumFractionDigits: 2 })
  const decimal = fmt.locale === 'fr' ? ',' : '.'
  const [pickedId, setPickedId] = useState<string | null>(null)
  const [picking, setPicking] = useState(false)
  const opener = useRef<HTMLButtonElement>(null)
  const j = Math.max(
    0,
    data.columns.findIndex((c) => c.id === pickedId),
  )
  const column = data.columns[j]!
  const done = students.filter((s) => s.cells[j]!.status === 'graded').length
  const draft = column.published_at === null
  const kind = column.lab_id ? t('gradebook.lab') : column.presentation ? t('gradebook.kind.presentation') : column.replaces_id ? t('gradebook.kind.rattrapage') : t(column.kind === 'quiz' ? 'gradebook.quiz' : 'gradebook.kind.manual')
  const categoryName = (c: BookColumn) => data.categories.find((x) => x.id === c.category_id)?.name ?? t('gradebook.noCategory')
  const meta = (c: BookColumn) =>
    [c.published_at === null ? t('gradebook.phone.draft') : t('gradebook.phone.published'), c.final_at === null ? t('gradebook.final.provisional') : null, c.mean === null ? null : t('gradebook.mean', { mean: num(c.mean) }), (c.to_grade ?? 0) > 0 ? t('gradebook.phone.toGrade', { count: c.to_grade ?? 0 }) : null]
      .filter(Boolean)
      .join(' · ')
  return (
    <div data-testid="gradebook-phone" className="flex flex-col gap-3">
      <button
        ref={opener}
        type="button"
        data-testid="gradebook-phone-picker"
        aria-haspopup="dialog"
        onClick={() => setPicking(true)}
        className="flex min-h-14 items-center gap-2.5 rounded-2xl border border-border bg-surface px-3.5 py-3 text-start focus-visible:outline-2 focus-visible:outline-ring"
      >
        <span data-testid="gradebook-phone-picker-text" className="min-w-0 flex-1">
          <span data-testid="gradebook-phone-picker-kind" className="block truncate text-overline uppercase text-fg-muted">
            {categoryName(column)} · {kind}
          </span>
          <span data-testid="gradebook-phone-picker-title" dir="auto" className="block text-body font-semibold [overflow-wrap:anywhere]">
            {column.title}
          </span>
          <span data-testid="gradebook-phone-picker-meta" className="text-caption text-fg-muted">
            {meta(column)}
          </span>
        </span>
        <Icon testId="gradebook-phone-picker-icon" name="caretDown" size={18} />
      </button>
      <p data-testid="gradebook-phone-hint" className="text-caption text-fg-muted">
        {t('gradebook.phone.hint')}
      </p>
      <FinalSwitch testId="gradebook-phone-final" classId={classId} columnId={column.id} readOnly={readOnly} className="rounded-2xl border border-border bg-surface px-4" />
      <section data-testid="gradebook-phone-list" aria-label={t('gradebook.label')} className="rounded-2xl border border-border bg-surface px-4 py-3.5">
        <div data-testid="gradebook-phone-list-head" className="mb-1.5 flex items-center justify-between gap-2">
          <h3 data-testid="gradebook-phone-count" className="text-body font-semibold">
            {t('gradebook.phone.count', { done: fmt.number(done), total: fmt.number(students.length) })}
          </h3>
          {!readOnly && column.kind === 'manual' && (
            <Button testId="gradebook-phone-edit" variant="ghost" size="sm" aria-label={t('gradebook.column.editOf', { title: column.title })} onClick={() => onEditColumn(column)}>
              {t('gradebook.phone.edit')}
            </Button>
          )}
        </div>
        {students.length === 0 ? (
          <p data-testid="gradebook-phone-empty" className="border-t border-divider py-3 text-body-sm text-fg-muted">
            {t('gradebook.noMatch')}
          </p>
        ) : (
          <ul data-testid="gradebook-phone-rows">
            {students.map((s) => {
              const cell = s.cells[j]!
              const editable = !readOnly && column.kind === 'manual' && !column.presentation && !cell.overridden
              return (
                <li key={s.member_id} data-testid={`gradebook-phone-row-${s.member_id}`} className="flex min-h-14 items-center gap-2.5 border-t border-divider">
                  <Avatar testId={`gradebook-phone-row-${s.member_id}-avatar`} name={s.name} toneKey={s.member_id} size={30} />
                  <span data-testid={`gradebook-phone-row-${s.member_id}-text`} className="min-w-0 flex-1">
                    <span data-testid={`gradebook-phone-row-${s.member_id}-name`} dir="auto" className="block truncate text-body-sm font-semibold">
                      {s.name}
                    </span>
                    {s.final !== null && (
                      <span data-testid={`gradebook-phone-row-${s.member_id}-final`} className={cn('text-micro', s.passed ? 'text-success-fg' : 'text-danger-fg')}>
                        {t('gradebook.phone.final', { value: num(s.final) })}
                      </span>
                    )}
                  </span>
                  {editable ? <GradeField classId={classId} student={s} column={column} cell={cell} decimal={decimal} /> : <StaticCell testId={`gradebook-phone-row-${s.member_id}-value`} column={column} cell={cell} num={num} />}
                </li>
              )
            })}
          </ul>
        )}
      </section>
      {!readOnly && draft && (
        // The sheet's action bar: the selected column's publication, kept in reach.
        <div data-testid="gradebook-phone-publish-bar" className="sticky bottom-0 z-10 -mx-4 flex border-t border-border bg-surface px-4 pt-2.5 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
          <Button testId="gradebook-phone-publish" size="lg" className="flex-1" onClick={() => onPublish(column)}>
            {t('gradebook.phone.publishColumn')}
          </Button>
        </div>
      )}
      <BottomSheet testId="gradebook-phone-sheet" open={picking} onClose={() => setPicking(false)} title={t('gradebook.phone.pick')} closeLabel={t('common.close')}>
        <ul data-testid="gradebook-phone-sheet-list" className="flex flex-col">
          {data.columns.map((c) => (
            <li key={c.id} data-testid={`gradebook-phone-pick-${c.id}-item`}>
              <button
                type="button"
                data-testid={`gradebook-phone-pick-${c.id}`}
                aria-current={c.id === column.id || undefined}
                onClick={() => {
                  setPickedId(c.id)
                  setPicking(false)
                }}
                className={cn('flex min-h-14 w-full items-center gap-2.5 border-t border-divider py-2 text-start focus-visible:outline-2 focus-visible:outline-ring', c.id === column.id && 'text-accent')}
              >
                <span data-testid={`gradebook-phone-pick-${c.id}-text`} className="min-w-0 flex-1">
                  <span data-testid={`gradebook-phone-pick-${c.id}-title`} dir="auto" className="block text-body-sm font-semibold [overflow-wrap:anywhere]">
                    {c.title}
                  </span>
                  <span data-testid={`gradebook-phone-pick-${c.id}-meta`} className="text-micro text-fg-muted">
                    {categoryName(c)} · {meta(c)}
                  </span>
                </span>
                {c.id === column.id && <Icon testId={`gradebook-phone-pick-${c.id}-check`} name="check" size={18} />}
              </button>
            </li>
          ))}
        </ul>
      </BottomSheet>
    </div>
  )
}

/** A cell that is not typed here: its grade, or what stands for it. */
function StaticCell({ testId, column, cell, num }: { testId: string; column: BookColumn; cell: BookCell; num: (n: number) => string }) {
  const { t } = useI18n()
  if (cell.status === 'excused') return <Badge testId={testId}>{t('gradebook.legend.excused')}</Badge>
  if (cell.status === 'missing') return <Badge testId={testId} tone="danger">{t('gradebook.phone.absent')}</Badge>
  if (cell.to_grade) return <Badge testId={testId} tone="todo">{t('gradebook.toGradeShort')}</Badge>
  if (cell.outside)
    return (
      <span data-testid={testId} data-outside="true" title={t('gradebook.outsideShort')} aria-label={t('gradebook.outsideShort')} className="text-caption text-fg-muted">
        {t('gradebook.outsideShort')}
      </span>
    )
  if (cell.status === 'pending')
    return (
      <span data-testid={testId} aria-label={t('gradebook.status.pending')} className="text-fg-muted">
        –
      </span>
    )
  const v = column.kind === 'manual' && cell.points !== undefined ? cell.points : (cell.value ?? 0)
  return (
    <span data-testid={testId} dir="ltr" className="min-w-12 text-end font-semibold tabular-nums">
      {num(v)}
    </span>
  )
}
