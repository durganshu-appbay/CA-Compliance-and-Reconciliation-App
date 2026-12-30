import { expect, test } from '@playwright/test'
import { signIn, syncBooks } from './helpers'

// Invented test company (internal/tally/testdata). The e2e fake Tally takes no imports, so the
// push is refused: the refusal must be shown and logged, never silent. A push that Tally accepts
// is tested in internal/push against Tally's recorded answer.
test('an entry is proposed, previewed, approved by the CA, and a refused push is shown and logged', async ({ page }) => {
  await signIn(page)
  await page.getByRole('link', { name: 'Shree Test Traders Pvt Ltd' }).click()
  await syncBooks(page)
  await page.getByRole('tab', { name: 'Push to Tally' }).click()

  await page.getByLabel('Voucher type').selectOption('Journal')
  await page.getByLabel('Date', { exact: true }).fill('02-04-2026')
  await page.getByLabel('Narration').fill('Invented rent adjustment')
  await page.getByLabel('Ledger of line 1').selectOption('Office Rent')
  await page.getByLabel('Debit of line 1').fill('100')
  await page.getByLabel('Ledger of line 2').selectOption('Test Bank Current A/c')
  await page.getByLabel('Credit of line 2').fill('99')
  await expect(page.getByTestId('push-lines')).toContainText('Debits and credits differ by ₹1.00.')
  await page.getByLabel('Credit of line 2').fill('100')
  await expect(page.getByTestId('push-lines')).toContainText('Debits and credits agree.')
  await page.getByRole('button', { name: 'Propose the entry' }).click()

  const entry = page.locator('[data-testid^="push-entry-"]').filter({ hasText: 'Invented rent adjustment' }).first()
  await expect(entry).toContainText('Office Rent')
  await entry.getByRole('button', { name: 'Preview what Tally gets' }).click()
  await expect(entry.getByTestId('push-preview')).toContainText('<LEDGERNAME>Office Rent</LEDGERNAME>')
  await expect(entry.getByTestId('push-preview')).toContainText('[CA-PUSH-')

  await entry.getByRole('button', { name: 'Approve' }).click()
  await entry.getByRole('button', { name: 'Push to Tally' }).click()
  await expect(entry.getByRole('alert')).toBeVisible()
  await expect(entry.getByTestId('push-log')).toContainText('failed:')
  // Still approved: it can be pushed again once Tally is ready.
  await expect(entry.getByRole('button', { name: 'Push to Tally' })).toBeVisible()
})
