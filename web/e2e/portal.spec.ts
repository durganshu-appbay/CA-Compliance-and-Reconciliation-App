import path from 'node:path'
import { expect, test } from '@playwright/test'
import { markGSTRegistered, signIn, uploadDocument } from './helpers'

// Invented portal downloads only; see internal/portal/*/testdata.
const repo = path.resolve(import.meta.dirname, '..', '..')
const gstr2b = path.join(repo, 'internal/portal/gstr2b/testdata/gstr2b-202604.json')
const gstr3bOld = path.join(repo, 'internal/portal/gstr3b/testdata/gstr3b-202604-old-layout.pdf')
const form26as = path.join(repo, 'internal/portal/form26as/testdata/form26as-2025-26.txt')

const twoB = 'GST portal download: GSTR-2B'
const filed = 'GST portal downloads: filed GSTR-1 and GSTR-3B'
const statement = 'Form 168 (old 26AS) and AIS'

test('portal downloads are read when uploaded and shown on the Portal data tab', async ({ page }) => {
  await signIn(page)
  await page.getByRole('link', { name: 'Shree Test Traders Pvt Ltd' }).click()
  await markGSTRegistered(page)

  // A GSTR-2B for another month is refused, with the reason.
  await uploadDocument(page, 'GSTR2B', twoB, gstr2b, { month: '2026-05' })
  await expect(page.getByTestId('doc-GSTR2B').getByRole('alert')).toHaveText('This GSTR-2B is for April 2026, not May 2026.')
  await expect(page.getByTestId('doc-GSTR2B').getByTestId('document-file')).toHaveCount(0)

  await uploadDocument(page, 'GSTR2B', twoB, gstr2b, { month: '2026-04' })
  await expect(page.getByTestId('doc-GSTR2B').getByTestId('document-file')).toContainText('gstr2b-202604.json')
  await uploadDocument(page, 'GST_FILED', filed, gstr3bOld, { month: '2026-04' })
  // The first PDF a server reads takes a few seconds: PDFium is compiled once, on first use.
  await expect(page.getByTestId('doc-GST_FILED').getByTestId('document-file').last()).toContainText('gstr3b-202604-old-layout.pdf', {
    timeout: 30_000,
  })
  await uploadDocument(page, 'FORM168_AIS', statement, form26as, { year: '2025-26' })
  await expect(page.getByTestId('doc-FORM168_AIS').getByTestId('document-file')).toContainText('form26as-2025-26.txt')

  await page.getByRole('tab', { name: 'Portal data' }).click()

  const b2b = page.getByTestId('portal-gstr2b')
  await expect(b2b).toContainText('GSTIN 27AAACS1234Q1Z5')
  await expect(b2b.getByRole('row').filter({ hasText: 'B2B invoices' }).first()).toContainText('₹43,500.00') // taxable
  await expect(b2b.getByRole('row').filter({ hasText: 'B2B invoices (rejected in IMS)' })).toContainText('₹900.00')
  await expect(b2b.getByRole('row').filter({ hasText: 'Import of goods' })).toContainText('₹3,600.50')

  // The 2017 layout has no Table 3.1.1 and one empty cell: blank and highlighted, never guessed.
  const threeB = page.getByTestId('portal-gstr3b')
  await expect(threeB).toContainText('7 cells were blank or not found')
  await expect(threeB).toContainText('Not found in the PDF: 3.1.1')
  await expect(threeB.getByTestId('blank-cell')).toHaveCount(7)
  await expect(threeB.getByRole('row').filter({ hasText: '(1) Import of goods' })).toContainText('₹3,600.50')
  await expect(threeB.getByRole('row').filter({ hasText: '29-Karnataka' })).toContainText('₹30,000.00')

  // The figures are checked beside the PDF before reconciliation uses them: one corrected, one typed.
  const check = threeB.getByTestId('gstr3b-check')
  await expect(check).toContainText('Not checked yet')
  await check.getByRole('button', { name: 'Check the figures beside the PDF' }).click()
  await expect(check.getByTitle('The filed GSTR-3B PDF')).toBeVisible()
  const figures = check.getByRole('form', { name: 'Check the GSTR-3B figures' })
  await figures.getByLabel(/^4 \(1\) Import of goods.*Integrated tax$/).fill('3,600.00')
  await figures.locator('input.bg-caution-soft').first().fill('10')
  await figures.getByRole('button', { name: 'Save the checked figures' }).click()
  await expect(check).toContainText('1 corrected, 1 typed')

  const tds = page.getByTestId('portal-form26as')
  await expect(tds).toContainText('PAN AAACS1234Q')
  await expect(tds.getByRole('row').filter({ hasText: 'PNEA12345B' })).toContainText('₹3,000.00')
  await expect(tds.getByRole('row').filter({ hasText: 'MUMB54321C' })).toContainText('₹85,000.00') // net of a reversal
  await expect(tds).toContainText('Not read yet: Part VII (1 line).')
})
