import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { api, setCSRFToken } from '../lib/api'

interface AuthValue {
  ready: boolean
  authenticated: boolean
  login: (password: string) => Promise<void>
  logout: () => Promise<void>
}

const AuthContext = createContext<AuthValue | null>(null)

/** Состояние входа: при первом запуске пароль может быть не задан. */
export function AuthProvider({ children }: { children: ReactNode }) {
  const [ready, setReady] = useState(false)
  const [authenticated, setAuthenticated] = useState(false)

  useEffect(() => {
    let alive = true
    api
      .session()
      .then((session) => {
        if (!alive) return
        if (session.authenticated && session.csrf) {
          setCSRFToken(session.csrf)
          setAuthenticated(true)
        } else {
          setAuthenticated(false)
        }
      })
      .catch(() => {
        if (alive) setAuthenticated(false)
      })
      .finally(() => {
        if (alive) setReady(true)
      })
    return () => {
      alive = false
    }
  }, [])

  const login = useCallback(async (password: string) => {
    const result = await api.login(password)
    if (result.csrf) setCSRFToken(result.csrf)
    setAuthenticated(true)
  }, [])

  const logout = useCallback(async () => {
    try {
      await api.logout()
    } finally {
      setCSRFToken('')
      setAuthenticated(false)
    }
  }, [])

  const value = useMemo(
    () => ({ ready, authenticated, login, logout }),
    [ready, authenticated, login, logout]
  )
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth(): AuthValue {
  const value = useContext(AuthContext)
  if (!value) throw new Error('useAuth вне AuthProvider')
  return value
}
