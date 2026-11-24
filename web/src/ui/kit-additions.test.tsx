// The kit additions (UX0-T05): roles, values, names, keyboard paths and the
// test-id parts. The looks are checked by eye on /dev/kit against the
// artboards (docs/ui-redesign/shots/UX0-T05/).
import { fireEvent, render, screen, within } from '@testing-library/react'
import { useState, type ReactNode } from 'react'
import { I18nProvider } from '../i18n/I18nProvider'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { Button } from './Button'
import { CodeChars } from './CodeChars'
import { DayBadge } from './DayBadge'
import { EmptyState } from './EmptyState'
import { ChipRow, FilterChip } from './FilterChip'
import { InfoBanner } from './InfoBanner'
import { ListRow } from './ListRow'
import { listRowClasses } from './list-row-styles'
import { Pagination, ShowAllFooter } from './Pagination'
import { ProgressBar, StackedProgressBar } from './ProgressBar'
import { RadioCardGroup } from './RadioCard'
import { SegmentedControl } from './SegmentedControl'
import { SelectionBar } from './SelectionBar'
import { StatCard, StatGrid } from './StatCard'
import { Stepper } from './Stepper'
import { Switch } from './Switch'

const i18n = (locale: 'fr' | 'ar') =>
  function Wrapper({ children }: { children: ReactNode }) {
    return <I18nProvider initialLocale={locale}>{children}</I18nProvider>
  }

describe('Switch', () => {
  function Controlled({ disabled }: { disabled?: boolean }) {
    const [on, setOn] = useState(false)
    return <Switch testId="sw" label="Absences" hint="Alertes d’absences" divider checked={on} disabled={disabled} onChange={(e) => setOn(e.target.checked)} />
  }

  test('a native switch named by its title, described by its hint, toggled by click and Enter', () => {
    const { container } = render(<Controlled />)
    const sw = screen.getByRole('switch', { name: 'Absences' })
    expect(sw).toBe(screen.getByTestId('sw'))
    expect(sw).toHaveAccessibleDescription('Alertes d’absences')
    expect(sw).not.toBeChecked()
    // 40x24 track, off border-strong, on the switch-on fill; the knob moves to the end (a logical inset: mirrored in RTL).
    expect(sw).toHaveClass('h-6', 'w-10', 'rounded-pill', 'bg-switch-off', 'checked:bg-switch-on')
    expect(screen.getByTestId('sw-knob')).toHaveClass('size-5', 'start-0.5', 'peer-checked:start-4.5')
    expect(screen.getByTestId('sw-field')).toHaveClass('border-t', 'border-divider')
    fireEvent.click(sw)
    expect(sw).toBeChecked()
    // Space toggles a native checkbox; Enter is added.
    fireEvent.keyDown(sw, { key: 'Enter' })
    expect(sw).not.toBeChecked()
    // The whole row is the label: a click on the title toggles it.
    fireEvent.click(screen.getByTestId('sw-label'))
    expect(sw).toBeChecked()
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })

  test('disabled: no toggle; hidden label keeps the name', () => {
    const { rerender } = render(<Controlled disabled />)
    const sw = screen.getByRole('switch')
    fireEvent.keyDown(sw, { key: 'Enter' })
    expect(sw).not.toBeChecked()
    rerender(<Switch testId="bare" label="Publier au fil des séances" hideLabel checked readOnly />)
    expect(screen.getByRole('switch', { name: 'Publier au fil des séances' })).toBeChecked()
    expect(screen.getByTestId('bare-label')).toHaveClass('sr-only')
  })

  test('a bare switch: the label wrapping the track is the 48px tap target', () => {
    function Bare() {
      const [on, setOn] = useState(false)
      return <Switch testId="bare" label="Publier" hint="Au fil des séances" hideLabel checked={on} onChange={(e) => setOn(e.target.checked)} />
    }
    const { container } = render(<Bare />)
    const field = screen.getByTestId('bare-field')
    expect(field.tagName).toBe('LABEL')
    expect(field).toHaveClass('pointer-coarse:before:min-h-12', 'pointer-coarse:before:min-w-12')
    expect(field).toContainElement(screen.getByTestId('bare'))
    const sw = screen.getByRole('switch', { name: 'Publier' })
    expect(sw).toHaveAccessibleDescription('Au fil des séances')
    // A tap on the touch box (the label, outside the 40x24 track) toggles it.
    fireEvent.click(field)
    expect(sw).toBeChecked()
    expectEveryElementHasTestId(container)
  })
})

