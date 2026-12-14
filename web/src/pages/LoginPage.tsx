import { useState } from 'react'
import { useAuth } from '../app/AuthProvider'
import { ApiError } from '../lib/api'
import { Icon } from '../components/icons'
import { useI18n } from '../i18n'
import { useTheme } from '../theme'
import { ThemeTemplate } from '../theme/Template'

/** Вход по мастер-паролю. Показывается, только если пароль задан. */
export function LoginPage() {
  const { login } = useAuth()
  const { t } = useI18n()
  const { templates } = useTheme()
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    if (!password || busy) return
    setBusy(true)
    setError('')
    try {
      await login(password)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'auth.invalid') {
        setError(t('login.invalid'))
      } else {
        setError(t('login.error'))
      }
    } finally {
      setBusy(false)
    }
  }

  if (templates.login) {
    return (
      <ThemeTemplate
        html={templates.login}
        t={t}
        data={{
          error,
          submitLabel: busy ? t('login.checking') : t('login.submit')
        }}
        models={{ password: { value: password, onChange: setPassword } }}
        actions={{ submit: (event) => void submit(event as React.FormEvent) }}
      />
    )
  }

  return (
    <main className="login-shell">
      <form className="login-card" onSubmit={submit}>
        <span className="brand-badge login-badge" aria-hidden="true">
          <Icon name="mail" size={22} />
        </span>
        <h1 className="login-title">{t('app.title')}</h1>
        <p className="login-subtitle">{t('login.subtitle')}</p>
        <label className="login-field">
          <span>{t('login.password')}</span>
          <input
            type="password"
            autoFocus
            autoComplete="current-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            aria-invalid={error !== ''}
          />
        </label>
        {error ? <p className="login-error" role="alert">{error}</p> : null}
        <button type="submit" className="login-button" disabled={busy || !password}>
          {busy ? t('login.checking') : t('login.submit')}
        </button>
      </form>
    </main>
  )
}
