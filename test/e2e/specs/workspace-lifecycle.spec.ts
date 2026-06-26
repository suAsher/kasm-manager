import { expect, type Page, test } from '../../../web/node_modules/@playwright/test'

const adminUsername = process.env.KASM_E2E_ADMIN_USERNAME ?? 'admin'
const adminSecret = process.env.KASM_E2E_ADMIN_SECRET ?? ''
const fakeKasmImage = process.env.KASM_E2E_KASM_IMAGE ?? 'kasm/fake:dev'
const storageClass = process.env.KASM_E2E_STORAGE_CLASS ?? 'standard'
const namespace = process.env.KASM_E2E_NAMESPACE ?? 'kasm-e2e'

test.beforeEach(async ({ page }) => {
  await login(page)
})

test('creates, stops, starts, restarts and deletes while retaining PVC', async ({ page }) => {
  const name = uniqueName('browser')

  await createWorkspace(page, {
    name,
    namespace,
    storageClass,
  })

  await expect(page.getByRole('heading', { name })).toBeVisible()
  await expect(page.getByText('Running')).toBeVisible({ timeout: 120_000 })

  await page.getByRole('button', { name: '停止' }).click()
  await expect(page.getByText('Stopped')).toBeVisible({ timeout: 120_000 })

  await page.getByRole('button', { name: '启动' }).click()
  await expect(page.getByText('Running')).toBeVisible({ timeout: 120_000 })

  await page.getByRole('button', { name: '重启' }).click()
  await expect(page.getByText(/Running|Pending/)).toBeVisible({ timeout: 120_000 })

  await deleteWorkspaceKeepingPVC(page, name)

  await page.getByRole('link', { name: '持久化卷' }).click()
  await expect(page.getByText(`${name}-data`)).toBeVisible({ timeout: 60_000 })
})

test('renders Ingress YAML with TLS before creating resources', async ({ page }) => {
  const name = uniqueName('ingress')

  await page.goto('/workspaces/new')
  await fillCommonWorkspaceFields(page, {
    name,
    namespace,
    storageClass,
  })

  await page.getByLabel('Ingress').click()
  await page.getByLabel('域名').fill(`${name}.e2e.example.test`)
  await page.getByLabel('启用 TLS').check()
  await page.getByLabel('TLS Secret').fill(`${name}-tls`)
  await page.getByRole('button', { name: '生成预览' }).click()

  const preview = page.locator('.yaml-preview')
  await expect(preview).toContainText('kind: Ingress')
  await expect(preview).toContainText(`host: ${name}.e2e.example.test`)
  await expect(preview).toContainText(`secretName: ${name}-tls`)
})

test('reveals and resets credentials without keeping the stale value on screen', async ({ page }) => {
  const name = uniqueName('creds')

  await createWorkspace(page, {
    name,
    namespace,
    storageClass,
  })

  await expect(page.getByText('Running')).toBeVisible({ timeout: 120_000 })
  await page.getByRole('tab', { name: '访问与凭据' }).click()
  await expect(page.getByText('••••••••')).toBeVisible()

  await page.getByRole('button', { name: '显示凭据' }).click()
  const revealedBefore = await currentCredentialLine(page)
  expect(revealedBefore).not.toContain('••••••••')

  await page.getByRole('button', { name: '重置密码' }).click()
  await expect(page.getByText('••••••••')).toBeVisible({ timeout: 60_000 })
  await expect(page.getByText(revealedBefore)).toHaveCount(0)

  await page.getByRole('button', { name: '显示凭据' }).click()
  const revealedAfter = await currentCredentialLine(page)
  expect(revealedAfter).not.toEqual(revealedBefore)
})

test('reuses a retained PVC for a replacement workspace', async ({ page }) => {
  const original = uniqueName('reuse')
  const replacement = `${original}-next`

  await createWorkspace(page, {
    name: original,
    namespace,
    storageClass,
  })
  await expect(page.getByText('Running')).toBeVisible({ timeout: 120_000 })
  await deleteWorkspaceKeepingPVC(page, original)

  await page.goto('/workspaces/new')
  await fillCommonWorkspaceFields(page, {
    name: replacement,
    namespace,
    storageClass,
  })
  await page.getByLabel('使用已有 PVC').click()
  await expect(page.getByLabel('已有 PVC')).toContainText(`${original}-data`, {
    timeout: 60_000,
  })
  await page.getByLabel('已有 PVC').selectOption(`${original}-data`)
  await page.getByRole('button', { name: '创建工作区' }).click()

  await expect(page.getByRole('heading', { name: replacement })).toBeVisible({ timeout: 60_000 })
  await page.getByRole('tab', { name: 'PVC' }).click()
  await expect(page.getByText(`${original}-data`)).toBeVisible({ timeout: 60_000 })
})

async function login(page: Page) {
  expect(adminSecret, 'Set KASM_E2E_ADMIN_SECRET for browser E2E login').not.toHaveLength(0)
  await page.goto('/login')
  await page.getByLabel('用户名').fill(adminUsername)
  await page.getByLabel('密码').fill(adminSecret)
  await page.getByRole('button', { name: '登录' }).click()
  await expect(page.getByText('全局 Kasm 资源')).toBeVisible()
}

async function createWorkspace(
  page: Page,
  options: {
    name: string
    namespace: string
    storageClass: string
  },
) {
  await page.goto('/workspaces/new')
  await fillCommonWorkspaceFields(page, options)
  await page.getByRole('button', { name: '创建工作区' }).click()
  await expect(page.getByRole('heading', { name: options.name })).toBeVisible({ timeout: 60_000 })
}

async function fillCommonWorkspaceFields(
  page: Page,
  options: {
    name: string
    namespace: string
    storageClass: string
  },
) {
  await expect(page.getByRole('heading', { name: '创建工作区' })).toBeVisible()
  await page.getByLabel('名称').fill(options.name)
  await page.getByLabel('命名空间').fill(options.namespace)
  await page.getByLabel('镜像').fill(fakeKasmImage)
  await page.getByLabel('CPU 请求').fill('250m')
  await page.getByLabel('内存请求').fill('512Mi')
  await page.getByLabel('StorageClass').fill(options.storageClass)
  await page.getByLabel('容量').fill('1Gi')
}

async function deleteWorkspaceKeepingPVC(page: Page, name: string) {
  await expect(page.getByRole('heading', { name })).toBeVisible()
  await page.getByRole('button', { name: '删除' }).click()
  await expect(page.getByText('PVC 将保留')).toBeVisible()
  await page.getByRole('dialog').getByRole('button', { name: '确认' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0, { timeout: 60_000 })
}

async function currentCredentialLine(page: Page) {
  const line = page.locator('.credential-card').getByText(/^密码：/)
  await expect(line).toBeVisible()
  return line.innerText()
}

function uniqueName(prefix: string) {
  return `e2e-${prefix}-${Date.now().toString(36)}`
}
