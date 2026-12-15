import { useEffect, useState } from 'react'
import { Icon } from '../../components/icons'
import { FoldersDialog } from './FoldersDialog'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { isValidLabelKeyword, labelDisplayName, normalizeLabelKeyword, userLabels } from '../../lib/labels'
import { presetIcon, presetSummary, virtualIcon, virtualSummary } from '../../lib/virtual'
import { COLOR_PRESETS, colorHex, isPresetColor, labelColorProps } from '../../lib/colors'
import { ColorPicker } from '../../components/ColorPicker'
import { ThemeTemplate } from '../../theme/Template'
import { ApiError, api } from '../../lib/api'
import type { Account, AccountCheck, AutoresponderConfig, Branding, DiagnosticsView, Folder, Label, MailTemplate, Reminder, SenderListsConfig, Settings, Signature, VirtualFolder } from '../../lib/api'
import { formatFullDate } from '../../lib/format'
import { brandIconFromFile } from '../../lib/brandIcon'
import { readIdleLockMinutes, readPageSize, readSendDelay, readSendShortcut, saveIdleLockMinutes, savePageSize, saveSendDelay, saveSendShortcut } from '../../lib/preferences'
import type { SendShortcut } from '../../lib/preferences'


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
  onPageSizeChanged
}: SettingsDialogProps) {
  const { t, locale, setLocale } = useI18n()
  const { themes, manifest, options, install, activate, setOption, refresh, templates } = useTheme()
  const [settings, setSettings] = useState<Settings | null>(null)
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [signatures, setSignatures] = useState<Signature[]>([])
  const [signatureBusy, setSignatureBusy] = useState(false)
  const [mailTemplates, setMailTemplates] = useState<MailTemplate[]>([])
  const [templateBusy, setTemplateBusy] = useState(false)
  const [autoEnabled, setAutoEnabled] = useState(false)
  const [autoAccountID, setAutoAccountID] = useState(0)
  const [autoSubject, setAutoSubject] = useState('Автоответ: {subject}')
  const [autoBody, setAutoBody] = useState('')
  const [autoStart, setAutoStart] = useState('')
  const [autoEnd, setAutoEnd] = useState('')
  const [autoBusy, setAutoBusy] = useState(false)
  const [listsDeny, setListsDeny] = useState('')
  const [listsAllow, setListsAllow] = useState('')
  const [listsBusy, setListsBusy] = useState(false)
  const [diag, setDiag] = useState<DiagnosticsView | null>(null)
  const [diagChecks, setDiagChecks] = useState<Record<number, AccountCheck>>({})
  const [diagChecking, setDiagChecking] = useState<Record<number, boolean>>({})
  const [reminderEnabled, setReminderEnabled] = useState(false)
  const [reminderDays, setReminderDays] = useState('3')
  const [reminderBusy, setReminderBusy] = useState(false)
  const [reminders, setReminders] = useState<Reminder[]>([])
  const [labelName, setLabelName] = useState('')
  const [labelKeyword, setLabelKeyword] = useState('')
  const [labelColor, setLabelColor] = useState(COLOR_PRESETS[0].hex)
  const [labelBusy, setLabelBusy] = useState(false)
  const [virtualName, setVirtualName] = useState('')
  const [virtualScope, setVirtualScope] = useState('all')
  const [virtualUnread, setVirtualUnread] = useState(false)
  const [virtualFlagged, setVirtualFlagged] = useState(false)
  const [virtualAttach, setVirtualAttach] = useState(false)
  const [virtualSnoozed, setVirtualSnoozed] = useState(false)
  const [virtualLabel, setVirtualLabel] = useState(0)
  const [virtualText, setVirtualText] = useState('')
  const [virtualBusy, setVirtualBusy] = useState(false)
  const [virtualEditID, setVirtualEditID] = useState<string | null>(null)
  const [themeBusy, setThemeBusy] = useState(false)
  const [themeError, setThemeError] = useState('')
  const [pageSize, setPageSize] = useState(readPageSize)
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
  const [showAddAccount, setShowAddAccount] = useState(false)
  const [accountBusy, setAccountBusy] = useState(false)
  const [detectBusy, setDetectBusy] = useState(false)
  const [accountEmail, setAccountEmail] = useState('')
  const [accountName, setAccountName] = useState('')
  const [accountPassword, setAccountPassword] = useState('')
  const [accountColor, setAccountColor] = useState(COLOR_PRESETS[0].hex)
  const [foldersAccount, setFoldersAccount] = useState<Account | null>(null)
  const [imapHost, setImapHost] = useState('')
  const [imapPort, setImapPort] = useState('993')
  const [imapSecurity, setImapSecurity] = useState('ssl')
  const [smtpHost, setSmtpHost] = useState('')
  const [smtpPort, setSmtpPort] = useState('465')
  const [smtpSecurity, setSmtpSecurity] = useState('ssl')

  const toLocalInput = (unix: number): string => {
    if (!unix) return ''
    const date = new Date(unix * 1000)
    const pad = (n: number) => String(n).padStart(2, '0')
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
  }

  const fromLocalInput = (value: string): number => {
    if (!value) return 0
    const time = new Date(value).getTime()
    return Number.isFinite(time) ? Math.floor(time / 1000) : 0
  }

  const applyAutoresponder = (cfg: AutoresponderConfig) => {
    setAutoEnabled(cfg.enabled)
    setAutoAccountID(cfg.account_id ?? 0)
    setAutoSubject(cfg.subject || 'Автоответ: {subject}')
    setAutoBody(cfg.body ?? '')
    setAutoStart(toLocalInput(cfg.start_at ?? 0))
    setAutoEnd(toLocalInput(cfg.end_at ?? 0))
  }

  const saveAutoresponder = async () => {
    setAutoBusy(true)
    try {
      const cfg = await api.saveAutoresponder({
        enabled: autoEnabled,
        account_id: autoAccountID,
        subject: autoSubject,
        body: autoBody,
        start_at: fromLocalInput(autoStart),
        end_at: fromLocalInput(autoEnd)
      })
      applyAutoresponder(cfg)
      onMessage(t('autoresponder.saved'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setAutoBusy(false)
    }
  }

  const applySenderLists = (cfg: SenderListsConfig) => {
    setListsDeny((cfg.deny ?? []).join('\n'))
    setListsAllow((cfg.allow ?? []).join('\n'))
  }

  const splitLines = (value: string): string[] =>
    value.split(/\r?\n/).map((line) => line.trim()).filter(Boolean)

  const saveSenderLists = async () => {
    setListsBusy(true)
    try {
      const cfg = await api.saveSenderLists({ deny: splitLines(listsDeny), allow: splitLines(listsAllow) })
      applySenderLists(cfg)
      onMessage(t('lists.saved'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setListsBusy(false)
    }
  }

  const loadDiagnostics = async () => {
    try {
      setDiag(await api.diagnostics())
    } catch {
      onMessage(t('common.error'))
    }
  }

  const checkDiagAccount = async (id: number) => {
    setDiagChecking((prev) => ({ ...prev, [id]: true }))
    try {
      const result = await api.checkAccount(id)
      setDiagChecks((prev) => ({ ...prev, [id]: result }))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setDiagChecking((prev) => ({ ...prev, [id]: false }))
    }
  }

  const loadReminders = async () => {
    try {
      const result = await api.reminders()
      setReminders(result.reminders)
    } catch {
      // напоминания не критичны для настроек
    }
  }

  const saveReminders = async () => {
    setReminderBusy(true)
    try {
      const cfg = await api.saveReplyReminder({ enabled: reminderEnabled, days: Number(reminderDays) || 3 })
      setReminderEnabled(cfg.enabled)
      setReminderDays(String(cfg.days))
      onMessage(t('reminders.saved'))
      await loadReminders()
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setReminderBusy(false)
    }
  }

  const dismissReminder = async (id: number) => {
    try {
      await api.dismissReminder(id)
      setReminders((current) => current.map((item) => (item.id === id ? { ...item, reminded: true } : item)))
    } catch {
      onMessage(t('common.error'))
    }
  }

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

  const detectAccount = async () => {
    if (!accountEmail.trim() || detectBusy) return
    setDetectBusy(true)
    try {
      const found = await api.detectAccount(accountEmail.trim())
      setImapHost(found.imap.host)
      setImapPort(String(found.imap.port))
      setImapSecurity(found.imap.security)
      setSmtpHost(found.smtp.host)
      setSmtpPort(String(found.smtp.port))
      setSmtpSecurity(found.smtp.security)
      onMessage(t('account.detected'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setDetectBusy(false)
    }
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
      setAccountColor(COLOR_PRESETS[0].hex)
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
    const keyword = normalizeLabelKeyword(labelKeyword)
    if (!name || labelBusy) return
    if (!isValidLabelKeyword(keyword)) {
      onMessage(t('labels.keyword_invalid'))
      return
    }
    setLabelBusy(true)
    try {
      await api.createLabel(name, keyword, labelColor)
      setLabelName('')
      setLabelKeyword('')
      onMessage(t('labels.created'))
      onLabelsChanged()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'label.exists') {
        onMessage(t('labels.exists'))
      } else if (err instanceof ApiError && err.code === 'label.invalid') {
        onMessage(t('labels.keyword_invalid'))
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
    setVirtualSnoozed(false)
    setVirtualLabel(0)
  }

  const startEditVirtual = (item: VirtualFolder) => {
    setVirtualEditID(item.id)
    setVirtualName(item.name ?? '')
    setVirtualScope(item.rules.scope || 'all')
    setVirtualUnread(item.rules.unread)
    setVirtualFlagged(item.rules.flagged)
    setVirtualAttach(item.rules.has_attach)
    setVirtualSnoozed(Boolean(item.rules.snoozed))
    setVirtualLabel(item.rules.label_ids?.[0] ?? 0)
    setVirtualText(item.rules.text ?? '')
  }

  const addPreset = async (preset: string) => {
    const presets: Record<string, { name: string; rules: Record<string, unknown> }> = {
      all: { name: t('preset.all'), rules: { scope: 'inbox' } },
      unread: { name: t('preset.unread'), rules: { scope: 'all', unread: true } },
      important: { name: t('preset.important'), rules: { scope: 'all', flagged: true } },
      spam: { name: t('preset.spam'), rules: { scope: 'any', role: 'junk' } },
      trash: { name: t('preset.trash'), rules: { scope: 'any', role: 'trash' } },
      snoozed: { name: t('preset.snoozed'), rules: { scope: 'all', snoozed: true } }
    }
    const item = presets[preset]
    if (!item) return
    try {
      await api.createVirtualFolder({
        name: item.name,
        scope: item.rules.scope ?? 'all',
        unread: Boolean(item.rules.unread),
        flagged: Boolean(item.rules.flagged),
        has_attach: false,
        label_ids: [],
        text: '',
        role: item.rules.role ?? '',
        snoozed: Boolean(item.rules.snoozed)
      })
      onMessage(t('virtual.created'))
      onVirtualChanged()
    } catch {
      onMessage(t('common.error'))
    }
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
      text: virtualText.trim(),
      role: '',
      snoozed: virtualSnoozed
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

  const customVirtuals = virtualFolders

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
    api
      .signatures()
      .then((data) => {
        if (alive) setSignatures(data.signatures)
      })
      .catch(() => undefined)
    api
      .templates()
      .then((data) => {
        if (alive) setMailTemplates(data.templates)
      })
      .catch(() => undefined)
    api
      .autoresponder()
      .then((cfg) => {
        if (alive) applyAutoresponder(cfg)
      })
      .catch(() => undefined)
    api
      .senderLists()
      .then((cfg) => {
        if (alive) applySenderLists(cfg)
      })
      .catch(() => undefined)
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
    api
      .diagnostics()
      .then((view) => {
        if (alive) setDiag(view)
      })
      .catch(() => undefined)
    api
      .replyReminder()
      .then((cfg) => {
        if (!alive) return
        setReminderEnabled(cfg.enabled)
        setReminderDays(String(cfg.days || 3))
      })
      .catch(() => undefined)
    api
      .reminders()
      .then((result) => {
        if (alive) setReminders(result.reminders)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [t])

  const updateSignature = (id: string, patch: Partial<Signature>) => {
    setSignatures((prev) => prev.map((sig) => (sig.id === id ? { ...sig, ...patch } : sig)))
  }

  const addSignature = () => {
    setSignatures((prev) => [
      ...prev,
      {
        id: 'new-' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6),
        title: '',
        body: '',
        account_id: 0,
        address: '',
        language: '',
        default: prev.length === 0
      }
    ])
  }

  const removeSignature = (id: string) => {
    setSignatures((prev) => prev.filter((sig) => sig.id !== id))
  }

  const updateTemplate = (id: string, patch: Partial<MailTemplate>) => {
    setMailTemplates((prev) => prev.map((item) => (item.id === id ? { ...item, ...patch } : item)))
  }

  const addTemplate = () => {
    setMailTemplates((prev) => [...prev, { id: 'new-' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6), title: '', body: '' }])
  }

  const removeTemplate = (id: string) => {
    setMailTemplates((prev) => prev.filter((item) => item.id !== id))
  }

  const persistTemplates = async () => {
    setTemplateBusy(true)
    try {
      const result = await api.saveTemplates(mailTemplates)
      setMailTemplates(result.templates)
      onMessage(t('templates.saved'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setTemplateBusy(false)
    }
  }

  const persistSignatures = async () => {
    setSignatureBusy(true)
    try {
      const result = await api.saveSignatures(signatures)
      setSignatures(result.signatures)
      onMessage(t('signatures.saved'))
    } catch (err) {
      onMessage(err instanceof ApiError && err.message ? err.message : t('common.error'))
    } finally {
      setSignatureBusy(false)
    }
  }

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

  const labelColorState = colorHex(labelColor)
  const labelKeywordInvalid = labelKeyword.trim() !== '' && !isValidLabelKeyword(normalizeLabelKeyword(labelKeyword))
  const labelCreateDisabled = labelBusy || !labelName.trim() || !isValidLabelKeyword(normalizeLabelKeyword(labelKeyword))

  const labelsSection = templates['settings-labels'] ? (
    <ThemeTemplate
      html={templates['settings-labels']}
      t={t}
      data={{
        labelColor,
        labelKeyword,
        labelKeywordInvalid,
        labelColors: COLOR_PRESETS.map((preset) => ({
          value: preset.hex,
          hex: preset.hex,
          active: preset.hex === labelColorState,
          title: t('color.' + preset.key)
        })),
        customActive: !isPresetColor(labelColor),
        labels: labels.map((label) => {
          const hex = colorHex(label.color)
          const color = labelColorProps(label.color)
          return {
            id: label.id,
            name: labelDisplayName(label, t),
            keyword: label.keyword,
            color: label.color,
            hex,
            colorClass: color.className,
            colorStyle: color.style,
            system: Boolean(label.system_key),
            placeholder: labelDisplayName(label, t),
            isCustom: !isPresetColor(label.color),
            colorOptions: COLOR_PRESETS.map((preset) => ({
              labelId: label.id,
              value: preset.hex,
              hex: preset.hex,
              active: preset.hex === hex,
              title: t('color.' + preset.key)
            }))
          }
        }),
        labelsEmpty: labels.length === 0,
        labelCreateDisabled,
        createLabelText: t('labels.create')
      }}
      models={{
        labelName: { value: labelName, onChange: setLabelName },
        labelKeyword: { value: labelKeyword, onChange: setLabelKeyword },
        labelColor: { value: labelColor, onChange: setLabelColor }
      }}
      actions={{
        createLabel: (event) => void createLabel(event as React.FormEvent),
        pickLabelColor: (_event, value) => setLabelColor(value),
        renameLabel: (event, id) => {
          const input = event.target as HTMLInputElement
          const value = input.value.trim()
          const label = labels.find((item) => item.id === Number(id))
          const current = label ? labelDisplayName(label, t) : ''
          if (!label || value === current) return
          if (!value) {
            input.value = current
            return
          }
          api.updateLabel(label.id, { name: value })
            .then(() => onLabelsChanged())
            .catch(() => {
              input.value = current
              onMessage(t('common.error'))
            })
        },
        setLabelColor: (event, id) => {
          void changeLabelColor(Number(id), (event.currentTarget as HTMLButtonElement).value)
        },
        setLabelCustomColor: (event, id) => {
          void changeLabelColor(Number(id), (event.target as HTMLInputElement).value)
        },
        deleteLabel: (_event, id) => {
          const label = labels.find((item) => item.id === Number(id))
          if (label) void deleteLabel(label)
        }
      }}
    />
  ) : (
        <section className="dialog-section" data-section="labels">
          <h3>{t('labels.title')}</h3>
          <p className="dialog-hint">{t('settings.labels_hint')}</p>
          <form className="label-create" onSubmit={createLabel}>
            <input
              className="label-name-input"
              value={labelName}
              onChange={(event) => setLabelName(event.target.value)}
              placeholder={t('labels.name')}
              aria-label={t('labels.name')}
            />
            <input
              className={'label-keyword-input label-settings-key' + (labelKeywordInvalid ? ' is-invalid' : '')}
              value={labelKeyword}
              onChange={(event) => setLabelKeyword(event.target.value)}
              placeholder="english-keyword"
              aria-label={t('labels.keyword')}
              maxLength={40}
            />
            <ColorPicker value={labelColor} onChange={setLabelColor} />
            <button type="submit" className="ghost-button label-create-submit" disabled={labelCreateDisabled}>
              {t('labels.create')}
            </button>
          </form>
          {labelKeywordInvalid ? <p className="dialog-hint label-keyword-error">{t('labels.keyword_invalid')}</p> : null}
          {labels.length === 0 ? <p className="dialog-hint">{t('labels.empty')}</p> : null}
          <ul className="label-settings-list">
            {labels.map((label) => {
              const color = labelColorProps(label.color)
              const displayName = labelDisplayName(label, t)
              return (
                <li className="label-settings-row" key={label.id}>
                  <input
                    className={'label-name-input label-filled ' + color.className}
                    style={color.style}
                    defaultValue={displayName}
                    placeholder={displayName}
                    aria-label={t('labels.name')}
                    onBlur={(event) => {
                      const input = event.target
                      const name = input.value.trim()
                      if (name === displayName) return
                      if (!name) {
                        input.value = displayName
                        return
                      }
                      api.updateLabel(label.id, { name })
                        .then(() => onLabelsChanged())
                        .catch(() => {
                          input.value = displayName
                          onMessage(t('common.error'))
                        })
                    }}
                  />
                  <code className="label-settings-key">{label.keyword}</code>
                  <ColorPicker value={label.color} onChange={(value) => void changeLabelColor(label.id, value)} />
                  {label.system_key ? null : (
                    <button
                      type="button"
                      className="icon-button label-delete"
                      title={t('labels.delete')}
                      aria-label={t('labels.delete')}
                      onClick={() => void deleteLabel(label)}
                    >
                      <Icon name="trash" size={15} />
                    </button>
                  )}
                </li>
              )
            })}
          </ul>
        </section>
  )

  const virtualSection = templates['settings-virtual'] ? (
    <ThemeTemplate
      html={templates['settings-virtual']}
      t={t}
      data={{
        presets: ['all', 'unread', 'important', 'spam', 'trash', 'snoozed'].map((preset) => ({
          id: preset,
          label: t('preset.' + preset),
          icon: presetIcon(preset),
          summary: presetSummary(preset, t)
        })),
        labels: userLabels(labels).map((label) => ({ id: label.id, name: labelDisplayName(label, t) })),
        virtualName,
        virtualScope,
        virtualLabel,
        virtualText,
        virtualUnread,
        virtualFlagged,
        virtualAttach,
        virtualSnoozed,
        editing: Boolean(virtualEditID),
        editingName: customVirtuals.find((item) => item.id === virtualEditID)?.name ?? '',
        virtualEmpty: customVirtuals.length === 0,
        virtualList: customVirtuals.map((item) => ({
          id: item.id,
          name: item.name ?? item.id,
          icon: virtualIcon(item.rules),
          summary: virtualSummary(item.rules, labels, t),
          unread: item.unread,
          total: item.count,
          editing: virtualEditID === item.id
        })),
        submitLabel: virtualEditID ? t('virtual.save') : t('virtual.create'),
        virtualDisabled: virtualBusy || !virtualName.trim()
      }}
      models={{
        virtualName: { value: virtualName, onChange: setVirtualName },
        virtualScope: { value: virtualScope, onChange: setVirtualScope },
        virtualLabel: { value: String(virtualLabel), onChange: (value: string) => setVirtualLabel(Number(value)) },
        virtualText: { value: virtualText, onChange: setVirtualText },
        virtualUnread: { value: 'false', onChange: (value: string) => setVirtualUnread(value === 'true') },
        virtualFlagged: { value: 'false', onChange: (value: string) => setVirtualFlagged(value === 'true') },
        virtualAttach: { value: 'false', onChange: (value: string) => setVirtualAttach(value === 'true') },
        virtualSnoozed: { value: 'false', onChange: (value: string) => setVirtualSnoozed(value === 'true') }
      }}
      actions={{
        addPreset: (_event, preset) => void addPreset(preset),
        createVirtual: (event) => void createVirtual(event as React.FormEvent),
        resetVirtual: () => resetVirtual(),
        editVirtual: (_event, id) => {
          const item = customVirtuals.find((entry) => entry.id === id)
          if (item) startEditVirtual(item)
        },
        deleteVirtual: (_event, id) => {
          const item = customVirtuals.find((entry) => entry.id === id)
          if (item) void deleteVirtual(item)
        }
      }}
    />
  ) : (
        <section className="dialog-section" data-section="virtual">
          <h3>{t('virtual.title')}</h3>
          <p className="dialog-hint">{t('settings.virtual_hint')}</p>
          <div className="preset-row">
            {(['all', 'unread', 'important', 'spam', 'trash', 'snoozed'] as const).map((preset) => (
              <button key={preset} type="button" className="ghost-button preset-card" onClick={() => void addPreset(preset)}>
                <Icon name={presetIcon(preset)} size={15} />
                <span>{t('preset.' + preset)}</span>
                <small>{presetSummary(preset, t)}</small>
              </button>
            ))}
          </div>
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
              {userLabels(labels).map((label) => (
                <option key={label.id} value={label.id}>{labelDisplayName(label, t)}</option>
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
            <label className="check-row">
              <input type="checkbox" checked={virtualSnoozed} onChange={(event) => setVirtualSnoozed(event.target.checked)} />
              {t('virtual.only_snoozed')}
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
              <li className={'label-settings-row virtual-row' + (virtualEditID === item.id ? ' is-editing' : '')} key={item.id}>
                <span className="virtual-row-icon" aria-hidden="true"><Icon name={virtualIcon(item.rules)} size={16} /></span>
                <span className="virtual-row-main">
                  <span className="label-settings-name">{item.name ?? item.id}</span>
                  <span className="virtual-row-summary">{virtualSummary(item.rules, labels, t)}</span>
                </span>
                <span className="folder-count virtual-row-count">{item.unread > 0 ? item.unread + ' / ' : ''}{item.count}</span>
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
  )

  const themeSection = templates['settings-theme'] ? (
    <ThemeTemplate
      html={templates['settings-theme']}
      t={t}
      data={{
        themes: themes.map((item) => ({
          id: item.id,
          name: item.name,
          meta: 'v' + item.version + (item.author ? ' · ' + item.author : ''),
          description: item.description ?? '',
          active: item.active,
          canDelete: item.id !== 'default',
          downloadURL: api.themeDownloadURL(item.id)
        })),
        themeError,
        installLabel: themeBusy ? t('common.loading') : t('theme.install'),
        hasOptions: Boolean(manifest?.options && Object.keys(manifest.options).length > 0),
        optionRows: Object.entries(manifest?.options ?? {}).map(([key, option]) => ({
          key,
          title: option.title || key,
          isSelect: option.type === 'select',
          isBoolean: option.type === 'boolean',
          currentValue: String(options[key] ?? option.default),
          checked: Boolean(options[key]),
          values: (option.values ?? []).map((variant) => ({ optValue: variant.value, label: variant.label }))
        }))
      }}
      actions={{
        activateTheme: (_event, id) => void activate(id),
        deleteTheme: (_event, id) => {
          const item = themes.find((entry) => entry.id === id)
          if (!item) return
          if (!window.confirm(t('theme.delete_confirm') + ' ' + item.name + '?')) return
          api.deleteTheme(item.id)
            .then(() => refresh())
            .then(() => onMessage(t('theme.deleted')))
            .catch(() => onMessage(t('common.error')))
        },
        changeOption: (_event, key) => void setOption(key, (_event.target as HTMLSelectElement).value),
        toggleOption: (_event, key) => void setOption(key, (_event.target as HTMLInputElement).checked),
        installTheme: (event) => {
          const input = event.target as HTMLInputElement
          const file = input.files?.[0] ?? null
          input.value = ''
          if (!file) return
          setThemeBusy(true)
          setThemeError('')
          install(file)
            .then(() => onMessage(t('theme.installed')))
            .catch(() => setThemeError(t('theme.install_error')))
            .finally(() => setThemeBusy(false))
        }
      }}
    />
  ) : (
        <section className="dialog-section" data-section="theme">
          <h3>{t('theme.section')}</h3>
          <p className="dialog-hint">{t('theme.hint')}</p>
          <ul className="theme-list">
            {themes.map((item) => (
              <li className={'theme-row' + (item.active ? ' is-active' : '')} key={item.id}>
                <span className="theme-row-main">
                  <span className="theme-row-name">{item.name}</span>
                  <span className="theme-row-meta">v{item.version}{item.author ? ' · ' + item.author : ''}</span>
                  {item.description ? <span className="theme-row-desc">{item.description}</span> : null}
                </span>
                {item.active ? (
                  <span className="theme-badge">{t('theme.active')}</span>
                ) : (
                  <button type="button" className="ghost-button" onClick={() => void activate(item.id)}>
                    {t('theme.activate')}
                  </button>
                )}
                <a className="ghost-button" href={api.themeDownloadURL(item.id)} download>
                  {t('theme.download')}
                </a>
                {item.id !== 'default' ? (
                  <button
                    type="button"
                    className="icon-button"
                    title={t('theme.delete')}
                    aria-label={t('theme.delete')}
                    onClick={() => {
                      if (!window.confirm(t('theme.delete_confirm') + ' ' + item.name + '?')) return
                      api.deleteTheme(item.id)
                        .then(() => refresh())
                        .then(() => onMessage(t('theme.deleted')))
                        .catch(() => onMessage(t('common.error')))
                    }}
                  >
                    <Icon name="trash" size={15} />
                  </button>
                ) : null}
              </li>
            ))}
          </ul>

          <div className="theme-install">
            <label className="ghost-button theme-install-button">
              <Icon name="folder" size={15} />
              {themeBusy ? t('common.loading') : t('theme.install')}
              <input
                type="file"
                accept=".zip,application/zip"
                hidden
                onChange={(event) => {
                  const file = event.target.files?.[0] ?? null
                  event.target.value = ''
                  if (!file) return
                  setThemeBusy(true)
                  setThemeError('')
                  install(file)
                    .then(() => onMessage(t('theme.installed')))
                    .catch(() => setThemeError(t('theme.install_error')))
                    .finally(() => setThemeBusy(false))
                }}
              />
            </label>
            {themeError ? <span className="dialog-error">{themeError}</span> : null}
          </div>

          {manifest?.options && Object.keys(manifest.options).length > 0 ? (
            <div className="theme-options">
              <h4>{t('theme.options')}</h4>
              {Object.entries(manifest.options).map(([key, option]) => (
                <div className="settings-row" key={key}>
                  <span className="settings-label">{option.title || key}</span>
                  {option.type === 'boolean' ? (
                    <input
                      type="checkbox"
                      checked={Boolean(options[key])}
                      aria-label={option.title || key}
                      onChange={(event) => void setOption(key, event.target.checked)}
                    />
                  ) : (
                    <select
                      value={String(options[key] ?? option.default)}
                      aria-label={option.title || key}
                      onChange={(event) => void setOption(key, event.target.value)}
                    >
                      {(option.values ?? []).map((variant) => (
                        <option key={variant.value} value={variant.value}>{variant.label}</option>
                      ))}
                    </select>
                  )}
                </div>
              ))}
            </div>
          ) : null}
        </section>
  )

  const accountColorState = colorHex(accountColor)

  const accountsSection = templates['settings-accounts'] ? (
    <ThemeTemplate
      html={templates['settings-accounts']}
      t={t}
      data={{
        accountsEmpty: accounts.length === 0,
        accountColors: COLOR_PRESETS.map((preset) => ({
          value: preset.hex,
          hex: preset.hex,
          active: preset.hex === accountColorState,
          title: t('color.' + preset.key)
        })),
        customActive: !isPresetColor(accountColor),
        accounts: accounts.map((account) => {
          const raw = account.color || COLOR_PRESETS[0].hex
          const hex = colorHex(raw)
          return {
            id: account.id,
            email: account.email,
            name: account.name,
            color: raw,
            hex,
            enabled: account.enabled,
            disabled: !account.enabled,
            isCustom: !isPresetColor(raw),
            colorOptions: COLOR_PRESETS.map((preset) => ({
              accountId: account.id,
              value: preset.hex,
              hex: preset.hex,
              active: preset.hex === hex,
              title: t('color.' + preset.key)
            }))
          }
        }),
        showAddAccount,
        accountBusy,
        detectBusy,
        detectLabel: detectBusy ? t('account.detecting') : t('account.detect'),
        addLabel: accountBusy ? t('common.loading') : t('account.add'),
        accountEmail,
        accountName,
        accountPassword,
        accountColor,
        imapHost,
        imapPort,
        imapSecurity,
        smtpHost,
        smtpPort,
        smtpSecurity
      }}
      models={{
        accountEmail: { value: accountEmail, onChange: setAccountEmail },
        accountName: { value: accountName, onChange: setAccountName },
        accountPassword: { value: accountPassword, onChange: setAccountPassword },
        accountColor: { value: accountColor, onChange: setAccountColor },
        imapHost: { value: imapHost, onChange: setImapHost },
        imapPort: { value: imapPort, onChange: setImapPort },
        imapSecurity: { value: imapSecurity, onChange: setImapSecurity },
        smtpHost: { value: smtpHost, onChange: setSmtpHost },
        smtpPort: { value: smtpPort, onChange: setSmtpPort },
        smtpSecurity: { value: smtpSecurity, onChange: setSmtpSecurity }
      }}
      actions={{
        toggleEnabled: (event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void toggleAccountEnabled(account, (event.target as HTMLInputElement).checked)
        },
        renameAccount: (event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          const value = (event.target as HTMLInputElement).value.trim()
          if (account && value !== account.name) void changeAccountName(account, value)
        },
        setAccountColor: (event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void changeAccountColor(account, (event.currentTarget as HTMLButtonElement).value)
        },
        setAccountCustomColor: (event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void changeAccountColor(account, (event.target as HTMLInputElement).value)
        },
        pickAccountColor: (_event, color) => setAccountColor(color),
        openFolders: (_event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) setFoldersAccount(account)
        },
        testAccount: (_event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void testAccount(account)
        },
        syncAccount: (_event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void syncAccount(account)
        },
        deleteAccount: (_event, id) => {
          const account = accounts.find((item) => item.id === Number(id))
          if (account) void deleteAccount(account)
        },
        addAccount: (event) => void addAccount(event as React.FormEvent),
        detectAccount: () => void detectAccount(),
        cancelAdd: () => setShowAddAccount(false),
        showAdd: () => setShowAddAccount(true)
      }}
    />
  ) : (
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
                <ColorPicker
                  value={account.color || COLOR_PRESETS[0].hex}
                  onChange={(color) => void changeAccountColor(account, color)}
                />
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
                <ColorPicker value={accountColor} onChange={setAccountColor} />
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
  )

  const signaturesSection = templates['settings-signatures'] ? (
    <ThemeTemplate
      html={templates['settings-signatures']}
      t={t}
      data={{
        signatures: signatures.map((sig) => ({
          id: sig.id,
          title: sig.title,
          body: sig.body,
          accountID: String(sig.account_id ?? 0),
          address: sig.address ?? '',
          language: sig.language ?? '',
          isDefault: sig.default
        })),
        accountsForSignature: accounts.map((account) => ({ id: account.id, email: account.email })),
        signaturesEmpty: signatures.length === 0,
        signatureBusy,
        signatureSaveLabel: signatureBusy ? t('common.loading') : t('signatures.save')
      }}
      actions={{
        addSignature: () => addSignature(),
        removeSignature: (_event, id) => removeSignature(id),
        saveSignatures: () => void persistSignatures(),
        changeSignatureTitle: (event, id) => updateSignature(id, { title: (event.target as HTMLInputElement).value }),
        changeSignatureBody: (event, id) => updateSignature(id, { body: (event.target as HTMLTextAreaElement).value }),
        changeSignatureAddress: (event, id) => updateSignature(id, { address: (event.target as HTMLInputElement).value }),
        changeSignatureAccount: (event, id) => updateSignature(id, { account_id: Number((event.target as HTMLSelectElement).value) || 0 }),
        changeSignatureLanguage: (event, id) => updateSignature(id, { language: (event.target as HTMLSelectElement).value }),
        toggleSignatureDefault: (event, id) => updateSignature(id, { default: (event.target as HTMLInputElement).checked })
      }}
    />
  ) : (
    <section className="dialog-section" data-section="signatures">
      <h3>{t('signatures.title')}</h3>
      <p className="dialog-hint">{t('signatures.hint')}</p>
      {signatures.length === 0 ? <p className="dialog-hint">{t('signatures.empty')}</p> : null}
      {signatures.map((sig) => (
        <div className="signature-row" key={sig.id}>
          <div className="signature-row-head">
            <input value={sig.title} onChange={(event) => updateSignature(sig.id, { title: event.target.value })} placeholder={t('signatures.name')} />
            <button type="button" className="icon-button" onClick={() => removeSignature(sig.id)} aria-label={t('actions.remove')}><Icon name="trash" size={15} /></button>
          </div>
          <textarea rows={3} value={sig.body} onChange={(event) => updateSignature(sig.id, { body: event.target.value })} placeholder={t('signatures.body')} />
          <div className="signature-row-meta">
            <select value={sig.account_id ?? 0} onChange={(event) => updateSignature(sig.id, { account_id: Number(event.target.value) })} aria-label={t('signatures.account')}>
              <option value={0}>{t('signatures.all_accounts')}</option>
              {accounts.map((account) => <option key={account.id} value={account.id}>{account.email}</option>)}
            </select>
            <input value={sig.address ?? ''} onChange={(event) => updateSignature(sig.id, { address: event.target.value })} placeholder={t('signatures.address')} />
            <select value={sig.language ?? ''} onChange={(event) => updateSignature(sig.id, { language: event.target.value })} aria-label={t('signatures.language')}>
              <option value="">{t('signatures.any_language')}</option>
              <option value="ru">{t('signatures.lang_ru')}</option>
              <option value="en">{t('signatures.lang_en')}</option>
            </select>
            <label className="check-row">
              <input type="checkbox" checked={sig.default} onChange={(event) => updateSignature(sig.id, { default: event.target.checked })} />
              {t('signatures.default')}
            </label>
          </div>
        </div>
      ))}
      <div className="rule-inline">
        <button type="button" className="ghost-button" onClick={() => addSignature()}>{t('signatures.add')}</button>
        <button type="button" className="primary-button" disabled={signatureBusy} onClick={() => void persistSignatures()}>
          {signatureBusy ? t('common.loading') : t('signatures.save')}
        </button>
      </div>
    </section>
  )

  const templatesSection = templates['settings-templates'] ? (
    <ThemeTemplate
      html={templates['settings-templates']}
      t={t}
      data={{
        templates: mailTemplates.map((item) => ({ id: item.id, title: item.title, body: item.body })),
        templatesEmpty: mailTemplates.length === 0,
        templateBusy,
        templateSaveLabel: templateBusy ? t('common.loading') : t('templates.save')
      }}
      actions={{
        addTemplate: () => addTemplate(),
        removeTemplate: (_event, id) => removeTemplate(id),
        saveTemplates: () => void persistTemplates(),
        changeTemplateTitle: (event, id) => updateTemplate(id, { title: (event.target as HTMLInputElement).value }),
        changeTemplateBody: (event, id) => updateTemplate(id, { body: (event.target as HTMLTextAreaElement).value })
      }}
    />
  ) : (
    <section className="dialog-section" data-section="templates">
      <h3>{t('templates.title')}</h3>
      <p className="dialog-hint">{t('templates.hint')}</p>
      {mailTemplates.length === 0 ? <p className="dialog-hint">{t('templates.empty')}</p> : null}
      {mailTemplates.map((item) => (
        <div className="signature-row" key={item.id}>
          <div className="signature-row-head">
            <input value={item.title} onChange={(event) => updateTemplate(item.id, { title: event.target.value })} placeholder={t('templates.name')} />
            <button type="button" className="icon-button" onClick={() => removeTemplate(item.id)} aria-label={t('actions.remove')}><Icon name="trash" size={15} /></button>
          </div>
          <textarea rows={4} value={item.body} onChange={(event) => updateTemplate(item.id, { body: event.target.value })} placeholder={t('templates.body')} />
        </div>
      ))}
      <div className="rule-inline">
        <button type="button" className="ghost-button" onClick={() => addTemplate()}>{t('templates.add')}</button>
        <button type="button" className="primary-button" disabled={templateBusy} onClick={() => void persistTemplates()}>
          {templateBusy ? t('common.loading') : t('templates.save')}
        </button>
      </div>
    </section>
  )

  const autoresponderSection = templates['settings-autoresponder'] ? (
    <ThemeTemplate
      html={templates['settings-autoresponder']}
      t={t}
      data={{
        autoAccounts: accounts.map((account) => ({ id: account.id, email: account.email })),
        autoEnabled,
        autoAccountID: String(autoAccountID),
        autoSubject,
        autoBody,
        autoStart,
        autoEnd,
        autoBusy,
        autoSaveLabel: autoBusy ? t('common.loading') : t('autoresponder.save')
      }}
      models={{
        autoEnabled: { value: 'false', onChange: (value: string) => setAutoEnabled(value === 'true') },
        autoAccountID: { value: String(autoAccountID), onChange: (value: string) => setAutoAccountID(Number(value) || 0) },
        autoSubject: { value: autoSubject, onChange: setAutoSubject },
        autoBody: { value: autoBody, onChange: setAutoBody },
        autoStart: { value: autoStart, onChange: setAutoStart },
        autoEnd: { value: autoEnd, onChange: setAutoEnd }
      }}
      actions={{
        saveAutoresponder: () => void saveAutoresponder()
      }}
    />
  ) : (
    <section className="dialog-section" data-section="autoresponder">
      <h3>{t('autoresponder.title')}</h3>
      <p className="dialog-hint">{t('autoresponder.hint')}</p>
      <label className="check-row">
        <input type="checkbox" checked={autoEnabled} onChange={(event) => setAutoEnabled(event.target.checked)} />
        {t('autoresponder.enabled')}
      </label>
      <label className="field"><span>{t('autoresponder.account')}</span>
        <select value={autoAccountID} onChange={(event) => setAutoAccountID(Number(event.target.value))}>
          <option value={0}>{t('autoresponder.all_accounts')}</option>
          {accounts.map((account) => <option key={account.id} value={account.id}>{account.email}</option>)}
        </select>
      </label>
      <label className="field"><span>{t('autoresponder.subject')}</span><input value={autoSubject} onChange={(event) => setAutoSubject(event.target.value)} /></label>
      <label className="field"><span>{t('autoresponder.body')}</span><textarea rows={5} value={autoBody} onChange={(event) => setAutoBody(event.target.value)} /></label>
      <label className="field"><span>{t('autoresponder.start')}</span><input type="datetime-local" value={autoStart} onChange={(event) => setAutoStart(event.target.value)} /></label>
      <label className="field"><span>{t('autoresponder.end')}</span><input type="datetime-local" value={autoEnd} onChange={(event) => setAutoEnd(event.target.value)} /></label>
      <p className="dialog-hint">{t('autoresponder.rules')}</p>
      <div className="rule-inline"><button type="button" className="primary-button" disabled={autoBusy} onClick={() => void saveAutoresponder()}>{autoBusy ? t('common.loading') : t('autoresponder.save')}</button></div>
    </section>
  )

  const senderListsSection = templates['settings-senderlists'] ? (
    <ThemeTemplate
      html={templates['settings-senderlists']}
      t={t}
      data={{
        listsDeny,
        listsAllow,
        listsBusy,
        listsSaveLabel: listsBusy ? t('common.loading') : t('lists.save')
      }}
      models={{
        listsDeny: { value: listsDeny, onChange: setListsDeny },
        listsAllow: { value: listsAllow, onChange: setListsAllow }
      }}
      actions={{
        saveSenderLists: () => void saveSenderLists()
      }}
    />
  ) : (
    <section className="dialog-section" data-section="senderlists">
      <h3>{t('lists.title')}</h3>
      <p className="dialog-hint">{t('lists.hint')}</p>
      <label className="field"><span>{t('lists.deny')}</span><textarea rows={5} value={listsDeny} onChange={(event) => setListsDeny(event.target.value)} /></label>
      <label className="field"><span>{t('lists.allow')}</span><textarea rows={5} value={listsAllow} onChange={(event) => setListsAllow(event.target.value)} /></label>
      <p className="dialog-hint">{t('lists.rules')}</p>
      <div className="rule-inline"><button type="button" className="primary-button" disabled={listsBusy} onClick={() => void saveSenderLists()}>{listsBusy ? t('common.loading') : t('lists.save')}</button></div>
    </section>
  )

  const remindersSection = templates['settings-reminders'] ? (
    <ThemeTemplate
      html={templates['settings-reminders']}
      t={t}
      data={{
        reminderEnabled,
        reminderDays,
        reminderBusy,
        reminderSaveLabel: reminderBusy ? t('common.loading') : t('reminders.save'),
        remindersEmpty: reminders.length === 0,
        remindersList: reminders.map((item) => ({
          id: String(item.id),
          subject: item.subject || t('list.no_subject'),
          meta: t('reminders.meta', { recipients: item.recipients, days: item.days }),
          canDismiss: !item.reminded
        }))
      }}
      models={{
        reminderEnabled: { value: 'false', onChange: (value: string) => setReminderEnabled(value === 'true') },
        reminderDays: { value: reminderDays, onChange: setReminderDays }
      }}
      actions={{
        saveReminders: () => void saveReminders(),
        dismissReminder: (_event, id) => void dismissReminder(Number(id))
      }}
    />
  ) : (
    <section className="dialog-section" data-section="reminders">
      <h3>{t('reminders.title')}</h3>
      <p className="dialog-hint">{t('reminders.hint')}</p>
      <label className="check-row">
        <input type="checkbox" checked={reminderEnabled} onChange={(event) => setReminderEnabled(event.target.checked)} />
        {t('reminders.enabled')}
      </label>
      <label className="field"><span>{t('reminders.days')}</span><input type="number" min={1} max={30} value={reminderDays} onChange={(event) => setReminderDays(event.target.value)} /></label>
      <div className="rule-inline"><button type="button" className="primary-button" disabled={reminderBusy} onClick={() => void saveReminders()}>{reminderBusy ? t('common.loading') : t('reminders.save')}</button></div>
      <h4>{t('reminders.waiting')}</h4>
      {reminders.length === 0 ? <p className="dialog-hint">{t('reminders.empty')}</p> : null}
      {reminders.map((item) => (
        <div className="reminder-row" key={item.id}>
          <div className="reminder-main">
            <strong>{item.subject || t('list.no_subject')}</strong>
            <span className="reminder-meta">{t('reminders.meta', { recipients: item.recipients, days: item.days })}</span>
          </div>
          {!item.reminded ? <button type="button" className="ghost-button" onClick={() => void dismissReminder(item.id)}>{t('reminders.dismiss')}</button> : <span className="reminder-done">{t('reminders.shown')}</span>}
        </div>
      ))}
    </section>
  )

  const diagnosticsSection = templates['settings-diagnostics'] ? (
    <ThemeTemplate
      html={templates['settings-diagnostics']}
      t={t}
      data={{
        serverTime: t('diagnostics.server_time', { time: diag ? formatFullDate(diag.server_time, locale) : '…' }),
        syncState: t('diagnostics.sync_state', {
          state: diag?.sync.running ? t('diagnostics.sync_running') : t('diagnostics.sync_idle')
        }),
        errorsState: diag ? t('diagnostics.errors_count', { count: diag.error_count }) : '…',
        refreshLabel: t('diagnostics.refresh'),
        diagAccounts: (diag?.accounts ?? []).map((account) => {
          const check = diagChecks[account.id]
          const checking = Boolean(diagChecking[account.id])
          return {
            id: String(account.id),
            email: account.email,
            hosts: `${t('diagnostics.imap')}: ${account.imap_host} · ${t('diagnostics.smtp')}: ${account.smtp_host}`,
            hasError: Boolean(account.last_error),
            lastError: account.last_error ? t('diagnostics.last_error') + ': ' + account.last_error : '',
            checked: Boolean(check),
            imapState: check ? t('diagnostics.protocol_state', {
              protocol: t('diagnostics.imap'),
              state: check.imap.ok ? t('diagnostics.ok') : t('diagnostics.fail') + ' — ' + (check.imap.error ?? ''),
              ms: check.imap.ms
            }) : '',
            imapClass: check ? (check.imap.ok ? 'diag-ok' : 'diag-fail') : '',
            smtpState: check ? t('diagnostics.protocol_state', {
              protocol: t('diagnostics.smtp'),
              state: check.smtp.ok ? t('diagnostics.ok') : t('diagnostics.fail') + ' — ' + (check.smtp.error ?? ''),
              ms: check.smtp.ms
            }) : '',
            smtpClass: check ? (check.smtp.ok ? 'diag-ok' : 'diag-fail') : '',
            checkLabel: checking ? t('diagnostics.checking') : t('diagnostics.check')
          }
        })
      }}
      actions={{
        checkAccount: (_event, id) => void checkDiagAccount(Number(id)),
        refreshDiag: () => void loadDiagnostics()
      }}
    />
  ) : (
    <section className="dialog-section" data-section="diagnostics">
      <h3>{t('diagnostics.title')}</h3>
      <p className="dialog-hint">{t('diagnostics.hint')}</p>
      {diag ? (
        <div className="diag-list">
          {diag.accounts.map((account) => (
            <div className="diag-account" key={account.id}>
              <div className="diag-head">
                <strong>{account.email}</strong>
                <span className="diag-hosts">{account.imap_host} · {account.smtp_host}</span>
                <button type="button" className="ghost-button" disabled={Boolean(diagChecking[account.id])} onClick={() => void checkDiagAccount(account.id)}>
                  {diagChecking[account.id] ? t('diagnostics.checking') : t('diagnostics.check')}
                </button>
              </div>
              {account.last_error ? <p className="diag-error">{account.last_error}</p> : null}
              {diagChecks[account.id] ? (
                <div className="diag-result">
                  <span className={diagChecks[account.id].imap.ok ? 'diag-ok' : 'diag-fail'}>IMAP: {diagChecks[account.id].imap.ok ? t('diagnostics.ok') : diagChecks[account.id].imap.error}</span>
                  <span className={diagChecks[account.id].smtp.ok ? 'diag-ok' : 'diag-fail'}>SMTP: {diagChecks[account.id].smtp.ok ? t('diagnostics.ok') : diagChecks[account.id].smtp.error}</span>
                </div>
              ) : null}
            </div>
          ))}
        </div>
      ) : <p className="dialog-hint">{t('common.loading')}</p>}
      <div className="rule-inline"><button type="button" className="ghost-button" onClick={() => void loadDiagnostics()}>{t('diagnostics.refresh')}</button></div>
    </section>
  )

  const sectionsContent = (
    <>
{appearanceSection}


{themeSection}

{passwordSection}

{accountsSection}

{signaturesSection}

{templatesSection}

{autoresponderSection}

{senderListsSection}

{remindersSection}

{diagnosticsSection}

{labelsSection}

{virtualSection}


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
        {foldersAccount ? (
          <FoldersDialog
            account={foldersAccount}
            folders={folders}
            onClose={() => setFoldersAccount(null)}
            onMessage={onMessage}
            onChanged={onAccountsChanged}
          />
        ) : null}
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
      {foldersAccount ? (
        <FoldersDialog
          account={foldersAccount}
          folders={folders}
          onClose={() => setFoldersAccount(null)}
          onMessage={onMessage}
          onChanged={onAccountsChanged}
        />
      ) : null}
    </div>
  )
}
