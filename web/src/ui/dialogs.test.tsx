import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState } from 'react'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { Drawer } from './Drawer'
import { Modal } from './Modal'

function ModalHarness({ initial = false }: { initial?: boolean }) {
  const [open, setOpen] = useState(initial)
  return (
    <>
      <button data-testid="harness-open" onClick={() => setOpen(true)}>
        open
      </button>
      <Modal
        testId="demo-modal"
        open={open}
        onClose={() => setOpen(false)}
        title="Archive?"
        closeLabel="Close"
        footer={<span data-testid="demo-modal-footer-content">actions</span>}
      >
        <p data-testid="demo-modal-text">Are you sure?</p>
      </Modal>
    </>
  )
}

test('modal opens on the native dialog, shows its parts and closes with the button', () => {
  const { container } = render(<ModalHarness />)
  const dialog = screen.getByTestId('demo-modal') as HTMLDialogElement
  expect(dialog.tagName).toBe('DIALOG')
  expect(dialog.open).toBe(false)
  expect(screen.queryByTestId('demo-modal-title')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('harness-open'))
  expect(dialog.open).toBe(true)
  expect(screen.getByTestId('demo-modal-title')).toHaveTextContent('Archive?')
  expect(dialog).toHaveAccessibleName('Archive?')
  expect(screen.getByTestId('demo-modal-body')).toHaveTextContent('Are you sure?')
  expect(screen.getByTestId('demo-modal-footer')).toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.click(screen.getByTestId('demo-modal-close'))
  expect(dialog.open).toBe(false)
  expect(screen.queryByTestId('demo-modal-body')).not.toBeInTheDocument()
})

test('modal closes on a backdrop click that also started on the backdrop, not on a panel click', async () => {
  render(<ModalHarness initial />)
  const dialog = screen.getByTestId('demo-modal') as HTMLDialogElement
  expect(dialog.open).toBe(true)

  fireEvent.mouseDown(screen.getByTestId('demo-modal-body'))
  fireEvent.click(screen.getByTestId('demo-modal-body'))
  expect(dialog.open).toBe(true)

  // Pressed inside the panel (a text selection), released on the backdrop: stays open.
  fireEvent.mouseDown(screen.getByTestId('demo-modal-body'))
  fireEvent.click(dialog)
  expect(dialog.open).toBe(true)

  // A click with no mousedown on the backdrop (e.g. synthetic) does not close either.
  fireEvent.click(dialog)
  expect(dialog.open).toBe(true)

  fireEvent.mouseDown(dialog) // the backdrop is the <dialog> itself
  fireEvent.click(dialog)
  expect(dialog.open).toBe(false)
  await waitFor(() => expect(screen.queryByTestId('demo-modal-body')).not.toBeInTheDocument())
})

test('modal closes when the browser closes it (Escape fires the native close event)', async () => {
  render(<ModalHarness initial />)
  const dialog = screen.getByTestId('demo-modal') as HTMLDialogElement
  act(() => {
    dialog.close() // what Escape does; the close event follows in a later task
  })
  await waitFor(() => expect(screen.queryByTestId('demo-modal-body')).not.toBeInTheDocument())
})

// onClose runs once per user close; a parent-driven close must not call it again
// when the (asynchronous) native close event arrives.
test('onClose is not called again after the parent closes the modal', async () => {
  const onClose = vi.fn()
  function Harness() {
    const [open, setOpen] = useState(true)
    return (
      <Modal
        testId="demo-modal"
        open={open}
        onClose={() => {
          onClose() // non-idempotent: counts its calls
          setOpen(false)
        }}
        title="Archive?"
        closeLabel="Close"
      >
        <p data-testid="demo-modal-text-b">Are you sure?</p>
      </Modal>
    )
  }
  render(<Harness />)
  fireEvent.click(screen.getByTestId('demo-modal-close'))
  await new Promise((r) => setTimeout(r, 20)) // let the close event fire
  expect(onClose).toHaveBeenCalledOnce()
})

