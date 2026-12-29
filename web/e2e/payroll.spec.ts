import path from 'node:path'
import { expect, test } from '@playwright/test'
import { addCompany, openSection, saveAnswers, signIn, uploadDocument } from './helpers'

// Invented employees (internal/payroll/testdata).
const repo = path.resolve(import.meta.dirname, '..', '..')
const register = path.join(repo, 'internal/payroll/testdata/salary-register-202604.csv')

test('the ECR and ESIC file come from the uploaded salary register', async ({ page }) => {
  await signIn(page)
  // A company whose books are not in Tally, with employees: the salary register is needed.
  await addCompany(page, 'Test Payroll LLP', 'AAAFP5555P')
  await page.getByLabel('Accounting software').selectOption({ label: 'Other' })
  await page.getByRole('button', { name: 'Save details' }).click()
  await expect(page.getByRole('button', { name: 'Edit' })).toBeVisible()
  await page.getByRole('tab', { name: 'Onboarding questions' }).click()
  await openSection(page, 'C')
  await page.getByLabel('How many employees in total?').fill('4')
  await saveAnswers(page)
  await uploadDocument(page, 'SALARY_REGISTER', 'Salary register', register, { month: '2026-04' })
  await expect(page.getByTestId('doc-SALARY_REGISTER').getByTestId('document-file').last()).toContainText('salary-register-202604.csv')

  await page.getByRole('tab', { name: 'Payroll' }).click()
  await page.getByLabel('Month').fill('2026-04')
  await expect(page.getByTestId('ecr').getByRole('row').filter({ hasText: 'Asha Test' })).toContainText('₹1,250')
  await expect(page.getByTestId('esic').getByRole('row').filter({ hasText: 'Meena Sample' })).toContainText('₹407.00')
  await expect(page.getByText('Kiran Demo has EPF wages but no UAN, so is not in the ECR.')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Download ECR file' })).toBeVisible()
})
