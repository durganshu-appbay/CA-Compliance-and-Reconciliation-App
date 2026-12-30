import path from 'node:path'
import { expect, test } from '@playwright/test'
import { signIn, syncBooks, uploadDocument } from './helpers'

// Invented ITR-6 (AY 2027-28) with revenue and total assets planted to differ from the recorded
// test books (internal/portal/itr/testdata).
const repo = path.resolve(import.meta.dirname, '..', '..')
const planted = path.join(repo, 'internal/portal/itr/testdata/itr6-2027-planted.json')

test('the filed ITR-6 is read and compared with the trial balance', async ({ page }) => {
  await signIn(page)
  await page.getByRole('link', { name: 'Shree Test Traders Pvt Ltd' }).click()
  await syncBooks(page)
  await uploadDocument(page, 'ITR_FILED', 'Filed income-tax return (ITR JSON)', planted, { year: '2026-27' })
  await expect(page.getByTestId('doc-ITR_FILED').getByTestId('document-file').last()).toContainText('itr6-2027-planted.json')

  await page.getByRole('tab', { name: 'Portal data' }).click()
  await expect(page.getByTestId('itr-figures').getByRole('row').filter({ hasText: 'Revenue from operations' })).toContainText('₹1,17,000.00')

  await page.getByRole('tab', { name: 'Reconciliation' }).click()
  await page.getByLabel('Reconciliation').selectOption('itr6')
  await page.getByLabel('Month').fill('2026-04')
  await page.getByRole('button', { name: 'Run reconciliation' }).click()
  await expect(page.getByTestId('difference-count')).toHaveText('2 differences.')
  await expect(page.getByRole('row').filter({ hasText: 'Revenue from operations in the ITR differs by 1,000.00' })).toBeVisible()
  await expect(page.getByRole('row').filter({ hasText: 'Total assets in the ITR differs by 500.00' })).toBeVisible()
  await expect(page.locator('main')).not.toContainText(/wrong/i)
})
