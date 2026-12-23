import { expect, test } from '@playwright/test'
import { choose, expectAccessible, expectFits, PASSWORD, signIn, THEMES } from './kit'

test('UI-005: a stranger lands on the sign-in page, and the right password leads in', async ({ page }) => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/login$/)
  const password = page.getByLabel('Break-glass password')
  const enter = page.getByRole('button', { name: 'Sign in', exact: true })
  await password.fill('wrong')
  await enter.click()
  await expect(page.getByRole('alert')).toHaveText('That password is not right.')
  await password.fill(PASSWORD)
  await enter.click()
  await expect(page.getByRole('heading', { name: 'Products', level: 1 })).toBeVisible()
})

test('UI-005, UI-018: a page opens from its address, and again after a reload', async ({ page }) => {
  await signIn(page)
  await page.goto('/audit')
  await expect(page.getByRole('heading', { name: 'Audit', level: 1 })).toBeVisible()
  await expect(page.getByText('Break-glass session')).toBeVisible()
  await expect(page.getByText('Connected')).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Audit', level: 1 })).toBeVisible()
})

test('UI-023: a lost event stream says so, and nothing is left of it once the stream is back', async ({ page }) => {
  await signIn(page)
  await page.route('**/api/v1/events*', (route) => route.abort())
  await page.goto('/')
  await expect(page.getByText(/Live updates paused/)).toBeVisible({ timeout: 15_000 })
  await page.unroute('**/api/v1/events*')
  await expect(page.getByText(/Live updates paused/)).toBeHidden({ timeout: 15_000 })
  await expect(page.getByText('Connected')).toBeVisible()
})

for (const theme of THEMES) {
  test(`UI-033: the sign-in page and the first page are accessible in the ${theme} theme`, async ({ page }) => {
    await choose(page, theme)
    await page.goto('/login')
    await expect(page.getByLabel('Break-glass password')).toBeVisible()
    await expect(page.getByRole('link', { name: /^Sign in with/ })).toHaveCount(0)
    await expectAccessible(page)
    await signIn(page)
    await page.goto('/')
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
    await expect(page.getByRole('heading', { name: 'Products', level: 1 })).toBeVisible()
    await expectAccessible(page)
  })

  test(`UI-034: without a choice the page follows a ${theme} system, and a choice is remembered`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: theme })
    await page.goto('/login')
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
    const other = theme === 'light' ? 'Dark' : 'Light'
    await page.getByRole('button', { name: 'Choose theme' }).click()
    await page.getByRole('menuitemradio', { name: other }).or(page.getByRole('menuitem', { name: other })).click()
    await page.reload()
    await expect(page.locator('html')).toHaveAttribute('data-theme', other.toLowerCase())
  })
}

test('on a phone the menu slides in and closes on the way', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 700 })
  await signIn(page)
  await page.goto('/')
  await page.getByRole('button', { name: 'Open menu' }).click()
  const menu = page.getByRole('dialog', { name: 'Menu' })
  await expectAccessible(page)
  await menu.getByRole('link', { name: 'Audit' }).click()
  await expect(menu).toBeHidden()
  await expect(page.getByRole('heading', { name: 'Audit', level: 1 })).toBeVisible()
  await expectFits(page)
})
