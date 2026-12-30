import { expect, test } from '@playwright/test'
import { signIn } from './helpers'

// The fake TallyPrime replays the invented company recorded in internal/tally/testdata/base.
test('Books: link Tally, sync, and read the trial balance, bills and ledger categories', async ({ page }) => {
  await signIn(page)
  await page.getByRole('link', { name: 'Shree Test Traders Pvt Ltd' }).click()
  await page.getByRole('tab', { name: 'Books' }).click()

  await page.getByRole('button', { name: 'Find companies open in Tally' }).click()
  await page.getByLabel('Test Softworks Pvt Ltd').check()
  await page.getByRole('button', { name: 'Link this company' }).click()
  await expect(page.getByText('Linked to Test Softworks Pvt Ltd, books from 1 Apr 2026')).toBeVisible()
  await expect(page.getByText('2026-27 has not been synced yet.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Sync changes' })).toBeDisabled()

  await page.getByRole('button', { name: 'Full sync' }).click()
  await expect(page.getByRole('status')).toHaveText('Synced 2026-27: 19 added, 0 changed, 0 deleted.')
  await expect(page.getByTestId('sync-row').first()).toContainText('19 added, 0 changed, 0 deleted')
  await expect(page.getByTestId('sync-row').first()).toContainText('E2E Test CA')

  // Trial balance at the end of May 2026, worked out from the vouchers.
  await page.getByLabel('Month', { exact: true }).selectOption('2026-05')
  await expect(page.getByRole('heading', { name: 'Trial balance, May 2026' })).toBeVisible()
  const bank = page.getByTestId('tb-row').filter({ hasText: 'Test Bank Current A/c' })
  await expect(bank).toContainText('₹4,67,360.00 Dr') // opening, from April
  await expect(bank).toContainText('₹4,40,960.00 Dr') // closing
  await expect(page.getByTestId('tb-agrees')).toHaveText('Closing debits and credits agree.')

  await page.getByRole('button', { name: 'Outstanding bills' }).click()
  await expect(page.getByTestId('bill-row')).toHaveCount(6)
  await expect(page.getByTestId('bill-row').filter({ hasText: 'Sample Traders' })).toContainText('₹47,200.00')

  // One Duties & Taxes ledger matches no rule: a person chooses its category once.
  await page.getByRole('button', { name: 'Ledger categories' }).click()
  await expect(page.getByText('1 ledger needs a category.')).toBeVisible()
  // The language model (a fake in the e2e server) suggests one; it is only a hint.
  await page.getByRole('button', { name: 'Suggest categories' }).click()
  await expect(page.getByText('Asked. Suggestions appear here')).toBeVisible()
  const row = page.getByTestId('ledger-row').filter({ hasText: 'TDS Payable 194C' })
  await expect(async () => {
    await page.reload()
    await page.getByRole('button', { name: 'Ledger categories' }).click()
    await expect(row.getByTestId('suggestion')).toHaveText('Suggested: TDS (not chosen yet)', { timeout: 1000 })
  }).toPass({ timeout: 20_000 })
  await expect(page.getByLabel('Category of TDS Payable 194C')).toHaveValue('')
  await page.getByLabel('Category of TDS Payable 194C').selectOption({ label: 'TDS' })
  await expect(page.getByText('Every ledger has a category.')).toBeVisible()
  await expect(page.getByTestId('ledger-row').filter({ hasText: 'TDS Payable 194C' })).toContainText('Chosen by E2E Test CA')

  await expect(page.getByRole('button', { name: 'Sync changes' })).toBeEnabled()
})
