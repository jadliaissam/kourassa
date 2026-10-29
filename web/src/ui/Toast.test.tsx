import { act, fireEvent, render, screen } from '@testing-library/react'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { ToastProvider } from './ToastProvider'
import { useToast } from './toast-context'

function Pusher({ kind, durationMs }: { kind?: 'info' | 'success' | 'error'; durationMs?: number }) {
  const toast = useToast()
  return (
    <button data-testid="harness-push" onClick={() => toast.push({ message: `Hello ${kind ?? 'info'}`, kind, durationMs })}>
      push
    </button>
  )
}

function setup(props: { kind?: 'info' | 'success' | 'error'; durationMs?: number } = {}) {
  return render(
    <ToastProvider testId="demo-toasts" dismissLabel="Dismiss">
      <Pusher {...props} />
    </ToastProvider>,
  )
}

afterEach(() => {
  vi.useRealTimers()
})

test('shows a toast with derived ids and dismisses it by button', () => {
  const { container } = setup()
  fireEvent.click(screen.getByTestId('harness-push'))
  expect(screen.getByTestId('demo-toasts-item-1')).toHaveAttribute('role', 'status')
  expect(screen.getByTestId('demo-toasts-message-1')).toHaveTextContent('Hello info')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.click(screen.getByTestId('demo-toasts-dismiss-1'))
  expect(screen.queryByTestId('demo-toasts-item-1')).not.toBeInTheDocument()
})

test('stacks toasts with distinct ids and uses an alert role for errors', () => {
  const { container } = setup({ kind: 'error' })
  fireEvent.click(screen.getByTestId('harness-push'))
  fireEvent.click(screen.getByTestId('harness-push'))
  expect(screen.getByTestId('demo-toasts-item-1')).toHaveAttribute('role', 'alert')
  expect(screen.getByTestId('demo-toasts-item-2')).toBeInTheDocument()
  expectNoDuplicateTestIds(container)
})

test('disappears by itself after its duration', () => {
  vi.useFakeTimers()
  setup()
  fireEvent.click(screen.getByTestId('harness-push'))
  act(() => {
    vi.advanceTimersByTime(4999)
  })
  expect(screen.getByTestId('demo-toasts-item-1')).toBeInTheDocument()
  act(() => {
    vi.advanceTimersByTime(2)
  })
  expect(screen.queryByTestId('demo-toasts-item-1')).not.toBeInTheDocument()
})

test('duration 0 keeps the toast until dismissed', () => {
  vi.useFakeTimers()
  setup({ durationMs: 0 })
  fireEvent.click(screen.getByTestId('harness-push'))
  act(() => {
    vi.advanceTimersByTime(60_000)
  })
  expect(screen.getByTestId('demo-toasts-item-1')).toBeInTheDocument()
})

test('useToast outside a provider fails loudly', () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  expect(() => render(<Pusher />)).toThrow(/ToastProvider/)
})
