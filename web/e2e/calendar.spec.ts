import { expect, test } from '@playwright/test'
import { addCompany, openSection, saveAnswers, signIn } from './helpers'

// Invented company; see tools/e2eserver. Dates depend on the day the test runs, so this checks
// the flow, not specific dates (the Go tests check those).
test('the calendar lists returns due and records a filing', async ({ page }) => {
  await signIn(page)
  await addCompany(page, 'Test Calendar LLP', 'AAAFC3333C')

  await page.getByRole('tab', { name: 'Onboarding questions' }).click()
  await page.getByLabel('What type of entity is it?').selectOption({ label: 'LLP' })
  await openSection(page, 'E')
  await page.locator('#q-payment_types').getByLabel('Salary').check()
  await saveAnswers(page)
  await expect(page.getByTestId('answered-count')).toContainText('2 of')

  await page.getByRole('tab', { name: 'Calendar' }).click()
  const filed = page.getByTestId('tile-filed')
  await expect(filed).toContainText('Filed0')
  // Whether GST applies is not answered yet, so GST forms cannot be placed. The reasons show on "Show all".
  const undecided = page.getByTestId('calendar-undecided')
  await undecided.getByRole('button', { name: /Show all/ }).click()
  await expect(undecided).toContainText('Whether it applies: Answer: Is it registered for GST?')

  // Record filing opens a side panel.
  await page.getByRole('row').filter({ hasText: 'TDS challan' }).first().getByRole('button', { name: 'Record filing' }).click()
  const panel = page.getByRole('dialog', { name: 'Record filing' })
  await panel.getByLabel('Acknowledgement number').fill('CHALLAN-E2E-1')
  await panel.getByRole('button', { name: 'Save' }).click()
  await expect(panel).toBeHidden()

  await expect(filed).toContainText('Filed1')
  await page.getByRole('button', { name: 'All', exact: true }).click()
  await expect(page.getByText('CHALLAN-E2E-1')).toBeVisible()

  // The status picker and the tiles agree; sorting by form shows one list.
  await page.getByRole('button', { name: /^Status: / }).click()
  await page.getByRole('menuitemcheckbox', { name: 'Filed' }).click()
  await page.keyboard.press('Escape')
  await expect(filed).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByText('CHALLAN-E2E-1')).toBeVisible()
  await page.getByRole('columnheader', { name: 'Form' }).getByRole('button').click()
  await expect(page.getByRole('columnheader', { name: 'Form' })).toHaveAttribute('aria-sort', 'ascending')
  await expect(page.getByText('CHALLAN-E2E-1')).toBeVisible()
})
