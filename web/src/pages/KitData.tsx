// Dev-only: the data display pieces (UX0-T07) for the /dev/kit gallery, every
// variant in a `.light` and a `.dark` panel (ThemePanels): the restyled
// table (sortable header, selection, sticky first column, row menu, footer)
// and the hand-rolled charts. Strings and figures are the artboards' French
// samples (Students, Gradebook, QuizResults, Main, Session).
import { useState, type ComponentType, type ReactNode } from 'react'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Button } from '../ui/Button'
import { BarChart, HBarList, Histogram, RingTimer, Sparkline, type HBarItem } from '../ui/charts'
import { Icon, type IconName } from '../ui/Icon'
import { MenuItem, MenuSeparator } from '../ui/Menu'
import { Pagination, ShowAllFooter } from '../ui/Pagination'
import { ProgressBar } from '../ui/ProgressBar'
import { SelectionBar } from '../ui/SelectionBar'
import { Table } from '../ui/Table'
import { sortRows, type TableSort } from '../ui/table-sort'
import { ThemePanels } from './KitComponents'

interface Student {
  id: string
  name: string
  apogee: string
  groups: string[]
  presence: number
  average: number
  points: number
  status?: { text: string; tone: 'todo' | 'neutral' }
}

const STUDENTS: Student[] = [
  { id: 'an', name: 'Achraf Naciri', apogee: 'R13001026', groups: ['Amphi', 'TD2', 'TP2'], presence: 44, average: 6.8, points: 0, status: { text: 'Non rapproché', tone: 'todo' } },
  { id: 'az', name: 'Adam Zniber', apogee: 'R13001032', groups: ['Amphi', 'TD2', 'TP2'], presence: 89, average: 12.4, points: 2 },
  { id: 'ab', name: 'Amina Benali', apogee: 'R13001001', groups: ['Amphi', 'TD1', 'TP1'], presence: 94, average: 14.1, points: 5, status: { text: 'Muet', tone: 'neutral' } },
  { id: 'fb', name: 'Fatima Zahra Bennani', apogee: 'R13001014', groups: ['Amphi', 'TD1', 'TP1'], presence: 95, average: 16.3, points: 4 },
]

const GROUP_TONE: Record<string, 'accent' | 'blue' | 'pink' | 'success' | 'todo'> = { Amphi: 'accent', TD1: 'success', TD2: 'blue', TP1: 'todo', TP2: 'pink' }

const fr = (n: number) => n.toLocaleString('fr-FR', { maximumFractionDigits: 2 })