describe('SegmentedControl', () => {
  function Seg(props: { semantics?: 'radio' | 'tabs' }) {
    const [v, setV] = useState('a')
    return (
      <SegmentedControl
        testId="seg"
        label="Vue"
        value={v}
        onChange={setV}
        {...props}
        options={[
          { value: 'a', label: 'Séances' },
          { value: 'b', label: 'Grille', count: { text: '3', label: '3 nouvelles', tone: 'alert' } },
          { value: 'c', label: 'Statistiques' },
        ]}
      />
    )
  }

  test('a radiogroup with roving focus; the arrows select and wrap, Home and End jump', () => {
    const { container } = render(<Seg />)
    const group = screen.getByRole('radiogroup', { name: 'Vue' })
    const [a, b, c] = within(group).getAllByRole('radio')
    expect(a).toHaveAttribute('aria-checked', 'true')
    expect(a).toHaveAttribute('tabindex', '0')
    expect(b).toHaveAttribute('tabindex', '-1')
    // The count is in the name, said in words.
    expect(b).toHaveAccessibleName('Grille 3 nouvelles')
    expect(screen.getByTestId('seg-b-count')).toHaveClass('bg-count-alert', 'text-brand-fg')
    fireEvent.keyDown(a!, { key: 'ArrowRight' })
    expect(b).toHaveAttribute('aria-checked', 'true')
    expect(b).toHaveFocus()
    expect(b).toHaveClass('bg-surface', 'font-semibold', 'shadow-xs')
    fireEvent.keyDown(b!, { key: 'End' })
    expect(c).toHaveAttribute('aria-checked', 'true')
    fireEvent.keyDown(c!, { key: 'ArrowRight' })
    expect(a).toHaveAttribute('aria-checked', 'true')
    fireEvent.keyDown(a!, { key: 'ArrowLeft' })
    expect(c).toHaveFocus()
    expect(group).toHaveClass('bg-segmented-track', 'rounded-lg', 'p-1')
    // No overflow box around the segments: their 48px touch areas stay whole.
    expect(group.className).not.toMatch(/overflow/)
    expectEveryElementHasTestId(container)
  })

  test('in RTL the arrows follow the reading direction; tabs semantics', () => {
    render(<Seg semantics="tabs" />)
    const tabs = screen.getAllByRole('tab')
    expect(screen.getByRole('tablist')).toBeInTheDocument()
    // jsdom does not inherit `direction`: set it on each segment.
    for (const t of tabs) t.style.direction = 'rtl'
    fireEvent.keyDown(tabs[0]!, { key: 'ArrowLeft' })
    expect(tabs[1]).toHaveAttribute('aria-selected', 'true')
    fireEvent.keyDown(tabs[1]!, { key: 'ArrowRight' })
    expect(tabs[0]).toHaveAttribute('aria-selected', 'true')
  })
})

describe('FilterChip and ChipRow', () => {
  test('toggle buttons with their count in a named group that scrolls on phones', () => {
    const onClick = vi.fn()
    const { container } = render(
      <ChipRow testId="chips" label="Filtrer">
        <FilterChip testId="chips-all" pressed count={38} onClick={onClick}>
          Tous
        </FilterChip>
        <FilterChip testId="chips-late" pressed={false} count={3}>
          En retard
        </FilterChip>
        <FilterChip testId="chips-gi2" pressed swatch="bg-category-cc">
          GI2
        </FilterChip>
      </ChipRow>,
    )
    expect(screen.getByRole('group', { name: 'Filtrer' })).toHaveClass('max-md:w-max', 'md:flex-wrap')
    expect(screen.getByTestId('chips-scroll')).toHaveClass('max-md:overflow-x-auto')
    const all = screen.getByRole('button', { name: 'Tous 38' })
    expect(all).toHaveAttribute('aria-pressed', 'true')
    expect(all).toHaveClass('bg-inverse', 'text-inverse-fg', 'min-h-8.5', 'rounded-pill', 'shrink-0', 'pointer-coarse:before:min-h-12')
    expect(screen.getByTestId('chips-all-count')).toHaveClass('opacity-70')
    expect(screen.getByTestId('chips-late')).toHaveClass('bg-surface', 'border-border', 'text-fg')
    expect(screen.getByTestId('chips-gi2')).toHaveClass('bg-accent-subtle', 'border-accent')
    fireEvent.click(all)
    expect(onClick).toHaveBeenCalledOnce()
    expectEveryElementHasTestId(container)
  })
})

