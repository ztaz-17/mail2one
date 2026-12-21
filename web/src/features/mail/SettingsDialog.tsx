import { useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import { VirtualFoldersSection } from './VirtualFoldersSection'
import { SettingsThemeSection } from './SettingsThemeSection'
import { SettingsDiagnosticsSection } from './SettingsDiagnosticsSection'
import { SettingsPluginsSection } from './SettingsPluginsSection'
import { SettingsAutoresponderSection } from './SettingsAutoresponderSection'
import { SettingsSenderListsSection } from './SettingsSenderListsSection'
import { SettingsRemindersSection } from './SettingsRemindersSection'
import { SettingsLabelsSection } from './SettingsLabelsSection'
import { SettingsAccountsSection } from './SettingsAccountsSection'
import { SettingsSignaturesSection } from './SettingsSignaturesSection'
import { SettingsTemplatesSection } from './SettingsTemplatesSection'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { ApiError, api } from '../../lib/api'
import type { Account, Branding, Folder, Label, Settings, VirtualFolder } from '../../lib/api'
import { brandIconFromFile } from '../../lib/brandIcon'
import { readIdleLockMinutes, readPageSize, readReadingAction, readSendDelay, readSendShortcut, saveIdleLockMinutes, savePageSize, saveReadingAction, saveSendDelay, saveSendShortcut } from '../../lib/preferences'
import type { ReadingAction, SendShortcut } from '../../lib/preferences'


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
  onBrandingChanged: (brand: Branding) => void
  loginName: string
  onLoginChanged: (login: string) => void
  section: string
  onSectionChange: (section: string) => void
  onPageSizeChanged: (size: number) => void
  onPluginsChanged: () => void
}

type DelayUnit = 'sec' | 'min' | 'hour'
type IdleUnit = 'min' | 'hour'

function decomposeDelay(seconds: number): { mode: 'now' | 'delay'; amount: string; unit: DelayUnit } {
  if (!Number.isFinite(seconds) || seconds <= 0) return { mode: 'now', amount: '30', unit: 'sec' }
  if (seconds % 3600 === 0) return { mode: 'delay', amount: String(seconds / 3600), unit: 'hour' }
  if (seconds % 60 === 0) return { mode: 'delay', amount: String(seconds / 60), unit: 'min' }
  return { mode: 'delay', amount: String(seconds), unit: 'sec' }
}

