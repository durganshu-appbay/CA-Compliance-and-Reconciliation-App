import { expect, test } from '@playwright/test'
import { addCompany, signIn } from './helpers'

// Invented company, PAN and people; see tools/e2eserver.
test('add a company and fill in its details', async ({ page }) => {
  await signIn(page)

  // A field's error goes away as soon as the field is changed.
  await page.getByRole('button', { name: 'Add company' }).click()
  const dialog = page.getByRole('dialog', { name: 'New company' })
  await dialog.getByLabel('Legal name').fill('Test Wrong PAN Pvt Ltd')
  await dialog.getByLabel('PAN').fill('AAACT9876')
  await dialog.getByRole('button', { name: 'Add company' }).click()
  await expect(dialog.getByText('must look like AAAAA9999A')).toBeVisible()
  await dialog.getByLabel('PAN').fill('')
  await expect(dialog.getByText('must look like AAAAA9999A')).toHaveCount(0)
  await dialog.getByRole('button', { name: 'Cancel' }).click()

  await addCompany(page, 'Test Onboarding Pvt Ltd', 'AAACT9876K', '27AAACT9876K1Z3')
  const missing = page.getByTestId('missing-details')
  await expect(missing).toContainText('Trade name')
  await expect(missing).toContainText('At least one director')

  // Each Still needed item jumps to its field.
  await missing.getByRole('button', { name: 'Trade name' }).click()
  await expect(page.getByLabel('Trade name')).toBeFocused()

  // A wrong CIN is reported next to the field, by the server.
  await page.getByLabel('Trade name').fill('Test Onboarding')
  await page.getByLabel('CIN (or LLPIN)').fill('U12345')
  await page.getByRole('button', { name: 'Save details' }).click()
  await expect(page.getByText('must be a CIN (21 characters) or an LLPIN (AAA-9999)')).toBeVisible()

  await page.getByLabel('CIN (or LLPIN)').fill('U72900MH2021PTC654321')
  await expect(page.getByText('must be a CIN (21 characters) or an LLPIN (AAA-9999)')).toHaveCount(0)

  // Dates are typed as DD-MM-YYYY and checked before saving.
  await page.getByLabel('Date of incorporation', { exact: true }).fill('31-02-2021')
  await page.getByRole('button', { name: 'Save details' }).click()
  await expect(page.getByText('Enter the date as DD-MM-YYYY')).toBeVisible()
  await page.getByLabel('Date of incorporation', { exact: true }).fill('14/06/2021')
  await page.getByLabel('Registered office state').selectOption({ label: 'Maharashtra (27)' })
  await page.getByRole('button', { name: 'Add director' }).click()
  await page.locator('[id="directors.0.name"]').fill('Ravi Test')
  await page.locator('[id="directors.0.din"]').fill('07654321')
  await page.getByLabel('Assigned manager').selectOption({ label: 'E2E Test CA (CA)' })
  await page.getByRole('button', { name: 'Save details' }).click()

  await expect(missing).not.toContainText('Trade name')
  await expect(missing).not.toContainText('At least one director')
  await expect(missing).not.toContainText('Assigned manager')
  await expect(missing).toContainText('Director 1: PAN') // still to give

  // Saved: still there after a reload, which keeps the same page.
  await page.reload()
  await expect(page.getByLabel('Trade name')).toHaveValue('Test Onboarding')
  await expect(page.locator('[id="directors.0.din"]')).toHaveValue('07654321')
  await expect(page.getByLabel('Date of incorporation', { exact: true })).toHaveValue('14-06-2021')
  await expect(page.locator('[id="gstins.0.gstin"]')).toHaveValue('27AAACT9876K1Z3')
})