test('onClose is not called when the parent closes it without a user action', async () => {
  const onClose = vi.fn()
  const modal = (open: boolean) => (
    <Modal testId="demo-modal" open={open} onClose={onClose} title="Archive?" closeLabel="Close">
      <p data-testid="demo-modal-text-c">Are you sure?</p>
    </Modal>
  )
  const { rerender } = render(modal(true))
  rerender(modal(false))
  await new Promise((r) => setTimeout(r, 20))
  expect((screen.getByTestId('demo-modal') as HTMLDialogElement).open).toBe(false)
  expect(onClose).not.toHaveBeenCalled()
})

test('drawer sits on the requested logical edge', () => {
  const { container, rerender } = render(
    <Drawer testId="demo-drawer" open onClose={() => {}} title="Details" closeLabel="Close">
      <p data-testid="demo-drawer-text">Panel</p>
    </Drawer>,
  )
  const dialog = screen.getByTestId('demo-drawer') as HTMLDialogElement
  expect(dialog.open).toBe(true)
  expect(dialog).toHaveClass('ms-auto')
  expect(screen.getByTestId('demo-drawer-title')).toHaveTextContent('Details')
  expect(screen.getByTestId('demo-drawer-body')).toHaveTextContent('Panel')
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  rerender(
    <Drawer testId="demo-drawer" open onClose={() => {}} title="Details" closeLabel="Close" side="start">
      <p data-testid="demo-drawer-text-2">Panel</p>
    </Drawer>,
  )
  expect(screen.getByTestId('demo-drawer')).toHaveClass('me-auto')
})

test('drawer reports close through the close button', () => {
  const onClose = vi.fn()
  render(
    <Drawer testId="demo-drawer" open onClose={onClose} title="Details" closeLabel="Close">
      <p data-testid="demo-drawer-text-3">Panel</p>
    </Drawer>,
  )
  fireEvent.click(screen.getByTestId('demo-drawer-close'))
  expect(onClose).toHaveBeenCalledOnce()
})

// ui-components/dialog: Chrome closes a modal on a second Esc without user
// activation even though `cancel` is prevented; while busy, the Modal reopens.
test('a busy modal closed by the browser (a second Esc) reopens; once idle, the close is reported', async () => {
  const onClose = vi.fn()
  const modal = (busy: boolean) => (
    <Modal testId="demo-modal" open onClose={onClose} busy={busy} title="Archive?" closeLabel="Close">
      <p data-testid="demo-modal-text-d">Saving…</p>
    </Modal>
  )
  const { rerender } = render(modal(true))
  const dialog = screen.getByTestId('demo-modal') as HTMLDialogElement
  expect(dialog.open).toBe(true)

  // The first Esc: the cancel event is prevented while busy.
  const cancel = new Event('cancel', { cancelable: true })
  dialog.dispatchEvent(cancel)
  expect(cancel.defaultPrevented).toBe(true)

  // The second Esc closes it anyway: it comes back, the parent is not told.
  act(() => dialog.close())
  await waitFor(() => expect(dialog.open).toBe(true))
  await new Promise((r) => setTimeout(r, 20))
  expect(dialog.open).toBe(true)
  expect(screen.getByTestId('demo-modal-body')).toBeInTheDocument()
  expect(onClose).not.toHaveBeenCalled()

  // A backdrop click while busy does not close it either.
  fireEvent.mouseDown(dialog)
  fireEvent.click(dialog)
  expect(onClose).not.toHaveBeenCalled()

  // Idle again: Esc closes and the parent hears it.
  rerender(modal(false))
  act(() => dialog.close())
  await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
})

test('a busy modal the parent closes is not reopened by a close the browser had queued', async () => {
  const onClose = vi.fn()
  const modal = (open: boolean) => (
    <Modal testId="demo-modal" open={open} onClose={onClose} busy title="Archive?" closeLabel="Close">
      <p data-testid="demo-modal-text-e">Saving…</p>
    </Modal>
  )
  const { rerender } = render(modal(true))
  const dialog = screen.getByTestId('demo-modal') as HTMLDialogElement
  // The browser closes it (its close event is queued), then the parent closes it while still busy.
  act(() => dialog.close())
  rerender(modal(false))
  await new Promise((r) => setTimeout(r, 20))
  expect(dialog.open).toBe(false)
  expect(onClose).not.toHaveBeenCalled()
})
