// The class's gradebook (M3-T14, UX11-T02): the heading with its actions, the
// two views (Carnet, Catégories et règles), the KPIs, the warnings, the
// filters and the grid. The grid has one row per student, the columns
// grouped by category with each category's average, then the final grade.
// The names and the header stay in place; rows are virtualized (the visible
// ones, a few around, and the one holding the active cell).
//
// Keyboard: the arrows move from cell to cell; on a manual column, typing a
// grade starts the entry, Enter saves it and goes down, Tab saves and goes to
// the next column, Escape gives up. A quiz's cell is read-only: Enter opens
// its override (a value or an excusal, with a reason); Shift+Enter opens the
// override of any cell. Grades are saved one at a time, in order.
//
// A column's grades are a draft until published (M3-T16): "Publier" lists
// the drafts, all ticked; publishing tells each concerned student once.
//
// A rattrapage column (M3-T15) follows the column it replaces; where a
// student has a rattrapage grade, that column's cell shows what it then
// counts for, by the class's rule.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type FormEvent, type KeyboardEvent, type ReactNode } from 'react'
import { ConfirmModal, FormError } from '../admin/period-ui'
import { errorMessageKey } from '../api/messages'
import { zonedDayStart } from '../i18n/format'
import { useI18n } from '../i18n/i18n-context'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { WithTimeZone } from '../i18n/WithTimeZone'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { buttonClasses } from '../ui/button-styles'
import { Checkbox } from '../ui/Checkbox'
import { EmptyState } from '../ui/EmptyState'
import { ChipRow, FilterChip } from '../ui/FilterChip'
import { Icon } from '../ui/Icon'
import { InfoBanner } from '../ui/InfoBanner'
import { Input } from '../ui/Input'
import { Menu } from '../ui/Menu'
import { menuItemClass } from '../ui/menu-styles'
import { Modal } from '../ui/Modal'
import { SearchField } from '../ui/SearchField'
import { Select } from '../ui/Select'
import { Skeleton } from '../ui/Skeleton'
import { StatCard, StatGrid } from '../ui/StatCard'
import { Tabs } from '../ui/Tabs'
import { Textarea } from '../ui/Textarea'
import { cn } from '../ui/cn'
import { useToast } from '../ui/toast-context'
import { wallClock } from '../workspace/attendance-api'
import { groupsQuery } from '../workspace/class-members-api'
import {
  COLUMN_TITLE_MAX,
  createColumn,
  deleteColumn,
  entryOf,
  GRADEBOOK_ERRORS,
  gradebookExportUrl,
  gradebookKey,
  gradebookQuery,
  pointsOf,
  finalizeGrades,
  publishGrades,
  REASON_MAX,
  removeOverride,
  replaceable,
  setExcluded,
  setGrade,
  setOverride,
  updateColumn,
  type BookCategory,
  type BookCell,
  type BookColumn,
  type BookStudent,
  type Gradebook,
  unfinalizeGrades,
  unpublishGrades,
} from '../workspace/gradebook-api'
import { SCALE } from '../workspace/grading-api'
import { useIsPhone } from '../ui/useIsPhone'
import { PhoneBook, PhoneTools } from './GradebookPhone'

export const BOOK_ROW_HEIGHT = 44
const OVERSCAN = 8
/** Without a layout (tests), the viewport is taken as this tall. */
const FALLBACK_VIEWPORT = 600
/** The grid's track widths, in rem: the names, a column, a category's average (the final is a column). */
const NAME_W = 13.125
const COL_W = 8.25
const AVG_W = 6
/** The header's two lines: the categories' band, then the columns. */
const BAND_HEIGHT = '1.875rem'
const COLUMNS_HEIGHT = '7.75rem'
const HEAD_HEIGHT = `calc(${BAND_HEIGHT} + ${COLUMNS_HEIGHT} + 1px)`

/** A category band's colors, in the categories' order (the artboard's accent, amber and neutral tags). */
const BAND_TONES = ['bg-accent-subtle text-accent-fg-strong', 'bg-warning-subtle text-warning-fg', 'bg-neutral-subtle text-fg-secondary', 'bg-success-subtle text-success-fg']

type Slot = { kind: 'col'; j: number; column: BookColumn } | { kind: 'avg'; i: number; category: BookCategory } | { kind: 'final' }
interface Band {
  key: string
  label: string
  span: number
  category?: BookCategory
  tone: string
}
interface CellRef {
  member: string
  col: string
}
interface Editing extends CellRef {
  text: string
  invalid: boolean
}

type View = 'book' | 'rules'
type Filter = 'all' | 'unvalidated' | 'toGrade' | 'absences'
const FILTERS: Record<Filter, (s: BookStudent) => boolean> = {
  all: () => true,
  // The others of the "validated" count: no final yet is not validated either.
  unvalidated: (s) => s.passed !== true,
  toGrade: (s) => s.cells.some((c) => c.to_grade === true),
  absences: (s) => s.cells.some((c) => c.status === 'missing'),
}

const keyOf = (member: string, col: string) => `${member}:${col}`
/** A name as searched: without accents or case. */
const fold = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/** The grid's columns in order: each category's columns then its average, the columns without a category, the final. */
function layoutOf(book: Gradebook, none: string, final: string) {
  const slots: Slot[] = []
  const bands: Band[] = []
  const placed = new Set<number>()
  book.categories.forEach((category, i) => {
    const before = slots.length
    book.columns.forEach((column, j) => {
      if (column.category_id !== category.id) return
      slots.push({ kind: 'col', j, column })
      placed.add(j)
    })
    if (slots.length === before) return
    slots.push({ kind: 'avg', i, category })
    bands.push({ key: category.id, label: category.name, span: slots.length - before, category, tone: BAND_TONES[bands.length % BAND_TONES.length]! })
  })
  const before = slots.length
  book.columns.forEach((column, j) => {
    if (!placed.has(j)) slots.push({ kind: 'col', j, column })
  })
  if (slots.length > before) bands.push({ key: 'none', label: none, span: slots.length - before, tone: 'bg-neutral-subtle text-fg-secondary' })
  slots.push({ kind: 'final' })
  bands.push({ key: 'final', label: final, span: 1, tone: 'bg-inverse text-inverse-fg' })
  const widths = slots.map((s) => (s.kind === 'avg' ? AVG_W : COL_W))
  return {
    slots,
    bands,
    nav: slots.flatMap((s) => (s.kind === 'col' ? [s.j] : [])),
    template: `${NAME_W}rem ${widths.map((w) => `${w}rem`).join(' ')}`,
    width: `${NAME_W + widths.reduce((a, b) => a + b, 0)}rem`,
  }
}

/** The first visible row of a scrolled node; it changes only at a row boundary. */
function useFirstRow(node: HTMLDivElement | null) {
  const subscribe = useCallback(
    (cb: () => void) => {
      node?.addEventListener('scroll', cb, { passive: true })
      window.addEventListener('resize', cb)
      return () => {
        node?.removeEventListener('scroll', cb)
        window.removeEventListener('resize', cb)
      }
    },
    [node],
  )
  const top = useSyncExternalStore(subscribe, () => Math.floor((node?.scrollTop ?? 0) / BOOK_ROW_HEIGHT))
  const rows = useSyncExternalStore(subscribe, () => Math.ceil((node?.clientHeight || FALLBACK_VIEWPORT) / BOOK_ROW_HEIGHT))
  return { top, rows }
}

/**
 * The Notes tab's gradebook: heading and actions, the two views and, in the
 * book view, the KPIs, warnings, filters and grid. `settings` is the other
 * view (the categories and the rules).
 */