function StudentsTable({ p }: { p: string }) {
  const [sort, setSort] = useState<TableSort>({ key: 'name', direction: 'asc' })
  const [selected, setSelected] = useState<Set<string>>(new Set(['az', 'ab']))
  const [page, setPage] = useState(1)
  const rows = sortRows(STUDENTS, sort, (s, key) => (key === 'name' ? s.name : key === 'presence' ? s.presence : key === 'average' ? s.average : null), 'fr')
  return (
    <Table<Student>
      testId={`${p}-students`}
      caption="Étudiants de la classe"
      rows={rows}
      rowKey={(s) => s.id}
      density="lg"
      tableClassName="min-w-240"
      sort={sort}
      onSortChange={setSort}
      selection={{ selected, onChange: setSelected, rowLabel: (s) => `Sélectionner ${s.name}`, allLabel: 'Tout sélectionner' }}
      rowActions={{
        header: 'Actions',
        label: (s) => `Actions pour ${s.name}`,
        items: (s, close) => (
          <>
            <MenuItem testId={`${p}-students-menu-${s.id}-profile`} icon="me" close={close} onSelect={() => {}}>
              Voir le profil
            </MenuItem>
            <MenuItem testId={`${p}-students-menu-${s.id}-message`} icon="message" close={close} onSelect={() => {}}>
              Envoyer un message
            </MenuItem>
            <MenuSeparator testId={`${p}-students-menu-${s.id}-sep`} />
            <MenuItem testId={`${p}-students-menu-${s.id}-remove`} icon="trash" tone="danger" close={close} onSelect={() => {}}>
              Retirer de la classe
            </MenuItem>
          </>
        ),
      }}
      toolbar={
        selected.size > 0 ? (
          <SelectionBar testId={`${p}-students-bar`} countText={`${selected.size} sélectionnés`} clearLabel="Annuler la sélection" onClear={() => setSelected(new Set())}>
            <Button testId={`${p}-students-bar-group`} variant="on-dark" size="sm" icon="users">
              Ajouter au groupe
            </Button>
            <Button testId={`${p}-students-bar-remove`} variant="on-dark-danger" size="sm" icon="trash">
              Retirer
            </Button>
          </SelectionBar>
        ) : undefined
      }
      footer={<Pagination testId={`${p}-students-pages`} page={page} pageSize={10} total={36} onPageChange={setPage} />}
      columns={[
        {
          key: 'name',
          header: 'Étudiant',
          sortable: true,
          cell: (s) => (
            <span data-testid={`${p}-students-name-${s.id}`} className="flex min-w-0 items-center gap-3">
              <Avatar testId={`${p}-students-avatar-${s.id}`} name={s.name} toneKey={s.id} size={36} />
              <span data-testid={`${p}-students-name-${s.id}-text`} className="min-w-0">
                <span data-testid={`${p}-students-name-${s.id}-full`} className="block font-semibold">
                  {s.name}
                </span>
                <span data-testid={`${p}-students-name-${s.id}-apogee`} className="block font-mono text-caption text-fg-muted">
                  {s.apogee}
                </span>
              </span>
            </span>
          ),
        },
        {
          key: 'groups',
          header: 'Groupes',
          cell: (s) => (
            <span data-testid={`${p}-students-groups-${s.id}`} className="flex flex-wrap gap-1">
              {s.groups.map((g) => (
                <Badge key={g} testId={`${p}-students-group-${s.id}-${g.toLowerCase()}`} tone={GROUP_TONE[g]} shape="tag">
                  {g}
                </Badge>
              ))}
            </span>
          ),
        },
        {
          key: 'presence',
          header: 'Présence',
          sortable: true,
          widthClassName: 'w-37.5',
          cell: (s) => (
            <span data-testid={`${p}-students-presence-${s.id}`} className="flex items-center gap-2">
              <span data-testid={`${p}-students-presence-${s.id}-value`} className={s.presence < 70 ? 'w-9.5 font-semibold text-danger-fg' : 'w-9.5 font-semibold'}>
                {s.presence} %
              </span>
              <ProgressBar testId={`${p}-students-presence-${s.id}-bar`} label={`Présence de ${s.name}`} value={s.presence} tone={s.presence < 70 ? 'danger' : 'success'} className="max-w-20 flex-1" />
            </span>
          ),
        },
        {
          key: 'average',
          header: 'Moyenne',
          sortable: true,
          widthClassName: 'w-20',
          cell: (s) => (
            <span data-testid={`${p}-students-average-${s.id}`} className="font-semibold tabular-nums">
              {fr(s.average)}
              <span data-testid={`${p}-students-average-${s.id}-max`} className="font-normal text-fg-muted">
                {' '}
                /20
              </span>
            </span>
          ),
        },
        {
          key: 'points',
          header: 'Participation',
          widthClassName: 'w-22.5',
          cell: (s) => (
            <span data-testid={`${p}-students-points-${s.id}`} className={s.points > 0 ? 'font-semibold text-success-fg' : 'font-semibold text-fg-muted'}>
              {s.points > 0 ? `+${s.points}` : s.points} pts
            </span>
          ),
        },
        {
          key: 'status',
          header: 'Statut',
          cell: (s) =>
            s.status ? (
              <Badge testId={`${p}-students-status-${s.id}`} tone={s.status.tone}>
                {s.status.text}
              </Badge>
            ) : null,
        },
      ]}
    />
  )
}

interface GradeRow {
  id: string
  name: string
  grades: (number | null)[]
  final: number
}

