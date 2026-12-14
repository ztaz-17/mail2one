import { useState } from 'react'
import { Icon } from '../icons'
import type { IconName } from '../icons'
import type { Account, Folder, Label, VirtualFolder } from '../../lib/api'
import { useI18n } from '../../i18n'
import { labelDisplayName } from '../../lib/labels'
import { useTheme } from '../../theme'
import { useAppShell } from './AppShell'
import { ThemeTemplate } from '../../theme/Template'
import type { ThemeMode } from '../../theme'

const FOLDER_ICONS: Record<string, IconName> = {
  inbox: 'inbox',
  sent: 'send',
  drafts: 'file',
  trash: 'trash',
  junk: 'alert',
  archive: 'folder'
}

const ROLE_ORDER = ['inbox', 'sent', 'drafts', 'archive', 'junk', 'trash']

const THEME_OPTIONS: Array<{ mode: ThemeMode; icon: IconName; labelKey: string }> = [
  { mode: 'light', icon: 'sun', labelKey: 'theme.light' },
  { mode: 'dark', icon: 'moon', labelKey: 'theme.dark' },
  { mode: 'system', icon: 'monitor', labelKey: 'theme.system' }
]

interface SidebarProps {
  accounts: Account[]
  folders: Folder[]
  labels: Label[]
  virtualFolders: VirtualFolder[]
  activeFolderId: number | null
  activeLabelId: number | null
  activeVirtualId: string | null
  settingsOpen: boolean
  onSelectFolder: (folderId: number) => void
  onSelectLabel: (labelId: number) => void
  onSelectVirtual: (virtualId: string) => void
  onCompose: () => void
  onOpenSettings: () => void
  onOpenJournal: () => void
  onOpenRules: () => void
  onOpenHelp: () => void
  onLogout: () => void
}

function folderLabel(folder: Folder, t: (key: string) => string): string {
  if (folder.role && folder.role !== 'other') {
    const key = 'folder.' + folder.role
    const label = t(key)
    if (label !== key) return label
  }
  return folder.name
}

function folderOrder(folder: Folder): number {
  const index = ROLE_ORDER.indexOf(folder.role)
  return index === -1 ? ROLE_ORDER.length : index
}

function accountCounts(folders: Folder[], accountID: number): { unread: number; total: number } {
  let unread = 0
  let total = 0
  for (const folder of folders) {
    if (folder.account_id !== accountID) continue
    unread += folder.unread
    total += folder.total
  }
  return { unread, total }
}