export function GradebookGrid({ classId, readOnly, settings }: { classId: string; readOnly: boolean; settings: ReactNode }) {
  const { t, locale } = useI18n()
  const book = useQuery(gradebookQuery(classId))
  const groups = useQuery(groupsQuery(classId)).data ?? []
  const [view, setView] = useState<View>('book')
  const [group, setGroup] = useState('')
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState<Filter>('all')
  const [columnForm, setColumnForm] = useState<{ column: BookColumn | null } | null>(null)
  const [publishing, setPublishing] = useState<string | boolean>(false)
  // "Ajouter au carnet" (GF-T01): its own dialog, apart from the publication.
  const [finalizing, setFinalizing] = useState<string | boolean>(false)
  const phone = useIsPhone()
  const data = book.data
  const drafts = data?.summary.drafts ?? 0
  const provisional = data?.summary.provisional ?? 0
  const students = useMemo(() => {
    if (!data) return []
    const q = fold(search.trim())
    return data.students.filter((s) => (!group || s.group_ids.includes(group)) && (q === '' || fold(s.name).includes(q)) && FILTERS[filter](s))
  }, [data, group, search, filter])
  return (
    <section data-testid="gradebook" aria-labelledby="gradebook-title" className="flex flex-col gap-4">
      <div data-testid="gradebook-heading" className="flex flex-wrap items-end justify-between gap-3">
        <div data-testid="gradebook-heading-text" className="min-w-0">
          <h2 id="gradebook-title" data-testid="gradebook-title" className="text-title-root md:text-title-1">
            {t('gradebook.title')}
          </h2>
          <p data-testid="gradebook-hint" className="max-md:hidden text-body-sm text-fg-muted md:text-body">
            {t('gradebook.hint', { scale: data?.rules.scale ?? SCALE })}
          </p>
        </div>
        {view === 'book' && data && phone && (
          <PhoneTools
            classId={classId}
            readOnly={readOnly}
            hasColumns={data.columns.length > 0}
            drafts={drafts}
            provisional={provisional}
            group={
              groups.length > 0 ? (
                <Select
                  testId="gradebook-phone-group"
                  variant="chip"
                  label={t('gradebook.group')}
                  value={group}
                  options={[{ value: '', label: t('attendance.wholeClass') }, ...groups.map((g) => ({ value: g.id, label: `${t(`students.kind.${g.kind}`)} ${g.name}` }))]}
                  onChange={(e) => setGroup(e.target.value)}
                />
              ) : null
            }
            onAdd={() => setColumnForm({ column: null })}
            onPublish={() => setPublishing(true)}
            onFinalize={() => setFinalizing(true)}
          />
        )}
        {view === 'book' && data && !phone && (
          <div data-testid="gradebook-tools" className="flex flex-wrap items-center gap-2">
            {groups.length > 0 && (
              <Select
                testId="gradebook-group"
                variant="chip"
                label={t('gradebook.group')}
                value={group}
                options={[{ value: '', label: t('attendance.wholeClass') }, ...groups.map((g) => ({ value: g.id, label: `${t(`students.kind.${g.kind}`)} ${g.name}` }))]}
                onChange={(e) => setGroup(e.target.value)}
              />
            )}
            {data.columns.length > 0 && (
              // Also on an archived class: the grades to keep before its purge (M3-T22).
              <Menu
                testId="gradebook-export-menu"
                label={t('gradebook.exportMenu')}
                trigger={
                  <>
                    <Icon testId="gradebook-export-menu-icon" name="download" size={16} />
                    {t('gradebook.exportMenu')}
                    <Icon testId="gradebook-export-menu-caret" name="caretDown" size={16} />
                  </>
                }
                triggerClassName={buttonClasses('secondary', 'md')}
              >
                {(close) => (
                  <>
                    <a data-testid="gradebook-export" role="menuitem" tabIndex={-1} href={gradebookExportUrl(classId, 'xlsx', locale)} download onClick={() => close()} className={menuItemClass}>
                      {t('gradebook.export')}
                    </a>
                    <a data-testid="gradebook-export-csv" role="menuitem" tabIndex={-1} href={gradebookExportUrl(classId, 'csv', locale)} download onClick={() => close()} className={menuItemClass}>
                      {t('gradebook.exportCsv')}
                    </a>
                  </>
                )}
              </Menu>
            )}
            {!readOnly && (
              <Button testId="gradebook-add-column" variant="secondary" onClick={() => setColumnForm({ column: null })}>
                <Icon testId="gradebook-add-column-icon" name="plus" className="size-4" />
                {t('gradebook.addColumn')}
              </Button>
            )}
            {!readOnly && data.columns.length > 0 && (
              <Button testId="gradebook-finalize" variant="secondary" disabled={provisional === 0} onClick={() => setFinalizing(true)}>
                <Icon testId="gradebook-finalize-icon" name="check" className="size-4" />
                {t('gradebook.final.open')}
                {provisional > 0 && (
                  <span data-testid="gradebook-finalize-count" aria-label={`${t('gradebook.kpi.provisional')} : ${provisional}`} className="inline-flex h-5 min-w-5 items-center justify-center rounded-pill bg-neutral-subtle px-1.5 text-micro tabular-nums">
                    {provisional}
                  </span>
                )}
              </Button>
            )}
            {!readOnly && data.columns.length > 0 && (
              <Button testId="gradebook-publish" disabled={drafts === 0} onClick={() => setPublishing(true)}>
                <Icon testId="gradebook-publish-icon" name="send" className="size-4" />
                {t('gradebook.publish.open')}
                {drafts > 0 && (
                  <span data-testid="gradebook-publish-count" aria-label={t('gradebook.publish.count', { count: drafts })} className="inline-flex h-5 min-w-5 items-center justify-center rounded-pill bg-brand-fg/25 px-1.5 text-micro tabular-nums">
                    {drafts}
                  </span>
                )}
              </Button>
            )}
          </div>
        )}
      </div>
      <Tabs
        testId="gradebook-views"
        label={t('gradebook.view.label')}
        value={view}
        onChange={(v) => setView(v as View)}
        tabs={[
          {
            id: 'book',
            label: t('gradebook.view.book'),
            content: !data ? (
              book.isError ? (
                <FormError testId="gradebook-error" message={t(errorMessageKey(book.error, GRADEBOOK_ERRORS))} />
              ) : (
                <BookSkeleton />
              )
            ) : (
              <BookTab
                classId={classId}
                readOnly={readOnly}
                data={data}
                students={students}
                search={search}
                onSearch={setSearch}
                filter={filter}
                onFilter={setFilter}
                filtered={group !== '' || search.trim() !== '' || filter !== 'all'}
                onEditColumn={(column) => setColumnForm({ column })}
                onPublish={(column) => setPublishing(column.id)}
                onFinalize={(column) => setFinalizing(column.id)}
                phone={phone}
              />
            ),
          },
          { id: 'rules', label: t('gradebook.view.rules'), content: settings },
        ]}
      />
      {data && (
        <>
          {publishing && <PublishDialog classId={classId} columns={data.columns} only={typeof publishing === 'string' ? publishing : undefined} auto={data.rules.grade_release === 'auto'} onClose={() => setPublishing(false)} />}
          {finalizing && <PublishDialog mode="finalize" classId={classId} columns={data.columns} only={typeof finalizing === 'string' ? finalizing : undefined} auto={false} onClose={() => setFinalizing(false)} />}
          {columnForm && <ColumnDialog key={columnForm.column?.id ?? 'new'} classId={classId} categories={data.categories} columns={data.columns} column={columnForm.column} onDone={() => setColumnForm(null)} />}
        </>
      )}
    </section>
  )
}

/** The book view while the gradebook is read: the KPIs, the filters and the grid in their final places. */
function BookSkeleton() {
  return (
    <div data-testid="gradebook-loading" aria-hidden="true" className="flex flex-col gap-4">
      <div data-testid="gradebook-loading-kpis" className="grid grid-cols-2 gap-2.5 md:grid-cols-4 md:gap-3">
        {[0, 1, 2, 3].map((i) => (
          <Skeleton key={i} testId={`gradebook-loading-kpi-${i}`} className="h-24 rounded-xl" />
        ))}
      </div>
      <Skeleton testId="gradebook-loading-filters" className="h-9.5 w-full max-w-md rounded-md" />
      <Skeleton testId="gradebook-loading-grid" className="h-80 rounded-2xl" />
    </div>
  )
}

/** The weights as the KPI says them: "Contrôle continu 30 % + TP 20 %", then what does not count yet. */
function averageNote(data: Gradebook, t: ReturnType<typeof useI18n>['t'], pct: (n: number) => string) {
  const total = data.categories.reduce((s, c) => s + c.weight, 0)
  const counted = new Set(data.summary.counted_categories)
  const parts: string[] = []
  const heard = data.categories.filter((c) => counted.has(c.id)).map((c) => `${c.name} ${pct(total > 0 ? (c.weight / total) * 100 : 0)}`)
  if (heard.length > 0) parts.push(heard.join(' + '))
  for (const c of data.categories) if (!counted.has(c.id)) parts.push(t('gradebook.kpi.notYet', { name: c.name }))
  return parts.join(' · ')
}

