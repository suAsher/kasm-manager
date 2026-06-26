import {
  useCallback,
  useEffect,
  useMemo,
  useState,
} from 'react'

import { api, clearCSRFToken } from '../api/client'
import {
  AuthContext,
  type AdminUser,
  type AuthContextValue,
  type AuthStatus,
  type LoginInput,
} from './auth-context'

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [user, setUser] = useState<AdminUser | null>(null)
  const [status, setStatus] = useState<AuthStatus>(() =>
    window.location.pathname === '/login' ? 'anonymous' : 'loading',
  )

  useEffect(() => {
    if (window.location.pathname === '/login') {
      return
    }

    let active = true
    api
      .get<AdminUser>('/api/auth/session')
      .then((session) => {
        if (!active) {
          return
        }
        setUser({ username: session.username })
        setStatus('authenticated')
      })
      .catch(() => {
        if (!active) {
          return
        }
        setUser(null)
        setStatus('anonymous')
      })
    return () => {
      active = false
    }
  }, [])

  const login = useCallback(async (input: LoginInput) => {
    const session = await api.post<AdminUser>('/api/auth/login', input, {
      csrf: false,
    })
    setUser({ username: session.username })
    setStatus('authenticated')
  }, [])

  const logout = useCallback(async () => {
    await api.post<{ loggedOut: boolean }>('/api/auth/logout', {})
    clearCSRFToken()
    setUser(null)
    setStatus('anonymous')
  }, [])

  const value = useMemo<AuthContextValue>(
    () => ({ login, logout, status, user }),
    [login, logout, status, user],
  )

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
