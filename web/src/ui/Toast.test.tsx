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
    <ToastProvider testId="demo-toasts" dismissLabel="Dismiss" regionLabel="Notifications">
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
  // One live mechanism: the named region is polite; a toast has no role of its own.
  const region = screen.getByRole('region', { name: 'Notifications' })
  expect(region).toBe(screen.getByTestId('demo-toasts'))
  expect(region).toHaveAttribute('aria-live', 'polite')
  expect(screen.getByTestId('demo-toasts-item-1')).not.toHaveAttribute('role')
  expect(screen.getByTestId('demo-toasts-message-1')).toHaveTextContent('Hello info')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.click(screen.getByTestId('demo-toasts-dismiss-1'))
  expect(screen.queryByTestId('demo-toasts-item-1')).not.toBeInTheDocument()
})

test('stacks toasts with distinct ids and marks errors by kind', () => {
  const { container } = setup({ kind: 'error' })
  fireEvent.click(screen.getByTestId('harness-push'))
  fireEvent.click(screen.getByTestId('harness-push'))
  expect(screen.getByTestId('demo-toasts-item-1')).toHaveAttribute('data-kind', 'error')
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

// ui-components/persistent-toast-notifications: dismissing the focused toast
// moves the focus to the next toast, then back to where it was.
test('dismissing a focused toast moves the focus to the next toast, then back', () => {
  setup({ durationMs: 0 })
  const pusher = screen.getByTestId('harness-push')
  fireEvent.click(pusher)
  fireEvent.click(pusher)
  fireEvent.click(pusher)
  pusher.focus()
  // Into the toasts (Tab from the pusher): the second one's dismiss button.
  act(() => screen.getByTestId('demo-toasts-dismiss-2').focus())
  fireEvent.click(screen.getByTestId('demo-toasts-dismiss-2'))
  expect(screen.queryByTestId('demo-toasts-item-2')).not.toBeInTheDocument()
  expect(screen.getByTestId('demo-toasts-dismiss-3')).toHaveFocus()
  // The last one: the previous takes the focus.
  fireEvent.click(screen.getByTestId('demo-toasts-dismiss-3'))
  expect(screen.getByTestId('demo-toasts-dismiss-1')).toHaveFocus()
  // None left: back to where the focus was before the toasts.
  fireEvent.click(screen.getByTestId('demo-toasts-dismiss-1'))
  expect(pusher).toHaveFocus()
})

test('dismissing a toast that does not hold the focus leaves the focus alone', () => {
  setup({ durationMs: 0 })
  const pusher = screen.getByTestId('harness-push')
  fireEvent.click(pusher)
  fireEvent.click(pusher)
  pusher.focus()
  fireEvent.click(screen.getByTestId('demo-toasts-dismiss-1'))
  expect(pusher).toHaveFocus()
  expect(screen.getByTestId('demo-toasts-item-2')).toBeInTheDocument()
})

test('a focused toast pushed out by a new one hands the focus on like a dismiss', () => {
  setup({ durationMs: 0 })
  const pusher = screen.getByTestId('harness-push')
  for (let i = 0; i < MAX_TOASTS; i++) fireEvent.click(pusher)
  pusher.focus()
  act(() => screen.getByTestId('demo-toasts-dismiss-1').focus())
  fireEvent.click(pusher) // a toast pushed from elsewhere (the focus stays in toast 1)
  expect(screen.queryByTestId('demo-toasts-item-1')).not.toBeInTheDocument()
  expect(screen.getByTestId('demo-toasts-dismiss-2')).toHaveFocus()
})