const COLUMNS = ['CC1', 'DS1', 'Ratt. DS1', 'Devoir 1', 'Devoir 2', 'Quiz ch. 3', 'TP1', 'TP2']
const GRADES: GradeRow[] = [
  { id: 'aa', name: 'Aya Amrani', grades: [14.5, 11, null, 15.25, 13, 16, 12.5, 14], final: 13.42 },
  { id: 'bm', name: 'Badr Mansouri', grades: [9.5, 7, 12.25, 10, null, 11, 13, 10.5], final: 10.82 },
  { id: 'ck', name: 'Chaimae Kabbaj', grades: [17, 15.5, null, 16, 18, 17.5, 15, 16], final: 16.34 },
]

function GradebookTable({ p }: { p: string }) {
  const [sort, setSort] = useState<TableSort>({ key: 'name', direction: 'asc' })
  const rows = sortRows(GRADES, sort, (g, key) => (key === 'name' ? g.name : key === 'final' ? g.final : null), 'fr')
  return (
    <Table<GradeRow>
      testId={`${p}-gradebook`}
      caption="Carnet de notes"
      rows={rows}
      rowKey={(g) => g.id}
      density="sm"
      stickyFirstColumn
      tableClassName="min-w-300"
      sort={sort}
      onSortChange={setSort}
      footer={<ShowAllFooter testId={`${p}-gradebook-all`} shown={3} total={32} onShowAll={() => {}} size="sm" />}
      columns={[
        {
          key: 'name',
          header: 'Nom',
          sortable: true,
          widthClassName: 'min-w-52.5',
          cell: (g) => (
            <span data-testid={`${p}-gradebook-name-${g.id}`} className="flex items-center gap-2.5 font-semibold whitespace-nowrap">
              <Avatar testId={`${p}-gradebook-avatar-${g.id}`} name={g.name} toneKey={g.id} size={26} />
              {g.name}
            </span>
          ),
        },
        ...COLUMNS.map((c, i) => ({
          key: `c${i}`,
          header: c,
          align: 'end' as const,
          widthClassName: 'w-33',
          cell: (g: GradeRow) => (
            <span data-testid={`${p}-gradebook-grade-${g.id}-${i}`} className={g.grades[i] == null ? 'text-border-strong' : 'tabular-nums'}>
              {g.grades[i] == null ? '·' : fr(g.grades[i]!)}
            </span>
          ),
        })),
        {
          key: 'final',
          header: 'Note finale',
          align: 'end',
          sortable: true,
          widthClassName: 'w-33',
          cell: (g) => (
            <strong data-testid={`${p}-gradebook-final-${g.id}`} className={g.final < 10 ? 'text-danger-fg tabular-nums' : 'tabular-nums'}>
              {fr(g.final)}
            </strong>
          ),
        },
      ]}
    />
  )
}

function CompactTable({ p }: { p: string }) {
  const [sort, setSort] = useState<TableSort>({ key: 'grade', direction: 'desc' })
  const data = [
    { id: 'an', name: 'Achraf Naciri', grade: 14.5, at: '19/11 10:58', time: '58 min' },
    { id: 'az', name: 'Adam Zniber', grade: 16, at: '19/11 11:12', time: '71 min' },
    { id: 'ab', name: 'Amina Benali', grade: 9.5, at: '19/11 11:20', time: '80 min' },
  ]
  const rows = sortRows(data, sort, (r, key) => (key === 'grade' ? r.grade : key === 'name' ? r.name : null), 'fr')
  return (
    <Table
      testId={`${p}-results`}
      caption="Copies rendues"
      rows={rows}
      rowKey={(r) => r.id}
      sort={sort}
      onSortChange={setSort}
      columns={[
        {
          key: 'name',
          header: 'Étudiant',
          sortable: true,
          cell: (r) => (
            <span data-testid={`${p}-results-name-${r.id}`} className="flex items-center gap-2.5 text-body font-semibold">
              <Avatar testId={`${p}-results-avatar-${r.id}`} name={r.name} toneKey={r.id} size={30} />
              {r.name}
            </span>
          ),
        },
        {
          key: 'grade',
          header: 'Note',
          sortable: true,
          cell: (r) => (
            <span data-testid={`${p}-results-grade-${r.id}`}>
              <strong data-testid={`${p}-results-grade-${r.id}-value`} className="text-heading tabular-nums">
                {fr(r.grade)}
              </strong>
              <span data-testid={`${p}-results-grade-${r.id}-max`} className="text-caption text-fg-muted">
                {' '}
                /20
              </span>
            </span>
          ),
        },
        { key: 'at', header: 'Rendu le', cell: (r) => <span data-testid={`${p}-results-at-${r.id}`} className="text-caption text-fg-muted">{r.at}</span> },
        { key: 'time', header: 'Durée', cell: (r) => <span data-testid={`${p}-results-time-${r.id}`} className="text-caption text-fg-muted">{r.time}</span> },
        {
          key: 'open',
          header: '',
          align: 'end',
          cell: (r) => (
            <a data-testid={`${p}-results-open-${r.id}`} href="#copie" className="font-semibold text-link hover:text-link-hover">
              Voir la copie
            </a>
          ),
        },
      ]}
    />
  )
}

