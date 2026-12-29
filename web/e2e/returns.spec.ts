import { expect, test } from '@playwright/test'
import { signIn, syncBooks } from './helpers'

// Invented test company and books (internal/tally/testdata).
test('GST forms are prepared from the books; blanks are entered by hand', async ({ page }) => {
  await signIn(page)
  await page.getByRole('link', { name: 'Shree Test Traders Pvt Ltd' }).click()
  await syncBooks(page)
  await page.getByRole('tab', { name: 'Returns' }).click()

  await page.getByLabel('Form', { exact: true }).selectOption('GSTR1')
  await page.getByLabel('Month', { exact: true }).fill('2026-04')
  await page.getByRole('button', { name: 'Prepare', exact: true }).click()

  const form = page.getByTestId('prepared-form')
  await expect(page.getByRole('heading', { name: /^GSTR-1 · April 2026/ })).toBeVisible()
  const b2b = form.getByRole('row').filter({ hasText: 'Taxable value' }).first()
  await expect(b2b).toContainText('₹45,000.00')
  await expect(form.getByTestId('blank-field')).toHaveCount(2) // HSN summary and documents issued

  // A blank is entered by hand and the row no longer shows as blank.
  const docs = form.getByRole('row').filter({ hasText: 'Documents issued' })
  await docs.getByLabel('Amount for Documents issued').fill('0')
  await docs.getByRole('button', { name: 'Save' }).click()
  await expect(form.getByTestId('blank-field')).toHaveCount(1)
  await expect(docs).toContainText('entered by E2E Test CA')
  await expect(form.getByRole('link', { name: 'Download portal JSON' })).toBeVisible()

  // GSTR-3B: its file waits until every blank is entered.
  await page.getByLabel('Form', { exact: true }).selectOption('GSTR3B')
  await page.getByRole('button', { name: 'Prepare', exact: true }).click()
  await expect(page.getByRole('heading', { name: /^GSTR-3B · April 2026/ })).toBeVisible()
  await expect(form.getByRole('row').filter({ hasText: '(a) Outward taxable supplies: Taxable value' })).toContainText('₹50,000.00')
  await expect(form).toContainText('The GSTR-3B file can be downloaded once every blank field is entered.')

  await form.getByRole('button', { name: 'Send for review' }).click()
  await expect(page.getByText(/^Under review · /)).toBeVisible()
  await expect(form.getByRole('button', { name: 'Send for review' })).toHaveCount(0)
})