describe('RadioCardGroup', () => {
  function Group({ variant }: { variant?: 'card' | 'row' }) {
    const [v, setV] = useState('replace')
    return (
      <RadioCardGroup
        testId="rc"
        legend="Rattrapage"
        name="ratt"
        value={v}
        onChange={setV}
        variant={variant}
        options={[
          { value: 'replace', title: 'Remplace l’examen', description: 'Même si plus basse' },
          { value: 'best', title: 'Garde la meilleure', description: 'La plus haute' },
          { value: 'off', title: 'Désactivé', disabled: true },
        ]}
      />
    )
  }

  test('native radios in a named group, described, the checked card ringed', () => {
    const { container } = render(<Group />)
    expect(screen.getByRole('group', { name: 'Rattrapage' })).toBe(screen.getByTestId('rc'))
    const best = screen.getByRole('radio', { name: 'Garde la meilleure' })
    expect(best).toHaveAccessibleDescription('La plus haute')
    expect(screen.getByRole('radio', { name: 'Remplace l’examen' })).toBeChecked()
    fireEvent.click(screen.getByTestId('rc-best-option'))
    expect(best).toBeChecked()
    expect(screen.getByRole('radio', { name: 'Désactivé' })).toBeDisabled()
    expect(screen.getByTestId('rc-best-option')).toHaveClass('rounded-lg', 'has-checked:border-2', 'has-checked:border-accent', 'has-focus-visible:shadow-glow')
    expect(screen.getByTestId('rc-best-mark')).toHaveClass('size-4.5', 'peer-checked:border-accent')
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })

  test('row variant: the phone sheet rows, 48px, the mark at the end, the checked title bold', () => {
    render(<Group variant="row" />)
    const option = screen.getByTestId('rc-replace-option')
    expect(option).toHaveClass('min-h-12', 'border-b', 'border-divider')
    expect(option.lastElementChild).toBe(screen.getByTestId('rc-replace-mark'))
    expect(screen.getByTestId('rc-replace-title')).toHaveClass('font-semibold')
    expect(screen.getByTestId('rc-best-title')).toHaveClass('font-normal')
  })
})

describe('StatCard and StatGrid', () => {
  test('label, value with its unit, a toned note with its dot, in a labelled grid', () => {
    const { container } = render(
      <StatGrid testId="kpis" label="Indicateurs">
        <StatCard testId="kpi" label="Moyenne dernier quiz" value="13,4" unit="/20" note="Quiz 4" />
        <StatCard testId="req" label="Étudiants inscrits" value="48" noteTone="warning" note="3 demandes en attente" />
        <StatCard testId="low" label="Sous 10" value="12" tone="danger" aside={<span data-testid="spark">~</span>} />
        <StatCard testId="todo" label="À corriger" value="6" tone="todo" />
      </StatGrid>,
    )
    expect(screen.getByRole('region', { name: 'Indicateurs' })).toHaveClass('grid-cols-2', 'md:grid-cols-[repeat(auto-fit,minmax(10.625rem,1fr))]')
    expect(screen.getByTestId('kpi-value')).toHaveTextContent('13,4/20')
    expect(screen.getByTestId('kpi-value')).toHaveClass('font-display', 'md:text-display', 'text-title-1-m', 'tabular-nums')
    expect(screen.getByTestId('kpi-unit')).toHaveClass('text-fg-muted')
    expect(screen.getByTestId('kpi')).toHaveClass('md:rounded-xl', 'md:p-4', 'rounded-2xl')
    expect(screen.getByTestId('req-note')).toHaveClass('text-warning-fg')
    expect(screen.getByTestId('req-note-dot')).toHaveClass('bg-warning')
    expect(screen.queryByTestId('kpi-note-dot')).not.toBeInTheDocument()
    expect(screen.getByTestId('low-value')).toHaveClass('text-danger-fg')
    expect(screen.getByTestId('todo-value')).toHaveClass('text-todo-fg')
    expect(screen.getByTestId('low-aside')).toContainElement(screen.getByTestId('spark'))
    expectEveryElementHasTestId(container)
  })
})

