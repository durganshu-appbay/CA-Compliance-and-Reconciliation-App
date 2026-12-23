import { expect, test } from '@playwright/test'
import { addCompany, signIn } from './helpers'

// Invented companies, PANs and people; see tools/e2eserver.
test('a new company opens in edit mode; errors keep it there; Save returns to read-only', async ({ page }) => {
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

  // Just added: the Details tab is in edit mode.
  await addCompany(page, 'Test Onboarding Pvt Ltd', 'AAACT9876K', '27AAACT9876K1Z3')
  await expect(page.getByRole('button', { name: 'Save details' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Edit' })).toHaveCount(0)
  const missing = page.getByTestId('missing-details')
  await expect(missing).toContainText('Trade name')
  await expect(missing).toContainText('At least one director')

  // Each Still needed item jumps to its field.
  await missing.getByRole('button', { name: 'Trade name' }).click()
  await expect(page.getByLabel('Trade name')).toBeFocused()

  // A server error stays in edit mode, keeps what was typed, and goes to the field.
  await page.getByLabel('Trade name').fill('Test Onboarding')
  await page.getByLabel('CIN (or LLPIN)').fill('U12345')
  await page.getByRole('button', { name: 'Save details' }).click()
  await expect(page.getByText('must be a CIN (21 characters) or an LLPIN (AAA-9999)')).toBeVisible()
  await expect(page.getByLabel('CIN (or LLPIN)')).toBeFocused()
  await expect(page.getByLabel('Trade name')).toHaveValue('Test Onboarding')

  await page.getByLabel('CIN (or LLPIN)').fill('U72900MH2021PTC654321')
  await expect(page.getByText('must be a CIN (21 characters) or an LLPIN (AAA-9999)')).toHaveCount(0)

  // Dates are typed as DD-MM-YYYY and checked before saving, also in edit mode.
  const incorporated = page.getByLabel('Date of incorporation', { exact: true })
  await incorporated.fill('31-02-2021')
  await page.getByRole('button', { name: 'Save details' }).click()
  await expect(page.getByText('Enter the date as DD-MM-YYYY')).toBeVisible()
  await expect(incorporated).toBeFocused()
  await incorporated.fill('14/06/2021')
  await page.getByLabel('Registered office state').selectOption({ label: 'Maharashtra (27)' })
  await page.getByRole('button', { name: 'Add director' }).click()
  await page.locator('[id="directors.0.name"]').fill('Ravi Test')
  await page.locator('[id="directors.0.din"]').fill('07654321')
  await page.getByLabel('Assigned manager').selectOption({ label: 'E2E Test CA (CA)' })
  await page.getByRole('button', { name: 'Save details' }).click()

  // Saved: back to read-only, with "Saved".
  await expect(page.getByRole('status').filter({ hasText: 'Saved' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Edit' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Save details' })).toHaveCount(0)
  await expect(missing).not.toContainText('Trade name')
  await expect(missing).not.toContainText('At least one director')
  await expect(missing).not.toContainText('Assigned manager')
  await expect(missing).toContainText('Director 1: PAN') // still to give

  // Still there after a reload, shown as text: an existing company opens read-only.
  await page.reload()
  await expect(page.getByRole('button', { name: 'Edit' })).toBeVisible()
  await expect(page.getByRole('textbox')).toHaveCount(0)
  const company = page.locator('#section-company')
  await expect(company).toContainText('Test Onboarding')
  await expect(company).toContainText('14 Jun 2021')
  await expect(company).toContainText('Maharashtra (27)')
  await expect(company).toContainText('Not entered') // TAN, email, phone
  await expect(page.locator('#section-directors')).toContainText('07654321')
  await expect(page.locator('#section-gstins')).toContainText('27AAACT9876K1Z3')
})

test('an existing company: edit and save, cancel, and a warning before leaving unsaved changes', async ({ page }) => {
  await signIn(page)
  await addCompany(page, 'Test Read Only Pvt Ltd', 'AAACR5555R')

  // Opened again from the list, it is read-only.
  await page.getByRole('link', { name: 'Companies', exact: true }).first().click()
  await page.getByRole('link', { name: 'Test Read Only Pvt Ltd' }).click()
  const company = page.locator('#section-company')
  await expect(page.getByRole('button', { name: 'Edit' })).toBeVisible()
  await expect(page.getByRole('textbox')).toHaveCount(0)

  // Edit and save.
  await page.getByRole('button', { name: 'Edit' }).click()
  await page.getByLabel('Trade name').fill('Old Name')
  await page.getByRole('button', { name: 'Save details' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Saved' })).toBeVisible()
  await expect(company).toContainText('Old Name')

  // Cancel puts the saved values back.
  await page.getByRole('button', { name: 'Edit' }).click()
  await page.getByLabel('Trade name').fill('New Name')
  await page.getByRole('button', { name: 'Cancel' }).click()
  await expect(page.getByRole('button', { name: 'Edit' })).toBeVisible()
  await expect(company).toContainText('Old Name')
  await expect(company).not.toContainText('New Name')

  // Leaving with unsaved changes asks first; "Keep editing" stays, "Discard changes" goes.
  await page.getByRole('button', { name: 'Edit' }).click()
  await page.getByLabel('Trade name').fill('Unsaved Name')
  await page.getByRole('tab', { name: 'Forms' }).click()
  const leave = page.getByRole('dialog', { name: 'Discard unsaved changes?' })
  await leave.getByRole('button', { name: 'Keep editing' }).click()
  await expect(page.getByLabel('Trade name')).toHaveValue('Unsaved Name')
  await page.getByRole('tab', { name: 'Forms' }).click()
  await leave.getByRole('button', { name: 'Discard changes' }).click()
  await expect(page.getByTestId('forms-summary')).toBeVisible()
  await page.getByRole('tab', { name: 'Details' }).click()
  await expect(company).toContainText('Old Name')

  // A Still needed item switches to edit mode and goes to its field.
  await page.getByTestId('missing-details').getByRole('button', { name: 'CIN' }).click()
  await expect(page.getByLabel('CIN (or LLPIN)')).toBeFocused()
})
