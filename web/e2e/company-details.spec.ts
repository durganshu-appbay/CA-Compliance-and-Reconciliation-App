import { expect, test } from '@playwright/test'
import { signIn } from './helpers'

// Invented company, PAN and people; see tools/e2eserver.
test('add a company and fill in its details', async ({ page }) => {
  await signIn(page)

  await page.getByLabel('Legal name').fill('Test Onboarding Pvt Ltd')
  await page.getByLabel('PAN').fill('AAACT9876K')
  await page.getByLabel('GSTINs (if registered)').fill('27AAACT9876K1Z3')
  await page.getByRole('button', { name: 'Add company' }).click()

  await expect(page.getByRole('heading', { name: 'Test Onboarding Pvt Ltd' })).toBeVisible()
  const missing = page.getByTestId('missing-details')
  await expect(missing).toContainText('Trade name')
  await expect(missing).toContainText('At least one director')

  // A wrong CIN is reported next to the field, by the server.
  await page.getByLabel('Trade name').fill('Test Onboarding')
  await page.getByLabel('CIN (or LLPIN)').fill('U12345')
  await page.getByRole('button', { name: 'Save details' }).click()
  await expect(page.getByText('must be a CIN (21 characters) or an LLPIN (AAA-9999)')).toBeVisible()

  await page.getByLabel('CIN (or LLPIN)').fill('U72900MH2021PTC654321')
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

  // Saved: still there after a reload.
  await page.reload()
  await page.getByRole('button', { name: /Test Onboarding Pvt Ltd/ }).click()
  await expect(page.getByLabel('Trade name')).toHaveValue('Test Onboarding')
  await expect(page.locator('[id="directors.0.din"]')).toHaveValue('07654321')
  await expect(page.locator('[id="gstins.0.gstin"]')).toHaveValue('27AAACT9876K1Z3')
})