describe('ProgressBar', () => {
  test('a progressbar with its clamped value, name and text', () => {
    const { container, rerender } = render(<ProgressBar testId="pb" label="Rendus" value={75} tone="success" valueText="36 sur 48" className="w-20" />)
    const bar = screen.getByRole('progressbar', { name: 'Rendus' })
    expect(bar).toHaveAttribute('aria-valuenow', '75')
    expect(bar).toHaveAttribute('aria-valuetext', '36 sur 48')
    expect(bar).toHaveClass('h-1.5', 'rounded-pill', 'bg-divider', 'w-20')
    expect(bar).not.toHaveClass('w-full')
    expect(screen.getByTestId('pb-fill')).toHaveClass('bg-success')
    expect(screen.getByTestId('pb-fill').style.inlineSize).toBe('75%')
    expectEveryElementHasTestId(container)
    rerender(<ProgressBar testId="pb" label="Rendus" value={140} size="lg" />)
    expect(bar).toHaveAttribute('aria-valuenow', '100')
    expect(bar).toHaveClass('h-2')
    rerender(<ProgressBar testId="pb" label="Rendus" value={Number.NaN} />)
    expect(bar).toHaveAttribute('aria-valuenow', '0')
  })

  test('stacked: segments in order, capped at 100, the total as the value', () => {
    render(
      <StackedProgressBar
        testId="st"
        label="Avancement"
        segments={[
          { value: 70, tone: 'success' },
          { value: 50, tone: 'accent-muted' },
        ]}
      />,
    )
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '100')
    expect(screen.getByTestId('st-segment-0').style.inlineSize).toBe('70%')
    expect(screen.getByTestId('st-segment-1').style.inlineSize).toBe('30%')
    expect(screen.getByTestId('st-segment-1')).toHaveClass('bg-accent-muted')
  })
})

describe('ListRow', () => {
  test('entity row: leading, title, meta, value and a mirrored chevron; a click makes it one button', () => {
    const onClick = vi.fn()
    const { container } = render(
      <ListRow testId="row" leading={<span data-testid="av">AR</span>} title="Amina Raji" meta="Rendu le 24/10" trailing="17,75" chevron selected onClick={onClick} />,
    )
    const row = screen.getByRole('button', { name: /Amina Raji/ })
    expect(row).toBe(screen.getByTestId('row'))
    expect(row).toHaveAttribute('aria-current', 'true')
    expect(row).toHaveClass('min-h-14', 'border-t', 'border-divider', 'cursor-pointer', 'bg-accent-subtle')
    expect(screen.getByTestId('row-chevron')).toHaveClass('rtl:-scale-x-100', 'text-fg-muted')
    expect(screen.getByTestId('row-title')).toHaveClass('text-body', 'font-semibold', 'truncate')
    expect(screen.getByTestId('row-trailing')).toHaveTextContent('17,75')
    fireEvent.click(row)
    expect(onClick).toHaveBeenCalledOnce()
    expectEveryElementHasTestId(container)
  })

  test('item row: a static div with the 15px title, badges and the 12px meta; the classes for a Link', () => {
    render(<ListRow testId="item" variant="item" as="li" title="Devoir 2" badges={<span data-testid="pill">Ouvert</span>} meta="20 pts" />)
    expect(screen.getByTestId('item').tagName).toBe('LI')
    expect(screen.getByTestId('item')).not.toHaveClass('cursor-pointer')
    expect(screen.getByTestId('item-title')).toHaveClass('text-heading')
    expect(screen.getByTestId('item-meta')).toHaveClass('text-caption')
    expect(listRowClasses('item', true)).toMatch(/px-4\.5 py-4 .*hover:bg-surface-subtle/)
  })
})

test('SelectionBar: a group named by its count, the count announced, a clear button', () => {
  const onClear = vi.fn()
  const { container } = render(
    <SelectionBar testId="sel" countText="2 sélectionnés" clearLabel="Annuler la sélection" onClear={onClear}>
      <Button testId="sel-msg" variant="on-dark" size="sm">
        Message
      </Button>
      <Button testId="sel-remove" variant="on-dark-danger" size="sm">
        Retirer
      </Button>
    </SelectionBar>,
  )
  const bar = screen.getByRole('group', { name: '2 sélectionnés' })
  expect(bar).toHaveClass('bg-inverse', 'text-inverse-fg', 'rounded-lg', 'm-2')
  expect(screen.getByTestId('sel-count')).toHaveAttribute('aria-live', 'polite')
  expect(screen.getByTestId('sel-remove')).toHaveClass('bg-inverse-danger', 'text-inverse-danger-fg')
  fireEvent.click(screen.getByRole('button', { name: 'Annuler la sélection' }))
  expect(onClear).toHaveBeenCalledOnce()
  expectEveryElementHasTestId(container)
})

