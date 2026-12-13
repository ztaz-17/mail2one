import { useEffect, useState } from 'react'
import { useAuth } from '../../app/AuthProvider'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { ApiError, api } from '../../lib/api'
import type { Account, Settings } from '../../lib/api'

interface SettingsDialogProps {
  accounts: Account[]
  onClose: () => void
  onMessage: (message: string) => void
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(0) + ' KB'
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
}

/** Настройки хаба: смена мастер-пароля, данные ящика, хранилище, выход. */
export function SettingsDialog({ accounts, onClose, onMessage }: SettingsDialogProps) {
  const { t } = useI18n()
  const { logout } = useAuth()
  const [settings, setSettings] = useState<Settings | null>(null)
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let alive = true
    api
      .settings()
      .then((data) => {
        if (alive) setSettings(data)
      })
      .catch(() => {
        if (alive) setError(t('common.error'))
      })
    return () => {
      alive = false
    }
  }, [t])

  const savePassword = async (event: React.FormEvent) => {
    event.preventDefault()
    if (next !== confirm) {
      setError(t('settings.mismatch'))
      return
    }
    setBusy(true)
    setError('')
    try {
      await api.changePassword(current, next)
      setCurrent('')
      setNext('')
      setConfirm('')
      onMessage(t('settings.saved'))
      setSettings((prev) => (prev ? { ...prev, has_password: next !== '' } : prev))
    } catch (err) {
      if (err instanceof ApiError && err.code === 'auth.invalid') {
        setError(t('login.invalid'))
      } else {
        setError(t('common.error'))
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="dialog-backdrop" role="presentation" onMouseDown={(event) => {
      if (event.target === event.currentTarget) onClose()
    }}>
      <div className="dialog settings-dialog">
        <header className="dialog-head">
          <h2>{t('settings.title')}</h2>
          <button type="button" className="icon-button" aria-label={t('actions.close')} onClick={onClose}>
            <Icon name="x" size={18} />
          </button>
        </header>

        <section className="dialog-section">
          <h3>{t('settings.password')}</h3>
          <p className="dialog-hint">{t('settings.password_hint')}</p>
          <form className="password-form" onSubmit={savePassword}>
            {settings?.has_password ? (
              <label className="field">
                <span>{t('settings.current')}</span>
                <input type="password" value={current} onChange={(event) => setCurrent(event.target.value)} />
              </label>
            ) : null}
            <label className="field">
              <span>{t('settings.new')}</span>
              <input type="password" value={next} onChange={(event) => setNext(event.target.value)} />
            </label>
            <label className="field">
              <span>{t('settings.confirm')}</span>
              <input type="password" value={confirm} onChange={(event) => setConfirm(event.target.value)} />
            </label>
            {error ? <p className="dialog-error" role="alert">{error}</p> : null}
            <button type="submit" className="ghost-button" disabled={busy}>
              {busy ? t('common.loading') : t('settings.save')}
            </button>
          </form>
        </section>

        <section className="dialog-section">
          <h3>{t('settings.account')}</h3>
          {accounts.map((account) => (
            <div className="settings-row" key={account.id}>
              <span className="settings-label">{account.email}</span>
              <span className="settings-value">{account.name}</span>
            </div>
          ))}
        </section>

        {settings ? (
          <section className="dialog-section">
            <h3>{t('settings.storage')}</h3>
            <div className="settings-row">
              <span className="settings-label">DB</span>
              <span className="settings-value">{formatSize(settings.db_size)}</span>
            </div>
            <div className="settings-row">
              <span className="settings-label">{t('settings.backup')}</span>
              <span className="settings-value">{settings.backup_dir}</span>
            </div>
            <div className="settings-row">
              <span className="settings-label">{t('settings.backup_keep', { count: settings.backup_keep })}</span>
              <span className="settings-value">{settings.sync_every}</span>
            </div>
          </section>
        ) : null}

        <footer className="dialog-foot">
          <button type="button" className="ghost-button" onClick={() => void logout()}>
            <Icon name="logout" size={15} />
            {t('settings.logout')}
          </button>
          <button type="button" className="primary-button" onClick={onClose}>
            {t('actions.close')}
          </button>
        </footer>
      </div>
    </div>
  )
}
