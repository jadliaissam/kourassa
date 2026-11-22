import { fireEvent, screen, waitFor } from '@testing-library/react'
import { ADMIN, PROFESSOR, fakeApi, json } from '../test/fakeApi'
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

// The owner's Arabic brand (2026-11-22): the wordmark and the logo letter follow the language.
test('the brand is Kourassa / K in French and كراسة / ك in Arabic, switching without a reload', async () => {
  fakeApi({ account: { ...ADMIN, display_name: 'Aissam Jadli' } })
  renderApp('/admin')
  await screen.findByTestId('admin-shell-topbar')
  expect(screen.getByTestId('admin-shell-topbar-brand-logo')).toHaveTextContent('K')
  expect(screen.getByTestId('admin-shell-topbar-brand-name')).toHaveTextContent('Kourassa')
  fireEvent.click(screen.getByTestId('admin-shell-topbar-language'))
  await waitFor(() => expect(screen.getByTestId('admin-shell-topbar-brand-name')).toHaveTextContent('كراسة'))
  expect(screen.getByTestId('admin-shell-topbar-brand-logo')).toHaveTextContent('ك')
  expect(screen.getByTestId('admin-shell-topbar-brand-name').className).toContain('rtl:tracking-normal')
  fireEvent.click(screen.getByTestId('admin-shell-topbar-language'))
  await waitFor(() => expect(screen.getByTestId('admin-shell-topbar-brand-name')).toHaveTextContent('Kourassa'))
  expect(screen.getByTestId('admin-shell-topbar-brand-logo')).toHaveTextContent('K')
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

// Main's header (UX1-T01): the logo and wordmark, the org button, then language as text,
// theme, the bell (a dot, its count in the name) and the accent avatar.
test('the professor header: logo, org button, language text, theme, bell, accent avatar', async () => {
  fakeApi({
    account: { ...PROFESSOR, display_name: 'Nadia Benali', active_org_id: 'org-a' },
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'Université Hassan II — FS', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/notifications/unread-count': () => json(200, { unread: 3 }),
    },
  })
  renderApp('/workspace/org-a')
  const bar = await screen.findByTestId('prof-shell-topbar')
  expect(screen.getByTestId('prof-shell-topbar-brand-logo')).toHaveTextContent('K')
  expect(screen.getByTestId('prof-shell-topbar-brand-name')).toHaveTextContent('Kourassa')
  expect(await screen.findByTestId('prof-shell-topbar-org-label')).toHaveTextContent('Université Hassan II — FS')
  const actions = screen.getByTestId('prof-shell-topbar-actions')
  expect(
    [...actions.querySelectorAll<HTMLElement>('[data-testid]')]
      .map((e) => e.dataset.testid)
      .filter((id) => /^prof-shell-topbar-(language|theme|bell|user)$/.test(id!)),
  ).toEqual(['prof-shell-topbar-language', 'prof-shell-topbar-theme', 'prof-shell-topbar-bell', 'prof-shell-topbar-user'])
  expect(screen.getByTestId('prof-shell-topbar-language')).toHaveTextContent('العربية')
  expect(screen.getByTestId('prof-shell-topbar-theme')).toHaveAccessibleName('Thème')
  expect(await screen.findByTestId('prof-shell-topbar-bell-badge')).toBeInTheDocument()
  expect(screen.getByTestId('prof-shell-topbar-bell')).toHaveAccessibleName('Notifications, 3 non lues')
  // The avatar: 34px, the accent (self) tone, the initials.
  const avatar = screen.getByTestId('prof-shell-topbar-user-initials')
  expect(avatar).toHaveTextContent('NB')
  expect(avatar).toHaveClass('size-8.5', 'bg-brand', 'rounded-full')
  expect(screen.getByTestId('prof-shell-topbar-user')).toHaveAccessibleName('Compte de Nadia Benali')
  expectEveryElementHasTestId(bar)
})