describe('Stepper', () => {
  function Points() {
    const [v, setV] = useState(1)
    return (
      <Stepper
        testId="st"
        label="Points"
        value={v}
        onChange={setV}
        min={0}
        max={2}
        tone="points"
        decrementLabel="Retirer un point"
        incrementLabel="Ajouter un point"
        format={(n) => `+${n}`}
      />
    )
  }

  test('steps within its bounds, the value announced, the buttons disabled at the ends', () => {
    const { container } = render(<Points />)
    expect(screen.getByRole('group', { name: 'Points' })).toBeInTheDocument()
    const minus = screen.getByRole('button', { name: 'Retirer un point' })
    const plus = screen.getByRole('button', { name: 'Ajouter un point' })
    expect(screen.getByTestId('st-value')).toHaveTextContent('+1')
    expect(screen.getByTestId('st-value')).toHaveAttribute('aria-live', 'polite')
    expect(minus).toHaveClass('text-danger-fg', 'size-7.5', 'pointer-coarse:before:min-h-12')
    expect(plus).toHaveClass('text-success-fg')
    fireEvent.click(plus)
    expect(screen.getByTestId('st-value')).toHaveTextContent('+2')
    expect(plus).toBeDisabled()
    fireEvent.click(minus)
    fireEvent.click(minus)
    expect(screen.getByTestId('st-value')).toHaveTextContent('+0')
    expect(minus).toBeDisabled()
    expectEveryElementHasTestId(container)
  })
})

