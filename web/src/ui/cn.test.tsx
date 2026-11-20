import { render, screen } from '@testing-library/react'
import { Icon } from './Icon'
import { Skeleton } from './Skeleton'
import { Button } from './Button'
import { ThemeToggle } from './ThemeToggle'
import { cn } from './cn'

test('cn skips falsy values and joins the rest', () => {
  expect(cn('a', false, null, undefined, 'b')).toBe('a b')
})

test('cn lets the last conflicting utility win and keeps the others', () => {
  expect(cn('size-5 shrink-0', 'size-4')).toBe('shrink-0 size-4')
  expect(cn('rounded-md', 'rounded-full')).toBe('rounded-full')
  expect(cn('size-10', 'size-8')).toBe('size-8')
  expect(cn('text-sm text-fg-muted', 'text-lg')).toBe('text-fg-muted text-lg')
  expect(cn('bg-surface text-fg', 'bg-brand')).toBe('text-fg bg-brand')
})

test('cn knows the design-spec type, radius and shadow steps (UX0-T01)', () => {
  // A type step is a font size, not a color: both survive.
  expect(cn('text-caption', 'text-fg-muted')).toBe('text-caption text-fg-muted')
  expect(cn('text-body text-todo-fg', 'text-title-1')).toBe('text-todo-fg text-title-1')
  expect(cn('text-sm', 'text-body-sm')).toBe('text-body-sm')
  expect(cn('rounded-md', 'rounded-control')).toBe('rounded-control')
  expect(cn('rounded-control-lg', 'rounded-pill')).toBe('rounded-pill')
  expect(cn('shadow-sm', 'shadow-fab')).toBe('shadow-fab')
  expect(cn('font-sans', 'font-display font-semibold')).toBe('font-display font-semibold')
  expect(cn('rounded-sm', 'rounded-dialog')).toBe('rounded-dialog')
  expect(cn('text-title-3', 'text-title-dialog')).toBe('text-title-dialog')
})

test('a caller className overrides the Icon default size', () => {
  render(<Icon testId="demo-icon" name="close" className="size-4" />)
  const svg = screen.getByTestId('demo-icon')
  expect(svg).toHaveClass('size-4')
  expect(svg).not.toHaveClass('size-5')
})

test('a caller className overrides the Button size and the Skeleton shape', () => {
  render(
    <>
      <Button testId="demo-button" size="icon" className="size-8">
        x
      </Button>
      <Skeleton testId="demo-skeleton" className="size-10 rounded-full" />
    </>,
  )
  expect(screen.getByTestId('demo-button')).toHaveClass('size-8')
  expect(screen.getByTestId('demo-button')).not.toHaveClass('size-10')
  expect(screen.getByTestId('demo-skeleton')).toHaveClass('rounded-full')
  expect(screen.getByTestId('demo-skeleton')).not.toHaveClass('rounded-md')
})

test('theme toggle buttons are the compact 32px size', () => {
  render(<ThemeToggle testId="demo-theme" labels={{ group: 'Theme', light: 'Light', dark: 'Dark', system: 'System' }} />)
  for (const p of ['light', 'dark', 'system']) {
    const button = screen.getByTestId(`demo-theme-${p}`)
    expect(button).toHaveClass('size-8')
    expect(button).not.toHaveClass('size-10')
    expect(screen.getByTestId(`demo-theme-${p}-icon`)).toHaveClass('size-4')
    expect(screen.getByTestId(`demo-theme-${p}-icon`)).not.toHaveClass('size-5')
  }
})
