import { expect, type Page, test } from '../../../web/node_modules/@playwright/test'

const adminUsername = process.env.KASM_E2E_ADMIN_USERNAME ?? 'admin'
const adminSecret = process.env.KASM_E2E_ADMIN_SECRET ?? ''
const fixtureDeployment = process.env.KASM_E2E_ADOPTION_DEPLOYMENT ?? 'fixture-kasm'
const targetName = process.env.KASM_E2E_ADOPTION_TARGET ?? fixtureDeployment

test.beforeEach(async ({ page }) => {
  await login(page)
})

test('adopts a discovered Kasm-like Deployment only after preview confirmation', async ({ page }) => {
  await page.goto('/discovery')

  await expect(page.getByRole('heading', { name: '发现与接管' })).toBeVisible()
  await page.getByLabel('目标工作区名称').fill(targetName)

  const row = page.getByRole('row').filter({ hasText: fixtureDeployment })
  await expect(row).toContainText('可接管', { timeout: 60_000 })
  await row.getByRole('button', { name: '预览接管' }).click()

  await expect(page.getByRole('heading', { name: '接管计划' })).toBeVisible()
  await expect(page.getByText(/Deployment/)).toBeVisible()
  await expect(page.getByRole('button', { name: '确认接管' })).toBeEnabled()

  await page.getByRole('button', { name: '确认接管' }).click()
  await page.getByRole('link', { name: '工作区' }).click()
  await expect(page.getByRole('link', { name: targetName })).toBeVisible({ timeout: 60_000 })
})

async function login(page: Page) {
  expect(adminSecret, 'Set KASM_E2E_ADMIN_SECRET for browser E2E login').not.toHaveLength(0)
  await page.goto('/login')
  await page.getByLabel('用户名').fill(adminUsername)
  await page.getByLabel('密码').fill(adminSecret)
  await page.getByRole('button', { name: '登录' }).click()
  await expect(page.getByText('全局 Kasm 资源')).toBeVisible()
}
