import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { api } from '../lib/api'
import type { ThemeInfo, ThemeManifest } from '../lib/api'

// Тема приложения: пакет оформления, его настройки и ночной режим.
// Днём и ночью управляет отдельный переключатель, остальное приходит из темы.

export type ThemeMode = 'system' | 'light' | 'dark'
export type ResolvedTheme = 'light' | 'dark'

const STORAGE_KEY = 'mail2one.theme'
const DARK_MEDIA = '(prefers-color-scheme: dark)'

function isThemeMode(value: string | null): value is ThemeMode {
  return value === 'system' || value === 'light' || value === 'dark'
}

export function readThemeMode(): ThemeMode {
  if (typeof localStorage === 'undefined') return 'system'
  const saved = localStorage.getItem(STORAGE_KEY)
  return isThemeMode(saved) ? saved : 'system'
}

function systemTheme(): ResolvedTheme {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return 'light'
  return window.matchMedia(DARK_MEDIA).matches ? 'dark' : 'light'
}

export function resolveTheme(mode: ThemeMode): ResolvedTheme {
  return mode === 'system' ? systemTheme() : mode
}

export function applyTheme(mode: ThemeMode): ResolvedTheme {
  const resolved = resolveTheme(mode)
  if (typeof document !== 'undefined') {
    document.documentElement.dataset.theme = resolved
  }
  return resolved
}

type ThemeOptions = Record<string, string | boolean>

interface ThemeValue {
  mode: ThemeMode
  resolved: ResolvedTheme
  setMode: (mode: ThemeMode) => void
  themes: ThemeInfo[]
  active: string
  manifest: ThemeManifest | null
  templates: Record<string, string>
  options: ThemeOptions
  loading: boolean
  error: string
  refresh: () => Promise<void>
  activate: (id: string) => Promise<void>
  install: (file: File) => Promise<ThemeManifest>
  setOption: (key: string, value: string | boolean) => Promise<void>
}

const ThemeContext = createContext<ThemeValue | null>(null)

function applyOptions(options: ThemeOptions) {
  const root = document.documentElement
  for (const [key, value] of Object.entries(options)) {
    if (key === 'density') root.dataset.density = String(value)
    if (key === 'layout') root.dataset.layout = String(value)
    root.dataset['themeOption' + key.replace(/(^|[-_])([a-z])/g, (_, __, char: string) => char.toUpperCase())] = String(value)
  }
}

function applyThemeCSS(cssURL: string) {
  const href = api.themeFileURL(cssURL)
  let link = document.getElementById('mail2one-theme-css') as HTMLLinkElement | null
  if (!link) {
    link = document.createElement('link')
    link.id = 'mail2one-theme-css'
    link.rel = 'stylesheet'
    document.head.appendChild(link)
  }
  if (link.getAttribute('href') !== href) link.setAttribute('href', href)
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [mode, setModeState] = useState<ThemeMode>(readThemeMode)
  const [resolved, setResolved] = useState<ResolvedTheme>(() => resolveTheme(readThemeMode()))
  const [themes, setThemes] = useState<ThemeInfo[]>([])
  const [active, setActive] = useState('')
  const [manifest, setManifest] = useState<ThemeManifest | null>(null)
  const [templates, setTemplates] = useState<Record<string, string>>({})
  const [options, setOptions] = useState<ThemeOptions>({})
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const loadedCSS = useRef('')

  const setMode = useCallback((next: ThemeMode) => {
    localStorage.setItem(STORAGE_KEY, next)
    setModeState(next)
    setResolved(applyTheme(next))
    // Режим дня/ночи — индивидуальная настройка, сохраняем в профиль.
    void api.savePreferences({ theme_mode: next }).catch(() => undefined)
  }, [])

  const refresh = useCallback(async () => {
    setLoading(true)
    try {
      const result = await api.themes()
      setThemes(result.themes)
      setActive(result.active)
      setManifest(result.manifest)
      setTemplates(result.templates ?? {})
      setOptions(result.options)
      applyOptions(result.options)
      applyThemeCSS(result.css_url)
      loadedCSS.current = result.css_url
      setError('')
    } catch {
      setError('не удалось загрузить тему')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void refresh()
  }, [refresh])

  // Режим «как в системе» слушает смену системной темы, пока приложение открыто.
  useEffect(() => {
    setResolved(applyTheme(mode))
    if (mode !== 'system' || typeof window.matchMedia !== 'function') return
    const media = window.matchMedia(DARK_MEDIA)
    const onChange = () => setResolved(applyTheme('system'))
    media.addEventListener('change', onChange)
    return () => media.removeEventListener('change', onChange)
  }, [mode])

  const activate = useCallback(async (id: string) => {
    await api.activateTheme(id)
    window.location.reload()
  }, [])

  const install = useCallback(async (file: File) => {
    const installed = await api.installTheme(file)
    await refresh()
    return installed
  }, [refresh])

  const setOption = useCallback(async (key: string, value: string | boolean) => {
    const next = { ...options, [key]: value }
    setOptions(next)
    applyOptions(next)
    if (!active) return
    await api.setThemeOptions(active, next)
    if (key === 'layout') window.location.reload()
  }, [active, options])

  const value = useMemo<ThemeValue>(() => ({
    mode,
    resolved,
    setMode,
    themes,
    active,
    manifest,
    templates,
    options,
    loading,
    error,
    refresh,
    activate,
    install,
    setOption
  }), [mode, resolved, setMode, themes, active, manifest, templates, options, loading, error, refresh, activate, install, setOption])

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
}

export function useTheme(): ThemeValue {
  const value = useContext(ThemeContext)
  if (!value) throw new Error('useTheme вне ThemeProvider')
  return value
}
