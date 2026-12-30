import { expect, test } from '@playwright/test'
import { signIn, syncBooks } from './helpers'

// Invented test company and books (internal/tally/testdata): Journal 1 deducts Rs 1,000 TDS
// on Rs 50,000 of contract charges; Payment 4 pays it on 2 May 2026.
test('Form 140 waits for what Tally does not hold, then is ready', async ({ page }) => {
  await signIn(page)
  await page.getByRole('link', { name: 'Shree Test Traders Pvt Ltd' }).click()
  await syncBooks(page)
  // The TDS ledger is marked once (books.spec does the same; whichever runs first).
  await page.getByRole('button', { name: 'Ledger categories' }).click()
  const category = page.getByLabel('Category of TDS Payable 194C')
  if ((await category.inputValue()) !== 'tds') await category.selectOption({ label: 'TDS' })

  await page.getByRole('tab', { name: 'TDS' }).click()
  const form = page.getByTestId('form140')
  await expect(form).toContainText('The file waits for:')
  await expect(form).toContainText('the section code of the TDS ledger "TDS Payable 194C"')

  await page.getByLabel('TDS Payable 194C').selectOption('1024')
  await page.getByLabel('BSR code for Tally Payment 4, 02-05-2026').fill('0510002')
  await page.getByLabel('Challan serial for Tally Payment 4, 02-05-2026').fill('12345')
  await page.getByRole('row').filter({ hasText: 'Tally Payment 4' }).getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('row').filter({ hasText: 'Tally Payment 4' }).getByRole('status')).toHaveText('Saved')

  await expect(form.getByRole('row').filter({ hasText: 'Contractor Services' })).toContainText('₹1,000.00')
  await expect(form).not.toContainText('the section code of the TDS ledger')
  await expect(form).not.toContainText('the BSR code')
  // The company has no TAN yet: the file still waits for it.
  await expect(form).toContainText("the deductor's TAN (company details)")

  // The quarter's challan file (.csi): how to download it, and it must be for the company's TAN.
  const challan = page.getByTestId('challan-file')
  await expect(challan).toContainText('No challan file (.csi) is uploaded for Q1')
  await expect(challan).toContainText('e-File > e-Pay Tax > Payment History')
  await challan.getByLabel('Upload the challan file (.csi)').setInputFiles({
    name: 'MUMS12345A301226.csi',
    mimeType: 'text/plain',
    buffer: Buffer.from('invented challan file\r\n'),
  })
  await expect(challan.getByRole('alert')).toContainText("Enter the company's TAN in its details first")
})
