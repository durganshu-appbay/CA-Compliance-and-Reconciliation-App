import { type Page, expect } from '@playwright/test'

// signIn logs in as the test CA created by tools/e2eserver.
export async function signIn(page: Page) {
  await page.goto('/')
  await page.getByLabel('Email').fill('ca@e2e.test')
  await page.getByLabel('Password').fill('e2e test password')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('heading', { name: 'Companies' })).toBeVisible()
}
