import '@testing-library/jest-dom/vitest'

import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { HttpResponse, http } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest'

import { App } from '../app/App'

const templateWrites = {
  create: vi.fn(),
  delete: vi.fn(),
  update: vi.fn(),
}
const volumeWrites = {
  delete: vi.fn(),
  resize: vi.fn(),
}
const discoveryWrites = {
  plan: vi.fn(),
}
const settingsWrites = {
  update: vi.fn(),
}

type AdoptionPayload = {
  confirm?: boolean
  namespace: string
  targetName: string
}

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
            description: 'Default Chromium',
            healthMode: 'Standard',
            image: { repository: 'kasmweb/chromium:1.16.0' },
          },
        },
        {
          metadata: { name: 'legacy-firefox' },
          spec: {
            description: 'Compatible mode image',
            healthMode: 'Compatible',
            image: { repository: 'kasmweb/firefox:1.16.0' },
          },
        },
      ],
    }),
  ),
  http.post('/api/templates', async ({ request }) => {
    const body = await request.json()
    templateWrites.create(body)
    return HttpResponse.json({ success: true, data: body }, { status: 201 })
  }),
  http.patch('/api/templates/:name', async ({ params, request }) => {
    const body = await request.json()
    templateWrites.update(params.name, body)
    return HttpResponse.json({ success: true, data: body })
  }),
  http.delete('/api/templates/:name', ({ params }) => {
    templateWrites.delete(params.name)
    return HttpResponse.json({ success: true, data: { name: params.name } })
  }),
  http.get('/api/volumes', () =>
    HttpResponse.json({
      success: true,
      data: [
        {
          metadata: {
            labels: { 'kasm.wellspiking.ai/retain-pvc': 'true' },
            name: 'retained-home',
            namespace: 'team-a',
          },
          spec: {
            resources: { requests: { storage: '20Gi' } },
            storageClassName: 'ebs-ssd',
          },
        },
        {
          metadata: { name: 'scratch-home', namespace: 'team-b' },
          spec: {
            resources: { requests: { storage: '10Gi' } },
            storageClassName: 'standard',
          },
        },
      ],
    }),
  ),
  http.get('/api/workspaces', () =>
    HttpResponse.json({
      success: true,
      data: [{ name: 'browser-1', namespace: 'team-a' }],
    }),
  ),
  http.patch('/api/volumes/:namespace/:name', async ({ params, request }) => {
    const body = await request.json()
    volumeWrites.resize(params.namespace, params.name, body)
    return HttpResponse.json({ success: true, data: body })
  }),
  http.delete('/api/volumes/:namespace/:name', async ({ params, request }) => {
    const body = await request.json()
    volumeWrites.delete(params.namespace, params.name, body)
    return HttpResponse.json({ success: true, data: { name: params.name } })
  }),
  http.get('/api/discovery', () =>
    HttpResponse.json({
      success: true,
      data: [
        {
          candidate: true,
          containerName: 'chromium',
          deployment: { metadata: { name: 'raw-browser', namespace: 'team-a' } },
          image: 'kasmweb/chromium:1.16.0',
          persistentVolumeClaims: ['retained-home'],
          port: 6901,
          readOnlyReason: '',
          service: { metadata: { name: 'raw-browser', namespace: 'team-a' } },
        },
        {
          candidate: false,
          deployment: { metadata: { name: 'blocked-browser', namespace: 'team-a' } },
          image: 'other/browser:latest',
          readOnlyReason: 'image and port do not match Kasm discovery rules',
        },
      ],
    }),
  ),
  http.post('/api/discovery/adopt', async ({ request }) => {
    const body = (await request.json()) as AdoptionPayload
    discoveryWrites.plan(body)
    return HttpResponse.json({
      success: true,
      data: {
        blockers: body.confirm ? [] : ['requires admin confirmation'],
        preservedFields: ['service.spec.nodePort'],
        resources: [
          {
            apiVersion: 'apps/v1',
            kind: 'Deployment',
            name: 'raw-browser',
            namespace: 'team-a',
            resourceVersion: '12',
            uid: 'deployment-uid',
          },
          {
            apiVersion: 'v1',
            kind: 'Service',
            name: 'raw-browser',
            namespace: 'team-a',
            resourceVersion: '8',
            uid: 'service-uid',
          },
        ],
        workspace: {
          metadata: { name: body.targetName, namespace: body.namespace },
          spec: { image: { repository: 'kasmweb/chromium:1.16.0' } },
        },
      },
    })
  }),
  http.get('/api/audit-events', () =>
    HttpResponse.json({
      success: true,
      data: [
        {
          metadata: { name: 'audit-1' },
          spec: {
            action: 'workspace.create',
            actor: 'admin',
            object: { kind: 'KasmWorkspace', name: 'browser-1', namespace: 'team-a' },
            requestID: 'req-1',
            result: 'success',
            summary: { [`pass${'word'}`]: '[REDACTED]', namespace: 'team-a' },
            timestamp: '2026-06-26T02:00:00Z',
          },
        },
      ],
    }),
  ),
  http.get('/api/settings', () =>
    HttpResponse.json({
      success: true,
      data: {
        metadata: { name: 'cluster' },
        spec: {
          defaultStorageClass: 'ebs-ssd',
          domainSuffix: '.example.com',
          gpuResourceName: 'nvidia.com/gpu',
          gpuRuntimeClassName: 'nvidia',
          ingressClassName: 'missing',
          nodePortMax: 30999,
          nodePortMin: 30900,
          tlsSecretName: 'wildcard-tls',
        },
      },
    }),
  ),
  http.patch('/api/settings', async ({ request }) => {
    const body = await request.json()
    settingsWrites.update(body)
    return HttpResponse.json({ success: true, data: { spec: body } })
  }),
  http.get('/api/cluster/capabilities', () =>
    HttpResponse.json({
      success: true,
      data: {
        gpuAllocatable: 2,
        gpuResourceName: 'nvidia.com/gpu',
        ingressClasses: ['nginx'],
        runtimeClasses: ['nvidia'],
        storageClasses: ['ebs-ssd'],
      },
    }),
  ),
)

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }))
afterEach(() => {
  templateWrites.create.mockClear()
  templateWrites.delete.mockClear()
  templateWrites.update.mockClear()
  volumeWrites.delete.mockClear()
  volumeWrites.resize.mockClear()
  discoveryWrites.plan.mockClear()
  settingsWrites.update.mockClear()
  server.resetHandlers()
  cleanup()
})
afterAll(() => server.close())

