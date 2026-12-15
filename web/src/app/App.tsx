import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { BrowserRouter, Route, Routes } from 'react-router-dom'
import { AuthProvider, useAuth } from '../app/AuthProvider'
import { I18nProvider, useI18n } from '../i18n'
import { ThemeProvider, useTheme } from '../theme'
import { api } from '../lib/api'
import { applyUiPreferences, readUiPreferences } from '../lib/preferences'
import { LoginPage } from '../pages/LoginPage'
import { MailPage } from '../features/mail/MailPage'

// basename берём из базового пути сборки, чтобы веб и Tauri жили одинаково.
const base = import.meta.env.BASE_URL.replace(/\/$/, '')

// Индивидуальные настройки интерфейса лежат в профиле на сервере. После входа
// забираем их и применяем к кэшу до отрисовки почты, чтобы новый браузер
// выглядел так же, как прежний. Если на сервере настроек ещё нет, переносим
// туда текущие локальные.
function PreferencesGate({ children }: { children: ReactNode }) {
  const { setMode } = useTheme()
  const { setLocale } = useI18n()
  const [ready, setReady] = useState(false)

  useEffect(() => {
    let alive = true
    api
      .preferences()
      .then(({ preferences }) => {
        if (!alive) return
        if (!preferences || Object.keys(preferences).length === 0) {
          void api.savePreferences(readUiPreferences()).catch(() => undefined)
        } else {
          applyUiPreferences(preferences)
          if (preferences.theme_mode === 'system' || preferences.theme_mode === 'light' || preferences.theme_mode === 'dark') {
            setMode(preferences.theme_mode)
          }
          if (preferences.locale === 'ru' || preferences.locale === 'en') {
            setLocale(preferences.locale)
          }
        }
        setReady(true)
      })
      .catch(() => {
        if (alive) setReady(true)
      })
    return () => {
      alive = false
    }
  }, [setMode, setLocale])

  if (!ready) {
    return <main className="app-loading" aria-busy="true" />
  }
  return <>{children}</>
}

function Root() {
  const { ready, authenticated } = useAuth()
  if (!ready) {
    return <main className="app-loading" aria-busy="true" />
  }
  return authenticated ? (
    <PreferencesGate>
      <MailPage />
    </PreferencesGate>
  ) : (
    <LoginPage />
  )
}

export function App() {
  return (
    <ThemeProvider>
      <I18nProvider>
        <AuthProvider>
          <BrowserRouter basename={base}>
            <Routes>
              <Route path="/" element={<Root />} />
              <Route path="*" element={<Root />} />
            </Routes>
          </BrowserRouter>
        </AuthProvider>
      </I18nProvider>
    </ThemeProvider>
  )
}
