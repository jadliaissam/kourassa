import { expect, request, test } from '@playwright/test'
import { ensureOrg, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The iCal feed (M7-T05b): a professor creates the subscription link on the
// account page, a calendar app (no cookie) reads it, regenerating stops the
// old link at once. What the feed holds is covered by the backend tests
// (docs/specs/calendar.md, T05b).

test('subscribe, read the feed without a cookie, regenerate: the old link stops', async ({ page, browser, baseURL }) => {
  test.setTimeout(90_000)
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-calendar-feed', 'E2E Calendrier')
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `feed-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name').fill('E2E Feed Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-confirm').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  await prof.goto('/account')
  await expect(prof.getByTestId('account-calendar-feed-state')).toHaveText('Désactivé')
  await prof.getByTestId('account-calendar-feed-create').click()
  const first = await prof.getByTestId('account-calendar-feed-url').inputValue()
  expect(first).toMatch(/\/cal\/[A-Za-z0-9_-]{43}\.ics$/)

  // A calendar app: no cookie.
  const app = await request.newContext({ baseURL })
  const feedPath = (url: string) => new URL(url).pathname
  const res = await app.get(feedPath(first))
  expect(res.status()).toBe(200)
  expect(res.headers()['content-type']).toBe('text/calendar; charset=utf-8')
  expect(await res.text()).toContain('BEGIN:VCALENDAR\r\nVERSION:2.0\r\n')

  // Reloaded: the link is not shown again.
  await prof.reload()
  await expect(prof.getByTestId('account-calendar-feed-hidden')).toBeVisible()
  await expect(prof.getByTestId('account-calendar-feed-url')).toHaveCount(0)

  await prof.getByTestId('account-calendar-feed-regenerate').click()
  await prof.getByTestId('account-calendar-feed-confirm-submit').click()
  const second = await prof.getByTestId('account-calendar-feed-url').inputValue()
  expect(second).not.toBe(first)
  expect((await app.get(feedPath(first))).status()).toBe(404)
  expect((await app.get(feedPath(second))).status()).toBe(200)

  await prof.getByTestId('account-calendar-feed-turn-off').click()
  await prof.getByTestId('account-calendar-feed-confirm-submit').click()
  await expect(prof.getByTestId('account-calendar-feed-create')).toBeVisible()
  expect((await app.get(feedPath(second))).status()).toBe(404)
  await app.dispose()
})
