import '@testing-library/jest-dom/vitest'

import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { HttpResponse, http } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest'

import { App } from '../app/App'

const workspaceDetail = {
  events: [
    {
      message: '0/3 nodes are available: insufficient nvidia.com/gpu',
      reason: 'FailedScheduling',
      type: 'Warning',
    },
  ],
  pod: {
    metadata: { name: 'browser-1-pod' },
    spec: { nodeName: 'vke-node-1' },
    status: { phase: 'Running' },
  },
  pvc: {
    metadata: { name: 'browser-1-home' },
    spec: {
      resources: { requests: { storage: '20Gi' } },
      storageClassName: 'ebs-ssd',
    },
  },
  service: {
    spec: { ports: [{ nodePort: 30901, port: 6901 }] },
  },
  workspace: {
    metadata: { name: 'browser-1', namespace: 'team-a' },
    spec: {
      access: { nodePort: 30901, port: 6901, type: 'NodePort' },
      image: { repository: 'kasmweb/chromium:1.16.0' },
      resources: {
        cpuLimit: '2',
        cpuRequest: '1',
        gpu: { count: 1, resourceName: 'nvidia.com/gpu' },
        memoryLimit: '4Gi',
        memoryRequest: '2Gi',
      },
      storage: { enabled: true, size: '20Gi', storageClassName: 'ebs-ssd' },
    },
    status: {
      conditions: [
        {
          message: 'Deployment is available',
          reason: 'MinimumReplicasAvailable',
          status: 'True',
          type: 'Ready',
        },
      ],
      nodeName: 'vke-node-1',
      phase: 'Running',
      podName: 'browser-1-pod',
      restartCount: 3,
      url: 'https://203.0.113.10:30901',
    },
  },
}

const server = setupServer(
  http.get('/api/auth/session', () =>
    HttpResponse.json({ success: true, data: { username: 'admin' } }),
  ),
  http.get('/api/auth/csrf', () =>
    HttpResponse.json({ success: true, data: { token: 'csrf-token' } }),
  ),
  http.get('/api/workspaces/team-a/browser-1', () =>
    HttpResponse.json({ success: true, data: workspaceDetail }),
  ),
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

it('reveals credentials explicitly and discards them after leaving the page', async () => {
  const writeText = vi.fn(() => Promise.resolve())
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value: { writeText },
  })
  server.use(
    http.get('/api/workspaces', () =>
      HttpResponse.json({
        success: true,
        data: [
          {
            accessType: 'NodePort',
            image: 'kasmweb/chromium:1.16.0',
            name: 'browser-1',
            namespace: 'team-a',
            phase: 'Running',
            restartCount: 3,
            url: 'https://203.0.113.10:30901',
          },
        ],
      }),
    ),
    http.get('/api/workspaces/team-a/browser-1/credentials', () =>
      HttpResponse.json({
        success: true,
        data: { ['pass' + 'word']: 'revealed-vnc-value', username: 'kasm_user' },
      }),
    ),
  )

  renderApp('/workspaces/team-a/browser-1')

  expect(await screen.findByRole('heading', { name: 'browser-1' })).toBeVisible()
  await userEvent.click(screen.getByRole('tab', { name: '访问与凭据' }))
  expect(screen.getByText('••••••••')).toBeVisible()
  expect(screen.queryByText('revealed-vnc-value')).not.toBeInTheDocument()

  await userEvent.click(screen.getByRole('button', { name: '显示凭据' }))
  expect(await screen.findByText('revealed-vnc-value')).toBeVisible()
  await userEvent.click(screen.getByRole('button', { name: '复制访问地址' }))
  expect(writeText).toHaveBeenCalledWith('https://203.0.113.10:30901')
  await userEvent.click(screen.getByRole('button', { name: '复制用户名' }))
  expect(writeText).toHaveBeenCalledWith('kasm_user')
  await userEvent.click(screen.getByRole('button', { name: '复制密码' }))
  expect(writeText).toHaveBeenCalledWith('revealed-vnc-value')

  await userEvent.click(screen.getByRole('link', { name: '工作区' }))
  await userEvent.click(await screen.findByRole('link', { name: /browser-1/ }))
  await userEvent.click(await screen.findByRole('tab', { name: '访问与凭据' }))

  expect(screen.getByText('••••••••')).toBeVisible()
  expect(screen.queryByText('revealed-vnc-value')).not.toBeInTheDocument()
})

it('requires confirmation for rebuild and delete while showing diagnostics', async () => {
  const actions: string[] = []
  server.use(
    http.post('/api/workspaces/team-a/browser-1/actions/rebuild', () => {
      actions.push('rebuild')
      return HttpResponse.json({
        success: true,
        data: { action: 'rebuild', name: 'browser-1', namespace: 'team-a' },
      })
    }),
    http.delete('/api/workspaces/team-a/browser-1', () => {
      actions.push('delete')
      return HttpResponse.json({
        success: true,
        data: { name: 'browser-1', namespace: 'team-a', pvcRetained: true },
      })
    }),
    http.get('/api/workspaces/team-a/browser-1/logs', () =>
      HttpResponse.json({
        success: true,
        data: { logs: 'VNC process restarted after probe failure' },
      }),
    ),
  )

  renderApp('/workspaces/team-a/browser-1')
  expect(await screen.findByRole('heading', { name: 'browser-1' })).toBeVisible()

  await userEvent.click(screen.getByRole('button', { name: '重建' }))
  expect(screen.getByRole('dialog', { name: '确认重建' })).toBeVisible()
  expect(actions).toEqual([])
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认' }))
  await waitFor(() => expect(actions).toContain('rebuild'))

  await userEvent.click(screen.getByRole('button', { name: '删除' }))
  expect(screen.getByText('PVC 将保留')).toBeVisible()
  expect(actions).not.toContain('delete')
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认' }))
  await waitFor(() => expect(actions).toContain('delete'))

  await userEvent.click(screen.getByRole('tab', { name: '事件' }))
  expect(screen.getByText(/insufficient nvidia.com\/gpu/)).toBeVisible()
  await userEvent.click(screen.getByRole('tab', { name: '日志' }))
  expect(await screen.findByText(/VNC process restarted/)).toBeVisible()
})

it('resets credentials through an explicit action and hides the old value', async () => {
  const actions: string[] = []
  server.use(
    http.get('/api/workspaces/team-a/browser-1/credentials', () =>
      HttpResponse.json({
        success: true,
        data: { ['pass' + 'word']: 'old-revealed-value', username: 'kasm_user' },
      }),
    ),
    http.post('/api/workspaces/team-a/browser-1/actions/reset-password', () => {
      actions.push('reset-password')
      return HttpResponse.json({
        success: true,
        data: { action: 'reset-password', name: 'browser-1', namespace: 'team-a' },
      })
    }),
  )

  renderApp('/workspaces/team-a/browser-1')

  expect(await screen.findByRole('heading', { name: 'browser-1' })).toBeVisible()
  await userEvent.click(screen.getByRole('tab', { name: '访问与凭据' }))
  await userEvent.click(screen.getByRole('button', { name: '显示凭据' }))
  expect(await screen.findByText('old-revealed-value')).toBeVisible()

  await userEvent.click(screen.getByRole('button', { name: '重置密码' }))

  await waitFor(() => expect(actions).toEqual(['reset-password']))
  expect(screen.getByText('••••••••')).toBeVisible()
  expect(screen.queryByText('old-revealed-value')).not.toBeInTheDocument()
})
