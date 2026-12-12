import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { ReactNode } from 'react'

// Модуль темы: только режим и палитра. Оформление компонентов лежит в styles/
// и работает через переменные из tokens.css, light.css и dark.css.

export type ThemeMode = 'system' | 'light' | 'dark'
export type ResolvedTheme = 'light' | 'dark'

const STORAGE_KEY = 'mail2one.theme'
const DARK_MEDIA = '(prefers-color-scheme: dark)'

function isThemeMode(value: string | null): value is ThemeMode {
  return value === 'system' || value === 'light' || value === 'dark'
}

/** Режим из localStorage. Неизвестное значение — «как в системе». */
export function readThemeMode(): ThemeMode {
  if (typeof localStorage === 'undefined') return 'system'
  const saved = localStorage.getItem(STORAGE_KEY)
  return isThemeMode(saved) ? saved : 'system'
}

function systemTheme(): ResolvedTheme {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return 'light'
  return window.matchMedia(DARK_MEDIA).matches ? 'dark' : 'light'
}

/** Итоговая палитра для режима. */
export function resolveTheme(mode: ThemeMode): ResolvedTheme {
  return mode === 'system' ? systemTheme() : mode
}

/**
 * Применяет палитру к документу: атрибут data-theme включает light.css/dark.css.
 * Вызывается синхронно до первого рендера, чтобы не было вспышки чужой темы.
 */
export function applyTheme(mode: ThemeMode): ResolvedTheme {
  const resolved = resolveTheme(mode)
  if (typeof document !== 'undefined') {
    document.documentElement.dataset.theme = resolved
  }
  return resolved
}

interface ThemeValue {
  mode: ThemeMode
  resolved: ResolvedTheme
  setMode: (mode: ThemeMode) => void
}

const ThemeContext = createContext<ThemeValue | null>(null)

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [mode, setModeState] = useState<ThemeMode>(readThemeMode)
  const [resolved, setResolved] = useState<ResolvedTheme>(() => resolveTheme(readThemeMode()))

  const setMode = useCallback((next: ThemeMode) => {
    localStorage.setItem(STORAGE_KEY, next)
    setModeState(next)
    setResolved(applyTheme(next))
  }, [])

  // Режим «как в системе» слушает смену системной темы, пока приложение открыто.
  useEffect(() => {
    setResolved(applyTheme(mode))
    if (mode !== 'system' || typeof window.matchMedia !== 'function') return
    const media = window.matchMedia(DARK_MEDIA)
    const onChange = () => setResolved(applyTheme('system'))
    media.addEventListener('change', onChange)
    return () => media.removeEventListener('change', onChange)
  }, [mode])

  const value = useMemo(() => ({ mode, resolved, setMode }), [mode, resolved, setMode])
  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}

export function useTheme(): ThemeValue {
  const value = useContext(ThemeContext)
  if (!value) throw new Error('useTheme вне ThemeProvider')
  return value
}
