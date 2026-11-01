import { expect, test } from '@playwright/test'
import { requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The app header and the collapsible sidebar (M1-T01a), on a laptop-sized
// window: the sidebar shows from 1024 px.
test.use({ viewport: { width: 1280, height: 800 } })

test('the sidebar collapses to icons and stays so; the header switches theme and language', async ({ page }) => {
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  // The language is saved on the account (M1-T07b): start from French.
  if ((await page.locator('html').getAttribute('dir')) === 'rtl') await page.getByTestId('admin-shell-topbar-language').click()
  await expect(page.locator('html')).toHaveAttribute('dir', 'ltr')
  const sidebar = page.getByTestId('admin-shell-sidebar')

  // Owner rule (Round 81): the page fills the width beside the sidebar.
  const fill = async () => {
    const s = (await sidebar.boundingBox())!
    const m = (await page.getByTestId('admin-shell-main').boundingBox())!
    return m.width / (1280 - s.width)
  }
  await expect.poll(fill).toBeGreaterThan(0.98)
  const toggle = page.getByTestId('admin-shell-sidebar-toggle')

  // Collapse: icons only, the label shows as a tooltip on hover.
  await toggle.click()
  await expect(page.getByTestId('admin-shell')).toHaveAttribute('data-sidebar', 'collapsed')
  await expect.poll(async () => (await sidebar.boundingBox())?.width).toBeLessThan(80)
  await expect.poll(fill).toBeGreaterThan(0.98)
  const orgs = page.getByTestId('admin-shell-sidebar-nav-item-orgs')
  await orgs.hover()
  await expect(page.getByTestId('admin-shell-sidebar-nav-item-orgs-label')).toHaveCSS('opacity', '1')

  // Kept across a reload, and the links still work.
  await page.reload()
  await expect(page.getByTestId('admin-shell')).toHaveAttribute('data-sidebar', 'collapsed')
  await orgs.click()
  await expect(page.getByTestId('orgs-header')).toBeVisible()
  await page.getByTestId('admin-shell-sidebar-toggle').click()
  await expect(page.getByTestId('admin-shell')).toHaveAttribute('data-sidebar', 'expanded')
  await expect(page.getByTestId('admin-shell-sidebar-brand')).toBeVisible()

  // Theme and language from the header.
  await page.getByTestId('admin-shell-topbar-theme').click()
  await page.getByTestId('admin-shell-topbar-theme-dark').click()
  await expect(page.locator('html')).toHaveClass(/\bdark\b/)
  await page.getByTestId('admin-shell-topbar-theme').click()
  await page.getByTestId('admin-shell-topbar-theme-system').click()
  await page.getByTestId('admin-shell-topbar-language').click()
  await expect(page.locator('html')).toHaveAttribute('dir', 'rtl')
  await page.getByTestId('admin-shell-topbar-language').click()
  await expect(page.locator('html')).toHaveAttribute('dir', 'ltr')

  // The account menu.
  await page.getByTestId('admin-shell-topbar-user').click()
  await expect(page.getByTestId('admin-shell-topbar-user-menu')).toBeVisible()
  await page.getByTestId('admin-shell-topbar-user-account').click()
  await expect(page.getByTestId('account-header')).toBeVisible()
})
