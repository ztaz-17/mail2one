import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'
import { api, setCSRFToken } from '../lib/api'
import { readIdleLockMinutes } from '../lib/preferences'

interface AuthValue {
  ready: boolean
  authenticated: boolean
  login: (loginName: string, password: string) => Promise<void>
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

  const login = useCallback(async (loginName: string, password: string) => {
    const result = await api.login(loginName, password)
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

  useEffect(() => {
    if (!authenticated) return
    let timer: number | null = null
    const schedule = () => {
      if (timer !== null) window.clearTimeout(timer)
      const minutes = readIdleLockMinutes()
      if (!Number.isFinite(minutes) || minutes <= 0) {
        timer = null
        return
      }
      timer = window.setTimeout(() => {
        void logout()
      }, minutes * 60_000)
    }
    const activity = () => schedule()
    schedule()
    const events: Array<[string, AddEventListenerOptions]> = [
      ['mousemove', { passive: true }],
      ['mousedown', { passive: true }],
      ['keydown', { passive: true }],
      ['touchstart', { passive: true }],
      ['wheel', { passive: true }],
      ['scroll', { capture: true, passive: true }]
    ]
    for (const [name, options] of events) window.addEventListener(name, activity, options)
    window.addEventListener('mail2one:idle-lock', schedule)
    return () => {
      if (timer !== null) window.clearTimeout(timer)
      for (const [name, options] of events) window.removeEventListener(name, activity, options)
      window.removeEventListener('mail2one:idle-lock', schedule)
    }
  }, [authenticated, logout])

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
