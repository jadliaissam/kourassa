import { expect, test } from '@playwright/test'
import { requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The app header and the icon rail (UX1-T01): the rail shows from 768 px, the
// bottom nav below it.
test.describe('laptop', () => {
  test.use({ viewport: { width: 1280, height: 800 } })

  test('the rail navigates and names its entries; the header switches theme and language', async ({ page }) => {
    await signIn(page, '/admin')
    await expect(page.getByTestId('admin-home-header')).toBeVisible()
    // The language is saved on the account (M1-T07b): start from French.
    if ((await page.locator('html').getAttribute('dir')) === 'rtl') await page.getByTestId('admin-shell-topbar-language').click()
    await expect(page.locator('html')).toHaveAttribute('dir', 'ltr')

    // The page fills the width beside the 64 px rail; there is no sidebar, toggle or bottom nav.
    const rail = page.getByTestId('admin-shell-rail')
    await expect.poll(async () => (await rail.boundingBox())?.width).toBe(64)
    const fill = async () => {
      const r = (await rail.boundingBox())!
      const m = (await page.getByTestId('admin-shell-main').boundingBox())!
      return m.width / (1280 - r.width)
    }
    await expect.poll(fill).toBeGreaterThan(0.98)
    await expect(page.getByTestId('admin-shell-sidebar')).toHaveCount(0)
    await expect(page.getByTestId('admin-shell-sidebar-toggle')).toHaveCount(0)
    await expect(page.getByTestId('admin-shell-tabbar')).toHaveCount(0)

    // The label shows as a tooltip on hover and on keyboard focus, and the link works.
    const orgs = page.getByTestId('admin-shell-rail-item-orgs')
    const label = page.getByTestId('admin-shell-rail-item-orgs-label')
    await expect(label).toHaveCSS('opacity', '0')
    await orgs.hover()
    await expect(label).toHaveCSS('opacity', '1')
    await page.mouse.move(700, 400)
    await orgs.focus()
    await page.keyboard.press('Shift+Tab')
    await page.keyboard.press('Tab')
    await expect(label).toHaveCSS('opacity', '1')
    await orgs.click()
    await expect(page.getByTestId('orgs-header')).toBeVisible()
    await expect(page.getByTestId('admin-shell-rail-item-orgs')).toHaveAttribute('aria-current', 'page')

    // The logo leads home.
    await page.getByTestId('admin-shell-topbar-brand').click()
    await expect(page.getByTestId('admin-home-header')).toBeVisible()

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
})

test.describe('phone', () => {
  test.use({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true })

  // The account page: the admin's home has a wide card on phones (a screen task of its own).
  test('the bottom nav replaces the rail; the header fits without scrolling sideways', async ({ page }) => {
    await signIn(page, '/account')
    await expect(page.getByTestId('account-header')).toBeVisible()
    if ((await page.locator('html').getAttribute('dir')) === 'rtl') await page.getByTestId('account-shell-topbar-language').tap()

    await expect(page.getByTestId('account-shell-rail')).toBeHidden()
    const bar = page.getByTestId('account-shell-tabbar')
    await expect(bar).toBeVisible()
    await expect(page.getByTestId('account-shell-tabbar-item-account')).toHaveAttribute('aria-current', 'page')
    // The bar sits at the bottom edge of the screen, whatever the page's length.
    await expect.poll(async () => Math.round((await bar.boundingBox())!.y + (await bar.boundingBox())!.height)).toBe(740)
    // Header: logo, language, theme, account; nothing scrolls sideways.
    for (const id of ['brand', 'language', 'theme', 'user']) await expect(page.getByTestId(`account-shell-topbar-${id}`)).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)

    await page.getByTestId('account-shell-topbar-user').tap()
    await expect(page.getByTestId('account-shell-topbar-user-menu')).toBeVisible()
    await page.keyboard.press('Escape')
    await page.getByTestId('account-shell-tabbar-item-home').tap()
    await expect(page.getByTestId('admin-home-header')).toBeVisible()
  })
})
