import '@testing-library/jest-dom/vitest'

import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { HttpResponse, http } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest'

import { App } from '../app/App'

const server = setupServer(
  http.get('/api/auth/session', () =>
    HttpResponse.json({ success: true, data: { username: 'admin' } }),
  ),
  http.get('/api/auth/csrf', () =>
    HttpResponse.json({ success: true, data: { token: 'csrf-token' } }),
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

it('renders workspace fields and reflects filters in the API query', async () => {
  const requestedQueries: string[] = []
  const deletedTargets: string[] = []
  const writeText = vi.fn((value: string) => Promise.resolve(value).then(() => undefined))
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value: { writeText },
  })
  server.use(
    http.get('/api/workspaces', ({ request }) => {
      const url = new URL(request.url)
      requestedQueries.push(url.search)
      return HttpResponse.json({
        success: true,
        data: [
          {
            accessType: 'NodePort',
            gpu: { count: 1, resourceName: 'nvidia.com/gpu' },
            image: 'kasmweb/chromium:1.16.0',
            name: 'browser-1',
            namespace: 'team-a',
            nodeName: 'vke-node-1',
            nodePort: 30901,
            phase: 'Running',
            restartCount: 2,
            resources: {
              cpuRequest: '2',
              memoryRequest: '4Gi',
            },
            url: 'https://203.0.113.10:30901',
          },
          {
            accessType: 'Ingress',
            gpu: { count: 0 },
            image: 'kasmweb/firefox:1.16.0',
            name: 'browser-stopped',
            namespace: 'team-b',
            phase: 'Stopped',
            restartCount: 0,
          },
        ],
      })
    }),
    http.delete('/api/workspaces/:namespace/:name', ({ params }) => {
      deletedTargets.push(`${params.namespace}/${params.name}`)
      return HttpResponse.json({
        success: true,
        data: { name: params.name, namespace: params.namespace, pvcRetained: true },
      })
    }),
  )

  renderApp('/workspaces')

  expect(await screen.findByRole('heading', { name: '工作区' })).toBeVisible()
  expect(await screen.findByRole('link', { name: /browser-1/ })).toBeVisible()
  expect(screen.getByText('team-a')).toBeVisible()
  expect(screen.getAllByText('Running').length).toBeGreaterThan(0)
  expect(screen.getByText('kasmweb/chromium:1.16.0')).toBeVisible()
  expect(screen.getByText('https://203.0.113.10:30901')).toBeVisible()
  await userEvent.click(
    within(screen.getByRole('row', { name: /browser-1/ })).getByRole('button', {
      name: '复制访问 browser-1',
    }),
  )
  expect(writeText).toHaveBeenCalledWith('https://203.0.113.10:30901')
  await userEvent.click(
    within(screen.getByRole('row', { name: /browser-1/ })).getByRole('button', {
      name: '复制镜像 browser-1',
    }),
  )
  expect(writeText).toHaveBeenCalledWith('kasmweb/chromium:1.16.0')
  expect(screen.getByText('GPU 1')).toBeVisible()
  expect(screen.getByText('vke-node-1')).toBeVisible()
  expect(screen.getByText('2 次')).toBeVisible()

  const stoppedRow = screen.getByRole('row', { name: /browser-stopped/ })
  expect(within(stoppedRow).getByRole('button', { name: '启动' })).toBeVisible()
  expect(within(stoppedRow).getByRole('button', { name: '删除' })).toBeVisible()
  expect(within(stoppedRow).queryByRole('button', { name: '停止' })).not.toBeInTheDocument()

  await userEvent.click(within(stoppedRow).getByRole('button', { name: '删除' }))
  expect(screen.getByRole('dialog', { name: '确认删除工作区' })).toBeVisible()
  expect(screen.getByText(/PVC 会保留/)).toBeVisible()
  expect(deletedTargets).toEqual([])
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '删除' }))
  await waitFor(() => expect(deletedTargets).toEqual(['team-b/browser-stopped']))

  await userEvent.type(screen.getByLabelText('命名空间'), 'team-a')
  await userEvent.selectOptions(screen.getByLabelText('阶段'), 'Running')
  await userEvent.click(screen.getByLabelText('仅 GPU'))

  await waitFor(() => {
    expect(requestedQueries.some((query) => query.includes('namespace=team-a'))).toBe(true)
    expect(requestedQueries.some((query) => query.includes('phase=Running'))).toBe(true)
    expect(requestedQueries.some((query) => query.includes('gpu=true'))).toBe(true)
  })
  expect(window.location.search).toContain('namespace=team-a')
  expect(window.location.search).toContain('phase=Running')
  expect(window.location.search).toContain('gpu=true')
})

