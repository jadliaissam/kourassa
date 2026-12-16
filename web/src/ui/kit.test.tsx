// The restyled kit primitives (UX0-T04): rendering, variants, accessible
// names and keyboard paths. The looks themselves are checked by eye on
// /dev/kit against the artboards (docs/ui-redesign/shots/UX0-T04/).
import { act, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { vi } from 'vitest'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { Avatar, AvatarStack } from './Avatar'
import { AVATAR_TONES, avatarTone, initials } from './avatar-tone'
import { Badge, StatusPill } from './Badge'
import { Button } from './Button'
import { Card, CardHeader } from './Card'
import { Checkbox, Radio, RadioGroup } from './Checkbox'
import { cn } from './cn'
import { Icon } from './Icon'
import { ICON_NAMES, ICONS } from './icon-paths'
import { IconButton } from './IconButton'
import { Input } from './Input'
import { Kbd } from './Kbd'
import { MarkdownToolbar } from './MarkdownToolbar'
import { Menu, MenuItem, MenuSeparator } from './Menu'
import { SearchField } from './SearchField'
import { Select } from './Select'
import { Tabs } from './Tabs'
import { Textarea } from './Textarea'

describe('Button', () => {
  test.each([
    ['primary', ['bg-brand', 'text-brand-fg', 'font-semibold']],
    ['dark', ['bg-inverse', 'text-inverse-fg']],
    ['secondary', ['border-border', 'bg-surface', 'text-fg', 'font-medium']],
    ['ghost', ['text-fg']],
    ['danger-text', ['text-danger-fg', 'font-semibold']],
    ['danger-outline', ['border-danger-border', 'bg-surface', 'text-danger-fg']],
    ['on-dark', ['bg-inverse-fg/10', 'text-inverse-fg']],
    ['danger', ['bg-danger', 'text-brand-fg']],
  ] as const)('%s', (variant, classes) => {
    render(
      <Button testId="b" variant={variant}>
        Go
      </Button>,
    )
    expect(screen.getByTestId('b')).toHaveClass(...classes)
    // Flat: no gradient, no shadow.
    expect(screen.getByTestId('b').className).not.toMatch(/shadow|bg-linear/)
  })

  test.each([
    ['sm', ['min-h-8.5', 'rounded-control-sm', 'px-3', 'text-body-sm']],
    ['md', ['min-h-10', 'rounded-control', 'px-3.5', 'text-body']],
    ['lg', ['min-h-12', 'rounded-control-lg', 'w-full']],
    ['hero', ['min-h-11', 'rounded-lg', 'px-4.5']],
    ['icon', ['size-9', 'rounded-md']],
  ] as const)('size %s', (size, classes) => {
    render(
      <Button testId="b" size={size} aria-label="x">
        Go
      </Button>,
    )
    expect(screen.getByTestId('b')).toHaveClass(...classes)
  })

  test('icons: leading replaced by the spinner while loading, trailing mirrored on request', () => {
    const { container, rerender } = render(
      <Button testId="b" icon="plus" iconEnd="chevronRight" mirrorIconEnd>
        Créer
      </Button>,
    )
    expect(screen.getByTestId('b-icon')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.getByTestId('b-icon-end')).toHaveClass('rtl:-scale-x-100')
    expect(screen.getByRole('button', { name: 'Créer' })).toBe(screen.getByTestId('b'))
    expectEveryElementHasTestId(container)
    rerender(
      <Button testId="b" icon="plus" loading>
        Créer
      </Button>,
    )
    expect(screen.queryByTestId('b-icon')).not.toBeInTheDocument()
    expect(screen.getByTestId('b-spinner')).toBeInTheDocument()
  })
})

describe('IconButton', () => {
  test('has its label as accessible name, a decorative icon and a touch area', () => {
    const onClick = vi.fn()
    const { container } = render(<IconButton testId="ib" label="Notifications" icon="bell" onClick={onClick} />)
    const b = screen.getByRole('button', { name: 'Notifications' })
    expect(b).toBe(screen.getByTestId('ib'))
    expect(b).toHaveAttribute('type', 'button')
    expect(b).toHaveClass('size-9', 'rounded-md', 'text-fg', 'pointer-coarse:before:min-h-12')
    expect(screen.getByTestId('ib-icon')).toHaveClass('size-4.5')
    fireEvent.click(b)
    expect(onClick).toHaveBeenCalledOnce()
    expectEveryElementHasTestId(container)
  })

  test.each([
    ['xs', 'size-7.5', 'size-3.5'],
    ['sm', 'size-8.5', 'size-4'],
    ['md', 'size-9', 'size-4.5'],
    ['lg', 'size-11', 'size-5'],
  ] as const)('size %s', (size, box, icon) => {
    render(<IconButton testId="ib" label="x" icon="more" size={size} />)
    expect(screen.getByTestId('ib')).toHaveClass(box)
    expect(screen.getByTestId('ib-icon')).toHaveClass(icon)
  })

  test('variants and tones', () => {
    render(
      <>
        <IconButton testId="a" label="a" icon="minus" variant="secondary" tone="danger" />
        <IconButton testId="b" label="b" icon="send" variant="primary" round />
        <IconButton testId="c" label="c" icon="close" variant="on-dark" />
        <IconButton testId="d" label="d" icon="more" tone="muted" />
      </>,
    )
    expect(screen.getByTestId('a')).toHaveClass('border-border', 'bg-surface', 'text-danger-fg')
    expect(screen.getByTestId('b')).toHaveClass('bg-brand', 'text-brand-fg', 'rounded-full')
    expect(screen.getByTestId('c')).toHaveClass('text-inverse-fg')
    expect(screen.getByTestId('d')).toHaveClass('text-fg-muted')
  })
})

describe('Icon', () => {
  test('every icon renders one decorative 24px path', () => {
    for (const name of ICON_NAMES) {
      const { unmount } = render(<Icon testId="i" name={name} />)
      const svg = screen.getByTestId('i')
      expect(svg).toHaveAttribute('viewBox', '0 0 24 24')
      expect(svg).toHaveAttribute('aria-hidden', 'true')
      expect(svg).toHaveAttribute('stroke-width', '1.8')
      expect(screen.queryByTestId('i-path') ?? screen.getByTestId('i-fill')).toBeInTheDocument()
      unmount()
    }
  })

  test('the artboards’ glyphs are all there (83 names for their 84 glyphs, plus the 12 kept)', () => {
    expect(ICON_NAMES).toHaveLength(95)
    for (const name of ['users', 'search', 'grip', 'qr', 'hand', 'live', 'bold', 'formula', 'settings', 'megaphone', 'folder'] as const) {
      expect(ICON_NAMES).toContain(name)
    }
    // Paths only: circles and rects are written as path commands.
    for (const v of Object.values(ICONS)) expect(JSON.stringify(v)).not.toMatch(/<|NaN|undefined/)
  })

  test('filled parts, sizes and mirroring', () => {
    render(
      <>
        <Icon testId="play" name="play" size={16} />
        <Icon testId="target" name="target" size={13} />
        <Icon testId="back" name="chevronLeft" size={22} mirror />
      </>,
    )
    expect(screen.queryByTestId('play-path')).not.toBeInTheDocument()
    expect(screen.getByTestId('play-fill')).toHaveAttribute('fill', 'currentColor')
    expect(screen.getByTestId('play')).toHaveClass('size-4')
    expect(screen.getByTestId('target-path')).toBeInTheDocument()
    expect(screen.getByTestId('target-fill')).toBeInTheDocument()
    expect(screen.getByTestId('target')).toHaveClass('size-3.25')
    expect(screen.getByTestId('back')).toHaveClass('size-5.5', 'rtl:-scale-x-100')
  })
})

describe('fields', () => {
  test('input: 42px, label above, a counter in its description', () => {
    function Demo() {
      const [v, setV] = useState('abc')
      return <Input testId="t" label="Titre" value={v} onChange={(e) => setV(e.target.value)} maxLength={120} counter hint="Visible par la classe" />
    }
    const { container } = render(<Demo />)
    const input = screen.getByLabelText('Titre')
    expect(input).toHaveClass('min-h-10.5', 'rounded-control', 'border-border-input')
    expect(screen.getByTestId('t-label')).toHaveClass('text-body-sm', 'font-semibold')
    expect(screen.getByTestId('t-counter')).toHaveTextContent('3 / 120')
    expect(input).toHaveAccessibleDescription('Visible par la classe 3 / 120')
    fireEvent.change(input, { target: { value: 'abcdef' } })
    expect(screen.getByTestId('t-counter')).toHaveTextContent('6 / 120')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })

  test('uncontrolled textarea counts what is typed; no counter without the flag', () => {
    const onChange = vi.fn()
    const { container, rerender } = render(<Textarea testId="t" label="Énoncé" defaultValue="ab" maxLength={2000} counter onChange={onChange} />)
    expect(screen.getByTestId('t-counter')).toHaveTextContent('2 / 2000')
    fireEvent.change(screen.getByTestId('t'), { target: { value: 'abcd' } })
    expect(screen.getByTestId('t-counter')).toHaveTextContent('4 / 2000')
    expect(onChange).toHaveBeenCalledOnce()
    expect(screen.getByTestId('t')).toHaveClass('rounded-lg')
    expectEveryElementHasTestId(container)
    rerender(<Textarea testId="t" label="Énoncé" maxLength={2000} />)
    expect(screen.queryByTestId('t-counter')).not.toBeInTheDocument()
  })

  test('textarea with a Markdown toolbar on its label line', () => {
    const onTool = vi.fn()
    const { container } = render(
      <Textarea
        testId="q"
        label="Énoncé"
        toolbar={
          <MarkdownToolbar
            testId="q-toolbar"
            label="Mise en forme"
            onTool={onTool}
            tools={[
              { tool: 'bold', label: 'Gras' },
              { tool: 'list', label: 'Liste' },
              { tool: 'formula', label: 'Formule' },
              { tool: 'image', label: 'Image' },
            ]}
          />
        }
      />,
    )
    expect(screen.getByTestId('q-label-row')).toContainElement(screen.getByTestId('q-toolbar'))
    expect(screen.getByRole('toolbar', { name: 'Mise en forme' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Formule' }))
    expect(onTool).toHaveBeenCalledWith('formula')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })

  test('select: field with a chevron, and the chip variant named by its label', () => {
    const { container } = render(
      <>
        <Select testId="cat" label="Catégorie" options={[{ value: 'cc', label: 'CC' }]} />
        <Select testId="grp" variant="chip" label="Groupe" options={[{ value: 'all', label: 'Groupe : tous' }]} />
      </>,
    )
    expect(screen.getByLabelText('Catégorie')).toHaveClass('appearance-none', 'min-h-10.5')
    expect(screen.getByTestId('cat-chevron')).toHaveAttribute('aria-hidden', 'true')
    const chip = screen.getByRole('combobox', { name: 'Groupe' })
    expect(chip).toHaveClass('rounded-pill', 'min-h-8.5')
    expect(screen.queryByTestId('grp-label')).not.toBeInTheDocument()
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })

  test('checkbox and radios: 18px accent controls; a radio group is a named fieldset', () => {
    function Demo() {
      const [v, setV] = useState('a')
      return (
        <RadioGroup
          testId="mode"
          legend="Note retenue"
          name="mode"
          value={v}
          onChange={setV}
          options={[
            { value: 'a', label: 'La meilleure' },
            { value: 'b', label: 'La moyenne', hint: 'Des deux sessions' },
          ]}
        />
      )
    }
    const { container } = render(
      <>
        <Checkbox testId="c" label="Prévenir" />
        <Radio testId="r" name="solo" value="x" label="Seul" />
        <Demo />
      </>,
    )
    expect(screen.getByLabelText('Prévenir')).toHaveClass('size-4.5', 'accent-brand')
    expect(screen.getByRole('radio', { name: 'Seul' })).toHaveAttribute('value', 'x')
    expect(screen.getByRole('group', { name: 'Note retenue' })).toBe(screen.getByTestId('mode'))
    expect(screen.getByRole('radio', { name: 'La meilleure' })).toBeChecked()
    fireEvent.click(screen.getByRole('radio', { name: 'La moyenne' }))
    expect(screen.getByRole('radio', { name: 'La moyenne' })).toBeChecked()
    expect(screen.getByRole('radio', { name: 'La moyenne' })).toHaveAccessibleDescription('Des deux sessions')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })
})

describe('MarkdownToolbar keyboard', () => {
  test('one tab stop; arrows, Home and End move along it (mirrored in RTL); disabled tools are skipped', () => {
    render(
      <div data-testid="tb-wrap" dir="rtl">
        <MarkdownToolbar
          testId="tb"
          label="Outils"
          onTool={() => {}}
          tools={[
            { tool: 'bold', label: 'Gras' },
            { tool: 'list', label: 'Liste', disabled: true },
            { tool: 'link', label: 'Lien' },
            { tool: 'code', label: 'Code' },
          ]}
        />
      </div>,
    )
    const bold = screen.getByTestId('tb-bold')
    expect(bold).toHaveAttribute('tabindex', '0')
    expect(screen.getByTestId('tb-link')).toHaveAttribute('tabindex', '-1')
    bold.focus()
    // jsdom does not inherit `direction` into the computed style: set it on each button.
    for (const b of screen.getAllByRole('button')) b.style.direction = 'rtl'
    fireEvent.keyDown(bold, { key: 'ArrowLeft' })
    expect(screen.getByTestId('tb-link')).toHaveFocus()
    expect(screen.getByTestId('tb-link')).toHaveAttribute('tabindex', '0')
    fireEvent.keyDown(screen.getByTestId('tb-link'), { key: 'End' })
    expect(screen.getByTestId('tb-code')).toHaveFocus()
    // RTL: ArrowRight goes back (the disabled Liste is skipped on the way).
    fireEvent.keyDown(screen.getByTestId('tb-code'), { key: 'ArrowRight' })
    expect(screen.getByTestId('tb-link')).toHaveFocus()
    fireEvent.keyDown(screen.getByTestId('tb-link'), { key: 'ArrowRight' })
    expect(bold).toHaveFocus()
    fireEvent.keyDown(bold, { key: 'ArrowRight' })
    expect(screen.getByTestId('tb-code')).toHaveFocus()
    fireEvent.keyDown(screen.getByTestId('tb-code'), { key: 'Home' })
    expect(bold).toHaveFocus()
  })
})

describe('review fixes', () => {
  test('a checkbox or radio row is one tap target: the label covers the row, the hint stays the description', () => {
    render(<Checkbox testId="c" label="Prévenir" hint="Par e-mail" />)
    expect(screen.getByTestId('c-field')).toHaveClass('relative', 'pointer-coarse:min-h-11')
    expect(screen.getByTestId('c-label')).toHaveClass('after:absolute', 'after:inset-0')
    expect(screen.getByTestId('c')).toHaveClass('relative', 'z-10')
    expect(screen.getByRole('checkbox', { name: 'Prévenir' })).toHaveAccessibleDescription('Par e-mail')
    fireEvent.click(screen.getByTestId('c-label'))
    expect(screen.getByRole('checkbox')).toBeChecked()
  })

  test('the chip select has 16px text on phones and a 44px floor on touch screens', () => {
    render(<Select testId="g" variant="chip" label="Groupe" options={[{ value: 'a', label: 'Groupe : tous' }]} />)
    expect(screen.getByTestId('g')).toHaveClass('max-sm:text-base', 'pointer-coarse:min-h-11', 'min-h-8.5')
  })

  test('a busy tool shows a spinner and keeps its focus and tab stop', () => {
    const onTool = vi.fn()
    render(<MarkdownToolbar testId="tb" label="Outils" onTool={onTool} tools={[{ tool: 'image', label: 'Image', busy: true }, { tool: 'bold', label: 'Gras' }]} />)
    const image = screen.getByRole('button', { name: 'Image' })
    expect(image).toHaveAttribute('aria-busy', 'true')
    expect(image).toBeEnabled()
    expect(image).toHaveAttribute('tabindex', '0')
    expect(screen.getByTestId('tb-image-spinner')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.queryByTestId('tb-image-icon')).not.toBeInTheDocument()
  })
})

describe('SearchField', () => {
  test('named by its label; clear button and Escape empty it; the key hint is decorative', () => {
    function Demo() {
      const [q, setQ] = useState('')
      return <SearchField testId="s" label="Rechercher" value={q} onChange={setQ} shortcut="⌘K" clearLabel="Effacer" placeholder="Rechercher…" />
    }
    const { container } = render(<Demo />)
    const box = screen.getByRole('searchbox', { name: 'Rechercher' })
    expect(screen.getByTestId('s-shortcut')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.getByTestId('s-shortcut')).toHaveAttribute('dir', 'ltr')
    expect(screen.queryByTestId('s-clear')).not.toBeInTheDocument()
    fireEvent.change(box, { target: { value: 'Salma' } })
    expect(screen.queryByTestId('s-shortcut')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Effacer' }))
    expect(box).toHaveValue('')
    expect(box).toHaveFocus()
    fireEvent.change(box, { target: { value: 'Omar' } })
    fireEvent.keyDown(box, { key: 'Escape' })
    expect(box).toHaveValue('')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })

  test('variants and sizes', () => {
    render(
      <>
        <SearchField testId="a" label="a" value="" onChange={() => {}} />
        <SearchField testId="b" label="b" value="" onChange={() => {}} variant="bordered" size="lg" pill />
      </>,
    )
    expect(screen.getByTestId('a-field')).toHaveClass('bg-surface-muted', 'min-h-9', 'rounded-md', 'focus-within:shadow-glow')
    expect(screen.getByTestId('b-field')).toHaveClass('border-border-input', 'bg-surface', 'min-h-10', 'rounded-pill')
  })
})

describe('Menu', () => {
  test('items with icons, a danger tone and a separator; the keyboard enters and leaves it', () => {
    const onRemove = vi.fn()
    const { container } = render(
      <Menu testId="m" label="Actions" trigger={<Icon testId="m-trigger-icon" name="more" />}>
        {(close) => (
          <>
            <MenuItem testId="m-profile" icon="users" onSelect={() => {}} close={close}>
              Voir le profil
            </MenuItem>
            <MenuSeparator testId="m-sep" />
            <MenuItem testId="m-remove" icon="trash" tone="danger" onSelect={onRemove} close={close}>
              Retirer
            </MenuItem>
          </>
        )}
      </Menu>,
    )
    const trigger = screen.getByRole('button', { name: 'Actions' })
    fireEvent.keyDown(trigger, { key: 'ArrowDown' })
    expect(screen.getByRole('menuitem', { name: 'Voir le profil' })).toHaveFocus()
    expect(screen.getByTestId('m-popover')).toHaveClass('min-w-61', 'rounded-xl', 'shadow-md')
    expect(screen.getByRole('separator')).toBe(screen.getByTestId('m-sep'))
    expect(screen.getByTestId('m-remove')).toHaveClass('text-danger-fg')
    expect(screen.getByTestId('m-profile-icon')).toHaveClass('size-4')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
    fireEvent.keyDown(screen.getByRole('menuitem', { name: 'Voir le profil' }), { key: 'ArrowDown' })
    expect(screen.getByRole('menuitem', { name: 'Retirer' })).toHaveFocus()
    fireEvent.click(screen.getByRole('menuitem', { name: 'Retirer' }))
    expect(onRemove).toHaveBeenCalledOnce()
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger).toHaveFocus()
  })
})

describe('Badge', () => {
  test.each([
    ['neutral', 'bg-neutral-subtle', 'text-fg-secondary'],
    ['accent', 'bg-accent-subtle', 'text-accent-fg-strong'],
    ['brand', 'bg-accent-subtle', 'text-accent-fg-strong'],
    ['success', 'bg-success-subtle', 'text-success-fg'],
    ['warning', 'bg-warning-subtle', 'text-warning-fg'],
    ['todo', 'bg-todo-subtle', 'text-todo-fg'],
    ['danger', 'bg-danger-subtle', 'text-danger-fg'],
    ['dark', 'bg-inverse', 'text-inverse-fg'],
    ['pink', 'bg-avatar-pink', 'text-avatar-pink-fg'],
    ['blue', 'bg-avatar-blue', 'text-avatar-blue-fg'],
    ['cyan', 'bg-cyan-subtle', 'text-cyan-fg'],
  ] as const)('%s', (tone, bg, fg) => {
    render(
      <Badge testId="b" tone={tone}>
        x
      </Badge>,
    )
    expect(screen.getByTestId('b')).toHaveClass(bg, fg, 'rounded-pill', 'text-micro', 'min-h-5.5')
  })

  test('status pill dot, icon and the tag shape; the dot and icon are decorative', () => {
    const { container } = render(
      <>
        <StatusPill testId="s" tone="success">
          Ouvert
        </StatusPill>
        <Badge testId="t" tone="pink" shape="tag" icon="lock">
          TD1
        </Badge>
      </>,
    )
    expect(screen.getByTestId('s-dot')).toHaveClass('bg-success', 'size-1.5')
    expect(screen.getByTestId('s-dot')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.getByTestId('s')).toHaveTextContent('Ouvert')
    expect(screen.getByTestId('t')).toHaveClass('rounded-xs', 'text-caption')
    expect(screen.getByTestId('t-icon')).toHaveClass('size-2.75')
    expectEveryElementHasTestId(container)
  })
})

describe('Avatar', () => {
  test('initials from the first and last words', () => {
    expect(initials('Salma Bennani')).toBe('SB')
    expect(initials('Youssef El Idrissi')).toBe('YI')
    expect(initials('N. B.')).toBe('NB')
    expect(initials('amina')).toBe('A')
    expect(initials('  ')).toBe('')
    expect(initials('أمينة بنعلي')).toBe('أب')
  })

  test('the tone is a stable hash, spread over the six tones', () => {
    expect(avatarTone('m-1')).toBe(avatarTone('m-1'))
    const seen = new Set(Array.from({ length: 60 }, (_, i) => avatarTone(`member-${i}`)))
    expect([...seen].sort()).toEqual([...AVATAR_TONES].sort())
  })

  test('decorative by default, an image with a label; sizes and the self tone', () => {
    const { container } = render(
      <>
        <Avatar testId="a" name="Salma Bennani" toneKey="m-1" />
        <Avatar testId="b" name="Nadia B." size={72} self label="Nadia B." />
      </>,
    )
    expect(screen.getByTestId('a')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.getByTestId('a')).toHaveTextContent('SB')
    expect(screen.getByTestId('a')).toHaveClass('size-7.5', 'text-initials', `bg-avatar-${avatarTone('m-1')}`)
    expect(screen.getByRole('img', { name: 'Nadia B.' })).toHaveClass('size-18', 'font-display', 'bg-brand', 'text-brand-fg')
    expectEveryElementHasTestId(container)
  })

  test('stack: the first ones overlap, the rest are counted', () => {
    const people = Array.from({ length: 12 }, (_, i) => ({ key: `p${i}`, name: `Étudiant ${i}` }))
    const { container } = render(<AvatarStack testId="st" people={people} label="12 en ligne" more={(n) => `+${n} en ligne`} />)
    expect(screen.getByRole('group', { name: '12 en ligne' })).toBe(screen.getByTestId('st'))
    expect(screen.getByTestId('st-avatar-p3')).toHaveClass('-ms-2', 'ring-2', 'ring-surface')
    expect(screen.getByTestId('st-avatar-p0')).not.toHaveClass('-ms-2')
    expect(screen.queryByTestId('st-avatar-p4')).not.toBeInTheDocument()
    expect(screen.getByTestId('st-more')).toHaveTextContent('+8 en ligne')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })
})

describe('Tabs', () => {
  test('counts in three tones, an end tab with an icon, a scrolling row', () => {
    function Demo() {
      const [tab, setTab] = useState('overview')
      return (
        <Tabs
          testId="t"
          label="Sections"
          value={tab}
          onChange={setTab}
          tabs={[
            { id: 'overview', label: 'Aperçu', content: <p data-testid="t-overview">a</p> },
            { id: 'chat', label: 'Discussion', badge: { text: '4', label: '4 non lus' } },
            { id: 'students', label: 'Étudiants', badge: { text: '48', label: '48 étudiants', tone: 'muted' } },
            { id: 'work', label: 'Devoirs', badge: { text: '12', label: '12 à noter', tone: 'warning' } },
            { id: 'settings', label: 'Réglages', end: true, icon: 'settings' },
          ]}
        />
      )
    }
    const { container } = render(<Demo />)
    expect(screen.getByTestId('t-scroll')).toHaveClass('overflow-x-auto', 'border-b')
    expect(screen.getByRole('tablist', { name: 'Sections' })).toHaveClass('w-max', 'min-w-full')
    const overview = screen.getByRole('tab', { name: 'Aperçu' })
    expect(overview).toHaveClass('min-h-11', 'border-brand', 'font-semibold', 'text-fg')
    expect(screen.getByRole('tab', { name: 'Discussion 4 non lus' })).toHaveClass('border-transparent', 'text-fg-muted')
    expect(screen.getByTestId('t-tab-chat-badge')).toHaveClass('bg-brand', 'min-w-7')
    expect(screen.getByTestId('t-tab-students-badge')).toHaveClass('text-fg-muted')
    expect(screen.getByTestId('t-tab-work-badge')).toHaveClass('bg-warning-subtle', 'text-warning-fg')
    const settings = screen.getByRole('tab', { name: 'Réglages' })
    expect(settings).toHaveClass('ms-auto')
    expect(screen.getByTestId('t-tab-settings-icon')).toHaveAttribute('aria-hidden', 'true')
    fireEvent.keyDown(overview, { key: 'End' })
    expect(settings).toHaveFocus()
    expect(settings).toHaveAttribute('aria-selected', 'true')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })
})

describe('Tabs with icons when narrow', () => {
  /** The row's width (the scroll box) and the width the names need (the hidden copy of the row). */
  let rowWidth = 1000
  const needed = 600
  let observers: (() => void)[] = []
  beforeEach(() => {
    observers = []
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
      return this.dataset.testid === 't-scroll' ? rowWidth : 0
    })
    vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(function (this: HTMLElement) {
      return this.dataset.testid === 't-measure' ? needed : 0
    })
    vi.stubGlobal(
      'ResizeObserver',
      class {
        cb: () => void
        constructor(cb: () => void) {
          this.cb = cb
        }
        observe() {
          observers.push(this.cb)
        }
        disconnect() {}
      },
    )
  })
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })
  const resize = (w: number) => {
    rowWidth = w
    act(() => observers.forEach((cb) => cb()))
  }

  function Demo({ iconsWhenNarrow = true }: { iconsWhenNarrow?: boolean }) {
    const [tab, setTab] = useState('overview')
    return (
      <Tabs
        testId="t"
        label="Sections"
        value={tab}
        onChange={setTab}
        iconsWhenNarrow={iconsWhenNarrow}
        tabs={[
          { id: 'overview', label: 'Aperçu', icon: 'dashboard', content: <p data-testid="t-narrow-overview">a</p> },
          { id: 'chat', label: 'Discussion', icon: 'message', badge: { text: '4', label: '4 non lus' } },
          { id: 'students', label: 'Étudiants', icon: 'users', badge: { text: '48', label: '48 étudiants', tone: 'muted' } },
          { id: 'settings', label: 'Réglages', end: true, icon: 'settings' },
        ]}
      />
    )
  }

  test('names with icons when they fit, icons alone when the row is narrower, back when it widens', () => {
    rowWidth = 1000
    const { container } = render(<Demo />)
    expect(screen.getByTestId('t-root')).toHaveAttribute('data-narrow', 'false')
    expect(screen.getByTestId('t-tab-overview')).toHaveTextContent('Aperçu')
    expect(screen.getByTestId('t-tab-overview')).not.toHaveAttribute('title')
    expect(screen.queryByTestId('t-tab-overview-label')).not.toBeInTheDocument()
    expect(screen.getByTestId('t-tab-students-badge')).toHaveTextContent('48')
    // The hidden copy draws the names by CSS: no second "Aperçu" in the page's text.
    expect(screen.getByTestId('t-measure-box')).toHaveAttribute('aria-hidden', 'true')
    expect(screen.getByTestId('t-measure-box')).toHaveTextContent('')
    expect(screen.getAllByText('Aperçu')).toHaveLength(1)

    resize(500)
    expect(screen.getByTestId('t-root')).toHaveAttribute('data-narrow', 'true')
    const overview = screen.getByRole('tab', { name: 'Aperçu' })
    expect(overview).toHaveAttribute('title', 'Aperçu')
    expect(overview).toHaveClass('min-w-11', 'justify-center')
    expect(screen.getByTestId('t-tab-overview-label')).toHaveClass('sr-only')
    expect(screen.getByTestId('t-tab-overview-icon')).toBeInTheDocument()
    // The unread pill stays; the plain count goes, still said in the tab's name.
    expect(screen.getByTestId('t-tab-chat-badge')).toHaveTextContent('4')
    expect(screen.getByRole('tab', { name: 'Discussion 4 non lus' })).toHaveAttribute('title', 'Discussion 4 non lus')
    expect(screen.queryByTestId('t-tab-students-badge')).not.toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Étudiants 48 étudiants' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Réglages' })).toHaveClass('ms-auto')
    // Still keyboard tabs.
    fireEvent.keyDown(overview, { key: 'ArrowRight' })
    expect(screen.getByRole('tab', { name: 'Discussion 4 non lus' })).toHaveAttribute('aria-selected', 'true')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)

    resize(700)
    expect(screen.getByTestId('t-root')).toHaveAttribute('data-narrow', 'false')
    expect(screen.getByTestId('t-tab-overview')).not.toHaveAttribute('title')
    expect(screen.getByTestId('t-tab-students-badge')).toBeInTheDocument()
  })

  test('without the option the row keeps its names and scrolls', () => {
    rowWidth = 300
    render(<Demo iconsWhenNarrow={false} />)
    expect(screen.queryByTestId('t-measure')).not.toBeInTheDocument()
    expect(screen.getByTestId('t-root')).not.toHaveAttribute('data-narrow')
    expect(screen.getByTestId('t-tab-overview')).toHaveTextContent('Aperçu')
    expect(screen.getByTestId('t-tab-overview')).not.toHaveAttribute('title')
  })
})

