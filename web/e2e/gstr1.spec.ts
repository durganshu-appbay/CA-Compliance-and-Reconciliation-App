import path from 'node:path'
import { type Page, expect, test } from '@playwright/test'
import { markGSTRegistered, signIn, syncBooks, uploadDocument } from './helpers'

// Invented test data only; see tools/e2eserver and internal/tally/testdata.
const repo = path.resolve(import.meta.dirname, '..', '..')
const filedApril = path.join(repo, 'internal/recon/testdata/recorded-filed-202604.json')
const filedMay = path.join(repo, 'internal/recon/testdata/recorded-filed-202605.json')


// reconcileMonth uploads the filed GSTR-1 on the Documents tab, then reconciles the month.
async function reconcileMonth(page: Page, month: string, filedFile: string) {
  await uploadDocument(page, 'GST_FILED', 'GST portal downloads: filed GSTR-1 and GSTR-3B', filedFile, { month })
  await expect(page.getByTestId('doc-GST_FILED').getByTestId('document-file').last()).toContainText(path.basename(filedFile))
  await page.getByRole('tab', { name: 'Reconciliation' }).click()
  await page.getByLabel('Month').fill(month)
  await page.getByRole('button', { name: 'Run reconciliation' }).click()
}

test('GSTR-1: clean month agrees, planted differences are found', async ({ page }) => {
  await signIn(page)
  await page.getByRole('link', { name: 'Shree Test Traders Pvt Ltd' }).click()
  await syncBooks(page) // GSTR-1 reads the books synced from the fake Tally
  await markGSTRegistered(page) // so the GST portal downloads can be uploaded
  await page.getByRole('tab', { name: 'Reconciliation' }).click()
  await page.getByLabel('Month').fill('2026-03')
  await expect(page.getByText('This reconciliation has not been run for March 2026 yet.')).toBeVisible()

  // April 2026: the books and the filed return match exactly.
  await reconcileMonth(page, '2026-04', filedApril)
  await expect(page.getByTestId('difference-count')).toHaveText('The books and the filed return agree.')
  await expect(page.getByText('Not compared — check by hand')).toBeVisible() // the filed hsn section

  // May 2026: planted differences (Sales 5 filed lower, Sales 6 not filed, invoice 9 and an
  // unregistered sale filed but not in the books), and their effect on the month totals.
  await reconcileMonth(page, '2026-05', filedMay)
  await expect(page.getByTestId('difference-count')).toHaveText('11 differences.')

  const taxableRow = page.getByRole('row').filter({ hasText: '5, customer 27AABCL1111A1ZG' }).filter({
    hasText: 'Taxable value',
  })
  await expect(taxableRow).toContainText('B2B invoice differs')
  await expect(taxableRow).toContainText('₹30,000.00') // books
  await expect(taxableRow).toContainText('₹28,000.00') // filed
  await expect(taxableRow).toContainText('₹2,000.00') // differs by
  await expect(taxableRow).toContainText('Books: Tally voucher 5')

  await expect(page.getByRole('row').filter({ hasText: 'B2B invoice not in filed return' })).toContainText('₹47,200.00')
  await expect(page.getByRole('row').filter({ hasText: 'B2B invoice not in books' })).toContainText('₹11,800.00')
  await expect(
    page.getByRole('row').filter({ hasText: 'Month total differs' }).filter({ hasText: 'Taxable value' }),
  ).toContainText('₹31,000.00')

  await expect(page.locator('main')).not.toContainText(/wrong/i) // findings say "differs", never "wrong"
})