function decomposeIdle(minutes: number): { mode: 'off' | 'delay'; amount: string; unit: IdleUnit } {
  if (!Number.isFinite(minutes) || minutes <= 0) return { mode: 'off', amount: '15', unit: 'min' }
  if (minutes % 60 === 0) return { mode: 'delay', amount: String(minutes / 60), unit: 'hour' }
  return { mode: 'delay', amount: String(minutes), unit: 'min' }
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
  onBrandingChanged,
  loginName,
  onLoginChanged,
  section,
  onSectionChange,
  onPageSizeChanged,
  onPluginsChanged
}: SettingsDialogProps) {
  const { t, locale, setLocale } = useI18n()
  const { templates } = useTheme()
  const [settings, setSettings] = useState<Settings | null>(null)
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [pageSize, setPageSize] = useState(readPageSize)
  const [afterAction, setAfterActionState] = useState<ReadingAction>(readReadingAction)
  const [sendMode, setSendMode] = useState<'now' | 'delay'>(() => decomposeDelay(readSendDelay()).mode)
  const [sendAmount, setSendAmount] = useState(() => decomposeDelay(readSendDelay()).amount)
  const [sendUnit, setSendUnit] = useState<DelayUnit>(() => decomposeDelay(readSendDelay()).unit)
  const [idleMode, setIdleMode] = useState<'off' | 'delay'>(() => decomposeIdle(readIdleLockMinutes()).mode)
  const [idleAmount, setIdleAmount] = useState(() => decomposeIdle(readIdleLockMinutes()).amount)
  const [idleUnit, setIdleUnit] = useState<IdleUnit>(() => decomposeIdle(readIdleLockMinutes()).unit)
  const [sendShortcut, setSendShortcutState] = useState<SendShortcut>(readSendShortcut)
  const [brandTitle, setBrandTitle] = useState('mail2one')
  const [brandIcon, setBrandIcon] = useState('')
  const [savedBrand, setSavedBrand] = useState<Branding>({ title: 'mail2one', icon: '' })
  const [brandBusy, setBrandBusy] = useState(false)
  const [loginValue, setLoginValue] = useState(loginName)
  const [savedLogin, setSavedLogin] = useState(loginName)
  const [loginBusy, setLoginBusy] = useState(false)
  const [loginError, setLoginError] = useState('')

  const sendDelaySeconds = (amount: string, unit: DelayUnit): number => {
    const value = Number(amount)
    if (!Number.isFinite(value) || value < 1) return 0
    const factor = unit === 'hour' ? 3600 : unit === 'min' ? 60 : 1
    return Math.min(86400, Math.max(1, Math.round(value * factor)))
  }

  const applySendDelay = (amount: string, unit: DelayUnit) => {
    const seconds = sendDelaySeconds(amount, unit)
    if (seconds <= 0) return
    saveSendDelay(seconds)
  }

  const changeSendMode = (value: string) => {
    if (value === 'now') {
      setSendMode('now')
      saveSendDelay(0)
      return
    }
    setSendMode('delay')
    if (sendDelaySeconds(sendAmount, sendUnit) <= 0) {
      setSendAmount('30')
      setSendUnit('sec')
      saveSendDelay(30)
    } else {
      applySendDelay(sendAmount, sendUnit)
    }
  }

  const changeSendAmount = (value: string) => {
    setSendAmount(value)
    applySendDelay(value, sendUnit)
  }

  const changeSendUnit = (value: string) => {
    const unit = (value === 'hour' ? 'hour' : value === 'min' ? 'min' : 'sec') as DelayUnit
    setSendUnit(unit)
    applySendDelay(sendAmount, unit)
  }

  const idleLockMinutes = (amount: string, unit: IdleUnit): number => {
    const value = Number(amount)
    if (!Number.isFinite(value) || value < 1) return 0
    return Math.min(10080, Math.max(1, Math.round(value * (unit === 'hour' ? 60 : 1))))
  }

  const applyIdleLock = (amount: string, unit: IdleUnit) => {
    const minutes = idleLockMinutes(amount, unit)
    if (minutes <= 0) return
    saveIdleLockMinutes(minutes)
  }

  const changeIdleMode = (value: string) => {
    if (value === 'off') {
      setIdleMode('off')
      saveIdleLockMinutes(0)
      return
    }
    setIdleMode('delay')
    if (idleLockMinutes(idleAmount, idleUnit) <= 0) {
      setIdleAmount('15')
      setIdleUnit('min')
      saveIdleLockMinutes(15)
    } else {
      applyIdleLock(idleAmount, idleUnit)
    }
  }

  const changeIdleAmount = (value: string) => {
    setIdleAmount(value)
    applyIdleLock(value, idleUnit)
  }

  const changeIdleUnit = (value: string) => {
    const unit: IdleUnit = value === 'hour' ? 'hour' : 'min'
    setIdleUnit(unit)
    applyIdleLock(idleAmount, unit)
  }

  const changeSendShortcut = (value: string) => {
    const shortcut: SendShortcut = value === 'enter' ? 'enter' : 'ctrl-enter'
    setSendShortcutState(shortcut)
    saveSendShortcut(shortcut)
  }

  const pickBrandIcon = async (event: React.ChangeEvent<HTMLInputElement>) => {
    const input = event.target
    const file = input.files?.[0] ?? null
    input.value = ''
    if (!file) return
    try {
      setBrandIcon(await brandIconFromFile(file))
    } catch (err) {
      const message = err instanceof Error && err.message === 'icon-size' ? t('brand.icon_size') : t('brand.icon_type')
      onMessage(message)
    }
  }

  const saveBranding = async () => {
    if (brandBusy) return
    setBrandBusy(true)
    try {
      const saved = await api.saveBranding({ title: brandTitle.trim() || 'mail2one', icon: brandIcon })
      setSavedBrand(saved)
      setBrandTitle(saved.title)
      setBrandIcon(saved.icon)
      onBrandingChanged(saved)
      onMessage(t('brand.saved'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setBrandBusy(false)
    }
  }

  const saveLogin = async () => {
    if (loginBusy) return
    setLoginBusy(true)
    setLoginError('')
    try {
      const info = await api.saveLogin(loginValue.trim())
      setLoginValue(info.login)
      setSavedLogin(info.login)
      onLoginChanged(info.login)
      onMessage(t('settings.login_saved'))
    } catch (err) {
      setLoginError(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setLoginBusy(false)
    }
  }

  const changePageSize = (value: number) => {
    setPageSize(value)
    savePageSize(value)
    onPageSizeChanged(value)
  }

  const changeAfterAction = (value: string) => {
    const action: ReadingAction = value === 'list' ? 'list' : 'next'
    setAfterActionState(action)
    saveReadingAction(action)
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
    api
      .branding()
      .then((brand) => {
        if (!alive) return
        setBrandTitle(brand.title)
        setBrandIcon(brand.icon)
        setSavedBrand(brand)
      })
      .catch(() => undefined)
    api
      .auth()
      .then((info) => {
        if (!alive) return
        setLoginValue(info.login)
        setSavedLogin(info.login)
      })
      .catch(() => undefined)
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

  const appearanceSection = templates['settings-appearance'] ? (
    <ThemeTemplate
      html={templates['settings-appearance']}
      t={t}
      data={{
        pageSizeOptions: [25, 50, 100, 200].map((value) => ({
          value: String(value), label: String(value), active: pageSize === value
        })),
        afterActionOptions: [
          { value: 'next', label: t('settings.after_action.next'), active: afterAction === 'next' },
          { value: 'list', label: t('settings.after_action.list'), active: afterAction === 'list' }
        ],
        shortcutOptions: [
          { value: 'ctrl-enter', label: 'Ctrl+Enter', active: sendShortcut === 'ctrl-enter' },
          { value: 'enter', label: 'Enter', active: sendShortcut === 'enter' }
        ],
        languages: [
          { value: 'ru', label: 'Русский' },
          { value: 'en', label: 'English' }
        ],
        sendModes: [
          { value: 'now', label: t('settings.send_delay.now') },
          { value: 'delay', label: t('settings.send_delay.custom') }
        ],
        sendUnits: [
          { value: 'sec', label: t('settings.unit.sec') },
          { value: 'min', label: t('settings.unit.min') },
          { value: 'hour', label: t('settings.unit.hour') }
        ],
        idleModes: [
          { value: 'off', label: t('settings.idle_lock.off') },
          { value: 'delay', label: t('settings.idle_lock.custom') }
        ],
        idleUnits: [
          { value: 'min', label: t('settings.unit.min') },
          { value: 'hour', label: t('settings.unit.hour') }
        ],
        sendDelayed: sendMode === 'delay',
        idleDelayed: idleMode === 'delay',
        brandTitle,
        brandIcon,
        hasBrandIcon: Boolean(brandIcon),
        brandDisabled: brandBusy || (brandTitle.trim() === savedBrand.title && brandIcon === savedBrand.icon),
        brandSaveLabel: brandBusy ? t('common.loading') : t('brand.save')
      }}
      models={{
        sendMode: { value: sendMode, onChange: changeSendMode },
        sendAmount: { value: sendAmount, onChange: changeSendAmount },
        sendUnit: { value: sendUnit, onChange: changeSendUnit },
        idleMode: { value: idleMode, onChange: changeIdleMode },
        idleAmount: { value: idleAmount, onChange: changeIdleAmount },
        idleUnit: { value: idleUnit, onChange: changeIdleUnit },
        brandTitle: { value: brandTitle, onChange: setBrandTitle },
        language: { value: locale, onChange: (value: string) => setLocale(value === 'en' ? 'en' : 'ru') }
      }}
      actions={{
        changePageSize: (_event, value) => changePageSize(Number(value)),
        setAfterAction: (_event, value) => changeAfterAction(value),
        setSendShortcut: (_event, value) => changeSendShortcut(value),
        saveBranding: () => void saveBranding(),
        pickBrandIcon: (event) => void pickBrandIcon(event as React.ChangeEvent<HTMLInputElement>),
        removeBrandIcon: () => setBrandIcon('')
      }}
    />
  ) : (
    <div className="settings-stack">
      <div className="settings-card">
        <h2 className="settings-card-title">{t('brand.title')}</h2>
        <p className="settings-card-sub">{t('brand.hint')}</p>
        <div className="settings-row">
          <div className="settings-row-text">
            <span className="settings-label">{t('brand.name')}</span>
            <span className="settings-desc">{t('brand.name_hint')}</span>
          </div>
          <div className="settings-row-control">
            <input value={brandTitle} maxLength={40} placeholder="mail2one" onChange={(event) => setBrandTitle(event.target.value)} aria-label={t('brand.name')} />
          </div>
        </div>
        <div className="settings-row">
          <div className="settings-row-text">
            <span className="settings-label">{t('brand.icon')}</span>
            <span className="settings-desc">{t('brand.icon_hint')}</span>
          </div>
          <div className="settings-row-control">
            {brandIcon ? <span className="brand-preview"><img src={brandIcon} alt="" /></span> : <span className="brand-preview"><Icon name="mail" size={18} /></span>}
            <label className="ghost-button">
              {t('brand.pick')}
              <input type="file" accept="image/png,image/jpeg,image/webp,image/gif" hidden onChange={(event) => { void pickBrandIcon(event) }} />
            </label>
            {brandIcon ? <button type="button" className="ghost-button" onClick={() => setBrandIcon('')}>{t('brand.remove')}</button> : null}
          </div>
        </div>
        <div className="rule-inline">
          <button type="button" className="primary-button" disabled={brandBusy || (brandTitle.trim() === savedBrand.title && brandIcon === savedBrand.icon)} onClick={() => void saveBranding()}>{brandBusy ? t('common.loading') : t('brand.save')}</button>
        </div>
      </div>
      <div className="settings-card">
        <h2 className="settings-card-title">{t('settings.appearance')}</h2>
        <p className="settings-card-sub">{t('settings.appearance_hint')}</p>
        <div className="settings-row">
          <div className="settings-row-text">
            <span className="settings-label">{t('settings.page_size')}</span>
            <span className="settings-desc">{t('settings.page_size_hint')}</span>
          </div>
          <div className="settings-row-control settings-segmented">
            {[25, 50, 100, 200].map((value) => (
              <button key={value} type="button" className={pageSize === value ? 'is-active' : ''} onClick={() => changePageSize(value)}>{value}</button>
            ))}
          </div>
        </div>
        <div className="settings-row">
          <div className="settings-row-text">
            <span className="settings-label">{t('settings.after_action')}</span>
            <span className="settings-desc">{t('settings.after_action_hint')}</span>
          </div>
          <div className="settings-row-control settings-segmented">
            <button type="button" className={afterAction === 'next' ? 'is-active' : ''} onClick={() => changeAfterAction('next')}>{t('settings.after_action.next')}</button>
            <button type="button" className={afterAction === 'list' ? 'is-active' : ''} onClick={() => changeAfterAction('list')}>{t('settings.after_action.list')}</button>
          </div>
        </div>
        <div className="settings-row">
          <div className="settings-row-text">
            <span className="settings-label">{t('settings.send_delay')}</span>
            <span className="settings-desc">{t('settings.send_delay_hint')}</span>
          </div>
          <div className="settings-row-control duration-control">
            <select value={sendMode} onChange={(event) => changeSendMode(event.target.value)} aria-label={t('settings.send_delay')}>
              <option value="now">{t('settings.send_delay.now')}</option>
              <option value="delay">{t('settings.send_delay.custom')}</option>
            </select>
            {sendMode === 'delay' ? (
              <>
                <input type="number" min={1} value={sendAmount} onChange={(event) => changeSendAmount(event.target.value)} aria-label={t('settings.amount')} />
                <select value={sendUnit} onChange={(event) => changeSendUnit(event.target.value)} aria-label={t('settings.unit')}>
                  <option value="sec">{t('settings.unit.sec')}</option>
                  <option value="min">{t('settings.unit.min')}</option>
                  <option value="hour">{t('settings.unit.hour')}</option>
                </select>
              </>
            ) : null}
          </div>
        </div>
        <div className="settings-row">
          <div className="settings-row-text">
            <span className="settings-label">{t('settings.send_shortcut')}</span>
            <span className="settings-desc">{t('settings.send_shortcut_hint')}</span>
          </div>
          <div className="settings-row-control settings-segmented">
            <button type="button" className={sendShortcut === 'ctrl-enter' ? 'is-active' : ''} onClick={() => changeSendShortcut('ctrl-enter')}>Ctrl+Enter</button>
            <button type="button" className={sendShortcut === 'enter' ? 'is-active' : ''} onClick={() => changeSendShortcut('enter')}>Enter</button>
          </div>
        </div>
        <div className="settings-row">
          <div className="settings-row-text">
            <span className="settings-label">{t('settings.idle_lock')}</span>
            <span className="settings-desc">{t('settings.idle_lock_hint')}</span>
          </div>
          <div className="settings-row-control duration-control">
            <select value={idleMode} onChange={(event) => changeIdleMode(event.target.value)} aria-label={t('settings.idle_lock')}>
              <option value="off">{t('settings.idle_lock.off')}</option>
              <option value="delay">{t('settings.idle_lock.custom')}</option>
            </select>
            {idleMode === 'delay' ? (
              <>
                <input type="number" min={1} value={idleAmount} onChange={(event) => changeIdleAmount(event.target.value)} aria-label={t('settings.amount')} />
                <select value={idleUnit} onChange={(event) => changeIdleUnit(event.target.value)} aria-label={t('settings.unit')}>
                  <option value="min">{t('settings.unit.min')}</option>
                  <option value="hour">{t('settings.unit.hour')}</option>
                </select>
              </>
            ) : null}
          </div>
        </div>
        <div className="settings-row">
          <div className="settings-row-text">
            <span className="settings-label">{t('settings.language')}</span>
            <span className="settings-desc">{t('settings.language_hint')}</span>
          </div>
          <div className="settings-row-control">
            <select value={locale} onChange={(event) => setLocale(event.target.value === 'en' ? 'en' : 'ru')} aria-label={t('settings.language')}>
              <option value="ru">Русский</option>
              <option value="en">English</option>
            </select>
          </div>
        </div>
      </div>
    </div>
  )

  const passwordSection = templates['settings-password'] ? (
    <ThemeTemplate
      html={templates['settings-password']}
      t={t}
      data={{
        hasCurrent: Boolean(settings?.has_password),
        error,
        busy,
        submitLabel: busy ? t('common.loading') : t('settings.save'),
        loginError,
        loginDisabled: loginBusy || loginValue.trim() === savedLogin,
        loginSaveLabel: loginBusy ? t('common.loading') : t('settings.login_save')
      }}
      models={{
        loginValue: { value: loginValue, onChange: setLoginValue },
        current: { value: current, onChange: setCurrent },
        next: { value: next, onChange: setNext },
        confirm: { value: confirm, onChange: setConfirm }
      }}
      actions={{
        saveLogin: (event) => {
          if (event && typeof event.preventDefault === 'function') event.preventDefault()
          void saveLogin()
        },
        save: (event) => void savePassword(event as React.FormEvent)
      }}
    />
  ) : (
    <section className="dialog-section" data-section="password">
      <h3>{t('settings.password')}</h3>
      <p className="dialog-hint">{t('settings.password_hint')}</p>
      <form className="password-form" onSubmit={(event) => { event.preventDefault(); void saveLogin() }}>
        <h4 className="settings-subhead">{t('settings.login_subhead')}</h4>
        <label className="field">
          <span>{t('settings.login')}</span>
          <input type="text" autoComplete="username" placeholder="admin" value={loginValue} onChange={(event) => setLoginValue(event.target.value)} />
        </label>
        <p className="dialog-hint">{t('settings.login_hint')}</p>
        {loginError ? <p className="dialog-error" role="alert">{loginError}</p> : null}
        <button type="submit" className="ghost-button" disabled={loginBusy || loginValue.trim() === savedLogin}>
          {loginBusy ? t('common.loading') : t('settings.login_save')}
        </button>
      </form>
      <h4 className="settings-subhead">{t('settings.password_subhead')}</h4>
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
  )

  const storageData = {
    dbSize: settings ? formatSize(settings.db_size) : '',
    syncEvery: settings?.sync_every ?? ''
  }

  const aboutSection = templates['settings-about'] ? (
    <ThemeTemplate html={templates['settings-about']} t={t} data={storageData} />
  ) : (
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
          <h3>{t('settings.storage')}</h3>
          <p className="dialog-hint">{t('settings.storage_hint')}</p>
          {settings ? (
            <>
              <div className="settings-row">
                <span className="settings-label">DB</span>
                <span className="settings-value">{formatSize(settings.db_size)}</span>
              </div>
              <div className="settings-row">
                <span className="settings-label">{t('settings.sync')}</span>
                <span className="settings-value">{settings.sync_every}</span>
              </div>
            </>
          ) : null}
        </section>
  )

  const sectionsContent = (
    <>
{appearanceSection}


<SettingsThemeSection onMessage={onMessage} />

{passwordSection}

<SettingsAccountsSection accounts={accounts} folders={folders} onAccountsChanged={onAccountsChanged} onMessage={onMessage} />

<SettingsSignaturesSection accounts={accounts} onMessage={onMessage} />

<SettingsTemplatesSection onMessage={onMessage} />

<SettingsAutoresponderSection accounts={accounts} onMessage={onMessage} />

<SettingsSenderListsSection onMessage={onMessage} />

<SettingsRemindersSection onMessage={onMessage} />

<SettingsDiagnosticsSection onMessage={onMessage} />

<SettingsPluginsSection onMessage={onMessage} onPluginsChanged={onPluginsChanged} />

<SettingsLabelsSection labels={labels} onLabelsChanged={onLabelsChanged} onMessage={onMessage} />

<VirtualFoldersSection
                accounts={accounts}
                folders={folders}
                labels={labels}
                virtualFolders={virtualFolders}
                onMessage={onMessage}
                onVirtualChanged={onVirtualChanged}
              />


{aboutSection}
    </>
  )

  if (templates.settings) {
    return (
      <>
        <ThemeTemplate
          html={templates.settings}
          t={t}
          data={{
            section,
            sections: [
              ['appearance', 'settings.tab.general'],
              ['theme', 'settings.tab.theme'],
              ['password', 'settings.tab.password'],
              ['accounts', 'settings.tab.accounts'],
              ['signatures', 'signatures.title'],
              ['templates', 'settings.tab.templates'],
              ['autoresponder', 'autoresponder.title'],
              ['reminders', 'reminders.title'],
              ['senderlists', 'settings.tab.lists'],
              ['labels', 'labels.title'],
              ['virtual', 'virtual.title'],
              ['plugins', 'settings.tab.plugins'],
              ['diagnostics', 'diagnostics.title'],
              ['about', 'settings.about']
            ].map(([id, labelKey]) => ({ id, label: t(labelKey), active: section === id }))
          }}
          actions={{
            close: () => onClose(),
            selectSection: (_event, id) => onSectionChange(id)
          }}
          slots={{ content: sectionsContent }}
        />
      </>
    )
  }

  const navSections = [
    ['appearance', 'settings.tab.general'],
    ['theme', 'settings.tab.theme'],
    ['password', 'settings.tab.password'],
    ['accounts', 'settings.tab.accounts'],
    ['signatures', 'signatures.title'],
    ['templates', 'settings.tab.templates'],
    ['autoresponder', 'autoresponder.title'],
    ['reminders', 'reminders.title'],
    ['senderlists', 'settings.tab.lists'],
    ['labels', 'labels.title'],
    ['virtual', 'virtual.title'],
    ['plugins', 'settings.tab.plugins'],
    ['diagnostics', 'diagnostics.title'],
    ['about', 'settings.about']
  ] as const

  return (
    <div className="settings-page">
      <header className="settings-page-head">
        <div className="settings-page-top">
          <div className="settings-page-titles">
            <h1>{t('settings.title')}</h1>
            <p>{t('settings.subtitle')}</p>
          </div>
          <button type="button" className="ghost-button settings-back" onClick={onClose}>{t('actions.back_to_mail')}</button>
        </div>
        <nav className="settings-tabs" role="tablist" aria-label={t('settings.title')}>
          {navSections.map(([id, labelKey]) => (
            <button
              key={id}
              type="button"
              role="tab"
              aria-selected={section === id}
              className={section === id ? 'is-active' : ''}
              onClick={() => onSectionChange(id)}
            >
              {t(labelKey)}
            </button>
          ))}
        </nav>
      </header>
      <div className="settings-page-scroll">
        <div className="settings-content" data-active={section}>
          {sectionsContent}
        </div>
      </div>
    </div>
  )
}
