import '@testing-library/jest-dom/vitest'

import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { HttpResponse, http } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, expect, it } from 'vitest'

import { App } from '../app/App'

const server = setupServer()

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

it('logs in and routes to the dashboard', async () => {
  server.use(
    http.post('/api/auth/login', () =>
      HttpResponse.json({
        success: true,
        data: { username: 'admin' },
      }),
    ),
  )

  renderApp('/login')
  await userEvent.type(screen.getByLabelText('用户名'), 'admin')
  await userEvent.type(screen.getByLabelText('密码'), 'correct-password')
  await userEvent.click(screen.getByRole('button', { name: '登录' }))

  expect(await screen.findByRole('heading', { name: '集群概览' })).toBeVisible()
})
