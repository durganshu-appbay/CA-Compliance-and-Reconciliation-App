import { type Page, expect, test } from '@playwright/test'
import { addCompany, signIn } from './helpers'

// Invented company and files only.
const pdf = (text: string) => Buffer.from(`%PDF-1.4\n% ${text}\ntrailer << >>\n%%EOF\n`)

// choose clicks a button that opens the file picker and picks an invented file.
async function choose(page: Page, button: ReturnType<Page['getByRole']>, name: string, buffer: Buffer, mimeType = 'application/pdf') {
  const chooser = page.waitForEvent('filechooser')
  await button.click()
  await (await chooser).setFiles({ name, mimeType, buffer })
}

test('upload, view, replace and remove a document; monthly files stay in their month', async ({ page }) => {
  await signIn(page)
  await addCompany(page, 'Test Uploads LLP', 'AAAFU7777U')
  // Books not in Tally: bank statements (monthly) are needed too.
  await page.getByLabel('Accounting software').selectOption({ label: 'Other' })
  await page.getByRole('button', { name: 'Save details' }).click()
  await expect(page.getByRole('button', { name: 'Edit' })).toBeVisible()
  await page.getByRole('tab', { name: 'Documents' }).click()

  const count = page.getByTestId('documents-uploaded')
  await expect(count).toContainText('0 of')

  // Upload.
  const pan = page.getByTestId('doc-PAN')
  await choose(page, pan.getByRole('button', { name: 'Upload PAN' }), 'pan-card.pdf', pdf('invented PAN'))
  await expect(pan.getByTestId('document-file')).toContainText('pan-card.pdf')
  await expect(pan.getByTestId('document-file')).toContainText('E2E Test CA')
  await expect(count).toContainText('1 of')

  // View: served by the API, the same bytes, as a PDF.
  const href = await pan.getByRole('link', { name: 'View' }).getAttribute('href')
  const res = await page.request.get(href!)
  expect(res.status()).toBe(200)
  expect(res.headers()['content-type']).toBe('application/pdf')
  expect((await res.body()).equals(pdf('invented PAN'))).toBe(true)

  // A file that is not what its name says is refused, with a clear message.
  await choose(page, pan.getByRole('button', { name: 'Upload PAN' }), 'not-really.pdf', Buffer.from('MZ an invented program'))
  await expect(pan.getByRole('alert')).toHaveText('This file is not a PDF, JPG, PNG, XLSX, CSV, JSON, XML, TXT or CSI file.')
  await expect(pan.getByTestId('document-file')).toHaveCount(1)

  // Replace.
  await choose(page, pan.getByRole('button', { name: 'Replace' }), 'pan-card-new.pdf', pdf('invented PAN, new'))
  await expect(pan.getByTestId('document-file')).toHaveCount(1)
  await expect(pan.getByTestId('document-file')).toContainText('pan-card-new.pdf')

  // Remove, after confirming.
  await pan.getByRole('button', { name: 'Remove' }).click()
  await page.getByRole('dialog', { name: 'Remove this file?' }).getByRole('button', { name: 'Remove' }).click()
  await expect(pan.getByTestId('document-file')).toHaveCount(0)
  await expect(count).toContainText('0 of')

  // Monthly: a file belongs to the month it was uploaded for.
  const month = page.getByLabel('Month', { exact: true })
  const first = await month.inputValue()
  const bank = page.getByTestId('doc-BANK_STATEMENTS')
  await choose(page, bank.getByRole('button', { name: 'Upload Bank statements' }), 'bank-statement.pdf', pdf('invented statement'))
  await expect(bank.getByTestId('document-file')).toContainText('bank-statement.pdf')
  const other = await month.locator('option').nth(2).getAttribute('value')
  await month.selectOption(other!)
  await expect(bank.getByTestId('document-file')).toHaveCount(0)
  await month.selectOption(first)
  await expect(bank.getByTestId('document-file')).toContainText('bank-statement.pdf')
})