describe('Card, Kbd', () => {
  test('card variants, the dashed create box and the header row', () => {
    const { container } = render(
      <>
        <Card testId="p" variant="panel" as="section" aria-labelledby="p-h">
          <CardHeader testId="p-head" titleId="p-h" title="À traiter" size="lg" action={<a data-testid="p-link" href="#x">Tout voir</a>} />
        </Card>
        <Card testId="k" variant="kpi">
          x
        </Card>
        <Card testId="d" dashed padding="none">
          +
        </Card>
      </>,
    )
    expect(screen.getByRole('region', { name: 'À traiter' })).toBe(screen.getByTestId('p'))
    expect(screen.getByTestId('p')).toHaveClass('rounded-3xl', 'max-md:rounded-2xl', 'border-border', 'bg-surface')
    expect(screen.getByTestId('p-head-title')).toHaveClass('text-heading-lg')
    expect(screen.getByTestId('k')).toHaveClass('rounded-xl', 'p-4')
    expect(screen.getByTestId('d')).toHaveClass('border-create', 'border-dashed', 'border-border-strong')
    expect(screen.getByTestId('d')).not.toHaveClass('bg-surface')
    expectNoDuplicateTestIds(container)
    expectEveryElementHasTestId(container)
  })

  test('kbd', () => {
    render(<Kbd testId="k">⌘K</Kbd>)
    expect(screen.getByTestId('k').tagName).toBe('KBD')
    expect(screen.getByTestId('k')).toHaveClass('font-mono', 'text-micro', 'rounded-xs')
    expect(screen.getByTestId('k')).not.toHaveAttribute('aria-hidden')
  })
})

test('cn knows the UX0-T04 tokens', () => {
  expect(cn('text-initials', 'text-fg')).toBe('text-initials text-fg')
  expect(cn('text-micro', 'text-initials-xl')).toBe('text-initials-xl')
  expect(cn('border border-create', 'border-border-strong')).toBe('border-create border-border-strong')
})
