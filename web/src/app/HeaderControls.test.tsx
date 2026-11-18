import { fireEvent, screen, waitFor } from '@testing-library/react'
import { ADMIN, fakeApi } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId } from '../test/testids'
import { initials } from './initials'

test('initials: first and last word, else the address', () => {
  expect(initials({ display_name: 'Aissam Jadli', email: 'a@x.test' })).toBe('AJ')
  expect(initials({ display_name: 'Nouvelle  Prof  Test', email: 'a@x.test' })).toBe('NT')
  expect(initials({ display_name: 'admin', email: 'a@x.test' })).toBe('A')
  // The Arabic article is skipped; whole graphemes, composed.
  expect(initials({ display_name: 'عصام الجدلي', email: 'a@x.test' })).toBe('عج')
  expect(initials({ display_name: '👩🏽‍🏫 Prof', email: 'a@x.test' })).toBe('👩🏽‍🏫P')
  expect(initials({ display_name: 'e\u0301lodie Martin', email: 'a@x.test' })).toBe('ÉM')
  expect(initials({ display_name: '  ', email: 'zoe@x.test' })).toBe('Z')
})

test('the header switches language and theme and opens the account menu', async () => {
  fakeApi({ account: { ...ADMIN, display_name: 'Aissam Jadli' } })
  renderApp('/admin')
  const bar = await screen.findByTestId('admin-shell-topbar')

  // Language: one button, named in the other language.
  const lang = screen.getByTestId('admin-shell-topbar-language')
  expect(lang).toHaveTextContent('العربية')
  fireEvent.click(lang)
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  expect(screen.getByTestId('admin-shell-topbar-language')).toHaveTextContent('Français')
  fireEvent.click(screen.getByTestId('admin-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('lang', 'fr'))

  // Theme: a menu of three choices, the current one checked.
  const theme = screen.getByTestId('admin-shell-topbar-theme')
  expect(theme).toHaveAttribute('aria-expanded', 'false')
  // Opened with a pointer (detail 1), the focus stays on the button; ArrowDown enters the list (M8-T07).
  theme.focus()
  fireEvent.click(theme, { detail: 1 })
  expect(screen.getByTestId('admin-shell-topbar-theme-menu')).toBeInTheDocument()
  expect(theme).toHaveFocus()
  fireEvent.keyDown(theme, { key: 'ArrowDown' })
  expect(screen.getByTestId('admin-shell-topbar-theme-light')).toHaveFocus()
  fireEvent.keyDown(screen.getByTestId('admin-shell-topbar-theme-menu'), { key: 'Escape' })
  expect(theme).toHaveFocus()
  // From the keyboard (Enter or Space: a click without a pointer, detail 0), the first item takes the focus.
  fireEvent.click(theme)
  expect(screen.getByTestId('admin-shell-topbar-theme-system')).toHaveAttribute('aria-checked', 'true')
  expect(screen.getByTestId('admin-shell-topbar-theme-light')).toHaveFocus()
  fireEvent.keyDown(screen.getByTestId('admin-shell-topbar-theme-menu'), { key: 'ArrowDown' })
  expect(screen.getByTestId('admin-shell-topbar-theme-dark')).toHaveFocus()
  fireEvent.click(screen.getByTestId('admin-shell-topbar-theme-dark'))
  expect(screen.queryByTestId('admin-shell-topbar-theme-menu')).not.toBeInTheDocument()
  expect(document.documentElement).toHaveClass('dark')
  fireEvent.click(theme)
  expect(screen.getByTestId('admin-shell-topbar-theme-dark')).toHaveAttribute('aria-checked', 'true')
  fireEvent.click(screen.getByTestId('admin-shell-topbar-theme-system'))

  // The account: initials; the menu names the account and closes on Escape,
  // giving the focus back to the avatar.
  const user = screen.getByTestId('admin-shell-topbar-user')
  expect(screen.getByTestId('admin-shell-topbar-user-initials')).toHaveTextContent('AJ')
  fireEvent.click(user)
  expect(screen.getByTestId('admin-shell-topbar-user-name')).toHaveTextContent('Aissam Jadli')
  expect(screen.getByTestId('admin-shell-topbar-user-account')).toHaveAttribute('href', '/account')
  expectEveryElementHasTestId(bar)
  fireEvent.keyDown(screen.getByTestId('admin-shell-topbar-user-menu'), { key: 'Escape' })
  expect(screen.queryByTestId('admin-shell-topbar-user-menu')).not.toBeInTheDocument()
  expect(user).toHaveFocus()

  // A click outside closes it too.
  fireEvent.click(user)
  fireEvent.mouseDown(screen.getByTestId('admin-shell-main'))
  expect(screen.queryByTestId('admin-shell-topbar-user-menu')).not.toBeInTheDocument()
})
