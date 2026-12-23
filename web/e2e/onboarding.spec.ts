import { expect, test } from '@playwright/test'
import { addCompany, answerYesNo, openSection, saveAnswers, signIn } from './helpers'

// Invented companies; see tools/e2eserver.
test('onboarding questions appear as answers make them relevant', async ({ page }) => {
  await signIn(page)
  await addCompany(page, 'Test Questions Pvt Ltd', 'AAACQ1111Q')
  await page.getByRole('tab', { name: 'Onboarding questions' }).click()

  const count = page.getByTestId('answered-count')
  const progress = page.getByRole('progressbar', { name: 'Questions answered' })
  const sections = page.getByRole('navigation', { name: 'Sections' })
  await expect(count).toContainText('0 of')
  await expect(sections.getByRole('button', { name: /^F\. / })).toHaveCount(0) // company law hidden until a company
  await expect(page.getByRole('button', { name: 'Back' })).toHaveCount(0) // first section

  // Answers wait for Save, but follow-up questions appear at once (the server previews them).
  await page.getByLabel('What type of entity is it?').selectOption({ label: 'Private limited company' })
  await expect(page.getByText('1 unsaved answer')).toBeVisible()
  await expect(sections.getByRole('button', { name: /^F\. / })).toHaveCount(1)
  await expect(count).toContainText('0 of')
  await saveAnswers(page)
  await openSection(page, 'F')
  await expect(page.getByLabel('Date of the last AGM', { exact: true })).toBeVisible()

  // Money is typed in rupees and shown back with Indian grouping, also before saving.
  await openSection(page, 'C')
  await expect(page.getByLabel('Paid-up capital')).toBeVisible()
  await page.getByLabel('Turnover last financial year').fill('25000000')
  await page.getByLabel('Turnover last financial year').blur()
  await expect(page.getByLabel('Turnover last financial year')).toHaveValue('2,50,00,000.00')
  await expect(progress).toHaveAttribute('aria-valuetext', /1 saved and 1 not saved yet/)

  // A bad amount is refused by the server, next to the question, and nothing is saved.
  await page.getByLabel('Paid-up capital').fill('12.345')
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(page.getByText('must be an amount in rupees, with at most two decimals')).toBeVisible()
  await expect(count).toContainText('1 of')
  await page.getByLabel('Paid-up capital').fill('')
  await saveAnswers(page)
  await expect(count).toContainText('2 of')

  // An amount pasted over the saved one is grouped again.
  await page.getByLabel('Turnover last financial year').fill('25000000')
  await page.getByLabel('Turnover last financial year').blur()
  await expect(page.getByLabel('Turnover last financial year')).toHaveValue('2,50,00,000.00')

  // Yes and No are buttons; "Which notices" appears with Yes, before saving, and goes with No.
  await openSection(page, 'H')
  await expect(page.getByRole('button', { name: 'Next' })).toHaveCount(0) // last section
  await answerYesNo(page, 'Are there open notices or demands?', 'Yes')
  await expect(page.getByLabel('Which notices or demands?')).toBeVisible()
  await answerYesNo(page, 'Are there open notices or demands?', 'No')
  await expect(page.getByLabel('Which notices or demands?')).toHaveCount(0)
  await saveAnswers(page)

  await expect(count).toContainText('3 of')

  // Back and Next move one section at a time.
  await page.getByRole('button', { name: 'Back' }).click()
  await expect(page.getByRole('heading', { name: 'G. Labour' })).toBeVisible()

  // Saved on the server: still there after a reload, which keeps the same page and tab.
  await page.reload()
  await expect(page.getByLabel('What type of entity is it?')).toHaveValue('private_limited')
  await openSection(page, 'C')
  await expect(page.getByLabel('Turnover last financial year')).toHaveValue('2,50,00,000.00')
})

test('the forms list follows the answers', async ({ page }) => {
  await signIn(page)
  await addCompany(page, 'Test Forms Pvt Ltd', 'AAACF2222F')

  await page.getByRole('tab', { name: 'Forms' }).click()
  await expect(page.getByTestId('cannot-decide')).toContainText('Answer: What type of entity is it?')

  await page.getByRole('tab', { name: 'Onboarding questions' }).click()
  await page.getByLabel('What type of entity is it?').selectOption({ label: 'Private limited company' })
  await saveAnswers(page)
  await openSection(page, 'F')
  await expect(page.getByLabel('Date of the last AGM', { exact: true })).toBeVisible()
  await openSection(page, 'E')
  await answerYesNo(page, 'Does it pay advance tax?', 'Yes')
  // Next saves, then moves on.
  await page.getByRole('button', { name: 'Next' }).click()
  await expect(page.getByRole('heading', { name: 'F. Company law' })).toBeVisible()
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
  await addCompany(page, 'Test Documents LLP', 'AAAFD4444D')

  await page.getByRole('tab', { name: 'Documents' }).click()
  await expect(page.getByTestId('doc-PAN')).toBeVisible()
  await expect(page.getByTestId('documents-undecided')).toContainText('Bank statements: Company details: the accounting software')

  // Books in Tally: bank statements are no longer asked for.
  await page.getByRole('tab', { name: 'Details' }).click()
  await page.getByRole('button', { name: 'Edit' }).click()
  await page.getByLabel('Accounting software').selectOption({ label: 'Tally' })
  await page.getByRole('button', { name: 'Save details' }).click()
  await expect(page.getByTestId('missing-details')).not.toContainText('Accounting software')

  await page.getByRole('tab', { name: 'Documents' }).click()
  await expect(page.getByTestId('documents-summary')).toBeVisible()
  await expect(page.getByText('Bank statements')).toHaveCount(0)
})
