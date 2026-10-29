import { fireEvent, screen } from '@testing-library/react'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

test('the kit gallery renders every component with unique test ids (dev only route)', async () => {
  const { container } = renderApp('/dev/kit')
  expect(await screen.findByTestId('kit-gallery')).toBeInTheDocument()
  for (const id of ['buttons', 'fields', 'badges', 'overlays', 'tabs', 'table', 'states']) {
    expect(screen.getByTestId(`kit-section-${id}`)).toBeInTheDocument()
  }
  expect(screen.getByTestId('kit-table-row-b2')).toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)

  fireEvent.click(screen.getByTestId('kit-toast-info'))
  expect(screen.getByTestId('kit-toasts-item-1')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('kit-open-modal'))
  expect((screen.getByTestId('kit-modal') as HTMLDialogElement).open).toBe(true)
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('the layout demos render', async () => {
  const { container, unmount } = renderApp('/dev/shell')
  expect(await screen.findByTestId('demo-shell-sidebar-nav')).toBeInTheDocument()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
  unmount()

  const student = renderApp('/dev/student-shell')
  expect(await screen.findByTestId('demo-student-tabbar')).toBeInTheDocument()
  expectNoDuplicateTestIds(student.container)
  student.unmount()

  const auth = renderApp('/dev/auth')
  expect(await screen.findByTestId('demo-auth-card')).toBeInTheDocument()
  expectNoDuplicateTestIds(auth.container)
  expectEveryElementHasTestId(auth.container)
})
