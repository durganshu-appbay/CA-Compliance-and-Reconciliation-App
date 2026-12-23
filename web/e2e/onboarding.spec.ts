import { expect, test } from '@playwright/test'
import { signIn } from './helpers'

// Invented company; see tools/e2eserver.
test('onboarding questions appear as answers make them relevant', async ({ page }) => {
  await signIn(page)
  await page.getByLabel('Legal name').fill('Test Questions Pvt Ltd')
  await page.getByLabel('PAN').fill('AAACQ1111Q')
  await page.getByRole('button', { name: 'Add company' }).click()
  await page.getByRole('tab', { name: 'Onboarding questions' }).click()

  const count = page.getByTestId('answered-count')
  await expect(count).toContainText('0 of')
  await expect(page.getByLabel('Date of the last AGM')).toHaveCount(0) // company law hidden until a company

  await page.getByLabel('What type of entity is it?').selectOption({ label: 'Private limited company' })
  await expect(page.getByLabel('Date of the last AGM')).toBeVisible()
  await expect(page.getByLabel('Paid-up capital')).toBeVisible()

  // Money is typed in rupees and shown back from paise, with Indian grouping.
  await page.getByLabel('Turnover last financial year').fill('25000000')
  await page.getByLabel('Turnover last financial year').blur()
  await expect(page.getByLabel('Turnover last financial year')).toHaveValue('2,50,00,000.00')

  // A bad amount is refused, next to the question.
  await page.getByLabel('Paid-up capital').fill('12.345')
  await page.getByLabel('Paid-up capital').blur()
  await expect(page.getByText('must be an amount in rupees, with at most two decimals')).toBeVisible()

  await page.getByLabel('Are there open notices or demands?').selectOption({ label: 'Yes' })
  await expect(page.getByLabel('Which notices or demands?')).toBeVisible()
  await page.getByLabel('Are there open notices or demands?').selectOption({ label: 'No' })
  await expect(page.getByLabel('Which notices or demands?')).toHaveCount(0)

  await expect(count).toContainText('3 of')

  // Saved on the server: still there after a reload.
  await page.reload()
  await page.getByRole('button', { name: /Test Questions Pvt Ltd/ }).click()
  await page.getByRole('tab', { name: 'Onboarding questions' }).click()
  await expect(page.getByLabel('Turnover last financial year')).toHaveValue('2,50,00,000.00')
  await expect(page.getByLabel('What type of entity is it?')).toHaveValue('private_limited')
})

test('the forms list follows the answers', async ({ page }) => {
  await signIn(page)
  await page.getByLabel('Legal name').fill('Test Forms Pvt Ltd')
  await page.getByLabel('PAN').fill('AAACF2222F')
  await page.getByRole('button', { name: 'Add company' }).click()

  await page.getByRole('tab', { name: 'Forms' }).click()
  await expect(page.getByTestId('cannot-decide')).toContainText('Answer: What type of entity is it?')

  await page.getByRole('tab', { name: 'Onboarding questions' }).click()
  await page.getByLabel('What type of entity is it?').selectOption({ label: 'Private limited company' })
  await expect(page.getByLabel('Date of the last AGM')).toBeVisible()
  await page.getByLabel('Does it pay advance tax?').selectOption({ label: 'Yes' })
  await expect(page.getByTestId('answered-count')).toContainText('2 of')

  await page.getByRole('tab', { name: 'Forms' }).click()
  await expect(page.getByTestId('form-ITR6')).toContainText('because: Company (always)')
  await expect(page.getByTestId('form-ITR6')).toContainText('needs CA check')
  await expect(page.getByTestId('form-ADVANCE_TAX')).toBeVisible()
  // Still undecided, and says what it is waiting for.
  await expect(page.getByTestId('cannot-decide')).toContainText('Answer: Is it a small company under the Companies Act?')
})

test('the document list follows the answers and the accounting software', async ({ page }) => {
  await signIn(page)
  await page.getByLabel('Legal name').fill('Test Documents LLP')
  await page.getByLabel('PAN').fill('AAAFD4444D')
  await page.getByRole('button', { name: 'Add company' }).click()

  await page.getByRole('tab', { name: 'Documents' }).click()
  await expect(page.getByTestId('doc-PAN')).toBeVisible()
  await expect(page.getByTestId('documents-undecided')).toContainText('Bank statements: Company details: the accounting software')

  // Books in Tally: bank statements are no longer asked for.
  await page.getByRole('tab', { name: 'Details' }).click()
  await page.getByLabel('Accounting software').selectOption({ label: 'Tally' })
  await page.getByRole('button', { name: 'Save details' }).click()
  await expect(page.getByTestId('missing-details')).not.toContainText('Accounting software')

  await page.getByRole('tab', { name: 'Documents' }).click()
  await expect(page.getByTestId('documents-summary')).toBeVisible()
  await expect(page.getByText('Bank statements')).toHaveCount(0)
})
