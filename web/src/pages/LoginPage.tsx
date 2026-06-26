import { useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'

import { ApiError } from '../api/client'
import { useAuth } from '../auth/auth-context'

type LocationState = {
  from?: {
    pathname?: string
  }
}

export function LoginPage() {
  const auth = useAuth()
  const location = useLocation()
  const navigate = useNavigate()
  const [error, setError] = useState('')
  const [isSubmitting, setIsSubmitting] = useState(false)

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    setIsSubmitting(true)
    const form = new FormData(event.currentTarget)
    const username = String(form.get('username') ?? '')
    const password = String(form.get('password') ?? '')

    try {
      await auth.login({ password, username })
      const state = location.state as LocationState | null
      navigate(state?.from?.pathname ?? '/', { replace: true })
    } catch (caught) {
      const message =
        caught instanceof ApiError && caught.status === 401
          ? '用户名或密码错误'
          : '登录失败，请稍后重试'
      setError(message)
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <main className="login-page">
      <section className="login-card" aria-labelledby="login-title">
        <div>
          <p className="eyebrow">Administrator only</p>
          <h1 id="login-title">Kasm 管理平台</h1>
          <p className="muted">使用单管理员账号管理整个集群的 Kasm 工作区。</p>
        </div>
        <form className="login-form" onSubmit={handleSubmit}>
          <label>
            用户名
            <input
              autoComplete="username"
              name="username"
              required
              type="text"
            />
          </label>
          <label>
            密码
            <input
              autoComplete="current-password"
              name="password"
              required
              type="password"
            />
          </label>
          {error ? <p className="form-error">{error}</p> : null}
          <button disabled={isSubmitting} type="submit">
            {isSubmitting ? '登录中…' : '登录'}
          </button>
        </form>
      </section>
    </main>
  )
}
