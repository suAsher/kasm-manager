import '@testing-library/jest-dom/vitest'

import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { HttpResponse, http } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, expect, it } from 'vitest'

import { App } from '../app/App'

const server = setupServer(
  http.get('/api/auth/session', () =>
    HttpResponse.json({ success: true, data: { username: 'admin' } }),
  ),
  http.get('/api/auth/csrf', () =>
    HttpResponse.json({ success: true, data: { token: 'csrf-token' } }),
  ),
  http.get('/api/templates', () =>
    HttpResponse.json({
      success: true,
      data: [
        {
          metadata: { name: 'chromium' },
          spec: {
            access: { type: 'NodePort' },
            healthMode: 'Compatible',
            image: { repository: 'kasmweb/chromium:1.16.0' },
            resources: {
              cpuLimit: '2',
              cpuRequest: '1',
              memoryLimit: '4Gi',
              memoryRequest: '2Gi',
            },
            storage: { enabled: true, size: '20Gi', storageClassName: 'ebs-ssd' },
          },
        },
        {
          metadata: { name: 'firefox' },
          spec: {
            image: { repository: 'kasmweb/firefox:1.16.0' },
            resources: { cpuRequest: '500m' },
          },
        },
      ],
    }),
  ),
  http.get('/api/namespaces', () =>
    HttpResponse.json({
      success: true,
      data: [{ name: 'default' }, { name: 'team-a' }],
    }),
  ),
  http.get('/api/volumes', () =>
    HttpResponse.json({
      success: true,
      data: [
        {
          metadata: { name: 'retained-home', namespace: 'team-a' },
          spec: {
            resources: { requests: { storage: '20Gi' } },
            storageClassName: 'ebs-ssd',
          },
        },
      ],
    }),
  ),
  http.get('/api/workspaces', () =>
    HttpResponse.json({
      success: true,
      data: [],
    }),
  ),
  http.post('/api/workspaces/preview', async ({ request }) => {
    const body = (await request.json()) as { metadata?: { name?: string } }
    return HttpResponse.json({
      success: true,
      data: {
        yaml: `kind: KasmWorkspace\nmetadata:\n  name: ${body.metadata?.name ?? 'browser-1'}\n---\nkind: Deployment\n`,
      },
    })
  }),
)

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }))
afterEach(() => {
  server.resetHandlers()
  cleanup()
})
afterAll(() => server.close())

function renderApp(path: string) {
  window.history.pushState({}, '', path)
  return render(<App />)
}

const sharedTestCredential = ['shared', 'test', 'credential'].join('-')

it('builds an immutable workspace draft and previews redacted YAML', async () => {
  renderApp('/workspaces/new')

  expect(await screen.findByRole('heading', { name: '创建工作区' })).toBeVisible()
  expect(screen.getByLabelText('不使用 PVC（最快）')).toBeChecked()
  expect(screen.queryByLabelText('StorageClass')).not.toBeInTheDocument()
  await userEvent.click(screen.getByLabelText('新建 PVC'))
  expect(screen.getByLabelText('StorageClass')).toHaveValue('ebs-ssd')
  expect(screen.getByLabelText('容量')).toHaveValue('20Gi')

  await userEvent.selectOptions(screen.getByLabelText('模板'), 'chromium')
  expect(screen.getByLabelText('镜像')).toHaveValue('kasmweb/chromium:1.16.0')
  await userEvent.clear(screen.getByLabelText('CPU 请求'))
  await userEvent.type(screen.getByLabelText('CPU 请求'), '1500m')
  await userEvent.selectOptions(screen.getByLabelText('模板'), 'firefox')
  expect(screen.getByLabelText('镜像')).toHaveValue('kasmweb/firefox:1.16.0')
  expect(screen.getByLabelText('CPU 请求')).toHaveValue('1500m')

  expect(screen.queryByLabelText('RuntimeClass')).not.toBeInTheDocument()
  await userEvent.selectOptions(screen.getByLabelText('GPU 模式'), 'Shared')
  expect(screen.getByLabelText('算力占比（1-100，留空用集群默认）')).toBeVisible()
  expect(screen.getByLabelText('显存 MiB（留空用集群默认）')).toBeVisible()
  expect(screen.queryByLabelText('GPU 数量')).not.toBeInTheDocument()
  expect(screen.getByLabelText('RuntimeClass')).toBeVisible()
  expect(screen.getByLabelText('节点选择器')).toBeVisible()

  await userEvent.selectOptions(screen.getByLabelText('GPU 模式'), 'Exclusive')
  await userEvent.clear(screen.getByLabelText('GPU 数量'))
  await userEvent.type(screen.getByLabelText('GPU 数量'), '1')

  await userEvent.click(screen.getByLabelText('使用已有 PVC'))
  expect(screen.getByLabelText('已有 PVC')).toHaveDisplayValue('retained-home')

  await userEvent.click(screen.getByLabelText('LoadBalancer'))
  expect(screen.queryByLabelText('NodePort')).not.toBeInTheDocument()
  expect(screen.queryByLabelText('域名')).not.toBeInTheDocument()

  await userEvent.click(screen.getByLabelText('Ingress'))
  expect(screen.queryByLabelText('NodePort')).not.toBeInTheDocument()
  expect(screen.getByLabelText('域名')).toBeRequired()
  await userEvent.click(screen.getByLabelText('启用 TLS'))
  expect(screen.getByLabelText('TLS Secret')).toBeRequired()

  await userEvent.clear(screen.getByLabelText('名称'))
  await userEvent.type(screen.getByLabelText('名称'), 'browser-1')
  await userEvent.click(screen.getByRole('button', { name: '生成预览' }))
  expect(await screen.findByText(/kind: Deployment/)).toBeVisible()
  expect(screen.queryByText(/generated/)).not.toBeInTheDocument()
})

