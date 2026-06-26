import '@testing-library/jest-dom/vitest'

import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { HttpResponse, http } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, expect, it } from 'vitest'

import { App } from '../app/App'

const server = setupServer(
  http.get('/api/auth/session', () =>
    HttpResponse.json({ success: true, data: { username: 'admin' } }),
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
  )

  renderApp('/workspaces')

  expect(await screen.findByRole('heading', { name: '工作区' })).toBeVisible()
  expect(await screen.findByRole('link', { name: /browser-1/ })).toBeVisible()
  expect(screen.getByText('team-a')).toBeVisible()
  expect(screen.getAllByText('Running').length).toBeGreaterThan(0)
  expect(screen.getByText('kasmweb/chromium:1.16.0')).toBeVisible()
  expect(screen.getByText('https://203.0.113.10:30901')).toBeVisible()
  expect(screen.getByText('GPU 1')).toBeVisible()
  expect(screen.getByText('vke-node-1')).toBeVisible()
  expect(screen.getByText('2 次')).toBeVisible()

  const stoppedRow = screen.getByRole('row', { name: /browser-stopped/ })
  expect(within(stoppedRow).getByRole('button', { name: '启动' })).toBeVisible()
  expect(within(stoppedRow).queryByRole('button', { name: '停止' })).not.toBeInTheDocument()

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
