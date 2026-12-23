import path from 'node:path'
import { type Page, expect, test } from '@playwright/test'

// Invented test data only; see tools/e2eserver and internal/tally/testdata.
const repo = path.resolve(import.meta.dirname, '..', '..')
const filedApril = path.join(repo, 'internal/forms/gstr1/testdata/filed-202604.json')
const filedMay = path.join(repo, 'internal/recon/testdata/filed-202605.json')

async function signIn(page: Page) {
  await page.goto('/')
  await page.getByLabel('Email').fill('ca@e2e.test')
  await page.getByLabel('Password').fill('e2e test password')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('heading', { name: 'Companies' })).toBeVisible()
}

async function reconcileMonth(page: Page, month: string, filedFile: string, vouchers: number) {
  await page.getByLabel('Month').fill(month)
  await page.getByRole('button', { name: 'Pull sales vouchers' }).click()
  await expect(page.getByText(`Pulled ${vouchers} sales vouchers.`)).toBeVisible()

  await page.locator('#filed').setInputFiles(filedFile)
  await page.getByRole('button', { name: 'Upload', exact: true }).click()
  await expect(page.getByText(`Uploaded GSTR-1 for 27AAACS1234Q1Z5, ${month}.`)).toBeVisible()

  await page.getByRole('button', { name: 'Run reconciliation' }).click()
}

test('GSTR-1: clean month agrees, planted differences are found', async ({ page }) => {
  await signIn(page)
  await page.getByRole('button', { name: /Shree Test Traders Pvt Ltd/ }).click()
  await expect(page.getByText('No reconciliation has been run for this company yet.')).toBeVisible()

  // April 2026: the books and the filed return match exactly.
  await reconcileMonth(page, '2026-04', filedApril, 4)
  await expect(page.getByTestId('difference-count')).toHaveText('The books and the filed return agree.')
  await expect(page.getByText('Not compared — check by hand')).toBeVisible() // the filed hsn section

  // May 2026: three planted differences, and their effect on the month totals.
  await reconcileMonth(page, '2026-05', filedMay, 4)
  await expect(page.getByTestId('difference-count')).toHaveText('10 differences.')

  const taxableRow = page.getByRole('row').filter({ hasText: 'INV-2605-002, customer 27AAFFP5678M1Z9' }).filter({
    hasText: 'Taxable value',
  })
  await expect(taxableRow).toContainText('B2B invoice differs')
  await expect(taxableRow).toContainText('₹80,000.00') // books
  await expect(taxableRow).toContainText('₹75,000.00') // filed
  await expect(taxableRow).toContainText('₹5,000.00') // differs by
  await expect(taxableRow).toContainText('Books: Tally voucher INV-2605-002')

  await expect(page.getByRole('row').filter({ hasText: 'B2B invoice not in filed return' })).toContainText('₹35,400.00')
  await expect(page.getByRole('row').filter({ hasText: 'B2B invoice not in books' })).toContainText('₹11,800.00')
  await expect(
    page.getByRole('row').filter({ hasText: 'Month total differs' }).filter({ hasText: 'Taxable value' }),
  ).toContainText('₹3,22,000.00')

  await expect(page.locator('main')).not.toContainText(/wrong/i) // findings say "differs", never "wrong"
})
