import { fireEvent, screen } from '@testing-library/react'
import { PROFESSOR, fakeApi } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// MAccount (UX12-T08): below 768px (jsdom reads as a phone) the page is a list of rows; a row opens its section under a back header.

test('the phone lists the sections; a row opens one, the back button returns', async () => {
  fakeApi({ account: { ...PROFESSOR, active_org_id: 'org-a', display_name: 'H. Alaoui' } })
  const { container } = renderApp('/account')
  expect(await screen.findByTestId('account-phone-list')).toBeInTheDocument()
  expect(screen.getByTestId('account-phone-row-profil-summary')).toHaveTextContent('H. Alaoui · Français')
  expect(screen.queryByTestId('account-profile')).toBeNull()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('account-phone-row-profil'))
  expect(await screen.findByTestId('account-profile-name-first')).toBeInTheDocument()
  expect(screen.getByTestId('account-phone-header-title')).toHaveTextContent('Profil')
  fireEvent.click(screen.getByTestId('account-phone-header-back'))
  expect(await screen.findByTestId('account-phone-list')).toBeInTheDocument()
})