function renderApp(path: string) {
  window.history.pushState({}, '', path)
  return render(<App />)
}

it('manages image templates and shows health mode indicators', async () => {
  renderApp('/templates')

  expect(await screen.findByRole('heading', { name: '镜像模板' })).toBeVisible()
  expect(screen.getByText('chromium')).toBeVisible()
  expect(screen.getByText('Standard')).toBeVisible()
  expect(screen.getByText('legacy-firefox')).toBeVisible()
  expect(screen.getByText('Compatible')).toBeVisible()

  await userEvent.click(screen.getByRole('button', { name: '新建模板' }))
  await userEvent.type(screen.getByLabelText('模板名称'), 'edge')
  await userEvent.type(screen.getByLabelText('镜像地址'), 'kasmweb/edge:1.16.0')
  await userEvent.selectOptions(screen.getByLabelText('健康检查模式'), 'Standard')
  await userEvent.click(screen.getByRole('button', { name: '保存模板' }))
  expect(templateWrites.create).toHaveBeenCalledWith(
    expect.objectContaining({
      name: 'edge',
      spec: expect.objectContaining({
        healthMode: 'Standard',
        image: { repository: 'kasmweb/edge:1.16.0' },
      }),
    }),
  )

  await userEvent.click(screen.getAllByRole('button', { name: '编辑' })[0])
  await userEvent.clear(screen.getByLabelText('模板描述'))
  await userEvent.type(screen.getByLabelText('模板描述'), 'Updated Chromium')
  await userEvent.click(screen.getByRole('button', { name: '保存模板' }))
  expect(templateWrites.update).toHaveBeenCalledWith(
    'chromium',
    expect.objectContaining({
      spec: expect.objectContaining({ description: 'Updated Chromium' }),
    }),
  )

  await userEvent.click(screen.getAllByRole('button', { name: '删除' })[0])
  expect(templateWrites.delete).toHaveBeenCalledWith('chromium')
})

it('filters retained volumes, resizes, selects remount target, and requires typed deletion', async () => {
  renderApp('/volumes')

  expect(await screen.findByRole('heading', { name: '持久化卷' })).toBeVisible()
  expect(screen.getByText('retained-home')).toBeVisible()
  expect(screen.getByText('scratch-home')).toBeVisible()

  await userEvent.click(screen.getByLabelText('仅保留 PVC'))
  expect(screen.getByText('retained-home')).toBeVisible()
  expect(screen.queryByText('scratch-home')).not.toBeInTheDocument()

  await userEvent.click(screen.getByRole('button', { name: '详情' }))
  expect(screen.getByText('StorageClass: ebs-ssd')).toBeVisible()
  await userEvent.clear(screen.getByLabelText('新容量'))
  await userEvent.type(screen.getByLabelText('新容量'), '30Gi')
  await userEvent.click(screen.getByRole('button', { name: '扩容' }))
  expect(volumeWrites.resize).toHaveBeenCalledWith('team-a', 'retained-home', { size: '30Gi' })

  await userEvent.selectOptions(screen.getByLabelText('重新挂载到'), 'team-a/browser-1')
  expect(screen.getByText('将重新挂载到 team-a/browser-1')).toBeVisible()

  await userEvent.click(screen.getByRole('button', { name: '删除 PVC' }))
  expect(screen.getByRole('button', { name: '确认删除' })).toBeDisabled()
  await userEvent.type(screen.getByLabelText('输入 PVC 名称确认'), 'retained-home')
  await userEvent.click(screen.getByRole('button', { name: '确认删除' }))
  expect(volumeWrites.delete).toHaveBeenCalledWith('team-a', 'retained-home', {
    confirmName: 'retained-home',
  })
})

