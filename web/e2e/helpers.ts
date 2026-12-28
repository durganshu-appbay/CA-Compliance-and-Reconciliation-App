import { type Page, expect } from '@playwright/test'

// signIn logs in as the test CA created by tools/e2eserver.
export async function signIn(page: Page) {
  await page.goto('/')
  await page.getByLabel('Email').fill('ca@e2e.test')
  await page.getByLabel('Password').fill('e2e test password')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('heading', { name: 'Companies' })).toBeVisible()
}

// addCompany opens the "Add company" dialog, fills it in and adds the company.
export async function addCompany(page: Page, legalName: string, pan: string, gstins = '') {
  await page.getByRole('button', { name: 'Add company' }).click()
  const dialog = page.getByRole('dialog', { name: 'New company' })
  await dialog.getByLabel('Legal name').fill(legalName)
  await dialog.getByLabel('PAN').fill(pan)
  if (gstins) await dialog.getByLabel('GSTINs (if registered)').fill(gstins)
  await dialog.getByRole('button', { name: 'Add company' }).click()
  await expect(page.getByRole('heading', { name: legalName })).toBeVisible()
}

// openSection shows one section of the onboarding questions, e.g. openSection(page, 'F').
export async function openSection(page: Page, letter: string) {
  await page.getByRole('navigation', { name: 'Sections' }).getByRole('button', { name: new RegExp(`^${letter}\\. `) }).click()
}

// answerYesNo clicks Yes or No for a question.
export async function answerYesNo(page: Page, question: string, answer: 'Yes' | 'No') {
  await page.getByRole('group', { name: question }).getByRole('button', { name: answer }).click()
}

// saveAnswers clicks Save on the onboarding questions and waits for the answers to be saved.
export async function saveAnswers(page: Page) {
  await page.getByRole('button', { name: 'Save', exact: true }).click()
  await expect(page.getByText('unsaved answer')).toHaveCount(0)
  await expect(page.getByRole('status').filter({ hasText: 'Saved' }).first()).toBeVisible()
}

// syncBooks opens the company's Books tab, links the fake Tally's company if it is not linked
// yet, and runs a full sync of 2026-27 if that year has not been synced.
export async function syncBooks(page: Page) {
  await page.getByRole('tab', { name: 'Books' }).click()
  const connect = page.getByRole('button', { name: 'Find companies open in Tally' })
  const linked = page.getByText('Linked to Test Softworks Pvt Ltd')
  await expect(connect.or(linked)).toBeVisible()
  if (await connect.isVisible()) {
    await connect.click()
    await page.getByLabel('Test Softworks Pvt Ltd').check()
    await page.getByRole('button', { name: 'Link this company' }).click()
    await expect(linked).toBeVisible()
  }
  const notSynced = page.getByText('2026-27 has not been synced yet.')
  if (await notSynced.isVisible()) {
    await page.getByRole('button', { name: 'Full sync' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Synced 2026-27' })).toBeVisible()
  }
}
