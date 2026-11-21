import { fireEvent, render, screen } from '@testing-library/react'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { Badge } from './Badge'
import { Button } from './Button'

test('renders a button with its test id and a safe default type', () => {
  const onClick = vi.fn()
  const { container } = render(
    <Button testId="demo-save" onClick={onClick}>
      Save
    </Button>,
  )
  const button = screen.getByTestId('demo-save')
  expect(button).toHaveTextContent('Save')
  expect(button).toHaveAttribute('type', 'button')
  fireEvent.click(button)
  expect(onClick).toHaveBeenCalledOnce()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('loading disables the button, hides clicks and shows a derived spinner', () => {
  const onClick = vi.fn()
  const { container } = render(
    <Button testId="demo-save" loading onClick={onClick}>
      Save
    </Button>,
  )
  const button = screen.getByTestId('demo-save')
  expect(button).toBeDisabled()
  expect(button).toHaveAttribute('aria-busy', 'true')
  expect(screen.getByTestId('demo-save-spinner')).toBeInTheDocument()
  fireEvent.click(button)
  expect(onClick).not.toHaveBeenCalled()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('variants and sizes only change classes, never the test id', () => {
  const { container } = render(
    <>
      <Button testId="demo-a" variant="danger" size="sm">
        A
      </Button>
      <Button testId="demo-b" variant="ghost" size="icon" aria-label="Close">
        B
      </Button>
    </>,
  )
  expect(screen.getByTestId('demo-a')).toHaveClass('bg-danger', 'min-h-8.5')
  // Minimum heights only (M8-T08): larger text grows the button, never clips it.
  expect(screen.getByTestId('demo-a').className).not.toMatch(/(?:^|\s)h-\d/)
  expect(screen.getByTestId('demo-a').className).not.toMatch(/text-\[\d+px\]/)
  // A 48px touch area on touch screens.
  expect(screen.getByTestId('demo-b')).toHaveClass('relative', 'pointer-coarse:before:min-h-12', 'pointer-coarse:before:min-w-12')
  expect(screen.getByTestId('demo-b')).toHaveAttribute('aria-label', 'Close')
  expectNoDuplicateTestIds(container)
})

test('badge shows its tone', () => {
  const { container } = render(
    <Badge testId="demo-badge" tone="success">
      Present
    </Badge>,
  )
  expect(screen.getByTestId('demo-badge')).toHaveTextContent('Present')
  expect(screen.getByTestId('demo-badge')).toHaveClass('text-success-fg')
  expectEveryElementHasTestId(container)
})
