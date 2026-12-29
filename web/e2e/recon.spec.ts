import path from 'node:path'
import { expect, test } from '@playwright/test'
import { markGSTRegistered, signIn, syncBooks, uploadDocument } from './helpers'

// Invented GSTR-2B with planted differences against the recorded test books (internal/recon/testdata).
const repo = path.resolve(import.meta.dirname, '..', '..')
const planted = path.join(repo, 'internal/recon/testdata/gstr2b-planted-202604.json')

test('purchases are matched with GSTR-2B invoice by invoice', async ({ page }) => {
  await signIn(page)
  await page.getByRole('link', { name: 'Shree Test Traders Pvt Ltd' }).click()
  await syncBooks(page)
  await markGSTRegistered(page)
  await uploadDocument(page, 'GSTR2B', 'GST portal download: GSTR-2B', planted, { month: '2026-04' })
  await expect(page.getByTestId('doc-GSTR2B').getByTestId('document-file').last()).toContainText('gstr2b-planted-202604.json')

  await page.getByRole('tab', { name: 'Reconciliation' }).click()
  await page.getByLabel('Reconciliation').selectOption('gstr2b')
  await page.getByLabel('Month').fill('2026-04')
  await page.getByRole('button', { name: 'Run reconciliation' }).click()
  await expect(page.getByTestId('difference-count')).toHaveText('7 differences.')
  await expect(page.getByRole('row').filter({ hasText: 'Probable match, number differs' })).toContainText('DHL/56A')
  await expect(page.getByRole('row').filter({ hasText: 'Purchase not in GSTR-2B' })).toContainText('₹2,160.00')
  await expect(page.getByRole('row').filter({ hasText: 'Purchase differs from GSTR-2B' })).toContainText('₹20.00')
  await expect(page.getByRole('row').filter({ hasText: 'GSTR-2B document not in books' }).first()).toContainText('Affects')

  // Run again: the findings are still open.
  await page.getByRole('button', { name: 'Run reconciliation' }).click()
  await expect(page.getByTestId('run-result')).toHaveText('0 new, 7 still open, 0 reopened, 0 closed since the last run.')
  await expect(page.locator('main')).not.toContainText(/wrong/i)
})
