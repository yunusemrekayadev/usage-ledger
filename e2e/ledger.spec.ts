import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'

async function previewTotal(page: Page) {
  const value = await page.locator('[data-total]').getAttribute('data-total')
  return Number(value)
}

test('backfills a historical hour, ignores a duplicate and replays without increasing the total', async ({ page }) => {
  await page.goto('/')
  const before = await previewTotal(page)
  const activity = page.locator('.activity')
  await page.getByRole('button', { name: 'Send late event' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Event accepted' })).toBeVisible()
  await expect.poll(() => previewTotal(page)).toBe(before + 500)
  await expect(activity.locator('tbody tr').first()).toContainText('Late')
  await expect(activity.locator('tbody tr').first()).toContainText('2026-12-03 08:25')

  const duplicate = page.getByRole('button', { name: 'Send same event again' })
  await duplicate.click()
  await expect(page.getByRole('status').filter({ hasText: 'Duplicate recognized' })).toBeVisible()
  await expect(duplicate).toBeEnabled()
  expect(await previewTotal(page)).toBe(before + 500)

  const rebuild = page.getByRole('button', { name: 'Rebuild this month' })
  await rebuild.click()
  await expect(page.getByRole('status').filter({ hasText: 'Hours queued for rebuild' })).toBeVisible()
  await expect(rebuild).toBeEnabled()
  await expect(page.locator('[data-pending]')).toHaveAttribute('data-pending', '0')
  expect(await previewTotal(page)).toBe(before + 500)
})

test('preserves the same event across an interrupted request and reload', async ({ page }) => {
  await page.goto('/?account=harbor')
  const before = await previewTotal(page)
  let id: string | undefined
  await page.route('**/api/events', async (route) => {
    const payload = route.request().postDataJSON() as { event_id: string }
    if (!id) {
      id = payload.event_id
      const upstream = await route.fetch()
      expect(upstream.status()).toBe(202)
      await route.abort()
      return
    }
    expect(payload.event_id).toBe(id)
    const upstream = await route.fetch()
    expect(upstream.status()).toBe(200)
    await route.fulfill({ response: upstream })
  })
  await page.getByRole('button', { name: 'Send late event' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'could not be completed' })).toBeVisible()
  await page.reload()
  await page.getByRole('button', { name: 'Send late event' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Duplicate recognized' })).toBeVisible()
  await expect.poll(() => previewTotal(page)).toBe(before + 500)
})

test('renders a Turkish mobile invoice and isolates accounts and billing months', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/')
  const northstar = await previewTotal(page)
  await page.getByRole('link', { name: 'Türkçe' }).click()
  await expect(page.locator('html')).toHaveAttribute('lang', 'tr')
  await expect(page.getByRole('heading', { name: 'Kullanım ve faturalama' })).toBeVisible()
  await page.getByRole('combobox', { name: 'Çalışma alanı' }).selectOption('harbor')
  await page.getByRole('button', { name: 'Uygula' }).click()
  await expect(page).toHaveURL(/account=harbor/)
  expect(await previewTotal(page)).toBeLessThan(northstar)
  await expect(page.getByRole('heading', { name: 'Fatura önizlemesi' })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
  const scan = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()
  expect(scan.violations).toEqual([])
  await page.getByRole('combobox', { name: 'Fatura ayı' }).selectOption('01')
  await page.getByRole('spinbutton', { name: 'Yıl' }).fill('2020')
  await page.getByRole('button', { name: 'Uygula' }).click()
  await expect(page).toHaveURL(/period=2020-01/)
  await expect(page.getByText('Bu dönemde kullanım olayı yok.')).toBeVisible()
  expect(await previewTotal(page)).toBe(0)
})
