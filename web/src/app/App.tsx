import { BrowserRouter, Route, Routes } from 'react-router-dom'
import { I18nProvider } from '../i18n'
import { ThemeProvider } from '../theme'
import { MailPage } from '../features/mail/MailPage'

// basename берём из базового пути сборки, чтобы веб и Tauri жили одинаково.
const base = import.meta.env.BASE_URL.replace(/\/$/, '')

export function App() {
  return (
    <ThemeProvider>
      <I18nProvider>
        <BrowserRouter basename={base}>
          <Routes>
            <Route path="/" element={<MailPage />} />
            <Route path="*" element={<MailPage />} />
          </Routes>
        </BrowserRouter>
      </I18nProvider>
    </ThemeProvider>
  )
}
