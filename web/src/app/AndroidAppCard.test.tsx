import { fireEvent, screen, waitFor } from '@testing-library/react'
import { expect, test } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { ANDROID_DOWNLOAD_URL } from './android-app'

// The Android app's download (docs/specs/mobile.md "Install prompt"): a card
// on the landing page, a footer under signed-in pages until the account says
// it has the app.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amal@etu.ma', display_name: 'Amal Alami' }
const student = (routes = {}) =>
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [] }),
      'GET /app/me/projects': () => json(200, { projects: [], next: '' }),
      'GET /app/me/phd': () => json(200, { phds: [], next: '' }),
      ...routes,
    },
  })

test('the landing page links to the latest release APK', async () => {
  fakeApi({ routes: { 'GET /public/app/android': () => json(200, { min_version: '0.0.0', download_url: ANDROID_DOWNLOAD_URL }) } })
  renderApp('/')
  const link = await screen.findByTestId('landing-android-download')
  expect(link).toHaveAttribute('href', ANDROID_DOWNLOAD_URL)
  expect(screen.getByTestId('landing-android-title')).toHaveTextContent('Kourassa sur Android')
})

test('the server address is used only when it is https', async () => {
  fakeApi({ routes: { 'GET /public/app/android': () => json(200, { min_version: '0.0.0', download_url: 'javascript:alert(1)' }) } })
  renderApp('/')
  await waitFor(() => expect(screen.getByTestId('landing-android-download')).toHaveAttribute('href', ANDROID_DOWNLOAD_URL))
})

test('"I already have it" is saved on the account and hides the footer', async () => {
  const { state, calls } = student({
    'PUT /app/me/app-installed': (init: RequestInit | undefined) => {
      expect(JSON.parse(String(init?.body))).toEqual({ installed: true })
      state.account = { ...state.account!, app_installed: true }
      return json(200, { account: state.account })
    },
  })
  renderApp('/home')
  fireEvent.click(await screen.findByTestId('home-shell-android-installed'))
  await waitFor(() => expect(screen.queryByTestId('home-shell-android')).not.toBeInTheDocument())
  expect(calls('PUT /app/me/app-installed')).toHaveLength(1)
})

test('no footer for an account that has the app, nor during an impersonation', async () => {
  student()
  const { app } = renderApp('/home')
  await screen.findByTestId('home-shell-android')
  app.queryClient.setQueryData(['me'], { ...STUDENT, app_installed: true })
  await waitFor(() => expect(screen.queryByTestId('home-shell-android')).not.toBeInTheDocument())
  app.queryClient.setQueryData(['me'], { ...STUDENT, impersonator_id: 'admin' })
  await waitFor(() => expect(screen.queryByTestId('home-shell-android')).not.toBeInTheDocument())
})
