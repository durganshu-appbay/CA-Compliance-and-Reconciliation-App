import path from 'node:path'
import { expect, test } from '@playwright/test'
import { addCompany, openSection, saveAnswers, signIn, uploadDocument } from './helpers'

// Invented employees (internal/payroll/testdata).
const repo = path.resolve(import.meta.dirname, '..', '..')
const register = path.join(repo, 'internal/payroll/testdata/salary-register-202604.csv')
const template = path.join(repo, 'internal/payroll/testdata/esic-template-invented.xlsx')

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

  // What the portal said about the ECR: a rejection needs the portal's message.
  const ecrResult = page.getByTestId('portal-result-ecr')
  await ecrResult.getByRole('button', { name: 'Rejected' }).click()
  await expect(ecrResult.getByRole('alert')).toContainText('Write what the portal said.')
  await ecrResult.getByLabel("Portal's message for the ECR").fill('Invented: UAN not linked')
  await ecrResult.getByRole('button', { name: 'Rejected' }).click()
  await expect(ecrResult).toContainText('Rejected: Invented: UAN not linked')

  // The ESIC portal's blank template (invented): its columns are matched once, then a copy is filled.
  const esic = page.getByTestId('esic-template')
  await esic.getByLabel('Upload the ESIC template').setInputFiles(template)
  await expect(esic).toContainText('Check which column is which')
  await expect(page.getByRole('link', { name: /Download the filled ESIC template|Download ESIC file/ })).toHaveCount(0)
  await expect(esic.getByLabel('Field for column IP Number (10 Digits)')).toHaveValue('ip')
  await esic.getByRole('button', { name: 'Confirm the columns' }).click()
  await expect(esic).toContainText('Columns confirmed by E2E Test CA')
  await expect(page.getByRole('link', { name: 'Download the filled ESIC template' })).toBeVisible()
})
