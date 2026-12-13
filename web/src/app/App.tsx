import { BrowserRouter, Route, Routes } from 'react-router-dom'
import { AuthProvider, useAuth } from '../app/AuthProvider'
import { I18nProvider } from '../i18n'
import { ThemeProvider } from '../theme'
import { LoginPage } from '../pages/LoginPage'
import { MailPage } from '../features/mail/MailPage'
import '../features/mail/styles.css'
import '../features/mail/reading.css'
import '../features/mail/dialogs.css'

// basename берём из базового пути сборки, чтобы веб и Tauri жили одинаково.
const base = import.meta.env.BASE_URL.replace(/\/$/, '')

function Root() {
  const { ready, authenticated } = useAuth()
  if (!ready) {
    return <main className="app-loading" aria-busy="true" />
  }
  return authenticated ? <MailPage /> : <LoginPage />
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
