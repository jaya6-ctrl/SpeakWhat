import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { getAccessToken, logoutApi, setTokens } from '../api/client'
import type { User } from '../types'

interface AuthState {
  token: string | null
  user: User | null
  login: (token: string, refreshToken: string, user: User) => void
  logout: () => void
}

const AuthContext = createContext<AuthState | null>(null)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [token, setToken] = useState<string | null>(() => getAccessToken())
  const [user, setUser] = useState<User | null>(() => {
    const raw = localStorage.getItem('user')
    return raw ? (JSON.parse(raw) as User) : null
  })

  useEffect(() => {
    const sync = () => {
      setToken(getAccessToken())
      const raw = localStorage.getItem('user')
      setUser(raw ? (JSON.parse(raw) as User) : null)
    }
    window.addEventListener('auth:changed', sync)
    return () => window.removeEventListener('auth:changed', sync)
  }, [])

  const login = (nextToken: string, refreshToken: string, nextUser: User) => {
    localStorage.setItem('user', JSON.stringify(nextUser))
    setTokens(nextToken, refreshToken)
    setToken(nextToken)
    setUser(nextUser)
  }

  const logout = () => {
    logoutApi()
    setToken(null)
    setUser(null)
  }

  return (
    <AuthContext.Provider value={{ token, user, login, logout }}>
      {children}
    </AuthContext.Provider>
  )
}

export function useAuth(): AuthState {
  const ctx = useContext(AuthContext)
  if (!ctx) {
    throw new Error('useAuth must be used within AuthProvider')
  }
  return ctx
}
