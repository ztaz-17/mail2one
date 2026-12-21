import { useState } from 'react'
import { Icon } from '../icons'
import type { IconName } from '../icons'
import type { Account, Folder, Label, VirtualFolder } from '../../lib/api'
import { useI18n } from '../../i18n'
import { labelDisplayName, userLabels } from '../../lib/labels'
import { compareFolders, folderLabel } from '../../lib/folders'
import { labelColorProps } from '../../lib/colors'
import { isMobileViewport } from '../../lib/viewport'
import { virtualIcon } from '../../lib/virtual'
import { useTheme } from '../../theme'
import { useAppShell } from './AppShell'
import { ThemeTemplate } from '../../theme/Template'

const FOLDER_ICONS: Record<string, IconName> = {
  inbox: 'inbox',
  sent: 'send',
  drafts: 'file',
  trash: 'trash',
  junk: 'alert',
  archive: 'folder'
}


interface SidebarProps {
  accounts: Account[]
  folders: Folder[]
  labels: Label[]
  virtualFolders: VirtualFolder[]
  activeFolderId: number | null
  activeLabelId: number | null
  activeVirtualId: string | null
  settingsOpen: boolean
  journalOpen: boolean
  rulesOpen: boolean
  filesOpen: boolean
  cloudEnabled: boolean
  brandTitle: string
  brandIcon: string
  loginName: string
  onSelectFolder: (folderId: number) => void
  onSelectLabel: (labelId: number) => void
  onSelectVirtual: (virtualId: string) => void
  onCompose: () => void
  onOpenSettings: () => void
  onOpenJournal: () => void
  onOpenRules: () => void
  onOpenFiles: () => void
  onOpenHelp: () => void
  onLogout: () => void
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
  journalOpen,
  rulesOpen,
  filesOpen,
  cloudEnabled,
  brandTitle,
  brandIcon,
  loginName,
  onSelectFolder,
  onSelectLabel,
  onSelectVirtual,
  onCompose,
  onOpenSettings,
  onOpenJournal,
  onOpenRules,
  onOpenFiles,
  onOpenHelp,
  onLogout
}: SidebarProps) {
  const appShell = useAppShell()

  const { t } = useI18n()
  const { resolved, setMode, templates } = useTheme()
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
      .sort(compareFolders)
      .map((folder) => {
        const count = folder.unread > 0 ? folder.unread : folder.total > 0 ? folder.total : ''
        return {
          id: folder.id,
          label: folderLabel(folder, t),
          icon: FOLDER_ICONS[folder.role] ?? 'folder',
          count,
          unread: folder.unread,
          total: folder.total,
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

  // В дереве только пользовательские метки, у которых есть письма: пустые
  // метки (0) в дереве не показываем. Это правило только для меток, не для
  // папок и общих папок. Служебные метки черновиков тоже скрыты.
  const visibleLabels = userLabels(labels).filter((label) => label.count > 0)
  const hasLabels = visibleLabels.length > 0

  const sidebarData = {
    settingsActive: settingsOpen,
    journalActive: journalOpen,
    rulesActive: rulesOpen,
    filesActive: filesOpen,
    cloudEnabled,
    cloudTitle: t('files.title'),
    brandTitle,
    brandIcon,
    hasBrandIcon: Boolean(brandIcon),
    loginName,
    virtuals: virtualFolders.map((item) => ({
      id: item.id,
      label: item.name ?? item.id,
      icon: virtualIcon(item.rules),
      count: item.count,
      unread: item.unread,
      total: item.count,
      active: activeVirtualId === item.id
    })),
    labels: visibleLabels.map((label) => {
      const color = labelColorProps(label.color)
      return {
        id: label.id,
        name: labelDisplayName(label, t),
        count: label.count,
        unread: label.unread,
        total: label.count,
        colorClass: color.className,
        colorStyle: color.style,
        active: activeLabelId === label.id
      }
    }),
    hasLabels,
    labelsEmpty: !hasLabels,
    accounts: accountsView,
    night: resolved === 'dark',
    themeIcon: resolved === 'dark' ? 'sun' : 'moon',
    themeTitle: resolved === 'dark' ? t('theme.day') : t('theme.night'),
    logoutTitle: t('actions.logout')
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
    openFiles: () => { closeMobile(); onOpenFiles() },
    help: () => { closeMobile(); onOpenHelp() },
    collapse: () => {
      if (isMobileViewport()) closeMobile()
      else appShell.openSidebar()
    },
    logout: () => onLogout(),
    toggleTheme: () => setMode(resolved === 'dark' ? 'light' : 'dark')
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
        {brandIcon ? (
          <span className="brand-badge brand-badge-image" aria-hidden="true">
            <img src={brandIcon} alt="" />
          </span>
        ) : (
          <span className="brand-badge" aria-hidden="true">
            <Icon name="mail" size={19} />
          </span>
        )}
        <span className="brand-text">
          <span className="brand-title">{brandTitle || t('app.title')}</span>
          <span className="brand-subtitle">{loginName}</span>
        </span>
        <div className="brand-actions">
          <button
            type="button"
            className="sidebar-icon-button"
            title={resolved === 'dark' ? t('theme.day') : t('theme.night')}
            aria-label={resolved === 'dark' ? t('theme.day') : t('theme.night')}
            onClick={() => setMode(resolved === 'dark' ? 'light' : 'dark')}
          >
            <Icon name={resolved === 'dark' ? 'sun' : 'moon'} size={16} />
          </button>
        </div>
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
                <span className="nav-icon"><Icon name={virtualIcon(item.rules)} size={16} /></span>
                <span className="nav-label">{label}</span>
                <span className="nav-count folder-count">
                  {item.unread > 0 ? <span className="account-count-unread">{item.unread}</span> : null}
                  {item.unread > 0 ? <span className="account-count-sep">/</span> : null}
                  <span>{item.count}</span>
                </span>
              </button>
            )
          })}
        </div>

        {cloudEnabled ? (
          <div className="nav-section">
            <button
              type="button"
              className={'nav-item' + (filesOpen ? ' is-active' : '')}
              aria-current={filesOpen ? 'page' : undefined}
              onClick={() => { closeMobile(); onOpenFiles() }}
              title={t('files.title')}
            >
              <span className="nav-icon"><Icon name="cloud" size={16} /></span>
              <span className="nav-label">{t('files.title')}</span>
            </button>
          </div>
        ) : null}

        {visibleLabels.length > 0 ? (
          <div className="nav-section">
            <div className="nav-heading">{t('labels.title')}</div>
            {visibleLabels.map((label) => {
              const active = activeLabelId === label.id
              const color = labelColorProps(label.color)
              return (
                <button
                  key={label.id}
                  type="button"
                  className={'label-nav ' + color.className + (active ? ' is-active' : '')}
                  style={color.style}
                  aria-current={active ? 'page' : undefined}
                  onClick={() => { closeMobile(); onSelectLabel(label.id) }}
                  title={label.keyword}
                >
                  <span className="label-nav-name">{label.name}</span>
                  <span className="label-nav-count folder-count">
                    {label.unread > 0 ? <span className="account-count-unread">{label.unread}</span> : null}
                    {label.unread > 0 ? <span className="account-count-sep">/</span> : null}
                    <span>{label.count}</span>
                  </span>
                </button>
              )
            })}
          </div>
        ) : null}

        <div className="nav-section">
          <div className="nav-heading">{t('nav.mailbox')}</div>
          {accounts.map((account) => {
            const open = expandedAccounts.has(account.id)
            const { unread, total } = accountCounts(folders, account.id)
            const accountFolders = folders
              .filter((folder) => folder.account_id === account.id)
              .sort(compareFolders)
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
                          <span className="nav-count folder-count">
                            {folder.unread > 0 ? <span className="account-count-unread">{folder.unread}</span> : null}
                            {folder.unread > 0 ? <span className="account-count-sep">/</span> : null}
                            <span>{folder.total}</span>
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
        <button type="button" className={'sidebar-action' + (rulesOpen ? ' is-active' : '')} onClick={() => { closeMobile(); onOpenRules() }} title={t('actions.rules')}>
          <Icon name="filter" size={16} />
          <span>{t('actions.rules')}</span>
        </button>
        <button type="button" className={'sidebar-action' + (journalOpen ? ' is-active' : '')} onClick={() => { closeMobile(); onOpenJournal() }} title={t('actions.journal')}>
          <Icon name="journal" size={16} />
          <span>{t('actions.journal')}</span>
        </button>
        <button type="button" className="sidebar-action" onClick={() => { closeMobile(); onOpenHelp() }} title={t('actions.help')}>
          <Icon name="help" size={16} />
          <span>{t('actions.help')}</span>
        </button>
      </div>
    </aside>
  )
}
