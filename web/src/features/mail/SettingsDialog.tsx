import { useEffect, useState } from 'react'
import { useAuth } from '../../app/AuthProvider'
import { Icon } from '../../components/icons'
import { FoldersDialog } from './FoldersDialog'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import type { ThemeMode } from '../../theme'
import { ApiError, api } from '../../lib/api'
import type { Account, Folder, Label, Settings, VirtualFolder } from '../../lib/api'
import { readDensity, readPageSize, saveDensity, savePageSize } from '../../lib/preferences'
import type { Density } from '../../lib/preferences'

interface SettingsDialogProps {
  accounts: Account[]
  folders: Folder[]
  labels: Label[]
  virtualFolders: VirtualFolder[]
  onClose: () => void
  onMessage: (message: string) => void
  onLabelsChanged: () => void
  onVirtualChanged: () => void
  onAccountsChanged: () => void
  onPageSizeChanged: (size: number) => void
}

const LABEL_COLORS = ['blue', 'green', 'orange', 'red', 'purple', 'teal', 'yellow', 'pink']
const ACCOUNT_COLORS = ['#1a73e8', '#188038', '#d93025', '#a142f4', '#e8710a', '#0d9488']
const ACCOUNT_COLOR_KEYS: Record<string, string> = {
  '#1a73e8': 'blue',
  '#188038': 'green',
  '#d93025': 'red',
  '#a142f4': 'purple',
  '#e8710a': 'orange',
  '#0d9488': 'teal'
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return bytes + ' B'
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(0) + ' KB'
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB'
}