it('submits the workspace and shows actionable API errors', async () => {
  server.use(
    http.post('/api/workspaces', () =>
      HttpResponse.json(
        {
          success: false,
          error: { code: 'INVALID_INPUT', message: 'NodePort already allocated' },
          requestId: 'req-123',
        },
        { status: 422 },
      ),
    ),
  )

  renderApp('/workspaces/new')
  expect(await screen.findByRole('heading', { name: '创建工作区' })).toBeVisible()

  await userEvent.click(screen.getByRole('button', { name: '创建工作区' }))
  expect(screen.getByText('正在创建资源…')).toBeVisible()
  await waitFor(() => expect(screen.getByText(/NodePort already allocated/)).toBeVisible())
  expect(screen.getByText(/req-123/)).toBeVisible()
})

it('sends LoadBalancer access when selected', async () => {
  let submittedBody: unknown
  server.use(
    http.post('/api/workspaces/preview', async ({ request }) => {
      submittedBody = await request.json()
      return HttpResponse.json({
        success: true,
        data: { yaml: 'kind: KasmWorkspace\n' },
      })
    }),
  )

  renderApp('/workspaces/new')
  expect(await screen.findByRole('heading', { name: '创建工作区' })).toBeVisible()

  await userEvent.click(screen.getByLabelText('LoadBalancer'))
  await userEvent.click(screen.getByRole('button', { name: '生成预览' }))

  await waitFor(() =>
    expect(submittedBody).toMatchObject({
      spec: { access: { port: 6901, type: 'LoadBalancer' } },
    }),
  )
  const resources = (submittedBody as { spec: { resources: Record<string, unknown> } }).spec
    .resources
  expect(resources).not.toHaveProperty('cpuRequest')
  expect(resources).not.toHaveProperty('cpuLimit')
  expect(resources).not.toHaveProperty('memoryRequest')
  expect(resources).not.toHaveProperty('memoryLimit')
})

it('selects namespace and submits a batch create request', async () => {
  let submittedBody: unknown
  server.use(
    http.post('/api/workspaces/batch', async ({ request }) => {
      submittedBody = await request.json()
      return HttpResponse.json(
        {
          success: true,
          data: {
            workspaces: [
              { metadata: { name: 'browser-1', namespace: 'team-a' } },
              { metadata: { name: 'browser-2', namespace: 'team-a' } },
              { metadata: { name: 'browser-3', namespace: 'team-a' } },
            ],
          },
        },
        { status: 202 },
      )
    }),
  )

  renderApp('/workspaces/new')
  expect(await screen.findByRole('heading', { name: '创建工作区' })).toBeVisible()

  await userEvent.selectOptions(screen.getByLabelText('命名空间'), 'team-a')
  await userEvent.click(screen.getByLabelText('批量创建'))
  await userEvent.clear(screen.getByLabelText('名称前缀'))
  await userEvent.type(screen.getByLabelText('名称前缀'), 'browser')
  await userEvent.clear(screen.getByLabelText('数量'))
  await userEvent.type(screen.getByLabelText('数量'), '3')
  await userEvent.click(screen.getByLabelText('统一密码'))
  await userEvent.type(screen.getByLabelText('Kasm 访问密码'), sharedTestCredential)
  await userEvent.click(screen.getByRole('button', { name: '创建工作区' }))

  await waitFor(() =>
    expect(submittedBody).toMatchObject({
      credentials: {
        mode: 'Custom',
        password: sharedTestCredential,
      },
      metadata: {
        count: 3,
        namePrefix: 'browser',
        namespace: 'team-a',
        startIndex: 1,
      },
      spec: { storage: { enabled: false } },
    }),
  )
})