function ChartCard({ testId, title, aside, children }: { testId: string; title: string; aside?: ReactNode; children: ReactNode }) {
  return (
    <section data-testid={testId} className="min-w-0 flex-1 basis-75 rounded-2xl border border-border bg-surface p-4.5">
      <div data-testid={`${testId}-head`} className="mb-4 flex items-baseline justify-between gap-2">
        <h3 data-testid={`${testId}-title`} className="text-heading">
          {title}
        </h3>
        {aside}
      </div>
      {children}
    </section>
  )
}

const ATTENDANCE = [92, 88, 90, 85, 79, 89, 84, 87]
const NOTES = [0, 1, 1, 2, 3, 5, 6, 7, 5, 4]
const QUESTIONS: { label: string; value: number; icon: IconName; tone: 'todo' | 'accent' | 'blue' | 'success' | 'pink' }[] = [
  { label: 'Volume d’archives WAL sur 7 jours', value: 42, icon: 'hash', tone: 'todo' },
  { label: 'Niveau d’isolation et lectures fantômes', value: 78, icon: 'target', tone: 'accent' },
  { label: 'VACUUM FULL ou VACUUM simple', value: 31, icon: 'checkSquare', tone: 'blue' },
  { label: 'Index B-tree et LIKE ’%abc’', value: 64, icon: 'check', tone: 'success' },
  { label: 'Commande EXPLAIN ANALYZE', value: 86, icon: 'list', tone: 'pink' },
]
const TILE: Record<(typeof QUESTIONS)[number]['tone'], string> = {
  todo: 'bg-todo-subtle text-todo-fg',
  accent: 'bg-accent-subtle text-accent-fg-strong',
  blue: 'bg-avatar-blue text-avatar-blue-fg',
  success: 'bg-success-subtle text-success-fg',
  pink: 'bg-avatar-pink text-avatar-pink-fg',
}