it('supports multi-select bulk actions and credential copying', async () => {
  const actionTargets: string[] = []
  const deletedTargets: string[] = []
  const credentialReads: string[] = []
  const writeText = vi.fn((value: string) => Promise.resolve(value).then(() => undefined))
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
            image: 'kasmweb/chromium:1.16.0',
            name: 'browser-1',
            namespace: 'team-a',
            phase: 'Running',
            url: 'https://203.0.113.10:30901',
          },
          {
            image: 'kasmweb/chromium:1.16.0',
            name: 'browser-2',
            namespace: 'team-a',
            phase: 'Running',
            url: 'https://203.0.113.10:30902',
          },
        ],
      }),
    ),
    http.post('/api/workspaces/:namespace/:name/actions/:action', ({ params }) => {
      actionTargets.push(`${params.namespace}/${params.name}:${params.action}`)
      return HttpResponse.json({
        success: true,
        data: { action: params.action, name: params.name, namespace: params.namespace },
      })
    }),
    http.delete('/api/workspaces/:namespace/:name', ({ params }) => {
      deletedTargets.push(`${params.namespace}/${params.name}`)
      return HttpResponse.json({
        success: true,
        data: { name: params.name, namespace: params.namespace, pvcRetained: true },
      })
    }),
    http.get('/api/workspaces/:namespace/:name/credentials', ({ params }) => {
      credentialReads.push(`${params.namespace}/${params.name}`)
      return HttpResponse.json({
        success: true,
        data: { password: `pw-${params.name}`, username: 'kasm_user' },
      })
    }),
  )

  renderApp('/workspaces')

  expect(await screen.findByRole('link', { name: /browser-1/ })).toBeVisible()
  await userEvent.click(screen.getByLabelText('选择 team-a/browser-1'))
  await userEvent.click(screen.getByLabelText('选择 team-a/browser-2'))

  expect(screen.getByText('已选择 2 个工作区')).toBeVisible()

  await userEvent.click(screen.getByRole('button', { name: '停止所选' }))
  await waitFor(() =>
    expect(actionTargets).toEqual(['team-a/browser-1:stop', 'team-a/browser-2:stop']),
  )

  await userEvent.click(screen.getByRole('button', { name: '复制访问与凭据' }))
  await waitFor(() =>
    expect(credentialReads).toEqual(['team-a/browser-1', 'team-a/browser-2']),
  )
  expect(writeText).toHaveBeenCalledWith(expect.stringContaining('team-a/browser-1'))
  const copied = writeText.mock.calls.at(-1)?.[0] as string
  expect(copied).toContain('URL: https://203.0.113.10:30901')
  expect(copied).toContain('用户名: kasm_user')
  expect(copied).toContain('密码: pw-browser-1')
  expect(copied).toContain('team-a/browser-2')
  expect(copied).toContain('密码: pw-browser-2')

  await userEvent.click(screen.getByRole('button', { name: '删除所选' }))
  expect(screen.getByRole('dialog', { name: '确认删除所选工作区' })).toBeVisible()
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '删除' }))
  await waitFor(() => expect(deletedTargets).toEqual(['team-a/browser-1', 'team-a/browser-2']))
})
