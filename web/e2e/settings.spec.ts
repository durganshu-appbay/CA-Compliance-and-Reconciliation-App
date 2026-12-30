import { expect, test } from '@playwright/test'
import { signIn } from './helpers'

// Compliance values (Settings). Runs after returns.spec, which prepared GSTR-1 for April 2026: a
// change to the B2CL limit from April 2026 shows what it affects before saving, then marks that
// form "prepare again" without changing it. Invented values only.
test('a CA changes a compliance value, sees what it affects, and confirms it', async ({ page }) => {
  await signIn(page)
  await page.getByRole('link', { name: 'Compliance values' }).click()
  await expect(page.getByRole('heading', { name: 'Compliance values' })).toBeVisible()

  // The filters a CA works through.
  await page.getByRole('button', { name: /^Not entered \(\d+\)$/ }).click()
  await expect(page.getByRole('region', { name: 'Due dates' })).toContainText('Not entered')
  await page.getByRole('button', { name: /^Needs CA check \(\d+\)$/ }).click()
  await expect(page.getByRole('region', { name: 'EPF and ESI' })).toContainText('₹25,000.00')

  await page.getByRole('button', { name: /^All/ }).click()
  await page.getByLabel('Search').fill('B2CL')
  const row = page.getByRole('row').filter({ hasText: 'GSTR-1 B2CL' })
  await expect(row).toContainText('₹1,00,000.00')
  await row.getByRole('button', { name: 'Open' }).click()

  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Value').fill('50,000')
  await dialog.getByLabel('In force from').fill('01-04-2026')
  await dialog.getByLabel('Source').fill('Invented test notification 1/2026')
  await expect(dialog.getByRole('button', { name: 'Save new version' })).toBeDisabled()
  await dialog.getByRole('button', { name: 'Check what it affects' }).click()
  await expect(dialog.getByRole('status')).toContainText('GSTR1')
  await expect(dialog.getByRole('status')).toContainText('2026-04')
  await dialog.getByRole('button', { name: 'Save new version' }).click()
  await expect(dialog.getByRole('status')).toContainText('Saved. Marked for working out again')

  const added = dialog.getByRole('row').filter({ hasText: 'Invented test notification 1/2026' })
  await expect(added).toContainText('₹50,000.00')
  await expect(added).toContainText('Needs CA check')
  await added.getByRole('button', { name: 'Confirm' }).click()
  await expect(added).toContainText('Confirmed')
  await page.keyboard.press('Escape')

  // The prepared form is marked, not changed.
  await page.getByRole('link', { name: 'Companies' }).click()
  await page.getByRole('link', { name: 'Shree Test Traders Pvt Ltd' }).click()
  await page.getByRole('tab', { name: 'Returns' }).click()
  await page.getByRole('row').filter({ hasText: 'GSTR-1' }).filter({ hasText: 'April 2026' }).first().getByRole('button', { name: 'Open' }).click()
  await expect(page.getByTestId('recalc-notice')).toContainText('GSTR-1 B2CL')
})
