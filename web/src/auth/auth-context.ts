import { createContext, useContext } from 'react'

export type AuthStatus = 'anonymous' | 'authenticated' | 'loading'

export type AdminUser = {
  username: string
}

export type LoginInput = {
  password: string
  username: string
}

export type AuthContextValue = {
  login: (input: LoginInput) => Promise<void>
  logout: () => Promise<void>
  status: AuthStatus
  user: AdminUser | null
}

export const AuthContext = createContext<AuthContextValue | null>(null)

export function useAuth() {
  const value = useContext(AuthContext)
  if (!value) {
    throw new Error('useAuth must be used within AuthProvider')
  }
  return value
}
