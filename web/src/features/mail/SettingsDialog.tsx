import { useEffect, useState } from 'react'
import { useAuth } from '../../app/AuthProvider'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import { ApiError, api } from '../../lib/api'
import type { Account, Label, Settings, VirtualFolder } from '../../lib/api'
import { readDensity, saveDensity } from '../../lib/preferences'
import type { Density } from '../../lib/preferences'

interface SettingsDialogProps {
  accounts: Account[]
  labels: Label[]
  virtualFolders: VirtualFolder[]
  onClose: () => void
  onMessage: (message: string) => void
  onLabelsChanged: () => void
  onVirtualChanged: () => void
  onAccountsChanged: () => void
}

const LABEL_COLORS = ['blue', 'green', 'orange', 'red', 'purple', 'teal', 'yellow', 'pink']

function formatSize(bytes: number): string {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(0) + ' KB'
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
}

/** Настройки хаба: смена мастер-пароля, данные ящика, хранилище, выход. */
export function SettingsDialog({
  accounts,
  labels,
  virtualFolders,
  onClose,
  onMessage,
  onLabelsChanged,
  onVirtualChanged,
  onAccountsChanged
}: SettingsDialogProps) {
  const { t } = useI18n()
  const { logout } = useAuth()
  const [settings, setSettings] = useState<Settings | null>(null)
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [labelName, setLabelName] = useState('')
  const [labelColor, setLabelColor] = useState('blue')
  const [labelBusy, setLabelBusy] = useState(false)
  const [virtualName, setVirtualName] = useState('')
  const [virtualScope, setVirtualScope] = useState('all')
  const [virtualUnread, setVirtualUnread] = useState(false)
  const [virtualFlagged, setVirtualFlagged] = useState(false)
  const [virtualAttach, setVirtualAttach] = useState(false)
  const [virtualLabel, setVirtualLabel] = useState(0)
  const [virtualText, setVirtualText] = useState('')
  const [virtualBusy, setVirtualBusy] = useState(false)
  const [density, setDensity] = useState<Density>(readDensity)
  const [section, setSection] = useState('appearance')
  const [showAddAccount, setShowAddAccount] = useState(false)
  const [accountBusy, setAccountBusy] = useState(false)
  const [accountEmail, setAccountEmail] = useState('')
  const [accountName, setAccountName] = useState('')
  const [accountPassword, setAccountPassword] = useState('')
  const [imapHost, setImapHost] = useState('')
  const [imapPort, setImapPort] = useState('993')
  const [imapSecurity, setImapSecurity] = useState('ssl')
  const [smtpHost, setSmtpHost] = useState('')
  const [smtpPort, setSmtpPort] = useState('465')
  const [smtpSecurity, setSmtpSecurity] = useState('ssl')

  const changeDensity = (value: Density) => {
    setDensity(value)
    saveDensity(value)
  }

  const addAccount = async (event: React.FormEvent) => {
    event.preventDefault()
    if (accountBusy) return
    setAccountBusy(true)
    try {
      await api.addAccount({
        email: accountEmail.trim(),
        name: accountName.trim(),
        imap: {
          host: imapHost.trim(),
          port: Number(imapPort) || 993,
          security: imapSecurity,
          user: accountEmail.trim(),
          secret: accountPassword
        },
        smtp: {
          host: smtpHost.trim(),
          port: Number(smtpPort) || 465,
          security: smtpSecurity,
          user: accountEmail.trim(),
          secret: accountPassword
        }
      })
      setShowAddAccount(false)
      setAccountEmail('')
      setAccountName('')
      setAccountPassword('')
      setImapHost('')
      setSmtpHost('')
      onMessage(t('account.added'))
      onAccountsChanged()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'account.exists') {
        onMessage(t('account.exists'))
      } else if (err instanceof ApiError && err.code === 'account.invalid') {
        onMessage(t('account.invalid'))
      } else {
        onMessage(t('common.error'))
      }
    } finally {
      setAccountBusy(false)
    }
  }

  const deleteAccount = async (account: Account) => {
    if (accounts.length <= 1) {
      onMessage(t('account.last'))
      return
    }
    if (!window.confirm(t('account.delete_confirm'))) return
    try {
      await api.deleteAccount(account.id)
      onMessage(t('account.deleted'))
      onAccountsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const createLabel = async (event: React.FormEvent) => {
    event.preventDefault()
    const name = labelName.trim()
    if (!name || labelBusy) return
    setLabelBusy(true)
    try {
      await api.createLabel(name, labelColor)
      setLabelName('')
      onMessage(t('labels.created'))
      onLabelsChanged()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'label.exists') {
        onMessage(t('labels.exists'))
      } else {
        onMessage(t('common.error'))
      }
    } finally {
      setLabelBusy(false)
    }
  }

  const createVirtual = async (event: React.FormEvent) => {
    event.preventDefault()
    const name = virtualName.trim()
    if (!name || virtualBusy) return
    setVirtualBusy(true)
    try {
      await api.createVirtualFolder({
        name,
        scope: virtualScope,
        unread: virtualUnread,
        flagged: virtualFlagged,
        has_attach: virtualAttach,
        label_ids: virtualLabel > 0 ? [virtualLabel] : [],
        text: virtualText.trim()
      })
      setVirtualName('')
      setVirtualText('')
      setVirtualUnread(false)
      setVirtualFlagged(false)
      setVirtualAttach(false)
      setVirtualLabel(0)
      onMessage(t('virtual.created'))
      onVirtualChanged()
    } catch {
      onMessage(t('common.error'))
    } finally {
      setVirtualBusy(false)
    }
  }

  const deleteVirtual = async (item: VirtualFolder) => {
    if (!window.confirm(t('virtual.delete') + ': ' + (item.name ?? item.id) + '?')) return
    try {
      await api.deleteVirtualFolder(item.id)
      onMessage(t('virtual.deleted'))
      onVirtualChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const customVirtuals = virtualFolders.filter((item) => !item.builtin)

  const changeLabelColor = async (id: number, color: string) => {
    try {
      await api.updateLabelColor(id, color)
      onLabelsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const deleteLabel = async (label: Label) => {
    if (!window.confirm(t('labels.delete') + ': ' + label.name + '?')) return
    try {
      await api.deleteLabel(label.id)
      onMessage(t('labels.deleted'))
      onLabelsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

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

        <div className="settings-body">
          <nav className="settings-nav" aria-label={t('settings.title')}>
            {([
              ['appearance', 'settings.appearance'],
              ['password', 'settings.password'],
              ['accounts', 'settings.account'],
              ['labels', 'labels.title'],
              ['virtual', 'virtual.title'],
              ['storage', 'settings.storage']
            ] as const).map(([id, labelKey]) => (
              <button
                key={id}
                type="button"
                className={section === id ? 'is-active' : ''}
                aria-pressed={section === id}
                onClick={() => setSection(id)}
              >
                {t(labelKey)}
              </button>
            ))}
          </nav>
          <div className="settings-content" data-active={section}>
        <section className="dialog-section" data-section="appearance">
          <h3>{t('settings.appearance')}</h3>
          <div className="settings-row">
            <span className="settings-label">{t('settings.density')}</span>
            <select
              value={density}
              aria-label={t('settings.density')}
              onChange={(event) => changeDensity(event.target.value as Density)}
            >
              <option value="normal">{t('density.normal')}</option>
              <option value="compact">{t('density.compact')}</option>
              <option value="spacious">{t('density.spacious')}</option>
            </select>
          </div>
        </section>

        <section className="dialog-section" data-section="password">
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

        <section className="dialog-section" data-section="accounts">
          <h3>{t('settings.account')}</h3>
          {accounts.length === 0 ? <p className="dialog-hint">{t('account.no_mailboxes')}</p> : null}
          <ul className="label-settings-list">
            {accounts.map((account) => (
              <li className="label-settings-row" key={account.id}>
                <span className="label-settings-name">{account.email}</span>
                <span className="label-settings-key">{account.name}</span>
                <button
                  type="button"
                  className="icon-button"
                  title={t('account.delete')}
                  aria-label={t('account.delete')}
                  onClick={() => void deleteAccount(account)}
                >
                  <Icon name="trash" size={15} />
                </button>
              </li>
            ))}
          </ul>
          {showAddAccount ? (
            <form className="account-form" onSubmit={addAccount}>
              <input placeholder={t('account.email')} value={accountEmail} onChange={(event) => setAccountEmail(event.target.value)} required />
              <input placeholder={t('account.name')} value={accountName} onChange={(event) => setAccountName(event.target.value)} />
              <input type="password" placeholder={t('account.password')} value={accountPassword} onChange={(event) => setAccountPassword(event.target.value)} required />
              <div className="account-form-row">
                <span className="settings-label">{t('account.imap')}</span>
                <input placeholder={t('account.host')} value={imapHost} onChange={(event) => setImapHost(event.target.value)} required />
                <input placeholder={t('account.port')} value={imapPort} onChange={(event) => setImapPort(event.target.value)} />
                <select value={imapSecurity} onChange={(event) => setImapSecurity(event.target.value)}>
                  <option value="ssl">SSL</option>
                  <option value="starttls">STARTTLS</option>
                </select>
              </div>
              <div className="account-form-row">
                <span className="settings-label">{t('account.smtp')}</span>
                <input placeholder={t('account.host')} value={smtpHost} onChange={(event) => setSmtpHost(event.target.value)} required />
                <input placeholder={t('account.port')} value={smtpPort} onChange={(event) => setSmtpPort(event.target.value)} />
                <select value={smtpSecurity} onChange={(event) => setSmtpSecurity(event.target.value)}>
                  <option value="ssl">SSL</option>
                  <option value="starttls">STARTTLS</option>
                </select>
              </div>
              <div className="rule-inline">
                <button type="button" className="ghost-button" onClick={() => setShowAddAccount(false)}>
                  {t('actions.cancel')}
                </button>
                <button type="submit" className="primary-button" disabled={accountBusy}>
                  {accountBusy ? t('common.loading') : t('account.add')}
                </button>
              </div>
            </form>
          ) : (
            <button type="button" className="ghost-button" onClick={() => setShowAddAccount(true)}>
              {t('account.add')}
            </button>
          )}
        </section>

        <section className="dialog-section" data-section="labels">
          <h3>{t('labels.title')}</h3>
          <form className="label-create" onSubmit={createLabel}>
            <input
              value={labelName}
              onChange={(event) => setLabelName(event.target.value)}
              placeholder={t('labels.name')}
              aria-label={t('labels.name')}
            />
            <select
              value={labelColor}
              onChange={(event) => setLabelColor(event.target.value)}
              aria-label={t('labels.color')}
            >
              {LABEL_COLORS.map((color) => (
                <option key={color} value={color}>{t('color.' + color)}</option>
              ))}
            </select>
            <button type="submit" className="ghost-button" disabled={labelBusy || !labelName.trim()}>
              {t('labels.create')}
            </button>
          </form>
          {labels.length === 0 ? <p className="dialog-hint">{t('labels.empty')}</p> : null}
          <ul className="label-settings-list">
            {labels.map((label) => (
              <li className="label-settings-row" key={label.id}>
                <span className={'label-dot color-' + label.color} aria-hidden="true" />
                <span className="label-settings-name">{label.name}</span>
                <code className="label-settings-key">{label.keyword}</code>
                <select
                  value={label.color}
                  aria-label={t('labels.color')}
                  onChange={(event) => void changeLabelColor(label.id, event.target.value)}
                >
                  {LABEL_COLORS.map((color) => (
                    <option key={color} value={color}>{t('color.' + color)}</option>
                  ))}
                </select>
                <button
                  type="button"
                  className="icon-button"
                  title={t('labels.delete')}
                  aria-label={t('labels.delete')}
                  onClick={() => void deleteLabel(label)}
                >
                  <Icon name="trash" size={15} />
                </button>
              </li>
            ))}
          </ul>
        </section>

        <section className="dialog-section" data-section="virtual">
          <h3>{t('virtual.title')}</h3>
          <form className="virtual-create" onSubmit={createVirtual}>
            <input
              value={virtualName}
              onChange={(event) => setVirtualName(event.target.value)}
              placeholder={t('virtual.name')}
              aria-label={t('virtual.name')}
            />
            <select
              value={virtualScope}
              onChange={(event) => setVirtualScope(event.target.value)}
              aria-label={t('virtual.scope')}
            >
              <option value="inbox">{t('virtual.scope.inbox')}</option>
              <option value="all">{t('virtual.scope.all')}</option>
              <option value="any">{t('virtual.scope.any')}</option>
            </select>
            <select
              value={virtualLabel}
              onChange={(event) => setVirtualLabel(Number(event.target.value))}
              aria-label={t('virtual.label')}
            >
              <option value={0}>{t('virtual.label_any')}</option>
              {labels.map((label) => (
                <option key={label.id} value={label.id}>{label.name}</option>
              ))}
            </select>
            <input
              value={virtualText}
              onChange={(event) => setVirtualText(event.target.value)}
              placeholder={t('virtual.text')}
              aria-label={t('virtual.text')}
            />
            <label className="check-row">
              <input type="checkbox" checked={virtualUnread} onChange={(event) => setVirtualUnread(event.target.checked)} />
              {t('virtual.only_unread')}
            </label>
            <label className="check-row">
              <input type="checkbox" checked={virtualFlagged} onChange={(event) => setVirtualFlagged(event.target.checked)} />
              {t('virtual.only_flagged')}
            </label>
            <label className="check-row">
              <input type="checkbox" checked={virtualAttach} onChange={(event) => setVirtualAttach(event.target.checked)} />
              {t('virtual.only_attach')}
            </label>
            <button type="submit" className="ghost-button" disabled={virtualBusy || !virtualName.trim()}>
              {t('virtual.create')}
            </button>
          </form>
          {customVirtuals.length === 0 ? <p className="dialog-hint">{t('virtual.empty')}</p> : null}
          <ul className="label-settings-list">
            {customVirtuals.map((item) => (
              <li className="label-settings-row" key={item.id}>
                <span className="label-settings-name">{item.name ?? item.id}</span>
                <button
                  type="button"
                  className="icon-button"
                  title={t('virtual.delete')}
                  aria-label={t('virtual.delete')}
                  onClick={() => void deleteVirtual(item)}
                >
                  <Icon name="trash" size={15} />
                </button>
              </li>
            ))}
          </ul>
        </section>

        {settings ? (
          <section className="dialog-section" data-section="storage">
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
          </div>
        </div>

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