/** Настройки хаба: смена мастер-пароля, данные ящика, хранилище, выход. */
export function SettingsDialog({
  accounts,
  folders,
  labels,
  virtualFolders,
  onClose,
  onMessage,
  onLabelsChanged,
  onVirtualChanged,
  onAccountsChanged,
  onPageSizeChanged
}: SettingsDialogProps) {
  const { t, locale, setLocale } = useI18n()
  const { mode: themeMode, setMode: setThemeMode } = useTheme()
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
  const [virtualEditID, setVirtualEditID] = useState<string | null>(null)
  const [density, setDensity] = useState<Density>(readDensity)
  const [section, setSection] = useState('appearance')
  const [pageSize, setPageSize] = useState(readPageSize)
  const [showAddAccount, setShowAddAccount] = useState(false)
  const [accountBusy, setAccountBusy] = useState(false)
  const [accountEmail, setAccountEmail] = useState('')
  const [accountName, setAccountName] = useState('')
  const [accountPassword, setAccountPassword] = useState('')
  const [accountColor, setAccountColor] = useState(ACCOUNT_COLORS[0])
  const [foldersAccount, setFoldersAccount] = useState<Account | null>(null)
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

  const changePageSize = (value: number) => {
    setPageSize(value)
    savePageSize(value)
    onPageSizeChanged(value)
  }

  const addAccount = async (event: React.FormEvent) => {
    event.preventDefault()
    if (accountBusy) return
    setAccountBusy(true)
    try {
      await api.addAccount({
        email: accountEmail.trim(),
        name: accountName.trim(),
        color: accountColor,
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
      setAccountColor(ACCOUNT_COLORS[0])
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

  const changeAccountName = async (account: Account, name: string) => {
    try {
      await api.updateAccount(account.id, { name, color: account.color, enabled: account.enabled })
      onMessage(t('account.saved'))
      onAccountsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const changeAccountColor = async (account: Account, color: string) => {
    try {
      await api.updateAccount(account.id, { name: account.name, color, enabled: account.enabled })
      onMessage(t('account.saved'))
      onAccountsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const toggleAccountEnabled = async (account: Account, enabled: boolean) => {
    try {
      await api.updateAccount(account.id, { name: account.name, color: account.color, enabled })
      onAccountsChanged()
    } catch {
      onMessage(t('common.error'))
    }
  }

  const testAccount = async (account: Account) => {
    try {
      await api.testAccount(account.id)
      onMessage(t('account.test_ok'))
    } catch {
      onMessage(t('account.test_failed'))
    }
  }

  const syncAccount = async (account: Account) => {
    try {
      await api.syncAccount(account.id)
      onMessage(t('account.sync_started'))
    } catch {
      onMessage(t('common.error'))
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

  const resetVirtual = () => {
    setVirtualEditID(null)
    setVirtualName('')
    setVirtualText('')
    setVirtualUnread(false)
    setVirtualFlagged(false)
    setVirtualAttach(false)
    setVirtualLabel(0)
  }

  const startEditVirtual = (item: VirtualFolder) => {
    setVirtualEditID(item.id)
    setVirtualName(item.name ?? '')
    setVirtualScope(item.rules.scope || 'all')
    setVirtualUnread(item.rules.unread)
    setVirtualFlagged(item.rules.flagged)
    setVirtualAttach(item.rules.has_attach)
    setVirtualLabel(item.rules.label_ids?.[0] ?? 0)
    setVirtualText(item.rules.text ?? '')
  }

  const createVirtual = async (event: React.FormEvent) => {
    event.preventDefault()
    const name = virtualName.trim()
    if (!name || virtualBusy) return
    setVirtualBusy(true)
    const payload = {
      name,
      scope: virtualScope,
      unread: virtualUnread,
      flagged: virtualFlagged,
      has_attach: virtualAttach,
      label_ids: virtualLabel > 0 ? [virtualLabel] : [],
      text: virtualText.trim()
    }
    try {
      if (virtualEditID) {
        await api.updateVirtualFolder(virtualEditID, payload)
        onMessage(t('virtual.saved'))
      } else {
        await api.createVirtualFolder(payload)
        onMessage(t('virtual.created'))
      }
      resetVirtual()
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
              ['storage', 'settings.storage'],
              ['about', 'settings.about']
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
            <span className="settings-label">{t('settings.theme')}</span>
            <select
              value={themeMode}
              aria-label={t('settings.theme')}
              onChange={(event) => setThemeMode(event.target.value as ThemeMode)}
            >
              <option value="light">{t('theme.light')}</option>
              <option value="dark">{t('theme.dark')}</option>
              <option value="system">{t('theme.system')}</option>
            </select>
          </div>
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
          <div className="settings-row">
            <span className="settings-label">{t('settings.page_size')}</span>
            <select
              value={pageSize}
              aria-label={t('settings.page_size')}
              onChange={(event) => changePageSize(Number(event.target.value))}
            >
              {[25, 50, 100, 200].map((size) => (
                <option key={size} value={size}>{size}</option>
              ))}
            </select>
          </div>
          <div className="settings-row settings-hotkeys">
            <span className="settings-label">{t('settings.hotkeys')}</span>
            <span className="settings-value">j / k, u, s, Del, Esc, /</span>
          </div>
          <div className="settings-row">
            <span className="settings-label">{t('settings.language')}</span>
            <select
              value={locale}
              aria-label={t('settings.language')}
              onChange={(event) => setLocale(event.target.value === 'en' ? 'en' : 'ru')}
            >
              <option value="ru">Русский</option>
              <option value="en">English</option>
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
              <li className={'label-settings-row account-row' + (account.enabled ? '' : ' is-disabled')} key={account.id}>
                <input
                  type="checkbox"
                  checked={account.enabled}
                  aria-label={t('account.enabled')}
                  title={t('account.enabled')}
                  onChange={(event) => void toggleAccountEnabled(account, event.target.checked)}
                />
                <span className="account-dot" style={{ background: account.color || 'var(--color-primary)' }} aria-hidden="true" />
                <span className="label-settings-name">{account.email}</span>
                <input
                  className="account-name-input"
                  defaultValue={account.name}
                  aria-label={t('account.name')}
                  onBlur={(event) => {
                    const value = event.target.value.trim()
                    if (value !== account.name) void changeAccountName(account, value)
                  }}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter') (event.target as HTMLInputElement).blur()
                  }}
                />
                <select
                  value={account.color || ACCOUNT_COLORS[0]}
                  aria-label={t('account.color')}
                  onChange={(event) => void changeAccountColor(account, event.target.value)}
                >
                  {ACCOUNT_COLORS.map((color) => (
                    <option key={color} value={color}>{t('color.' + ACCOUNT_COLOR_KEYS[color])}</option>
                  ))}
                </select>
                <button
                  type="button"
                  className="icon-button"
                  title={t('folders.title')}
                  aria-label={t('folders.title')}
                  onClick={() => setFoldersAccount(account)}
                >
                  <Icon name="folder" size={15} />
                </button>
                <button
                  type="button"
                  className="icon-button"
                  title={t('account.test')}
                  aria-label={t('account.test')}
                  onClick={() => void testAccount(account)}
                >
                  <Icon name="check" size={15} />
                </button>
                <button
                  type="button"
                  className="icon-button"
                  title={t('account.sync')}
                  aria-label={t('account.sync')}
                  onClick={() => void syncAccount(account)}
                >
                  <Icon name="refresh" size={15} />
                </button>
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
                <span className="settings-label">{t('account.color')}</span>
                <select value={accountColor} aria-label={t('account.color')} onChange={(event) => setAccountColor(event.target.value)}>
                  {ACCOUNT_COLORS.map((color) => (
                    <option key={color} value={color}>{t('color.' + ACCOUNT_COLOR_KEYS[color])}</option>
                  ))}
                </select>
              </div>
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
            <div className="rule-inline">
              {virtualEditID ? (
                <button type="button" className="ghost-button" onClick={resetVirtual}>
                  {t('actions.cancel')}
                </button>
              ) : null}
              <button type="submit" className="ghost-button" disabled={virtualBusy || !virtualName.trim()}>
                {virtualEditID ? t('virtual.save') : t('virtual.create')}
              </button>
            </div>
          </form>
          {customVirtuals.length === 0 ? <p className="dialog-hint">{t('virtual.empty')}</p> : null}
          <ul className="label-settings-list">
            {customVirtuals.map((item) => (
              <li className="label-settings-row" key={item.id}>
                <span className="label-settings-name">{item.name ?? item.id}</span>
                <button
                  type="button"
                  className="ghost-button folder-row-action"
                  onClick={() => startEditVirtual(item)}
                >
                  {t('virtual.edit')}
                </button>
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

        <section className="dialog-section" data-section="about">
          <h3>{t('settings.about')}</h3>
          <p className="dialog-hint">{t('about.text')}</p>
          <div className="settings-row">
            <span className="settings-label">{t('about.version')}</span>
            <span className="settings-value">0.2.0</span>
          </div>
          <div className="settings-row">
            <span className="settings-label">{t('about.stack')}</span>
            <span className="settings-value">Go, SQLite, React</span>
          </div>
          <div className="settings-row">
            <span className="settings-label">{t('about.security')}</span>
            <span className="settings-value">{t('about.security_text')}</span>
          </div>
        </section>
          </div>
        </div>

        {foldersAccount ? (
          <FoldersDialog
            account={foldersAccount}
            folders={folders}
            onClose={() => setFoldersAccount(null)}
            onMessage={onMessage}
            onChanged={onAccountsChanged}
          />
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