/** Дерево в духе прототипа: быстрые виды, метки, ящики с папками, действия снизу. */
export function Sidebar({
  accounts,
  folders,
  labels,
  virtualFolders,
  activeFolderId,
  activeLabelId,
  activeVirtualId,
  settingsOpen,
  onSelectFolder,
  onSelectLabel,
  onSelectVirtual,
  onCompose,
  onOpenSettings,
  onOpenJournal,
  onOpenRules,
  onOpenHelp,
  onLogout
}: SidebarProps) {
  const appShell = useAppShell()

  const { t, locale, setLocale } = useI18n()
  const { mode, setMode, templates } = useTheme()
  const [expandedAccounts, setExpandedAccounts] = useState<ReadonlySet<number>>(new Set())

  const toggleAccount = (accountID: number) => {
    setExpandedAccounts((current) => {
      const next = new Set(current)
      if (next.has(accountID)) next.delete(accountID)
      else next.add(accountID)
      return next
    })
  }

  const accountsView = accounts.map((account) => {
    const { unread, total } = accountCounts(folders, account.id)
    const accountFolders = folders
      .filter((folder) => folder.account_id === account.id)
      .sort((a, b) => folderOrder(a) - folderOrder(b) || a.name.localeCompare(b.name))
      .map((folder) => {
        const count = folder.unread > 0 ? folder.unread : folder.total > 0 ? folder.total : ''
        return {
          id: folder.id,
          label: folderLabel(folder, t),
          icon: FOLDER_ICONS[folder.role] ?? 'folder',
          count,
          active: folder.id === activeFolderId
        }
      })
    return {
      id: account.id,
      email: account.email,
      color: account.color,
      disabled: !account.enabled,
      open: expandedAccounts.has(account.id),
      unread,
      total,
      folders: accountFolders
    }
  })

  const sidebarData = {
    settingsActive: settingsOpen,
    firstEmail: accounts[0]?.email ?? t('app.subtitle'),
    virtuals: virtualFolders.map((item) => ({
      id: item.id,
      label: item.name ?? item.id,
      count: item.count,
      active: activeVirtualId === item.id
    })),
    labels: labels.map((label) => ({
      id: label.id,
      name: labelDisplayName(label, t),
      count: label.count,
      colorClass: 'color-' + label.color,
      active: activeLabelId === label.id
    })),
    labelsEmpty: labels.length === 0,
    accounts: accountsView,
    themeButtons: THEME_OPTIONS.map((option) => ({
      mode: option.mode,
      icon: option.icon,
      active: mode === option.mode
    })),
    languages: [
      { locale: 'en', label: 'EN', active: locale === 'en' },
      { locale: 'ru', label: 'RU', active: locale === 'ru' }
    ]
  }

  const closeMobile = () => appShell.closeSidebar()
  const sidebarActions = {
    compose: () => { closeMobile(); onCompose() },
    selectFolder: (_event: React.SyntheticEvent, arg: string) => { closeMobile(); onSelectFolder(Number(arg)) },
    selectLabel: (_event: React.SyntheticEvent, arg: string) => { closeMobile(); onSelectLabel(Number(arg)) },
    selectVirtual: (_event: React.SyntheticEvent, arg: string) => { closeMobile(); onSelectVirtual(arg) },
    toggleAccount: (_event: React.SyntheticEvent, arg: string) => toggleAccount(Number(arg)),
    settings: () => { closeMobile(); onOpenSettings() },
    rules: () => { closeMobile(); onOpenRules() },
    journal: () => { closeMobile(); onOpenJournal() },
    help: () => { closeMobile(); onOpenHelp() },
    collapse: () => appShell.openSidebar(),
    logout: () => onLogout(),
    setMode: (_event: React.SyntheticEvent, arg: string) => setMode(arg as ThemeMode),
    setLocale: (_event: React.SyntheticEvent, arg: string) => setLocale(arg === 'en' ? 'en' : 'ru')
  }

  if (templates.sidebar) {
    return (
      <ThemeTemplate
        html={templates.sidebar}
        t={t}
        data={sidebarData}
        actions={sidebarActions}
      />
    )
  }

  return (
    <aside className="app-sidebar" aria-label={t('nav.mailbox')}>
      <div className="brand">
        <span className="brand-badge" aria-hidden="true">
          <Icon name="mail" size={19} />
        </span>
        <span className="brand-text">
          <span className="brand-title">{t('app.title')}</span>
          <span className="brand-subtitle">{accounts[0]?.email ?? t('app.subtitle')}</span>
        </span>
      </div>

      <button type="button" className="compose-button" onClick={onCompose}>
        <Icon name="compose" size={17} />
        {t('actions.compose')}
      </button>

      <div className="app-sidebar-scroll">
        <div className="nav-section">
          {virtualFolders.map((item) => {
            const active = activeVirtualId === item.id
            const label = item.builtin && item.title_key ? t(item.title_key) : (item.name ?? item.id)
            return (
              <button
                key={item.id}
                type="button"
                className={'nav-item' + (active ? ' is-active' : '')}
                aria-current={active ? 'page' : undefined}
                onClick={() => { closeMobile(); onSelectVirtual(item.id) }}
                title={label}
              >
                <span className="nav-icon"><Icon name="search" size={16} /></span>
                <span className="nav-label">{label}</span>
                {item.count > 0 ? <span className="nav-count">{item.count}</span> : null}
              </button>
            )
          })}
        </div>

        <div className="nav-section">
          <div className="nav-heading">{t('labels.title')}</div>
          {labels.length === 0 ? <p className="sidebar-hint">{t('labels.empty')}</p> : null}
          {labels.map((label) => {
            const active = activeLabelId === label.id
            return (
              <button
                key={label.id}
                type="button"
                className={'label-nav color-' + label.color + (active ? ' is-active' : '')}
                aria-current={active ? 'page' : undefined}
                onClick={() => { closeMobile(); onSelectLabel(label.id) }}
                title={label.keyword}
              >
                <span className="label-nav-name">{label.name}</span>
                {label.count > 0 ? <span className="label-nav-count">{label.count}</span> : null}
              </button>
            )
          })}
        </div>

        <div className="nav-section">
          <div className="nav-heading">{t('nav.mailbox')}</div>
          {accounts.map((account) => {
            const open = expandedAccounts.has(account.id)
            const { unread, total } = accountCounts(folders, account.id)
            const accountFolders = folders
              .filter((folder) => folder.account_id === account.id)
              .sort((a, b) => folderOrder(a) - folderOrder(b) || a.name.localeCompare(b.name))
            return (
              <div className={'account-group' + (account.enabled ? '' : ' is-disabled')} key={account.id}>
                <button
                  type="button"
                  className="account-header"
                  aria-expanded={open}
                  onClick={() => toggleAccount(account.id)}
                >
                  <span
                    className="account-dot"
                    style={{ background: account.color || 'var(--color-primary)' }}
                    aria-hidden="true"
                  />
                  <span className="account-meta">
                    <span className="account-name">{account.email}</span>
                  </span>
                  <span className="account-count">
                    {unread > 0 ? <span className="account-count-unread">{unread}</span> : null}
                    {unread > 0 ? <span className="account-count-sep">/</span> : null}
                    <span>{total}</span>
                  </span>
                  <Icon
                    name="chevron-right"
                    size={14}
                    className={'account-chevron' + (open ? ' is-open' : '')}
                  />
                </button>
                {open ? (
                  <div className="account-folders">
                    {accountFolders.map((folder) => {
                      const active = folder.id === activeFolderId
                      return (
                        <button
                          key={folder.id}
                          type="button"
                          className={'nav-item folder-item' + (active ? ' is-active' : '')}
                          aria-current={active ? 'page' : undefined}
                          onClick={() => { closeMobile(); onSelectFolder(folder.id) }}
                          title={folder.name}
                        >
                          <span className="nav-icon">
                            <Icon name={FOLDER_ICONS[folder.role] ?? 'folder'} size={15} />
                          </span>
                          <span className="nav-label">{folderLabel(folder, t)}</span>
                          <span className="nav-count">
                            {folder.unread > 0 ? folder.unread : folder.total > 0 ? folder.total : ''}
                          </span>
                        </button>
                      )
                    })}
                  </div>
                ) : null}
              </div>
            )
          })}
        </div>
      </div>

      <div className="sidebar-actions">
        <button type="button" className={'sidebar-action' + (settingsOpen ? ' is-active' : '')} onClick={() => { closeMobile(); onOpenSettings() }} title={t('actions.settings')}>
          <Icon name="settings" size={16} />
          <span>{t('actions.settings')}</span>
        </button>
        <button type="button" className="sidebar-action" onClick={() => { closeMobile(); onOpenRules() }} title={t('actions.rules')}>
          <Icon name="filter" size={16} />
          <span>{t('actions.rules')}</span>
        </button>
        <button type="button" className="sidebar-action" onClick={() => { closeMobile(); onOpenJournal() }} title={t('actions.journal')}>
          <Icon name="journal" size={16} />
          <span>{t('actions.journal')}</span>
        </button>
        <button type="button" className="sidebar-action sidebar-collapse" onClick={() => appShell.openSidebar()} title={t('actions.collapse_sidebar')}>
          <Icon name="menu" size={16} />
          <span>{t('actions.collapse_sidebar')}</span>
        </button>
        <button type="button" className="sidebar-action" onClick={() => { closeMobile(); onOpenHelp() }} title={t('actions.help')}>
          <Icon name="help" size={16} />
          <span>{t('actions.help')}</span>
        </button>
        <button type="button" className="sidebar-action" onClick={onLogout} title={t('actions.logout')}>
          <Icon name="logout" size={16} />
          <span>{t('actions.logout')}</span>
        </button>
      </div>

      <div className="sidebar-footer">
        <div className="segmented" role="group" aria-label={t('theme.label')}>
          {THEME_OPTIONS.map((option) => (
            <button
              key={option.mode}
              type="button"
              className={mode === option.mode ? 'is-active' : ''}
              aria-pressed={mode === option.mode}
              aria-label={t(option.labelKey)}
              title={t(option.labelKey)}
              onClick={() => setMode(option.mode)}
            >
              <Icon name={option.icon} size={15} />
            </button>
          ))}
        </div>
        <div className="segmented" role="group" aria-label={t('language.label')}>
          <button
            type="button"
            className={'lang-button' + (locale === 'en' ? ' is-active' : '')}
            aria-pressed={locale === 'en'}
            aria-label={t('lang.en')}
            onClick={() => setLocale('en')}
          >
            EN
          </button>
          <button
            type="button"
            className={'lang-button' + (locale === 'ru' ? ' is-active' : '')}
            aria-pressed={locale === 'ru'}
            aria-label={t('lang.ru')}
            onClick={() => setLocale('ru')}
          >
            RU
          </button>
        </div>
      </div>
    </aside>
  )
}
