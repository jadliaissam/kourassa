import { act, fireEvent, render, screen } from '@testing-library/react'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { MAX_TOASTS, ToastProvider } from './ToastProvider'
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

test('hovering or focusing a toast pauses its countdown until it is left', () => {
  vi.useFakeTimers()
  setup()
  fireEvent.click(screen.getByTestId('harness-push'))
  const item = screen.getByTestId('demo-toasts-item-1')
  act(() => {
    vi.advanceTimersByTime(3000)
  })
  fireEvent.mouseEnter(item)
  act(() => {
    vi.advanceTimersByTime(60_000)
  })
  expect(item).toBeInTheDocument()

  fireEvent.mouseLeave(item) // 2 s were left
  act(() => {
    vi.advanceTimersByTime(1999)
  })
  expect(screen.getByTestId('demo-toasts-item-1')).toBeInTheDocument()
  act(() => {
    vi.advanceTimersByTime(2)
  })
  expect(screen.queryByTestId('demo-toasts-item-1')).not.toBeInTheDocument()

  // Keyboard focus pauses too.
  fireEvent.click(screen.getByTestId('harness-push'))
  const second = screen.getByTestId('demo-toasts-item-2')
  fireEvent.focus(second)
  act(() => {
    vi.advanceTimersByTime(60_000)
  })
  expect(screen.getByTestId('demo-toasts-item-2')).toBeInTheDocument()
  fireEvent.blur(second)
  act(() => {
    vi.advanceTimersByTime(5001)
  })
  expect(screen.queryByTestId('demo-toasts-item-2')).not.toBeInTheDocument()
})

test(`at most ${MAX_TOASTS} toasts show; the oldest is pushed out`, () => {
  const { container } = setup({ durationMs: 0 })
  for (let i = 0; i < MAX_TOASTS + 2; i++) fireEvent.click(screen.getByTestId('harness-push'))
  const shown = [...container.querySelectorAll('[data-testid^="demo-toasts-item-"]')].map((e) => e.getAttribute('data-testid'))
  expect(shown).toEqual(['demo-toasts-item-3', 'demo-toasts-item-4', 'demo-toasts-item-5'])
})

test('the viewport leaves room for the student bottom tab bar', () => {
  setup()
  expect(screen.getByTestId('demo-toasts')).toHaveClass('bottom-[calc(1rem+var(--bottom-bar-height,0px))]')
})

test('useToast outside a provider fails loudly', () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  expect(() => render(<Pusher />)).toThrow(/ToastProvider/)
})
