import { act, fireEvent, render, screen } from '@testing-library/react'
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

test('modal closes on Escape (native close event) and on a backdrop click, not on a panel click', () => {
  render(<ModalHarness initial />)
  const dialog = screen.getByTestId('demo-modal') as HTMLDialogElement
  expect(dialog.open).toBe(true)

  fireEvent.click(screen.getByTestId('demo-modal-body'))
  expect(dialog.open).toBe(true)

  fireEvent.click(dialog) // the backdrop is the <dialog> itself
  expect(dialog.open).toBe(false)

  fireEvent.click(screen.getByTestId('harness-open'))
  expect(dialog.open).toBe(true)
  act(() => {
    dialog.dispatchEvent(new Event('close')) // what the browser fires on Escape
  })
  expect(screen.queryByTestId('demo-modal-body')).not.toBeInTheDocument()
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