function BookTab({
  classId,
  readOnly,
  data,
  students,
  search,
  onSearch,
  filter,
  onFilter,
  filtered,
  onEditColumn,
  onPublish,
  onFinalize,
  phone,
}: {
  classId: string
  readOnly: boolean
  data: Gradebook
  students: BookStudent[]
  search: string
  onSearch: (s: string) => void
  filter: Filter
  onFilter: (f: Filter) => void
  filtered: boolean
  onEditColumn: (c: BookColumn) => void
  onPublish: (c: BookColumn) => void
  onFinalize: (c: BookColumn) => void
  phone: boolean
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const { orgId } = useParams({ strict: false }) as { orgId?: string }
  const s = data.summary
  const num = (n: number) => fmt.number(n, { maximumFractionDigits: 2 })
  const pct = (n: number) => `${fmt.number(n, { maximumFractionDigits: 1 })} %`
  const exclude = useMutation({
    mutationFn: ({ column, excluded }: { column: BookColumn; excluded: boolean }) => setExcluded(qc, classId, column.id, excluded),
    onSuccess: (_, { column, excluded }) => toast.push({ kind: 'success', message: t(excluded ? 'gradebook.excludeDone' : 'gradebook.includeDone', { title: column.title }) }),
    onError: (err) => toast.push({ kind: 'error', message: t(errorMessageKey(err, GRADEBOOK_ERRORS)) }),
  })
  // A closed quiz nobody sat (or a past manual column left blank): every student counts 0, so the professor looks before publishing.
  const checks = data.columns.filter((c) => c.readiness === 'check' && !c.excluded)
  const note = averageNote(data, t, pct)
  const chips: { id: Filter; count: number }[] = [
    { id: 'all', count: s.students },
    { id: 'unvalidated', count: s.students - s.validated },
    { id: 'toGrade', count: s.with_to_grade },
    { id: 'absences', count: s.with_missing },
  ]
  if (phone && data.columns.length > 0) {
    return (
      <div data-testid="gradebook-phone-book" className="flex flex-col gap-3.5">
        <PhoneBook classId={classId} readOnly={readOnly} data={data} students={students} onEditColumn={onEditColumn} onPublish={onPublish} />
      </div>
    )
  }
  return (
    <div data-testid="gradebook-book" className="flex flex-col gap-3.5">
      <StatGrid testId="gradebook-kpis" label={t('gradebook.kpi.label')}>
        <StatCard
          testId="gradebook-kpi-average"
          label={t('gradebook.kpi.average')}
          value={s.class_average === null ? '–' : num(s.class_average)}
          unit={s.class_average === null ? undefined : `/${data.rules.scale}`}
          note={note || undefined}
        />
        <StatCard
          testId="gradebook-kpi-validated"
          label={t('gradebook.kpi.validated')}
          value={
            <span data-testid="gradebook-kpi-validated-figure" dir="ltr">
              {fmt.number(s.validated)} / {fmt.number(s.students)}
            </span>
          }
          note={t('gradebook.kpi.validatedNote', { passMark: num(data.rules.pass_mark) })}
        />
        <StatCard testId="gradebook-kpi-to-grade" label={t('gradebook.kpi.toGrade')} value={fmt.number(s.to_grade)} tone={s.to_grade > 0 ? 'todo' : 'default'} note={t('gradebook.kpi.toGradeNote')} />
        <StatCard testId="gradebook-kpi-drafts" label={t('gradebook.kpi.drafts')} value={t('gradebook.kpi.draftsValue', { count: s.drafts })} note={t('gradebook.kpi.draftsNote')} />
        {s.provisional > 0 && (
          <StatCard testId="gradebook-kpi-provisional" label={t('gradebook.kpi.provisional')} value={t('gradebook.kpi.draftsValue', { count: s.provisional })} tone="todo" />
        )}
      </StatGrid>
      {checks.map((c) => (
        <InfoBanner
          key={c.id}
          testId={`gradebook-check-${c.id}`}
          live="none"
          title={t('gradebook.check.title', { title: c.title })}
          actions={
            <>
              {c.kind === 'quiz' && orgId && (
                <Link data-testid={`gradebook-check-${c.id}-open-link`} to="/workspace/$orgId/classes/$classId/quizzes/$quizId" params={{ orgId, classId, quizId: c.id }} className="font-semibold hover:underline">
                  {t('gradebook.check.openQuiz')}
                </Link>
              )}
              {!readOnly && (
                <Button testId={`gradebook-check-${c.id}-exclude`} variant="secondary" size="sm" loading={exclude.isPending && exclude.variables?.column.id === c.id} onClick={() => exclude.mutate({ column: c, excluded: true })}>
                  {t('gradebook.exclude')}
                </Button>
              )}
            </>
          }
        >
          {t(c.kind === 'quiz' ? 'gradebook.check.quiz' : 'gradebook.check.manual', { count: c.missing })}
        </InfoBanner>
      ))}
      {data.columns.length > 0 && (
        <div data-testid="gradebook-filters" className="flex flex-wrap items-center gap-2">
          <SearchField
            testId="gradebook-search"
            label={t('gradebook.search')}
            placeholder={t('gradebook.search')}
            variant="bordered"
            size="md"
            value={search}
            onChange={onSearch}
            clearLabel={t('gradebook.searchClear')}
            className="min-w-0 flex-[0_1_16.25rem]"
          />
          <ChipRow testId="gradebook-filter-chips" label={t('gradebook.filter.label')} className="md:items-center">
            {chips.map((c) => (
              <FilterChip key={c.id} testId={`gradebook-filter-${c.id}`} pressed={filter === c.id} count={fmt.number(c.count)} onClick={() => onFilter(c.id)}>
                {t(`gradebook.filter.${c.id}`)}
              </FilterChip>
            ))}
          </ChipRow>
          <Legend passMark={num(data.rules.pass_mark)} />
        </div>
      )}
      {data.columns.length === 0 ? (
        <EmptyState testId="gradebook-empty" icon="inbox" title={t('gradebook.empty')} description={t('gradebook.emptyHint')} />
      ) : students.length === 0 ? (
        <EmptyState
          testId="gradebook-no-students"
          icon="inbox"
          title={t(filtered ? 'gradebook.noMatch' : 'gradebook.noStudents')}
          description={t(filtered ? 'gradebook.noMatchHint' : 'gradebook.noStudentsHint')}
        />
      ) : (
        <BookGrid classId={classId} readOnly={readOnly} data={data} students={students} filtered={filtered} onEditColumn={onEditColumn} onFinalize={onFinalize} onToggleExcluded={(column) => exclude.mutate({ column, excluded: !column.excluded })} />
      )}
    </div>
  )
}

/** What the grid's markers mean, at the end of the filters' line. */
function Legend({ passMark }: { passMark: string }) {
  const { t } = useI18n()
  return (
    <div data-testid="gradebook-legend" className="flex flex-wrap gap-x-2.5 gap-y-1 text-micro text-fg-muted md:ms-auto">
      <span data-testid="gradebook-legend-missing" className="inline-flex items-center gap-1">
        <span data-testid="gradebook-legend-missing-key" className="font-bold text-danger-fg uppercase">
          {t('gradebook.missingShort')} 0
        </span>
        {t('gradebook.legend.missing')}
      </span>
      <span data-testid="gradebook-legend-excused" className="inline-flex items-center gap-1">
        <span data-testid="gradebook-legend-excused-key" className="font-semibold text-accent">
          {t('gradebook.excusedShort')}
        </span>
        {t('gradebook.legend.excused')}
      </span>
      <span data-testid="gradebook-legend-rattrapage" className="inline-flex items-center gap-1">
        <s data-testid="gradebook-legend-rattrapage-old" dir="ltr">
          7
        </s>
        <strong data-testid="gradebook-legend-rattrapage-new" dir="ltr" className="font-semibold text-fg">
          12,25
        </strong>
        {t('gradebook.legend.rattrapage')}
      </span>
      <span data-testid="gradebook-legend-override" className="inline-flex items-center gap-1">
        <span data-testid="gradebook-legend-override-dot" aria-hidden className="size-1.5 rounded-full bg-warning" />
        {t('gradebook.legend.override')}
      </span>
      <span data-testid="gradebook-legend-below" className="inline-flex items-center gap-1">
        <span data-testid="gradebook-legend-below-key" className="font-semibold text-danger-fg" dir="ltr">
          &lt; {passMark}
        </span>
        {t('gradebook.legend.below')}
      </span>
    </div>
  )
}

function BookGrid({
  classId,
  readOnly,
  data,
  students,
  filtered,
  onEditColumn,
  onFinalize,
  onToggleExcluded,
}: {
  classId: string
  readOnly: boolean
  data: Gradebook
  students: BookStudent[]
  filtered: boolean
  onEditColumn: (c: BookColumn) => void
  onFinalize: (c: BookColumn) => void
  onToggleExcluded: (c: BookColumn) => void
}) {
  const { t, dir } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const toast = useToast()
  const [scroller, setScroller] = useState<HTMLDivElement | null>(null)
  const [active, setActive] = useState<CellRef | null>(null)
  const [editing, setEditing] = useState<Editing | null>(null)
  // Grades typed and not yet answered by the server, by cell.
  const [pending, setPending] = useState<Record<string, number | null>>({})
  const [overriding, setOverriding] = useState<CellRef | null>(null)
  const [withdrawing, setWithdrawing] = useState<BookColumn | null>(null)
  // A column taken back out of the gradebook (GF-T01): confirmed, its grades stay.
  const [removing, setRemoving] = useState<BookColumn | null>(null)
  const remove = useMutation({
    mutationFn: (c: BookColumn) => unfinalizeGrades(qc, classId, [c.id]),
    onSuccess: () => {
      setRemoving(null)
      toast.push({ kind: 'success', message: t('gradebook.final.removed') })
    },
  })
  const withdraw = useMutation({
    mutationFn: (c: BookColumn) => unpublishGrades(qc, classId, [c.id]),
    onSuccess: () => {
      setWithdrawing(null)
      toast.push({ kind: 'success', message: t('gradebook.publish.withdrawn') })
    },
  })
  // The cell to focus once rendered (a move, the end of an entry, a dialog closed): each request is a new object.
  const [focusOn, setFocusOn] = useState<CellRef | null>(null)
  const queue = useRef<Promise<void>>(Promise.resolve())
  // The entry in progress as the handlers see it: a commit and the blur it causes do not both save.
  const entry = useRef<Editing | null>(null)

  const layout = useMemo(() => layoutOf(data, t('gradebook.noCategory'), t('gradebook.final')), [data, t])
  const { top, rows: visible } = useFirstRow(scroller)

  useEffect(() => {
    if (!focusOn || !scroller) return
    const el = scroller.querySelector<HTMLElement>(`[data-testid="gradebook-cell-${focusOn.member}-${focusOn.col}"]`)
    if (!el) return
    el.focus({ preventScroll: true })
    // Under the sticky header and names: the cells' scroll margins keep it in view.
    el.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
  }, [focusOn, scroller])

  const passMark = data.rules.pass_mark
  const num = (n: number) => fmt.number(n, { maximumFractionDigits: 2 })
  const setEntry = (e: Editing | null) => {
    entry.current = e
    setEditing(e)
  }
  const goTo = (member: string, col: string) => {
    setActive({ member, col })
    setFocusOn({ member, col })
  }
  /** Moves from a cell by rows and columns, staying inside the grid. */
  const move = (from: CellRef, dr: number, dc: number) => {
    const r = students.findIndex((s) => s.member_id === from.member)
    const c = layout.nav.findIndex((j) => data.columns[j]!.id === from.col)
    if (r < 0 || c < 0) return
    const nr = Math.min(students.length - 1, Math.max(0, r + dr))
    const nc = Math.min(layout.nav.length - 1, Math.max(0, c + dc))
    goTo(students[nr]!.member_id, data.columns[layout.nav[nc]!]!.id)
  }
  const find = (ref: CellRef) => {
    const j = data.columns.findIndex((c) => c.id === ref.col)
    const student = data.students.find((s) => s.member_id === ref.member)
    return j >= 0 && student ? { student, column: data.columns[j]!, cell: student.cells[j]! } : null
  }
  const editable = (column: BookColumn, cell: BookCell) => !readOnly && column.kind === 'manual' && !column.presentation && !cell.overridden

  const save = (ref: CellRef, value: number | null) => {
    const key = keyOf(ref.member, ref.col)
    setPending((p) => ({ ...p, [key]: value }))
    queue.current = queue.current.then(async () => {
      try {
        await setGrade(qc, classId, ref.col, ref.member, value)
      } catch (err) {
        toast.push({ kind: 'error', message: t(errorMessageKey(err, GRADEBOOK_ERRORS)) })
        void qc.invalidateQueries({ queryKey: gradebookKey(classId) })
      } finally {
        setPending((p) => {
          // A later entry in the same cell is still on its way: it stays shown.
          if (!(key in p) || p[key] !== value) return p
          return Object.fromEntries(Object.entries(p).filter(([k]) => k !== key))
        })
      }
    })
  }
  const startEdit = (ref: CellRef, text: string) => {
    setActive(ref)
    setEntry({ ...ref, text, invalid: false })
  }
  /** Ends the entry: saved when it is a grade (or empty) and differs; false when it is not a grade. */
  const commit = (): boolean => {
    const e = entry.current
    if (!e) return true
    const found = find(e)
    if (!found) {
      setEntry(null)
      return true
    }
    const value = entryOf(e.text, found.column.max_points)
    if (value === undefined) {
      setEntry({ ...e, invalid: true })
      return false
    }
    const key = keyOf(e.member, e.col)
    const current = key in pending ? pending[key]! : (found.cell.points ?? null)
    if (value !== current) save(e, value)
    setEntry(null)
    return true
  }
  /** Enter on a cell: the entry of a manual cell, the override of the others. */
  const open = (ref: CellRef, override: boolean) => {
    const found = find(ref)
    if (!found || readOnly) return
    if (!override && editable(found.column, found.cell)) {
      const key = keyOf(ref.member, ref.col)
      const shown = key in pending ? pending[key] : (found.cell.points ?? null)
      startEdit(ref, shown === null || shown === undefined ? '' : String(shown).replace('.', fmt.locale === 'fr' ? ',' : '.'))
    } else {
      setActive(ref)
      setOverriding(ref)
    }
  }
  const forward = dir === 'rtl' ? -1 : 1
  const onCellKey = (e: KeyboardEvent<HTMLElement>, ref: CellRef) => {
    if (e.target !== e.currentTarget || e.ctrlKey || e.metaKey || e.altKey) return
    const step: Record<string, [number, number]> = {
      ArrowDown: [1, 0],
      ArrowUp: [-1, 0],
      ArrowRight: [0, forward],
      ArrowLeft: [0, -forward],
      PageDown: [10, 0],
      PageUp: [-10, 0],
      Home: [0, -layout.nav.length],
      End: [0, layout.nav.length],
    }
    const by = step[e.key]
    if (by) {
      e.preventDefault()
      move(ref, by[0], by[1])
      return
    }
    if (e.key === 'Enter' || e.key === 'F2') {
      e.preventDefault()
      open(ref, e.shiftKey)
      return
    }
    const found = find(ref)
    if (!found || !editable(found.column, found.cell)) return
    if (/^[0-9٠-٩۰-۹.,٫]$/.test(e.key)) {
      e.preventDefault()
      startEdit(ref, e.key)
    } else if (e.key === 'Backspace' || e.key === 'Delete') {
      e.preventDefault()
      startEdit(ref, '')
    }
  }
  const onEntryKey = (e: KeyboardEvent<HTMLInputElement>) => {
    const cur = entry.current
    if (!cur) return
    const ref = { member: cur.member, col: cur.col }
    const done = (dr: number, dc: number) => {
      e.preventDefault()
      if (commit()) move(ref, dr, dc)
    }
    if (e.key === 'Enter') done(e.shiftKey ? -1 : 1, 0)
    else if (e.key === 'Tab') done(0, e.shiftKey ? -1 : 1)
    else if (e.key === 'ArrowDown') done(1, 0)
    else if (e.key === 'ArrowUp') done(-1, 0)
    else if (e.key === 'Escape') {
      e.preventDefault()
      setEntry(null)
      setFocusOn(ref)
    }
  }
  // Leaving the entry otherwise (a click elsewhere) saves a grade and drops what is not one.
  const onEntryBlur = () => {
    if (entry.current && !commit()) setEntry(null)
  }

  const { template, width } = layout
  const first = Math.max(0, top - OVERSCAN)
  const last = Math.min(students.length, top + visible + OVERSCAN)
  // In row order, the active row included even outside the window (its
  // focus must not fall to the page): a row that scrolls out keeps its place
  // among its siblings, so React never moves the node that holds the focus.
  const indexes: number[] = []
  for (let i = first; i < last; i++) indexes.push(i)
  const activeRow = active ? students.findIndex((s) => s.member_id === active.member) : -1
  if (activeRow >= 0 && activeRow < first) indexes.unshift(activeRow)
  else if (activeRow >= last) indexes.push(activeRow)
  // One cell of the grid is in the tab order: the active one, or the first.
  const activeListed = active !== null && activeRow >= 0 && layout.nav.some((j) => data.columns[j]!.id === active.col)
  const tabStop = active && activeListed ? active : students[0] && layout.nav.length > 0 ? { member: students[0].member_id, col: data.columns[layout.nav[0]!]!.id } : null
  const activeCell = active ? find(active) : null
  const overridden = overriding ? find(overriding) : null
  const totalWeight = data.categories.reduce((s, c) => s + c.weight, 0)
  const counted = new Set(data.summary.counted_categories)

  return (
    <>
      <section data-testid="gradebook-card" aria-label={t('gradebook.label')} className="overflow-hidden rounded-2xl border border-border bg-surface">
        <div
          ref={setScroller}
          data-testid="gradebook-scroller"
          role="grid"
          aria-label={t('gradebook.label')}
          aria-rowcount={students.length + 2}
          aria-colcount={layout.slots.length + 1}
          aria-readonly={readOnly || undefined}
          className="relative max-h-[70dvh] overflow-auto"
        >
          <div data-testid="gradebook-head" role="rowgroup" className="sticky top-0 z-20 border-b border-border bg-surface-subtle" style={{ width, height: HEAD_HEIGHT }}>
            <div data-testid="gradebook-bands" role="row" aria-rowindex={1} className="grid" style={{ gridTemplateColumns: template, height: BAND_HEIGHT }}>
              <div data-testid="gradebook-bands-corner" role="columnheader" className="sticky start-0 z-10 bg-surface-subtle" />
              {layout.bands.map((b) => (
                <div
                  key={b.key}
                  data-testid={`gradebook-band-${b.key}`}
                  role="columnheader"
                  aria-colspan={b.span}
                  className={cn('flex min-w-0 items-center gap-2 border-s border-border px-2.5 text-overline uppercase', b.tone)}
                  style={{ gridColumn: `span ${b.span}` }}
                >
                  <span data-testid={`gradebook-band-${b.key}-label`} dir="auto" className="truncate">
                    {b.label}
                  </span>
                  {b.category && (
                    <span data-testid={`gradebook-band-${b.key}-share`} dir="ltr" className="shrink-0 font-semibold normal-case tracking-normal">
                      {counted.has(b.category.id)
                        ? `· ${fmt.number(totalWeight > 0 ? (b.category.weight / totalWeight) * 100 : 0, { maximumFractionDigits: 1 })} %`
                        : `· ${t('gradebook.band.notYet')}`}
                    </span>
                  )}
                </div>
              ))}
            </div>
            <div data-testid="gradebook-columns" role="row" aria-rowindex={2} className="grid" style={{ gridTemplateColumns: template, height: COLUMNS_HEIGHT }}>
              <div data-testid="gradebook-corner" role="columnheader" className="sticky start-0 z-10 flex items-end bg-surface-subtle px-3.5 py-2.5 text-caption font-semibold text-fg-muted">
                {t('gradebook.students', { count: students.length })}
              </div>
              {layout.slots.map((s) =>
                s.kind === 'col' ? (
                  <ColumnHead
                    key={s.column.id}
                    classId={classId}
                    column={s.column}
                    readOnly={readOnly}
                    mean={s.column.mean === null ? null : num(s.column.mean)}
                    onEdit={() => onEditColumn(s.column)}
                    onWithdraw={() => setWithdrawing(s.column)}
                    onFinal={() => (s.column.final_at === null ? onFinalize(s.column) : setRemoving(s.column))}
                    onToggleExcluded={() => onToggleExcluded(s.column)}
                  />
                ) : s.kind === 'avg' ? (
                  <div
                    key={`avg-${s.category.id}`}
                    data-testid={`gradebook-avg-head-${s.category.id}`}
                    role="columnheader"
                    className="flex min-w-0 flex-col justify-end border-s border-border bg-surface-muted px-2.5 py-2.5 text-body-sm font-semibold"
                  >
                    {t('gradebook.average')}
                    <span data-testid={`gradebook-avg-head-${s.category.id}-scale`} dir="auto" className="truncate text-micro font-normal text-fg-muted">
                      {s.category.name} ·{' '}
                      <span data-testid={`gradebook-avg-head-${s.category.id}-over`} dir="ltr">
                        /{data.rules.scale}
                      </span>
                    </span>
                  </div>
                ) : (
                  <div key="final" data-testid="gradebook-final-head" role="columnheader" className="flex flex-col justify-end border-s border-border bg-surface-muted px-2.5 py-2.5 text-body-sm font-semibold">
                    {t('gradebook.finalGrade')}
                    <span data-testid="gradebook-final-head-scale" className="text-micro font-normal text-fg-muted" dir="ltr">
                      /{data.rules.scale}
                    </span>
                  </div>
                ),
              )}
            </div>
          </div>
          <div data-testid="gradebook-body" role="rowgroup" className="relative" style={{ height: students.length * BOOK_ROW_HEIGHT, width }}>
            {indexes.map((i) => {
              const s = students[i]!
              return (
                <div
                  key={s.member_id}
                  data-testid={`gradebook-row-${s.member_id}`}
                  role="row"
                  aria-rowindex={i + 3}
                  className="absolute inset-x-0 grid border-b border-divider"
                  style={{ top: i * BOOK_ROW_HEIGHT, height: BOOK_ROW_HEIGHT, gridTemplateColumns: template }}
                >
                  <div data-testid={`gradebook-row-${s.member_id}-name`} role="rowheader" className="sticky start-0 z-10 flex min-w-0 items-center gap-2.5 bg-surface px-3.5">
                    <Avatar testId={`gradebook-row-${s.member_id}-avatar`} name={s.name} toneKey={s.member_id} size={28} />
                    <span data-testid={`gradebook-row-${s.member_id}-label`} dir="auto" className="truncate text-body-sm font-semibold">
                      {s.name}
                    </span>
                  </div>
                  {layout.slots.map((slot) => {
                    if (slot.kind === 'avg') {
                      const v = s.averages[slot.i] ?? null
                      return (
                        <div
                          key={`avg-${slot.category.id}`}
                          data-testid={`gradebook-avg-${s.member_id}-${slot.category.id}`}
                          role="gridcell"
                          aria-readonly
                          className={cn('flex items-center justify-end border-s border-border bg-surface-subtle px-2.5 text-body-sm font-semibold tabular-nums', v !== null && v < passMark && 'text-danger-fg')}
                        >
                          {v === null ? '–' : num(v)}
                        </div>
                      )
                    }
                    if (slot.kind === 'final') {
                      return (
                        <div
                          key="final"
                          data-testid={`gradebook-final-${s.member_id}`}
                          data-passed={s.passed === null ? undefined : s.passed}
                          role="gridcell"
                          aria-readonly
                          aria-label={s.final_rounded === null ? undefined : t(s.passed ? 'gradebook.finalPassed' : 'gradebook.finalFailed', { grade: num(s.final_rounded) })}
                          title={s.final === null ? undefined : t('gradebook.finalExact', { grade: fmt.number(s.final, { maximumFractionDigits: 3 }) })}
                          className={cn(
                            'flex items-center justify-between gap-1.5 border-s border-border bg-surface-subtle px-2.5 text-body font-bold tabular-nums',
                            s.passed === false && 'bg-danger-subtle-alt text-danger-fg',
                          )}
                        >
                          {s.passed !== null && (
                            <span
                              data-testid={`gradebook-final-${s.member_id}-${s.passed ? 'passed' : 'below'}`}
                              aria-hidden
                              className={cn('text-overline uppercase', s.passed ? 'text-success-fg' : 'text-danger-fg')}
                            >
                              {t(s.passed ? 'gradebook.validated' : 'gradebook.notValidated')}
                            </span>
                          )}
                          <span data-testid={`gradebook-final-${s.member_id}-value`} className="ms-auto">
                            {s.final_rounded === null ? '–' : num(s.final_rounded)}
                          </span>
                        </div>
                      )
                    }
                    const ref = { member: s.member_id, col: slot.column.id }
                    const key = keyOf(ref.member, ref.col)
                    return (
                      <GridCell
                        key={slot.column.id}
                        student={s}
                        column={slot.column}
                        cell={s.cells[slot.j]!}
                        passMark={passMark}
                        num={num}
                        tabStop={tabStop !== null && tabStop.member === ref.member && tabStop.col === ref.col}
                        active={active !== null && active.member === ref.member && active.col === ref.col}
                        editing={editing !== null && editing.member === ref.member && editing.col === ref.col ? editing : null}
                        saving={key in pending}
                        typed={key in pending ? pending[key]! : undefined}
                        canEdit={editable(slot.column, s.cells[slot.j]!)}
                        onFocus={() => setActive(ref)}
                        onKeyDown={(e) => onCellKey(e, ref)}
                        onOpen={() => open(ref, false)}
                        onEntryChange={(text) => entry.current && setEntry({ ...entry.current, text, invalid: false })}
                        onEntryKey={onEntryKey}
                        onEntryBlur={onEntryBlur}
                      />
                    )
                  })}
                </div>
              )
            })}
          </div>
        </div>
        <div data-testid="gradebook-footer" className="flex flex-wrap justify-between gap-x-4 gap-y-1 border-t border-divider px-4 py-3 text-caption text-fg-muted">
          <span data-testid="gradebook-count">{filtered ? t('gradebook.shown', { count: students.length, total: data.students.length }) : t('gradebook.students', { count: students.length })}</span>
          <span data-testid="gradebook-keys">{t('gradebook.keys')}</span>
        </div>
      </section>
      <div data-testid="gradebook-active" role="status">
        {activeCell && (
          <ActiveCard
            classId={classId}
            student={activeCell.student}
            column={activeCell.column}
            cell={activeCell.cell}
            num={num}
            action={
              !readOnly && (
                <Button testId="gradebook-override" variant="secondary" size="sm" onClick={() => active && setOverriding(active)}>
                  {t(activeCell.cell.overridden ? 'gradebook.override.edit' : 'gradebook.override.open')}
                </Button>
              )
            }
          />
        )}
      </div>
      <Modal
        testId="gradebook-override-dialog"
        open={overridden !== null}
        onClose={() => {
          setOverriding(null)
          if (overriding) setFocusOn(overriding)
        }}
        title={overridden ? t('gradebook.override.title', { name: overridden.student.name, column: overridden.column.title }) : ''}
        closeLabel={t('common.close')}
      >
        {overridden && (
          <OverrideForm
            key={keyOf(overridden.student.member_id, overridden.column.id)}
            classId={classId}
            scale={data.rules.scale}
            student={overridden.student}
            column={overridden.column}
            cell={overridden.cell}
            num={num}
            onDone={() => {
              setOverriding(null)
              if (overriding) setFocusOn(overriding)
            }}
          />
        )}
      </Modal>
      <ConfirmModal
        testId="gradebook-withdraw"
        open={withdrawing !== null}
        title={withdrawing ? t('gradebook.publish.withdrawTitle', { title: withdrawing.title }) : ''}
        body={t(data.rules.grade_release === 'auto' && withdrawing?.kind === 'quiz' ? 'gradebook.publish.withdrawBodyAuto' : 'gradebook.publish.withdrawBody')}
        confirmLabel={t('gradebook.publish.withdraw')}
        pending={withdraw.isPending}
        error={withdraw.isError ? t(errorMessageKey(withdraw.error, GRADEBOOK_ERRORS)) : undefined}
        onConfirm={() => withdrawing && withdraw.mutate(withdrawing)}
        onClose={() => {
          setWithdrawing(null)
          withdraw.reset()
        }}
      />
      <ConfirmModal
        testId="gradebook-unfinalize"
        open={removing !== null}
        title={removing ? t('gradebook.final.removeTitle', { title: removing.title }) : ''}
        body={t(removing?.published_at ? 'gradebook.final.removeBodyPublished' : 'gradebook.final.removeBody')}
        confirmLabel={t('gradebook.final.remove')}
        pending={remove.isPending}
        error={remove.isError ? t(errorMessageKey(remove.error, GRADEBOOK_ERRORS)) : undefined}
        onConfirm={() => removing && remove.mutate(removing)}
        onClose={() => {
          setRemoving(null)
          remove.reset()
        }}
      />
    </>
  )
}

/**
 * A column's header: its kind and publication state, its title, and the
 * class's mean; a manual column opens its form, a lab's column (M4-T07) its
 * lab, where its title and category are set. A column left out of the
 * averages says so, and can be counted again.
 */
function ColumnHead({
  classId,
  column,
  readOnly,
  mean,
  onEdit,
  onWithdraw,
  onFinal,
  onToggleExcluded,
}: {
  classId: string
  column: BookColumn
  readOnly: boolean
  mean: string | null
  onEdit: () => void
  onWithdraw: () => void
  /** Provisional: adds it to the gradebook; counted: takes it back out (GF-T01). */
  onFinal: () => void
  onToggleExcluded: () => void
}) {
  const { t } = useI18n()
  const fmt = useFormat()
  const id = `gradebook-col-${column.id}`
  // A quiz is always on 20: only the manual columns (a rattrapage included) say their points.
  const over = column.kind === 'manual' ? `/${fmt.number(column.max_points)}` : null
  const kind = column.lab_id ? t('gradebook.lab') : column.presentation ? t('gradebook.kind.presentation') : column.replaces_id ? t('gradebook.kind.rattrapage') : t(column.kind === 'quiz' ? 'gradebook.quiz' : 'gradebook.kind.manual')
  const title = (
    <span data-testid={`${id}-title`} dir="auto" className="line-clamp-3 text-start text-body-sm font-semibold leading-snug [overflow-wrap:anywhere]">
      {column.title}
    </span>
  )
  const { orgId } = useParams({ strict: false }) as { orgId?: string }
  return (
    <div
      data-testid={id}
      data-kind={column.kind}
      data-rattrapage={column.replaces_id ? 'true' : undefined}
      data-lab={column.lab_id ? 'true' : undefined}
      data-presentation={column.presentation ? 'true' : undefined}
      data-excluded={column.excluded ? 'true' : undefined}
      data-provisional={column.final_at === null ? 'true' : undefined}
      role="columnheader"
      title={column.title}
      className={cn('flex min-w-0 flex-col gap-1.5 overflow-hidden border-s border-divider px-3 py-2.5', column.replaces_id && 'border-dashed')}
    >
      <span data-testid={`${id}-meta`} className="flex items-center gap-1.5 text-overline uppercase text-fg-muted">
        <span data-testid={column.lab_id ? `${id}-lab-badge` : `${id}-kind`}>{kind}</span>
        <span data-testid={`${id}-meta-fill`} className="flex-1" />
        {/* Counted in the gradebook, apart from the publication (GF-T01). */}
        {readOnly ? (
          <span
            data-testid={`${id}-final`}
            data-final={column.final_at !== null}
            title={column.final_at ? t('gradebook.final.finalOn', { date: fmt.dateTime(column.final_at) }) : t('gradebook.final.provisionalHint')}
            className={cn('text-micro font-semibold normal-case tracking-normal', column.final_at ? 'text-fg-secondary' : 'text-warning-fg')}
          >
            {t(column.final_at ? 'gradebook.final.final' : 'gradebook.final.provisional')}
          </span>
        ) : (
          <button
            type="button"
            data-testid={`${id}-final`}
            data-final={column.final_at !== null}
            title={column.final_at ? t('gradebook.final.finalOn', { date: fmt.dateTime(column.final_at) }) : t('gradebook.final.provisionalHint')}
            aria-label={`${t(column.final_at ? 'gradebook.final.remove' : 'gradebook.final.open')} « ${column.title} »`}
            onClick={onFinal}
            className={cn(
              'rounded-sm text-micro font-semibold normal-case tracking-normal hover:underline focus-visible:outline-2 focus-visible:outline-ring',
              column.final_at ? 'text-fg-secondary' : 'text-warning-fg',
            )}
          >
            {t(column.final_at ? 'gradebook.final.final' : 'gradebook.final.provisional')}
          </button>
        )}
        {column.published_at && !readOnly ? (
          // Published: the badge undoes it (after a confirmation).
          <button
            type="button"
            data-testid={`${id}-published`}
            data-published="true"
            title={t('gradebook.publish.publishedOn', { date: fmt.dateTime(column.published_at) })}
            aria-label={t('gradebook.publish.withdrawOf', { title: column.title })}
            onClick={onWithdraw}
            className="inline-flex items-center gap-1 rounded-sm text-micro font-semibold normal-case tracking-normal text-success-fg hover:underline focus-visible:outline-2 focus-visible:outline-ring"
          >
            <span data-testid={`${id}-published-dot`} aria-hidden className="size-1.5 rounded-full bg-success" />
            {t('gradebook.publish.published')}
          </button>
        ) : (
          <span
            data-testid={`${id}-published`}
            data-published={column.published_at !== null}
            title={column.published_at ? t('gradebook.publish.publishedOn', { date: fmt.dateTime(column.published_at) }) : t('gradebook.publish.draftHint')}
            className={cn('inline-flex items-center gap-1 text-micro font-semibold normal-case tracking-normal', column.published_at ? 'text-success-fg' : 'text-fg-muted')}
          >
            <span data-testid={`${id}-published-dot`} aria-hidden className={cn('size-1.5 rounded-full', column.published_at ? 'bg-success' : 'bg-fg-muted')} />
            {t(column.published_at ? 'gradebook.publish.published' : 'gradebook.publish.draft')}
          </span>
        )}
      </span>
      {column.lab_id && orgId ? (
        <Link
          data-testid={`${id}-lab`}
          to="/workspace/$orgId/classes/$classId/labs/$labId"
          params={{ orgId, classId, labId: column.lab_id }}
          aria-label={t('gradebook.labOf', { title: column.title })}
          className="rounded-sm text-start hover:text-accent focus-visible:outline-2 focus-visible:outline-ring"
        >
          {title}
        </Link>
      ) : column.kind === 'manual' && !readOnly ? (
        <button
          type="button"
          data-testid={`${id}-edit`}
          aria-label={t('gradebook.column.editOf', { title: column.title })}
          onClick={onEdit}
          className="rounded-sm text-start hover:text-accent focus-visible:outline-2 focus-visible:outline-ring"
        >
          {title}
        </button>
      ) : (
        title
      )}
      <span data-testid={`${id}-foot`} className="mt-auto flex items-center justify-between gap-1 text-micro text-fg-muted">
        <span data-testid={`${id}-mean`} title={t('gradebook.meanOf', { count: column.graded })} className="tabular-nums">
          {t('gradebook.mean', { mean: mean ?? '—' })}
        </span>
        <span data-testid={`${id}-foot-end`} className="flex items-center gap-1.5">
          {over && (
            <span data-testid={`${id}-over`} dir="ltr">
              {over}
            </span>
          )}
          {column.excluded &&
            (readOnly || column.replaces_id ? (
            <span data-testid={`${id}-excluded`} title={t('gradebook.excludedHint')} className="rounded-sm bg-neutral-subtle px-1.5 font-semibold text-fg-secondary">
              {t('gradebook.excluded')}
            </span>
          ) : (
            <button
              type="button"
              data-testid={`${id}-excluded`}
              title={t('gradebook.excludedHint')}
              aria-label={t('gradebook.include', { title: column.title })}
              onClick={onToggleExcluded}
              className="rounded-sm bg-neutral-subtle px-1.5 font-semibold text-fg-secondary hover:underline focus-visible:outline-2 focus-visible:outline-ring"
            >
              {t('gradebook.excluded')}
            </button>
          ))}
        </span>
      </span>
    </div>
  )
}

/** What a cell shows: a manual cell its entry in the column's points, a quiz's its grade on 20. */
function cellText(column: BookColumn, cell: BookCell, num: (n: number) => string, excused: string): string {
  if (cell.status === 'excused') return excused
  if (cell.status === 'pending') return ''
  if (cell.status === 'missing') return num(0)
  return num(column.kind === 'manual' && cell.points !== undefined ? cell.points : (cell.value ?? 0))
}

function GridCell({
  student,
  column,
  cell,
  passMark,
  num,
  tabStop,
  active,
  editing,
  saving,
  typed,
  canEdit,
  onFocus,
  onKeyDown,
  onOpen,
  onEntryChange,
  onEntryKey,
  onEntryBlur,
}: {
  student: BookStudent
  column: BookColumn
  cell: BookCell
  passMark: number
  num: (n: number) => string
  tabStop: boolean
  active: boolean
  editing: Editing | null
  saving: boolean
  /** The grade typed and being saved (null: emptied). */
  typed: number | null | undefined
  canEdit: boolean
  onFocus: () => void
  onKeyDown: (e: KeyboardEvent<HTMLElement>) => void
  onOpen: () => void
  onEntryChange: (text: string) => void
  onEntryKey: (e: KeyboardEvent<HTMLInputElement>) => void
  onEntryBlur: () => void
}) {
  const { t } = useI18n()
  const id = `gradebook-cell-${student.member_id}-${column.id}`
  const text = typed !== undefined ? (typed === null ? '' : num(typed)) : cellText(column, cell, num, t('gradebook.excusedShort'))
  // With a rattrapage grade the cell counts for something else than its own grade: that is what passes or not.
  const counts = typed === undefined ? cell.counts : undefined
  const below = typed === undefined && (counts !== undefined ? counts < passMark : cell.status === 'missing' || (cell.status === 'graded' && cell.value !== null && cell.value < passMark))
  // Handed in and not graded (M5-T02d): the cell says so, it is left out of the averages until graded.
  const toGrade = cell.to_grade === true && typed === undefined
  // One of the category's lowest cells, left out of its average (drop-lowest): the grade shows, struck, and the cell says so.
  const dropped = cell.dropped === true && typed === undefined
  const status = t(toGrade ? 'gradebook.status.toGrade' : `gradebook.status.${cell.status}`)
  // Nothing to show yet: a quiet dot, as the artboard draws it (the pill says "à noter" instead).
  const empty = text === '' && !toGrade
  return (
    <div
      data-testid={id}
      data-status={cell.status}
      data-to-grade={toGrade ? 'true' : undefined}
      data-overridden={cell.overridden ? 'true' : undefined}
      data-below={below ? 'true' : undefined}
      data-counts={counts}
      data-dropped={dropped ? 'true' : undefined}
      data-outside={cell.outside ? 'true' : undefined}
      role="gridcell"
      tabIndex={tabStop && !editing ? 0 : -1}
      aria-selected={active}
      aria-readonly={!canEdit}
      aria-label={
        t('gradebook.cell', { name: student.name, column: column.title, value: text || '–', status }) +
        (cell.overridden ? ` ${t('gradebook.overriddenBy', { reason: cell.reason ?? '' })}` : '') +
        (counts !== undefined ? ` ${t('gradebook.countsWith', { grade: num(counts), scale: SCALE })}` : '') +
        (dropped ? ` ${t('gradebook.droppedNote')}` : '')
      }
      title={cell.overridden ? t('gradebook.overriddenBy', { reason: cell.reason ?? '' }) : cell.status === 'missing' ? t('gradebook.status.missing') : toGrade ? t('gradebook.status.toGrade') : cell.outside ? t('gradebook.outsideShort') : undefined}
      onFocus={onFocus}
      onKeyDown={onKeyDown}
      onDoubleClick={onOpen}
      className={cn(
        'relative flex items-center justify-end gap-1.5 border-s border-divider px-2.5 text-body-sm tabular-nums outline-hidden',
        'focus:z-[1] focus:ring-2 focus:ring-inset focus:ring-ring',
        active && 'bg-brand-subtle/40',
        cell.status === 'missing' && 'bg-danger-subtle-alt',
        cell.status === 'excused' && 'font-semibold text-accent',
        below && 'text-danger-fg',
        toGrade && 'justify-center',
        column.excluded && 'opacity-60',
        cell.outside && 'bg-neutral-subtle/50',
        saving && 'opacity-60',
      )}
      style={{ scrollMarginBlockStart: HEAD_HEIGHT, scrollMarginInlineStart: `${NAME_W}rem` }}
    >
      {editing ? (
        <input
          data-testid={`${id}-input`}
          autoFocus
          inputMode="decimal"
          dir="ltr"
          value={editing.text}
          maxLength={8}
          aria-label={t('gradebook.entry', { name: student.name, column: column.title, max: num(column.max_points) })}
          aria-invalid={editing.invalid || undefined}
          title={editing.invalid ? t('gradebook.error.entry', { max: num(column.max_points) }) : undefined}
          onChange={(e) => onEntryChange(e.target.value)}
          onKeyDown={onEntryKey}
          onBlur={onEntryBlur}
          onFocus={(e) => {
            // After a digit started the entry, the caret stays at its end.
            const n = e.currentTarget.value.length
            e.currentTarget.setSelectionRange(n > 1 ? 0 : n, n)
          }}
          className={cn(
            'absolute inset-0.5 w-[calc(100%-0.25rem)] rounded-md border bg-surface px-1.5 text-end text-body-sm tabular-nums outline-hidden max-sm:text-base',
            editing.invalid ? 'border-danger ring-2 ring-danger/30' : 'border-ring ring-2 ring-ring/30',
          )}
        />
      ) : (
        <>
          {cell.overridden && typed === undefined && (
            <span data-testid={`${id}-override`} aria-hidden className="me-auto size-1.5 rounded-full bg-warning" />
          )}
          {toGrade && (
            <span data-testid={`${id}-to-grade`} aria-hidden className="rounded-pill bg-todo-subtle px-2.5 py-0.5 text-micro font-semibold text-todo-fg">
              {t('gradebook.toGradeShort')}
            </span>
          )}
          {cell.status === 'missing' && typed === undefined && (
            <span data-testid={`${id}-missing`} aria-hidden className="me-auto text-overline font-bold uppercase">
              {t('gradebook.missingShort')}
            </span>
          )}
          {dropped && (
            <span data-testid={`${id}-dropped`} title={t('gradebook.droppedNote')} className="me-auto inline-flex items-center gap-0.5 text-micro font-semibold text-fg-muted">
              <Icon testId={`${id}-dropped-icon`} name="eyeOff" className="size-3" />
              {t('gradebook.dropped')}
            </span>
          )}
          <span
            data-testid={`${id}-value`}
            aria-hidden={empty || undefined}
            className={cn(
              (dropped || (counts !== undefined && cell.value !== counts)) && 'text-micro text-fg-muted line-through',
              empty && 'text-border-strong',
            )}
          >
            {empty ? '·' : text}
          </span>
          {counts !== undefined && cell.value !== counts && (
            <span data-testid={`${id}-counts`} title={t('gradebook.countsWith', { grade: num(counts), scale: SCALE })} className="font-bold" dir="ltr">
              {num(counts)}
              <span data-testid={`${id}-counts-scale`} className="text-micro font-normal">
                /{SCALE}
              </span>
            </span>
          )}
        </>
      )}
    </div>
  )
}

/**
 * The active cell in words, under the grid: whose and which, what it holds
 * and, overridden, why; a handed-in work waiting for its grade has its
 * "Corriger" link (the assignment's grader, the quiz).
 */
function ActiveCard({
  classId,
  student,
  column,
  cell,
  num,
  action,
}: {
  classId: string
  student: BookStudent
  column: BookColumn
  cell: BookCell
  num: (n: number) => string
  action: ReactNode
}) {
  const { t } = useI18n()
  const { orgId } = useParams({ strict: false }) as { orgId?: string }
  const toGrade = cell.to_grade === true
  const fix = 'font-semibold text-accent hover:underline focus-visible:outline-2 focus-visible:outline-ring'
  return (
    <div data-testid="gradebook-active-card" className="flex max-w-xl items-start gap-2.5 rounded-xl border border-border bg-surface px-3.5 py-3 text-body-sm">
      <Avatar testId="gradebook-active-avatar" name={student.name} toneKey={student.member_id} size={28} />
      <div data-testid="gradebook-active-body" className="min-w-0 flex-1 text-fg-muted">
        <span data-testid="gradebook-active-cell" dir="auto" className="block font-semibold text-fg">
          {student.name} · {column.title}
        </span>
        <span data-testid="gradebook-active-state">{cell.status === 'graded' && cell.value !== null ? t('gradebook.activeGraded', { grade: num(cell.value), scale: SCALE }) : t(`gradebook.status.${cell.status}`)}</span>
        {toGrade && (
          <span data-testid="gradebook-active-to-grade" className="ms-2">
            {t('gradebook.activeToGrade')}
          </span>
        )}
        {cell.counts !== undefined && (
          <span data-testid="gradebook-active-counts" className="ms-2">
            {t('gradebook.countsWith', { grade: num(cell.counts), scale: SCALE })}
          </span>
        )}
        {cell.dropped && (
          <span data-testid="gradebook-active-dropped" className="ms-2">
            {t('gradebook.droppedNote')}
          </span>
        )}
        {cell.overridden && (
          <span data-testid="gradebook-active-override" dir="auto" className="ms-2">
            {t(cell.raw === undefined ? 'gradebook.activeOverride' : 'gradebook.activeOverrideFrom', { reason: cell.reason ?? '', raw: cell.raw === undefined ? '' : num(cell.raw), scale: SCALE })}
          </span>
        )}
      </div>
      <div data-testid="gradebook-active-actions" className="flex shrink-0 items-center gap-3">
        {toGrade && orgId && (
          column.kind === 'quiz' ? (
            <Link data-testid="gradebook-active-fix-quiz" to="/workspace/$orgId/classes/$classId/quizzes/$quizId" params={{ orgId, classId, quizId: column.id }} className={fix}>
              {t('gradebook.fix')}
            </Link>
          ) : (
            <Link
              data-testid="gradebook-active-fix"
              to="/workspace/$orgId/classes/$classId/assignments/$assignmentId/grade"
              params={{ orgId, classId, assignmentId: column.id }}
              search={{ student: student.member_id }}
              className={fix}
            >
              {t('gradebook.fix')}
            </Link>
          )
        )}
        {action}
      </div>
    </div>
  )
}

/** A cell's override: a value or an excusal, with its reason; an overridden cell can go back to what it is by itself. */
function OverrideForm({
  classId,
  scale,
  student,
  column,
  cell,
  num,
  onDone,
}: {
  classId: string
  scale: number
  student: BookStudent
  column: BookColumn
  cell: BookCell
  num: (n: number) => string
  onDone: () => void
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const manual = column.kind === 'manual'
  const max = manual ? column.max_points : scale
  const shown = manual ? cell.points : (cell.value ?? undefined)
  const [mode, setMode] = useState<'value' | 'excused'>(cell.status === 'excused' ? 'excused' : 'value')
  const [value, setValue] = useState(shown === undefined || cell.status === 'missing' ? '' : String(shown))
  const [reason, setReason] = useState(cell.overridden ? (cell.reason ?? '') : '')
  const [tried, setTried] = useState(false)
  const parsed = entryOf(value, max)
  const valueOk = mode === 'excused' || (parsed !== null && parsed !== undefined)
  const reasonOk = reason.trim() !== ''
  const save = useMutation({
    mutationFn: () =>
      setOverride(qc, classId, column.id, student.member_id, mode === 'excused' ? { value: null, excused: true, reason } : { value: parsed as number, excused: false, reason }),
    onSuccess: onDone,
  })
  const remove = useMutation({ mutationFn: () => removeOverride(qc, classId, column.id, student.member_id), onSuccess: onDone })
  const busy = save.isPending || remove.isPending
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (valueOk && reasonOk && !busy) save.mutate()
  }
  const error = save.error ?? remove.error
  return (
    <form data-testid="gradebook-override-form" noValidate onSubmit={submit} className="flex flex-col gap-4">
      <p data-testid="gradebook-override-current" className="text-sm text-fg-muted">
        {cell.overridden && cell.raw !== undefined
          ? t('gradebook.override.was', { raw: num(cell.raw), scale })
          : cell.status === 'graded' && !cell.overridden && cell.value !== null
            ? t('gradebook.override.now', { grade: num(cell.value), scale })
            : t('gradebook.override.nothing')}
      </p>
      <Select
        testId="gradebook-override-mode"
        label={t('gradebook.override.mode')}
        value={mode}
        options={[
          { value: 'value', label: t('gradebook.override.modeValue') },
          { value: 'excused', label: t('gradebook.override.modeExcused') },
        ]}
        hint={mode === 'excused' ? t('gradebook.override.excusedHint') : undefined}
        onChange={(e) => setMode(e.target.value as 'value' | 'excused')}
      />
      {mode === 'value' && (
        <Input
          testId="gradebook-override-value"
          label={t('gradebook.override.value', { max: num(max) })}
          inputMode="decimal"
          dir="ltr"
          value={value}
          maxLength={8}
          error={tried && !valueOk ? t('gradebook.error.entry', { max: num(max) }) : undefined}
          onChange={(e) => setValue(e.target.value)}
        />
      )}
      <Textarea
        testId="gradebook-override-reason"
        label={t('gradebook.override.reason')}
        hint={t('gradebook.override.reasonHint')}
        dir="auto"
        rows={2}
        value={reason}
        maxLength={REASON_MAX}
        error={tried && !reasonOk ? t('gradebook.error.reason') : undefined}
        onChange={(e) => setReason(e.target.value)}
      />
      {error && <FormError testId="gradebook-override-error" message={t(errorMessageKey(error, GRADEBOOK_ERRORS))} />}
      <div data-testid="gradebook-override-actions" className="flex flex-wrap justify-end gap-2">
        {cell.overridden && (
          <Button testId="gradebook-override-remove" variant="ghost" className="me-auto" disabled={busy} loading={remove.isPending} onClick={() => remove.mutate()}>
            {t('gradebook.override.remove')}
          </Button>
        )}
        <Button testId="gradebook-override-cancel" variant="ghost" disabled={busy} onClick={onDone}>
          {t('common.cancel')}
        </Button>
        <Button testId="gradebook-override-save" type="submit" loading={save.isPending} disabled={remove.isPending}>
          {t('common.save')}
        </Button>
      </div>
    </form>
  )
}

/** The columns whose grades are still a draft, all ticked: publishing them is one action, one message per student. */
const READINESS_TONE = {
  ready: 'success',
  check: 'warning',
  pending: 'neutral',
  empty: 'neutral',
  to_grade: 'todo',
} as const

function PublishDialog({
  mode = 'publish',
  classId,
  columns,
  auto,
  only,
  onClose,
}: {
  /** publish: to the students (the drafts); finalize: into the gradebook's averages (the provisional columns, GF-T01). Two switches. */
  mode?: 'publish' | 'finalize'
  classId: string
  columns: BookColumn[]
  auto: boolean
  only?: string
  onClose: () => void
}) {
  const { t } = useI18n()
  const qc = useQueryClient()
  const toast = useToast()
  const fin = mode === 'finalize'
  const k = fin ? 'gradebook-finalize' : 'gradebook-publish'
  const drafts = columns.filter((c) => (fin ? c.final_at === null : c.published_at === null))
  const readyCount = drafts.filter((c) => c.readiness === 'ready').length
  const [readyOnly, setReadyOnly] = useState(false)
  const shown = readyOnly ? drafts.filter((c) => c.readiness === 'ready') : drafts
  const [picked, setPicked] = useState<Record<string, boolean>>(() => Object.fromEntries(drafts.map((c) => [c.id, only === undefined || c.id === only])))
  const ids = shown.filter((c) => picked[c.id]).map((c) => c.id)
  // Work handed in and not graded in the ticked columns (M5-T02d): it is left out of those students' averages, so publishing it is confirmed.
  const waiting = shown.filter((c) => picked[c.id] && (c.to_grade ?? 0) > 0)
  const waitingCount = waiting.reduce((n, c) => n + (c.to_grade ?? 0), 0)
  const [confirmed, setConfirmed] = useState(false)
  const blocked = waiting.length > 0 && !confirmed
  const publish = useMutation({
    // The listed columns only: "all" would be the server's list, which may hold a column this dialog never showed.
    mutationFn: async () => {
      if (fin) return { published: await finalizeGrades(qc, classId, ids, waiting.length > 0 && confirmed), notified: 0 }
      return publishGrades(qc, classId, ids, waiting.length > 0 && confirmed)
    },
    onSuccess: (done) => {
      toast.push({
        kind: 'success',
        message: fin
          ? t('gradebook.final.added')
          : t('gradebook.publish.done', {
              count: done.published,
              students: done.notified,
            }),
      })
      onClose()
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ids.length > 0 && !blocked && !publish.isPending) publish.mutate()
  }
  return (
    <Modal
      testId={`${k}-dialog`}
      open
      onClose={onClose}
      busy={publish.isPending}
      size="lg"
      icon={fin ? 'check' : 'send'}
      title={t(fin ? 'gradebook.final.open' : 'gradebook.publish.title')}
      description={t(fin ? 'gradebook.final.lead' : 'gradebook.publish.lead')}
      closeLabel={t('common.close')}
      footer={
        <>
          <Button testId={`${k}-cancel`} variant="ghost" disabled={publish.isPending} onClick={onClose}>
            {t('common.cancel')}
          </Button>
          <Button testId={`${k}-submit`} type="submit" form={`${k}-form`} disabled={ids.length === 0 || blocked} loading={publish.isPending}>
            {fin ? t('gradebook.final.open') : t('gradebook.publish.submit', { count: ids.length })}
          </Button>
        </>
      }
    >
      <form id={`${k}-form`} data-testid={`${k}-form`} noValidate onSubmit={submit} className="flex flex-col gap-3.5">
        {!fin && (
          <p data-testid={`${k}-hint`} className="text-body-sm text-fg-muted">
            {t('gradebook.publish.hint')}
            {auto && ` ${t('gradebook.publish.autoHint')}`}
          </p>
        )}
        <ChipRow testId={`${k}-filter`} label={t('gradebook.publish.filter')}>
          <FilterChip testId={`${k}-filter-ready`} pressed={readyOnly} count={readyCount} onClick={() => setReadyOnly(true)}>
            {t('gradebook.publish.filterReady')}
          </FilterChip>
          <FilterChip testId={`${k}-filter-all`} pressed={!readyOnly} count={drafts.length} onClick={() => setReadyOnly(false)}>
            {t('gradebook.publish.filterAll')}
          </FilterChip>
        </ChipRow>
        <div data-testid={`${k}-columns`} className="flex flex-col divide-y divide-divider rounded-xl border border-border">
          {shown.length === 0 && (
            <p data-testid={`${k}-none`} className="px-3.5 py-3 text-body-sm text-fg-muted">
              {t('gradebook.publish.noneReady')}
            </p>
          )}
          {shown.map((c) => (
            <div key={c.id} data-testid={`${k}-row-${c.id}`} className="flex items-center gap-3 px-3.5 py-2.5">
              <Checkbox
                testId={`${k}-column-${c.id}`}
                label={c.title}
                hint={t('gradebook.publish.graded', { count: c.graded }) + ((c.to_grade ?? 0) > 0 ? ` · ${t('gradebook.publish.toGrade', { count: c.to_grade ?? 0 })}` : '')}
                checked={picked[c.id] ?? false}
                onChange={(e) => setPicked((p) => ({ ...p, [c.id]: e.target.checked }))}
              />
              <Badge testId={`${k}-readiness-${c.id}`} tone={READINESS_TONE[c.readiness]} className="ms-auto shrink-0">
                {t(`gradebook.readiness.${c.readiness}`)}
              </Badge>
            </div>
          ))}
        </div>
        {waiting.length > 0 && (
          <InfoBanner testId={`${k}-ungraded`} tone="warning" title={t('gradebook.publish.toGrade', { count: waitingCount })}>
            <span data-testid={`${k}-ungraded-note`}>{t('gradebook.publish.ungraded')}</span>
            <ul data-testid={`${k}-ungraded-list`} className="mt-1 list-disc ps-5">
              {waiting.map((c) => (
                <li key={c.id} data-testid={`${k}-ungraded-${c.id}`} dir="auto">
                  {c.title} : {t('gradebook.publish.toGrade', { count: c.to_grade ?? 0 })}
                </li>
              ))}
            </ul>
            <Checkbox testId={`${k}-confirm`} label={t(fin ? 'gradebook.final.confirmUngraded' : 'gradebook.publish.confirmUngraded')} checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} />
          </InfoBanner>
        )}
        {publish.isError && <FormError testId={`${k}-error`} message={t(errorMessageKey(publish.error, GRADEBOOK_ERRORS))} />}
      </form>
    </Modal>
  )
}

/** A manual column's form: a new one, or an existing one with its delete. */
interface ColumnFormProps {
  classId: string
  categories: BookCategory[]
  columns: BookColumn[]
  column: BookColumn | null
  onDone: () => void
}

function ColumnDialog(props: ColumnFormProps) {
  // The date is a day of the org's calendar: the dialog waits for its zone (M7-T09).
  const { t } = useI18n()
  const tz = useTimeZone()
  if (tz) return <ColumnDialogIn {...props} tz={tz} />
  return (
    <Modal testId="gradebook-column-dialog" open onClose={props.onDone} title={props.column ? t('gradebook.column.editTitle') : t('gradebook.column.addTitle')} closeLabel={t('common.close')}>
      <WithTimeZone testId="gradebook-column-form">{() => null}</WithTimeZone>
    </Modal>
  )
}

function ColumnDialogIn({ classId, categories, columns, column, onDone, tz }: ColumnFormProps & { tz: string }) {
  const { t } = useI18n()
  const fmt = useFormat()
  const qc = useQueryClient()
  const [title, setTitle] = useState(column?.title ?? '')
  const [categoryId, setCategory] = useState(column?.category_id ?? '')
  const [points, setPoints] = useState(String(column?.max_points ?? SCALE))
  // The day from which empty cells count as 0, on the institution's calendar.
  const [day, setDay] = useState(column?.closes_at ? wallClock(column.closes_at, tz).slice(0, 10) : '')
  // What the column is the rattrapage of: chosen for a new column, fixed afterwards.
  const [replaces, setReplaces] = useState(column?.replaces_id ?? '')
  const [tried, setTried] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const rattrapage = replaces !== ''
  const candidates = column ? [] : replaceable(columns)
  const replaced = columns.find((c) => c.id === replaces)
  const max = pointsOf(points)
  const closes = rattrapage || day === '' ? null : (zonedDayStart(day, tz) ?? undefined)
  const save = useMutation({
    mutationFn: () => {
      // A rattrapage column counts through the column it replaces: no category, no date.
      const input = {
        title,
        category_id: rattrapage ? null : categoryId || null,
        max_points: max!,
        closes_at: closes ? closes.toISOString() : null,
      }
      return column ? updateColumn(qc, classId, column.id, input) : createColumn(qc, classId, rattrapage ? { ...input, replaces_id: replaces } : input)
    },
    onSuccess: onDone,
  })
  const remove = useMutation({
    mutationFn: () => deleteColumn(qc, classId, column!.id),
    onSuccess: onDone,
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setTried(true)
    if (title.trim() && max !== null && closes !== undefined && !save.isPending) save.mutate()
  }
  const category = categories.find((c) => c.id === categoryId)
  const total = categories.reduce((n, c) => n + c.weight, 0)
  const share = category && total > 0 ? category.weight / total : null
  return (
    <>
      <Modal
        testId="gradebook-column-dialog"
        open
        onClose={onDone}
        busy={save.isPending}
        icon="plus"
        title={column ? t('gradebook.column.editTitle') : t('gradebook.column.addTitle')}
        closeLabel={t('common.close')}
        footerNote={column ? undefined : t('gradebook.column.draftNote')}
        footer={
          <>
            {column && (
              <Button testId="gradebook-column-delete" variant="ghost" className="me-auto text-danger-fg" disabled={save.isPending} onClick={() => setDeleting(true)}>
                <Icon testId="gradebook-column-delete-icon" name="trash" className="size-4" />
                {t('common.delete')}
              </Button>
            )}
            <Button testId="gradebook-column-cancel" variant="ghost" disabled={save.isPending} onClick={onDone}>
              {t('common.cancel')}
            </Button>
            <Button testId="gradebook-column-save" type="submit" form="gradebook-column-form" loading={save.isPending}>
              {column ? t('common.save') : t('gradebook.addColumn')}
            </Button>
          </>
        }
      >
        <form id="gradebook-column-form" data-testid="gradebook-column-form" noValidate onSubmit={submit} className="flex flex-col gap-4">
          <Input
            testId="gradebook-column-title"
            label={t('gradebook.column.title')}
            placeholder={t('gradebook.column.titlePlaceholder')}
            dir="auto"
            value={title}
            maxLength={COLUMN_TITLE_MAX}
            error={tried && !title.trim() ? t('gradebook.error.title') : undefined}
            onChange={(e) => setTitle(e.target.value)}
          />
          {column === null && candidates.length > 0 && (
            <Select
              testId="gradebook-column-replaces"
              label={t('gradebook.column.replaces')}
              hint={t(rattrapage ? 'gradebook.column.replacesHint' : 'gradebook.column.replacesNoneHint')}
              value={replaces}
              options={[{ value: '', label: t('gradebook.column.replacesNone') }, ...candidates.map((c) => ({ value: c.id, label: c.title }))]}
              onChange={(e) => setReplaces(e.target.value)}
            />
          )}
          {column !== null && rattrapage && (
            <p data-testid="gradebook-column-replaced" dir="auto" className="text-sm text-fg-muted">
              {t('gradebook.column.replacedIs', {
                title: replaced?.title ?? '',
              })}
            </p>
          )}
          <div data-testid="gradebook-column-fields" className="grid gap-4 sm:grid-cols-2">
            {!rattrapage && (
              <Select
                testId="gradebook-column-category"
                label={t('quizzes.field.category')}
                hint={categoryId === '' ? t('gradebook.column.noCategoryHint') : undefined}
                value={categoryId}
                options={[{ value: '', label: t('quizzes.field.categoryUnset') }, ...categories.map((c) => ({ value: c.id, label: c.name }))]}
                onChange={(e) => setCategory(e.target.value)}
              />
            )}
            {!column?.presentation && <Input testId="gradebook-column-points" label={t('gradebook.column.points')} inputMode="decimal" dir="ltr" value={points} maxLength={8} error={tried && max === null ? t('gradebook.error.points') : undefined} onChange={(e) => setPoints(e.target.value)} />}
          </div>
          {column?.presentation && (
            <p data-testid="gradebook-column-presentation" className="text-sm text-fg-muted">
              {t('gradebook.column.presentationNote')}
            </p>
          )}
          {!rattrapage && !column?.presentation && <Input testId="gradebook-column-date" type="date" label={t('gradebook.column.date', { zone: tz })} hint={t('gradebook.column.dateHint')} value={day} error={tried && closes === undefined ? t('gradebook.error.date') : undefined} onChange={(e) => setDay(e.target.value)} />}
          {!rattrapage && share !== null && (
            <InfoBanner testId="gradebook-column-share" tone="warning" live="none" icon="info">
              {t('gradebook.column.shareNote', {
                name: category!.name,
                share: fmt.percent(share, Number.isInteger(Math.round(share * 1000) / 10) ? 0 : 1),
              })}
            </InfoBanner>
          )}
          {save.isError && <FormError testId="gradebook-column-error" message={t(errorMessageKey(save.error, GRADEBOOK_ERRORS))} />}
        </form>
      </Modal>
      <ConfirmModal
        testId="gradebook-column-delete-confirm"
        open={deleting}
        title={t('gradebook.column.deleteTitle', {
          title: column?.title ?? '',
        })}
        body={t('gradebook.column.deleteBody')}
        confirmLabel={t('common.delete')}
        pending={remove.isPending}
        error={remove.isError ? t(errorMessageKey(remove.error, GRADEBOOK_ERRORS)) : undefined}
        onConfirm={() => remove.mutate()}
        onClose={() => {
          setDeleting(false)
          remove.reset()
        }}
      />
    </>
  )
}
