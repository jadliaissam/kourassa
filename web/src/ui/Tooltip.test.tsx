// The Tooltip (UX4-T08): the trigger's name, the panel's three openings
// (hover, focus, tap), its closings, and its place inside the viewport.
import { act, fireEvent, render, screen } from '@testing-library/react'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { Tooltip } from './Tooltip'

function sample() {
  return (
    <div data-testid="sample">
      <Tooltip testId="tip" label="Absences. 4 absences" content={<span data-testid="tip-text">4 absences</span>} triggerClassName="size-7">
        <span data-testid="tip-icon">i</span>
      </Tooltip>
      <button type="button" data-testid="other">
        autre
      </button>
    </div>
  )
}

test('a button named by the text; the panel is not there until opened', () => {
  const { container } = render(sample())
  const trigger = screen.getByRole('button', { name: 'Absences. 4 absences' })
  expect(trigger).toBe(screen.getByTestId('tip-trigger'))
  expect(screen.queryByRole('tooltip')).toBeNull()
  fireEvent.focus(trigger)
  expect(screen.getByRole('tooltip')).toHaveTextContent('4 absences')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('hover opens; leaving closes after a short pause, and moving onto the panel keeps it open (hoverable)', () => {
  vi.useFakeTimers()
  try {
    render(sample())
    const root = screen.getByTestId('tip')
    fireEvent.pointerEnter(root, { pointerType: 'touch' })
    expect(screen.queryByRole('tooltip')).toBeNull()
    fireEvent.pointerEnter(root, { pointerType: 'mouse' })
    expect(screen.getByRole('tooltip')).toBeInTheDocument()
    // Out and straight back (onto the panel): still open after the pause.
    fireEvent.pointerLeave(root, { pointerType: 'mouse' })
    act(() => void vi.advanceTimersByTime(60))
    fireEvent.pointerEnter(root, { pointerType: 'mouse' })
    act(() => void vi.advanceTimersByTime(200))
    expect(screen.getByRole('tooltip')).toBeInTheDocument()
    fireEvent.pointerLeave(root, { pointerType: 'mouse' })
    act(() => void vi.advanceTimersByTime(200))
    expect(screen.queryByRole('tooltip')).toBeNull()
  } finally {
    vi.useRealTimers()
  }
})

test('Escape closes a panel opened by hover alone (focus elsewhere)', () => {
  render(sample())
  fireEvent.pointerEnter(screen.getByTestId('tip'), { pointerType: 'mouse' })
  expect(screen.getByRole('tooltip')).toBeInTheDocument()
  fireEvent.keyDown(document.body, { key: 'Escape' })
  expect(screen.queryByRole('tooltip')).toBeNull()
})

test('a mouse click focuses the button but does not keep the panel once the pointer leaves', () => {
  vi.useFakeTimers()
  try {
    render(sample())
    const root = screen.getByTestId('tip')
    const trigger = screen.getByTestId('tip-trigger')
    fireEvent.pointerEnter(root, { pointerType: 'mouse' })
    fireEvent.pointerDown(trigger, { pointerType: 'mouse' })
    trigger.focus()
    fireEvent.click(trigger)
    fireEvent.pointerLeave(root, { pointerType: 'mouse' })
    act(() => void vi.advanceTimersByTime(200))
    expect(screen.queryByRole('tooltip')).toBeNull()
  } finally {
    vi.useRealTimers()
  }
})

test('keyboard: focus opens, Escape and blur close, Enter toggles', () => {
  render(sample())
  const trigger = screen.getByTestId('tip-trigger')
  fireEvent.focus(trigger)
  expect(screen.getByRole('tooltip')).toBeInTheDocument()
  fireEvent.keyDown(trigger, { key: 'Escape' })
  expect(screen.queryByRole('tooltip')).toBeNull()
  fireEvent.focus(trigger)
  fireEvent.blur(trigger, { relatedTarget: screen.getByTestId('other') })
  expect(screen.queryByRole('tooltip')).toBeNull()
  fireEvent.click(trigger)
  expect(screen.getByRole('tooltip')).toBeInTheDocument()
  fireEvent.click(trigger)
  expect(screen.queryByRole('tooltip')).toBeNull()
})

test('only one tooltip is open at a time', () => {
  render(
    <div data-testid="two">
      <Tooltip testId="a" label="A" content={<span data-testid="a-text">A</span>}>
        <span data-testid="a-icon">a</span>
      </Tooltip>
      <Tooltip testId="b" label="B" content={<span data-testid="b-text">B</span>}>
        <span data-testid="b-icon">b</span>
      </Tooltip>
    </div>,
  )
  fireEvent.focus(screen.getByTestId('a-trigger'))
  expect(screen.getByTestId('a-panel')).toBeInTheDocument()
  fireEvent.focus(screen.getByTestId('b-trigger'))
  expect(screen.queryByTestId('a-panel')).toBeNull()
  expect(screen.getByTestId('b-panel')).toBeInTheDocument()
})

test('tap: the press focuses and the click keeps it open; a second tap or a tap outside closes; a cancelled press is forgotten', () => {
  render(sample())
  const trigger = screen.getByTestId('tip-trigger')
  fireEvent.pointerDown(trigger, { pointerType: 'touch' })
  fireEvent.focus(trigger)
  fireEvent.click(trigger)
  expect(screen.getByRole('tooltip')).toBeInTheDocument()
  fireEvent.pointerDown(trigger, { pointerType: 'touch' })
  fireEvent.click(trigger)
  expect(screen.queryByRole('tooltip')).toBeNull()
  fireEvent.pointerDown(trigger, { pointerType: 'touch' })
  fireEvent.focus(trigger)
  fireEvent.click(trigger)
  expect(screen.getByRole('tooltip')).toBeInTheDocument()
  fireEvent.pointerDown(screen.getByTestId('other'))
  expect(screen.queryByRole('tooltip')).toBeNull()
  // A press that was cancelled (a scroll) does not decide the next keyboard click.
  fireEvent.pointerDown(trigger, { pointerType: 'touch' })
  fireEvent.pointerCancel(trigger)
  fireEvent.click(trigger)
  expect(screen.getByRole('tooltip')).toBeInTheDocument()
})

describe('position', () => {
  const rect = (r: Partial<DOMRect>) => ({ top: 0, left: 0, right: 0, bottom: 0, width: 0, height: 0, x: 0, y: 0, toJSON: () => ({}), ...r }) as DOMRect

  function open(dir: 'ltr' | 'rtl', triggerRect: DOMRect) {
    document.documentElement.dir = dir
    Object.defineProperty(document.documentElement, 'clientWidth', { value: 400, configurable: true })
    vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(800)
    vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(200)
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(100)
    render(sample())
    const trigger = screen.getByTestId('tip-trigger')
    vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(triggerRect)
    trigger.style.direction = dir
    fireEvent.focus(trigger)
    return screen.getByTestId('tip-panel')
  }

  afterEach(() => {
    vi.restoreAllMocks()
    document.documentElement.dir = ''
  })

  test('centred under the trigger, below it', () => {
    const panel = open('ltr', rect({ left: 150, right: 178, top: 100, bottom: 128, width: 28, height: 28 }))
    expect(panel.style.insetInlineStart).toBe('64px')
    expect(panel.style.top).toBe('136px')
  })

  test('kept inside the viewport at the start and end edges', () => {
    const start = open('ltr', rect({ left: 0, right: 28, top: 100, bottom: 128, width: 28, height: 28 }))
    expect(start.style.insetInlineStart).toBe('8px')
    // Never wider than the viewport minus the margins (400 - 16), nor than 22rem.
    expect(start.style.maxInlineSize).toBe('352px')
  })

  test('at the end edge: the panel ends 8px before the viewport edge', () => {
    const end = open('ltr', rect({ left: 372, right: 400, top: 100, bottom: 128, width: 28, height: 28 }))
    expect(end.style.insetInlineStart).toBe('192px')
  })

  test('above the trigger when there is no room below', () => {
    const panel = open('ltr', rect({ left: 150, right: 178, top: 740, bottom: 768, width: 28, height: 28 }))
    expect(panel.style.top).toBe('632px')
  })

  test('bounded: never taller than the viewport minus the margins, and kept inside at the bottom edge', () => {
    const panel = open('ltr', rect({ left: 150, right: 178, top: 770, bottom: 798, width: 28, height: 28 }))
    expect(panel.style.maxBlockSize).toBe('784px')
    expect(panel).toHaveClass('overflow-y-auto')
    expect(Number.parseFloat(panel.style.top)).toBeGreaterThanOrEqual(8)
    expect(Number.parseFloat(panel.style.top) + 100).toBeLessThanOrEqual(792)
  })

  test('RTL: the inline-start inset counts from the right edge', () => {
    const panel = open('rtl', rect({ left: 150, right: 178, top: 100, bottom: 128, width: 28, height: 28 }))
    // Physical left 64, width 200, viewport 400: 136px from the right edge.
    expect(panel.style.insetInlineStart).toBe('136px')
  })
})
