import '@testing-library/jest-dom/vitest'

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import { HttpResponse, http } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, expect, it } from 'vitest'

import { NodeAlertBanner } from './NodeAlertBanner'

const server = setupServer()

beforeAll(() => server.listen({ onUnhandledRequest: 'error' }))
afterEach(() => {
  server.resetHandlers()
  cleanup()
})
afterAll(() => server.close())

function renderBanner() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <NodeAlertBanner />
    </QueryClientProvider>,
  )
}

it('warns that desktops may drop when a node is under disk pressure', async () => {
  server.use(
    http.get('/api/cluster/node-alerts', () =>
      HttpResponse.json({
        success: true,
        data: [
          {
            condition: 'DiskPressure',
            message: 'kubelet has disk pressure',
            node: 'gpu-1',
            severity: 'critical',
          },
        ],
      }),
    ),
  )

  renderBanner()

  expect(await screen.findByText(/节点异常/)).toBeInTheDocument()
  expect(screen.getByText('gpu-1')).toBeInTheDocument()
  expect(screen.getByText(/磁盘空间不足/)).toBeInTheDocument()
})

it('shows nothing when every node is healthy', async () => {
  server.use(
    http.get('/api/cluster/node-alerts', () =>
      HttpResponse.json({ success: true, data: [] }),
    ),
  )

  const { container } = renderBanner()

  await waitFor(() => expect(container).toBeEmptyDOMElement())
})

it('stays silent when the alerts cannot be fetched', async () => {
  // A banner that cannot tell "no alerts" from "could not ask" teaches people to
  // ignore it, which defeats the point of having one.
  server.use(
    http.get('/api/cluster/node-alerts', () => HttpResponse.json({ success: false }, { status: 500 })),
  )

  const { container } = renderBanner()

  await waitFor(() => expect(container).toBeEmptyDOMElement())
})
