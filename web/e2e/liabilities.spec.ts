import { expect, test } from '@playwright/test'
import { signIn, syncBooks } from './helpers'

// Invented test company and books (internal/tally/testdata).
test('the liability ledger carries a shortfall forward with interest', async ({ page }) => {
  await signIn(page)
  await page.getByRole('link', { name: 'Shree Test Traders Pvt Ltd' }).click()
  await syncBooks(page)
  await page.getByRole('tab', { name: 'Liabilities' }).click()
  await page.getByLabel('Interest up to').fill('2026-06-30')

  // April's SGST after input tax credit: Rs 1,510 due by 20 May, not paid in the books.
  const april = page.getByTestId('liability-sgst').getByRole('row').filter({ hasText: /^April 2026/ })
  await expect(april).toContainText('₹1,510.00')
  await expect(april).toContainText('20 May 2026')
  await expect(april).toContainText('₹30.53') // 41 days at 18% a year
  // May carries it in.
  await expect(page.getByTestId('liability-sgst').getByRole('row').filter({ hasText: /^May 2026/ })).toContainText('₹1,510.00')
})
