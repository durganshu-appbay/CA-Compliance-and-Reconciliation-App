import { expect, test } from '@playwright/test'

// Settings, AI model (admin only). Runs after books.spec, which uses the server's model: nothing
// saved means the server's settings are in use. The key is invented; the page shows only its last
// four characters, and never puts the key back in the box.
test('an admin saves the AI model settings; the key is never shown', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Email').fill('admin@e2e.test')
  await page.getByLabel('Password').fill('e2e test password')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await page.getByRole('link', { name: 'AI model' }).click()

  await expect(page.getByTestId('ai-in-use')).toContainText("the server's own model settings are in use")
  await expect(page.getByRole('note')).toContainText('cannot be turned off')
  await page.getByRole('button', { name: 'Test connection' }).click()
  await expect(page.getByRole('status')).toContainText('The model e2e-fake-model answered')

  // http:// to another host is refused.
  await page.getByLabel('Provider', { exact: true }).fill('Invented provider')
  await page.getByLabel('Address', { exact: true }).fill('http://models.example.test')
  await page.getByLabel('Model', { exact: true }).fill('invented-model')
  await page.getByLabel('API key').fill('sk-invented-e2e-key-W3K9')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('must start with https://')).toBeVisible()

  await page.getByLabel('Address', { exact: true }).fill('https://models.example.test')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByTestId('ai-key-saved')).toContainText('Key saved (ends W3K9)')
  await expect(page.getByLabel('API key')).toHaveValue('')
  await expect(page.getByTestId('ai-in-use')).toContainText('The AI model is off')
  await expect(page.locator('body')).not.toContainText('sk-invented-e2e-key')

  // A changed address needs the key again.
  await page.getByLabel('Address', { exact: true }).fill('https://other.example.test')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('enter the API key again')).toBeVisible()
})

test('only an admin sees the AI model settings', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Email').fill('ca@e2e.test')
  await page.getByLabel('Password').fill('e2e test password')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('heading', { name: 'Companies' })).toBeVisible()
  await expect(page.getByRole('link', { name: 'AI model' })).toHaveCount(0)
  await page.goto('/settings/ai-model')
  await expect(page.getByText('only an admin can see or change the AI model settings')).toBeVisible()
})