describe('InfoBanner', () => {
  test('warning and danger alert by default; info is a status; none for a banner present from the start', () => {
    const { container, rerender } = render(
      <InfoBanner testId="b" title="Contrôle continu 2 :" actions={<a data-testid="b-link" href="#q">Ouvrir le quiz</a>}>
        aucune copie enregistrée.
      </InfoBanner>,
    )
    const banner = screen.getByRole('alert')
    expect(banner).toHaveTextContent('Contrôle continu 2 : aucune copie enregistrée.')
    expect(banner).toHaveClass('bg-warning-banner', 'border-warning-banner-border', 'text-warning-banner-fg', 'rounded-xl')
    expect(screen.getByTestId('b-icon')).toHaveClass('text-orange', 'size-4.5')
    expect(screen.getByTestId('b-actions')).toContainElement(screen.getByTestId('b-link'))
    expectEveryElementHasTestId(container)
    rerender(<InfoBanner testId="b" tone="danger">x</InfoBanner>)
    expect(screen.getByRole('alert')).toHaveClass('bg-danger-subtle-alt', 'text-danger-banner-fg')
    expect(screen.getByTestId('b-icon')).toHaveClass('size-5')
    rerender(<InfoBanner testId="b" tone="info">x</InfoBanner>)
    expect(screen.getByRole('status')).toBeInTheDocument()
    rerender(<InfoBanner testId="b" tone="danger" live="none">x</InfoBanner>)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

test('CodeChars: one box per character in JetBrains Mono, read as the label and the spaced code, left to right', () => {
  const { container } = render(<CodeChars testId="code" code="MPE8NWM6" label="Code d’inscription" size="lg" tone="projection" />)
  const code = screen.getByTestId('code')
  expect(code).toHaveAttribute('dir', 'ltr')
  expect(code).toHaveClass('font-mono', 'font-bold', 'text-projection-code')
  expect(screen.getByTestId('code-label')).toHaveTextContent('Code d’inscription, M P E 8 N W M 6')
  expect(screen.getByTestId('code-char-7')).toHaveTextContent('6')
  expect(screen.getByTestId('code-char-0')).toHaveAttribute('aria-hidden', 'true')
  expect(screen.getByTestId('code-char-0')).toHaveClass('h-12.5', 'w-10', 'rounded-md')
  expect(screen.queryByTestId('code-char-8')).not.toBeInTheDocument()
  expect(screen.queryByTestId('code-dash-4')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
})

test('CodeChars groups: a dash every n characters (Main: 4 + 4)', () => {
  render(<CodeChars testId="join" code="MPE8NWM6" label="Code" group={4} />)
  expect(screen.getByTestId('join-dash-4')).toHaveAttribute('aria-hidden', 'true')
  expect(screen.getByTestId('join-dash-4').previousElementSibling).toBe(screen.getByTestId('join-char-3'))
  expect(screen.queryByTestId('join-dash-0')).not.toBeInTheDocument()
})

test('DayBadge: an image named by the full date; the accent tone for today', () => {
  const { container } = render(<DayBadge testId="day" weekday="JEU" day="19" month="NOV" label="jeudi 19 novembre" tone="accent" />)
  const day = screen.getByRole('img', { name: 'jeudi 19 novembre' })
  expect(day).toHaveClass('bg-brand', 'text-brand-fg', 'w-13', 'h-14.5', 'rounded-lg')
  expect(screen.getByTestId('day-day')).toHaveClass('font-display', 'text-title-2')
  expect(screen.getByTestId('day-weekday')).toHaveTextContent('JEU')
  expectEveryElementHasTestId(container)
})

describe('Pagination', () => {
  function Paged({ total = 36 }: { total?: number }) {
    const [page, setPage] = useState(1)
    return <Pagination testId="pg" page={page} pageSize={10} total={total} onPageChange={setPage} />
  }

  test('"1–10 sur 36", previous and next within bounds, mirrored chevrons', () => {
    const { container } = render(<Paged />, { wrapper: i18n('fr') })
    expect(screen.getByRole('navigation', { name: 'Pagination' })).toBeInTheDocument()
    expect(screen.getByTestId('pg-range')).toHaveTextContent('1–10 sur 36')
    const prev = screen.getByRole('button', { name: 'Page précédente' })
    const next = screen.getByRole('button', { name: 'Page suivante' })
    expect(prev).toBeDisabled()
    expect(screen.getByTestId('pg-next-icon')).toHaveClass('rtl:-scale-x-100')
    fireEvent.click(next)
    fireEvent.click(next)
    fireEvent.click(next)
    expect(screen.getByTestId('pg-range')).toHaveTextContent('31–36 sur 36')
    expect(next).toBeDisabled()
    fireEvent.click(prev)
    expect(screen.getByTestId('pg-range')).toHaveTextContent('21–30 sur 36')
    expectEveryElementHasTestId(container)
  })

  test('empty list and Arabic strings', () => {
    render(<Paged total={0} />, { wrapper: i18n('ar') })
    expect(screen.getByTestId('pg-range')).toHaveTextContent('0 من 0')
    expect(screen.getByTestId('pg-range')).not.toHaveTextContent('–')
    expect(screen.getByRole('button', { name: 'الصفحة التالية' })).toBeDisabled()
  })

  test('ShowAllFooter: "12 sur 38 · Afficher tout", the link gone once all show', () => {
    function All() {
      const [all, setAll] = useState(false)
      return <ShowAllFooter testId="all" shown={all ? 38 : 12} total={38} onShowAll={() => setAll(true)} hint="Flèches" />
    }
    const { container } = render(<All />, { wrapper: i18n('fr') })
    expect(screen.getByTestId('all-count')).toHaveTextContent('12 sur 38 · Afficher tout')
    expect(screen.getByTestId('all-hint')).toHaveTextContent('Flèches')
    expectEveryElementHasTestId(container)
    fireEvent.click(screen.getByRole('button', { name: 'Afficher tout' }))
    expect(screen.getByTestId('all-count')).toHaveTextContent('38 sur 38')
    expect(screen.queryByTestId('all-action')).not.toBeInTheDocument()
  })

  test('ShowAllFooter "Afficher plus" in Arabic', () => {
    render(<ShowAllFooter testId="more" shown={10} total={22} more onShowAll={() => {}} />, { wrapper: i18n('ar') })
    expect(screen.getByTestId('more-count')).toHaveTextContent('10 من 22 · عرض المزيد')
  })
})

test('EmptyState restyled: the 44px muted tile, the card title, API unchanged', () => {
  render(<EmptyState testId="e" title="Aucun devoir" description="Créez un devoir." icon="fileText" />)
  expect(screen.getByTestId('e-icon')).toHaveClass('size-11', 'rounded-lg', 'bg-surface-muted', 'text-fg-muted')
  expect(screen.getByTestId('e-icon-svg')).toHaveClass('size-5')
  expect(screen.getByRole('heading', { name: 'Aucun devoir' })).toHaveClass('text-heading')
  expect(screen.getByTestId('e-description')).toHaveClass('text-body-sm', 'text-fg-muted')
})