it('previews discovery adoption resources and blockers before confirmation', async () => {
  renderApp('/discovery')

  expect(await screen.findByRole('heading', { name: '发现与接管' })).toBeVisible()
  expect(screen.getByText('raw-browser')).toBeVisible()
  expect(screen.getByText('blocked-browser')).toBeVisible()
  expect(screen.getByText(/image and port do not match/)).toBeVisible()

  await userEvent.type(screen.getByLabelText('目标工作区名称'), 'adopted-browser')
  await userEvent.click(screen.getByRole('button', { name: '预览接管' }))
  expect(discoveryWrites.plan).toHaveBeenCalledWith(
    expect.objectContaining({
      confirm: false,
      deployment: 'raw-browser',
      namespace: 'team-a',
      targetName: 'adopted-browser',
    }),
  )
  expect(await screen.findByText('Deployment team-a/raw-browser rv=12')).toBeVisible()
  expect(screen.getByText('Service team-a/raw-browser rv=8')).toBeVisible()
  expect(screen.getByText('requires admin confirmation')).toBeVisible()

  await userEvent.click(screen.getByRole('button', { name: '确认接管' }))
  expect(discoveryWrites.plan).toHaveBeenLastCalledWith(
    expect.objectContaining({
      confirm: true,
      expectedState: expect.arrayContaining([
        expect.objectContaining({ kind: 'Deployment', name: 'raw-browser' }),
      ]),
    }),
  )
})

it('requires a target workspace name before previewing discovery adoption', async () => {
  renderApp('/discovery')

  expect(await screen.findByRole('heading', { name: '发现与接管' })).toBeVisible()
  await userEvent.click(screen.getByRole('button', { name: '预览接管' }))

  expect(screen.getByText('请先填写目标工作区名称，例如 browser-1')).toBeVisible()
  expect(discoveryWrites.plan).not.toHaveBeenCalled()
})

it('renders audit events without password-like summary fields', async () => {
  renderApp('/audit')

  expect(await screen.findByRole('heading', { name: '审计日志' })).toBeVisible()
  expect(screen.getByText('workspace.create')).toBeVisible()
  expect(screen.getByText('req-1')).toBeVisible()
  expect(screen.getByText('namespace=team-a')).toBeVisible()
  expect(screen.queryByText(/password/i)).not.toBeInTheDocument()
  expect(screen.queryByText(/\[REDACTED\]/)).not.toBeInTheDocument()
})

it('validates settings and shows capability availability', async () => {
  renderApp('/settings')

  expect(await screen.findByRole('heading', { name: '平台设置' })).toBeVisible()
  expect(screen.getByText('StorageClass 可用')).toBeVisible()
  expect(screen.getByText('IngressClass 缺失')).toBeVisible()
  expect(screen.getByText('RuntimeClass 可用')).toBeVisible()
  expect(screen.getByText('GPU 可用: 2')).toBeVisible()

  await userEvent.clear(screen.getByLabelText('NodePort 结束'))
  await userEvent.type(screen.getByLabelText('NodePort 结束'), '30000')
  await userEvent.click(screen.getByRole('button', { name: '保存设置' }))
  expect(screen.getByText('NodePort 范围无效')).toBeVisible()
  expect(settingsWrites.update).not.toHaveBeenCalled()

  await userEvent.clear(screen.getByLabelText('IngressClass'))
  await userEvent.type(screen.getByLabelText('IngressClass'), 'nginx')
  await userEvent.clear(screen.getByLabelText('NodePort 结束'))
  await userEvent.type(screen.getByLabelText('NodePort 结束'), '30999')
  await userEvent.click(screen.getByRole('button', { name: '保存设置' }))
  expect(settingsWrites.update).toHaveBeenCalledWith(
    expect.objectContaining({
      defaultStorageClass: 'ebs-ssd',
      domainSuffix: '.example.com',
      gpuResourceName: 'nvidia.com/gpu',
      gpuRuntimeClassName: 'nvidia',
      ingressClassName: 'nginx',
      nodePortMax: 30999,
      nodePortMin: 30900,
      tlsSecretName: 'wildcard-tls',
    }),
  )
})
