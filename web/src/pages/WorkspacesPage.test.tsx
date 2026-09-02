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
  http.get('/api/cluster/node-alerts', () =>
    HttpResponse.json({ success: true, data: [] }),
  ),
  http.get('/api/namespaces', () =>
    HttpResponse.json({
      success: true,
      data: [{ name: 'default' }, { name: 'team-a' }, { name: 'team-b' }],
    }),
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
            gpu: { cores: 3, memoryMiB: 700, mode: 'Shared' },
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
  expect(
    within(screen.getByRole('row', { name: /browser-1/ })).getByText('team-a'),
  ).toBeVisible()
  expect(screen.getAllByText('Running').length).toBeGreaterThan(0)
  expect(screen.getByText('kasmweb/chromium:1.16.0')).toBeVisible()
  // The raw /desktop/ address must not be offered for copying. It only opens
  // for someone who already holds a grant, so every time it was forwarded the
  // recipient was told their access had expired.
  expect(screen.queryByText('https://203.0.113.10:30901')).not.toBeInTheDocument()
  expect(
    within(screen.getByRole('row', { name: /browser-1/ })).getByRole('button', {
      name: '复制访问链接',
    }),
  ).toBeVisible()
  await userEvent.click(
    within(screen.getByRole('row', { name: /browser-1/ })).getByRole('button', {
      name: '复制镜像 browser-1',
    }),
  )
  expect(writeText).toHaveBeenCalledWith('kasmweb/chromium:1.16.0')
  expect(screen.getByText('独占 1')).toBeVisible()
  // A shared slice carries no device count; reading count alone rendered it as
  // "—" and hid every GPU-backed seat in the list.
  expect(screen.getByText('共享 3% / 700MiB')).toBeVisible()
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

  await userEvent.selectOptions(screen.getByLabelText('命名空间'), 'team-a')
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
    http.post('/api/workspaces/access-links', async ({ request }) => {
      const body = (await request.json()) as {
        workspaces: Array<{ name: string; namespace: string }>
      }
      return HttpResponse.json({
        success: true,
        data: body.workspaces.map(({ name, namespace }) => ({
          expiresAt: '2026-08-15T00:00:00Z',
          name,
          namespace,
          url: `https://portal.example.com/d/${namespace}/${name}?t=token-${name}`,
        })),
      })
    }),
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

  await userEvent.click(screen.getByRole('button', { name: '复制链接+凭据（管理用）' }))
  await waitFor(() =>
    expect(credentialReads).toEqual(['team-a/browser-1', 'team-a/browser-2']),
  )
  expect(writeText).toHaveBeenCalledWith(expect.stringContaining('team-a/browser-1'))
  const copied = writeText.mock.calls.at(-1)?.[0] as string
  // The signed link must come first: the desktop address alone always answers
  // "link expired" for anyone without an operator session.
  expect(copied).toContain('发给用户的访问链接:')
  expect(copied.indexOf('发给用户的访问链接:')).toBeLessThan(
    copied.indexOf('桌面地址(仅管理员可开，勿发给用户):'),
  )
  expect(copied).toContain('桌面地址(仅管理员可开，勿发给用户): https://203.0.113.10:30901')
  expect(copied).toContain('VNC 用户名: kasm_user')
  expect(copied).toContain('VNC 密码: pw-browser-1')
  expect(copied).toContain('team-a/browser-2')
  expect(copied).toContain('VNC 密码: pw-browser-2')

  await userEvent.click(screen.getByRole('button', { name: '删除所选' }))
  expect(screen.getByRole('dialog', { name: '确认删除所选工作区' })).toBeVisible()
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '删除' }))
  await waitFor(() => expect(deletedTargets).toEqual(['team-a/browser-1', 'team-a/browser-2']))
})

it('shows which desktops are occupied and which are free', async () => {
  // Arrange: occupancy comes from the portal proxy, so a Running pod with
  // nobody connected must still read as idle.
  server.use(
    http.get('/api/workspaces', () =>
      HttpResponse.json({
        success: true,
        data: [
          {
            accessType: 'Portal',
            image: 'kasm-chromium:1.19.0-lowlatency',
            name: 'lowlat-01',
            namespace: 'default',
            phase: 'Running',
            session: { active: true, startedAt: new Date().toISOString() },
          },
          {
            accessType: 'Portal',
            image: 'kasm-chromium:1.19.0-lowlatency',
            name: 'lowlat-02',
            namespace: 'default',
            phase: 'Running',
          },
        ],
      }),
    ),
  )

  // Act
  renderApp('/workspaces')

  // Assert
  const occupied = await screen.findByRole('row', { name: /lowlat-01/ })
  expect(within(occupied).getByText('使用中')).toBeInTheDocument()

  // A desktop with no recorded session reads as unrecorded, not as long-idle:
  // the mark is only written when a session ends, so its absence says nothing
  // about whether somebody was working there an hour ago.
  const free = screen.getByRole('row', { name: /lowlat-02/ })
  expect(within(free).getByText('未记录')).toBeInTheDocument()
})