function Charts({ p }: { p: string }) {
  const items: HBarItem[] = QUESTIONS.map((q, i) => ({
    key: `q${i + 1}`,
    index: `${i + 1}.`,
    label: q.label,
    value: q.value,
    display: `${q.value}\u00a0%`,
    icon: (
      <span data-testid={`${p}-questions-tile-${i + 1}`} className={`flex size-6.5 items-center justify-center rounded-sm ${TILE[q.tone]}`}>
        <Icon testId={`${p}-questions-tile-${i + 1}-icon`} name={q.icon} size={13} />
      </span>
    ),
  }))
  return (
    <div data-testid={`${p}-grid`} className="flex flex-wrap gap-4">
      <ChartCard
        testId={`${p}-attendance`}
        title="Présence par séance"
        aside={
          <a data-testid={`${p}-attendance-link`} href="#details" className="text-body-sm font-medium text-link">
            Détails
          </a>
        }
      >
        <BarChart
          testId={`${p}-attendance-chart`}
          label="Présence par séance, en pourcentage"
          data={ATTENDANCE.map((v, i) => ({ key: `s${i + 1}`, label: `S${i + 1}`, value: v, srText: `S${i + 1} — ${v}\u00a0%`, current: i === ATTENDANCE.length - 1 }))}
        />
      </ChartCard>
      <ChartCard testId={`${p}-notes`} title="Répartition des notes">
        <Histogram
          testId={`${p}-notes-chart`}
          label="Nombre d’étudiants par tranche de 2 points"
          note="Nombre d’étudiants par tranche de 2 points · en rouge : sous 10"
          bins={NOTES.map((n, i) => ({ key: `b${i * 2}`, label: String(i * 2), count: n, low: i * 2 < 10, srText: `De ${i * 2} à ${i * 2 + 2} : ${n} étudiant${n > 1 ? 's' : ''}` }))}
        />
      </ChartCard>
      <ChartCard
        testId={`${p}-questions`}
        title="Réussite par question"
        aside={
          <span data-testid={`${p}-questions-hint`} className="text-caption text-fg-muted">
            les plus difficiles en rouge
          </span>
        }
      >
        <HBarList testId={`${p}-questions-list`} label="Réussite par question" items={items} />
      </ChartCard>
      <ChartCard testId={`${p}-sparkline`} title="Tendance (Sparkline)">
        <div data-testid={`${p}-sparkline-row`} className="flex items-end justify-between gap-2">
          <p data-testid={`${p}-sparkline-value`} className="font-display text-display tabular-nums">
            87<span data-testid={`${p}-sparkline-unit`} className="text-title-3 text-fg-muted">&nbsp;%</span>
          </p>
          <Sparkline testId={`${p}-sparkline-chart`} label="Tendance de présence sur 8 séances" values={ATTENDANCE} />
        </div>
        <p data-testid={`${p}-sparkline-flat`} className="mt-3 flex items-center justify-between gap-2 text-caption text-fg-muted">
          Une série plate reste plate, une valeur manquante est sautée
          <Sparkline testId={`${p}-sparkline-gap`} label="Série incomplète" values={[90, null, 90, 90, null, 90]} />
        </p>
      </ChartCard>
      <section data-testid={`${p}-rings`} className="flex min-w-0 flex-1 basis-75 flex-wrap items-center gap-6 rounded-2xl bg-projection-surface p-4.5 text-projection-fg">
        {([34, 44, 56] as const).map((size) => (
          <span key={size} data-testid={`${p}-rings-${size}-wrap`} className="flex flex-col items-center gap-1.5 text-micro text-projection-fg-muted">
            <RingTimer testId={`${p}-rings-${size}`} size={size} remaining={14} total={20} label="Nouveau QR dans 14 secondes" />
            <span data-testid={`${p}-rings-${size}-caption`}>{size}px · nouveau QR</span>
          </span>
        ))}
        <span data-testid={`${p}-rings-end-wrap`} className="flex flex-col items-center gap-1.5 text-micro text-projection-fg-muted">
          <RingTimer testId={`${p}-rings-end`} remaining={2} total={20} label="Nouveau QR dans 2 secondes" />
          <span data-testid={`${p}-rings-end-caption`}>2 s restantes</span>
        </span>
      </section>
    </div>
  )
}

const KIT_DATA: { id: string; title: string; render: (p: string) => ReactNode }[] = [
  {
    id: 'data-tables',
    title: 'DataTable (selection, sort, row menu, footer; sticky first column; compact)',
    render: (p) => (
      <>
        <StudentsTable p={p} />
        <GradebookTable p={p} />
        <CompactTable p={p} />
      </>
    ),
  },
  { id: 'charts', title: 'Charts (BarChart, Histogram, HBarList, RingTimer, Sparkline)', render: (p) => <Charts p={p} /> },
]

export function KitDataSections({ Section }: { Section: ComponentType<{ id: string; title: string; children: ReactNode }> }) {
  return (
    <>
      {KIT_DATA.map((a) => (
        <Section key={a.id} id={a.id} title={a.title}>
          <ThemePanels id={a.id}>{(p) => a.render(p)}</ThemePanels>
        </Section>
      ))}
    </>
  )
}
