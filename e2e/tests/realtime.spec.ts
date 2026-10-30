import { expect, test, type WebSocketRoute } from '@playwright/test'
import { requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The socket goes through Playwright's WebSocket routing, connected to the
// real server, so the test can cut it and keep the retries out.
test('a dropped socket shows the offline banner until the reconnect resumes', async ({ page }) => {
  let refuse = false
  const live: WebSocketRoute[] = []
  await page.routeWebSocket(/\/app\/ws\?v=1$/, (ws) => {
    if (refuse) {
      void ws.close({ code: 1011, reason: 'test: server away' })
      return
    }
    ws.connectToServer()
    live.push(ws)
  })

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-shell')).toBeVisible()
  await expect.poll(() => live.length).toBe(1)
  await expect(page.getByTestId('offline-banner')).toBeHidden()

  refuse = true
  await live[0]!.close({ code: 1001, reason: 'test: cut' })
  await expect(page.getByTestId('offline-banner')).toBeVisible()
  await expect(page.getByTestId('offline-banner-text')).toHaveText(/Hors ligne|غير متصل/)

  refuse = false
  await expect.poll(() => live.length, { timeout: 15_000 }).toBe(2)
  await expect(page.getByTestId('offline-banner')).toBeHidden()
})