it('distinguishes a valid access link from an expired one and from none at all', async () => {
  // Arrange
  const inThreeDays = new Date(Date.now() + 3 * 86400000).toISOString()
  const yesterday = new Date(Date.now() - 86400000).toISOString()
  server.use(
    http.get('/api/workspaces', () =>
      HttpResponse.json({
        success: true,
        data: [
          {
            accessLinkExpiresAt: inThreeDays,
            accessType: 'Portal',
            image: 'img',
            name: 'link-valid',
            namespace: 'default',
            phase: 'Running',
          },
          {
            accessLinkExpiresAt: yesterday,
            accessType: 'Portal',
            image: 'img',
            name: 'link-expired',
            namespace: 'default',
            phase: 'Running',
          },
          {
            accessType: 'Portal',
            image: 'img',
            name: 'link-none',
            namespace: 'default',
            phase: 'Running',
          },
        ],
      }),
    ),
  )

  // Act
  renderApp('/workspaces')

  // Assert
  const valid = await screen.findByRole('row', { name: /link-valid/ })
  expect(within(valid).getByText('剩 3 天')).toBeInTheDocument()

  const expired = screen.getByRole('row', { name: /link-expired/ })
  expect(within(expired).getByText('已过期')).toBeInTheDocument()

  const none = screen.getByRole('row', { name: /link-none/ })
  expect(within(none).getByText('未签发')).toBeInTheDocument()
})

it('issues a management link for the namespace being viewed', async () => {
  // Arrange
  const writeText = vi.fn((value: string) => Promise.resolve(value).then(() => undefined))
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
  const requested: Array<{ path: string; body: unknown }> = []
  server.use(
    http.get('/api/workspaces', () => HttpResponse.json({ success: true, data: [] })),
    http.post('/api/operator-links/:namespace', async ({ params, request }) => {
      requested.push({ body: await request.json(), path: String(params.namespace) })
      return HttpResponse.json({
        success: true,
        data: {
          expiresAt: new Date(Date.now() + 30 * 86400000).toISOString(),
          namespace: String(params.namespace),
          url: 'https://portal.example/ops/team-a?t=signed',
        },
      })
    }),
  )

  // Act
  renderApp('/workspaces?namespace=team-a')
  await userEvent.click(await screen.findByRole('button', { name: '签发并复制管理链接' }))

  // Assert
  await waitFor(() => expect(requested).toHaveLength(1))
  expect(requested[0].path).toBe('team-a')
  expect(requested[0].body).toMatchObject({ ttlHours: 720 })
  expect(writeText).toHaveBeenCalledWith('https://portal.example/ops/team-a?t=signed')
})

it('refuses to issue a management link without a namespace', async () => {
  // Arrange: the link grants authority over a whole namespace, so guessing one
  // would hand out access to desktops the operator was not looking at.
  const calls: string[] = []
  server.use(
    http.get('/api/workspaces', () => HttpResponse.json({ success: true, data: [] })),
    http.post('/api/operator-links/:namespace', ({ params }) => {
      calls.push(String(params.namespace))
      return HttpResponse.json({ success: true, data: {} })
    }),
  )

  // Act
  renderApp('/workspaces')
  await userEvent.click(await screen.findByRole('button', { name: '签发并复制管理链接' }))

  // Assert
  expect(await screen.findByText(/请先在上方筛选一个命名空间/)).toBeInTheDocument()
  expect(calls).toHaveLength(0)
})

it('copies a signed link that a user can open directly', async () => {
  // Arrange: whatever the console offers for copying has to work when pasted
  // into somebody else's browser.
  const writeText = vi.fn((value: string) => Promise.resolve(value).then(() => undefined))
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
  server.use(
    http.get('/api/workspaces', () =>
      HttpResponse.json({
        success: true,
        data: [
          {
            accessType: 'Portal',
            image: 'img',
            name: 'desk-1',
            namespace: 'default',
            phase: 'Running',
            url: 'https://portal.example/desktop/default/desk-1/?path=x',
          },
        ],
      }),
    ),
    http.post('/api/workspaces/:namespace/:name/access-link', () =>
      HttpResponse.json({
        success: true,
        data: {
          expiresAt: new Date(Date.now() + 30 * 86400000).toISOString(),
          name: 'desk-1',
          namespace: 'default',
          url: 'https://portal.example/d/default/desk-1?t=signed-token',
        },
      }),
    ),
  )

  // Act
  renderApp('/workspaces')
  const row = await screen.findByRole('row', { name: /desk-1/ })
  await userEvent.click(within(row).getByRole('button', { name: '复制访问链接' }))

  // Assert: the signed link, not the desktop address
  await waitFor(() =>
    expect(writeText).toHaveBeenCalledWith('https://portal.example/d/default/desk-1?t=signed-token'),
  )
  expect(writeText).not.toHaveBeenCalledWith(expect.stringContaining('/desktop/'))
})

it('filters the list by whether somebody is on the desktop', async () => {
  // Arrange: counting occupied desktops by eye down a list of a hundred is not
  // a thing to ask of an operator.
  server.use(
    http.get('/api/workspaces', () =>
      HttpResponse.json({
        success: true,
        data: [
          {
            accessType: 'Portal',
            image: 'img',
            name: 'busy-one',
            namespace: 'default',
            phase: 'Running',
            session: { active: true, startedAt: new Date().toISOString() },
          },
          {
            accessType: 'Portal',
            image: 'img',
            name: 'free-one',
            namespace: 'default',
            phase: 'Running',
          },
        ],
      }),
    ),
  )

  // Act
  renderApp('/workspaces')
  expect(await screen.findByRole('link', { name: /busy-one/ })).toBeVisible()
  // The counts describe everything, so they stay put while the view narrows.
  expect(screen.getByText(/共 2 台 · 使用中 1 · 空闲 1/)).toBeVisible()

  await userEvent.selectOptions(screen.getByLabelText('使用状态'), 'inuse')

  // Assert
  expect(screen.getByRole('link', { name: /busy-one/ })).toBeVisible()
  expect(screen.queryByRole('link', { name: /free-one/ })).not.toBeInTheDocument()
  expect(screen.getByText(/共 2 台 · 使用中 1 · 空闲 1/)).toBeVisible()

  await userEvent.selectOptions(screen.getByLabelText('使用状态'), 'idle')
  expect(screen.getByRole('link', { name: /free-one/ })).toBeVisible()
  expect(screen.queryByRole('link', { name: /busy-one/ })).not.toBeInTheDocument()
})

it('says how long each free desktop has been sitting there, and narrows to the stale ones', async () => {
  // Arrange: a running desktop costs the same whether or not anybody is on it,
  // so "idle" is not the useful fact — "idle since when" is. Picking which of a
  // hundred to stop is impossible without it.
  const hoursAgo = (hours: number) =>
    new Date(Date.now() - hours * 3_600_000).toISOString()
  server.use(
    http.get('/api/workspaces', () =>
      HttpResponse.json({
        success: true,
        data: [
          {
            accessType: 'Portal',
            image: 'img',
            lastSessionAt: hoursAgo(30),
            name: 'long-idle',
            namespace: 'default',
            phase: 'Running',
          },
          {
            accessType: 'Portal',
            image: 'img',
            lastSessionAt: hoursAgo(1),
            name: 'just-left',
            namespace: 'default',
            phase: 'Running',
          },
          {
            accessType: 'Portal',
            image: 'img',
            name: 'never-opened',
            namespace: 'default',
            phase: 'Running',
          },
        ],
      }),
    ),
  )

  // Act
  renderApp('/workspaces')
  expect(await screen.findByRole('link', { name: /long-idle/ })).toBeVisible()

  // Assert: the duration is on the row, and a desktop with no mark yet is shown
  // as unrecorded rather than being counted as idle on no evidence.
  expect(screen.getByText('闲置 1 天')).toBeVisible()
  expect(screen.getByText('闲置 1 小时')).toBeVisible()
  expect(screen.getByText('未记录')).toBeVisible()
  expect(screen.getByText(/闲置 ≥4 小时 1/)).toBeVisible()

  await userEvent.selectOptions(screen.getByLabelText('使用状态'), 'stale')

  expect(screen.getByRole('link', { name: /long-idle/ })).toBeVisible()
  expect(screen.queryByRole('link', { name: /never-opened/ })).not.toBeInTheDocument()
  expect(screen.queryByRole('link', { name: /just-left/ })).not.toBeInTheDocument()
})

it('offers the cluster\'s namespaces as a list instead of a name to be typed', async () => {
  // Arrange: with several teams in play, "type the namespace exactly right" is
  // not a filter — a typo silently shows an empty table.
  server.use(
    http.get('/api/workspaces', () =>
      HttpResponse.json({
        success: true,
        data: [
          {
            accessType: 'Portal',
            image: 'img',
            name: 'browser-1',
            namespace: 'team-a',
            phase: 'Running',
          },
        ],
      }),
    ),
  )
  renderApp('/workspaces')
  expect(await screen.findByRole('link', { name: /browser-1/ })).toBeVisible()

  // Act & Assert
  const picker = screen.getByLabelText('命名空间')
  expect(picker.tagName).toBe('SELECT')
  expect(within(picker).getByRole('option', { name: '全部' })).toBeInTheDocument()
  for (const name of ['default', 'team-a', 'team-b']) {
    expect(within(picker).getByRole('option', { name })).toBeInTheDocument()
  }
})
