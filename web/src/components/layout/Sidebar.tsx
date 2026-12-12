import { useState } from 'react'
import { Icon } from '../icons'
import type { IconName } from '../icons'
import type {
  MailAccount,
  MailCounts,
  MailFolder,
  Selection,
  ViewId
} from '../../features/mail/types'
import { FOLDER_LABELS, VIEW_LABELS } from '../../features/mail/labels'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import type { ThemeMode } from '../../theme'

const VIEWS: Array<{ id: ViewId; icon: IconName }> = [
  { id: 'all', icon: 'inbox' },
  { id: 'unread', icon: 'circle' },
  { id: 'starred', icon: 'star' },
  { id: 'drafts', icon: 'file' },
  { id: 'sent', icon: 'send' }
]

const FOLDER_ICONS: Record<MailFolder['role'], IconName> = {
  inbox: 'inbox',
  sent: 'send',
  drafts: 'file',
  trash: 'trash',
  junk: 'alert'
}

const THEME_OPTIONS: Array<{ mode: ThemeMode; icon: IconName; labelKey: string }> = [
  { mode: 'light', icon: 'sun', labelKey: 'theme.light' },
  { mode: 'dark', icon: 'moon', labelKey: 'theme.dark' },
  { mode: 'system', icon: 'monitor', labelKey: 'theme.system' }
]

interface SidebarProps {
  accounts: MailAccount[]
  folders: MailFolder[]
  counts: MailCounts
  selection: Selection
  onSelectView: (view: ViewId) => void
  onSelectFolder: (folderId: string) => void
}

/** Дерево ящиков и быстрые виды. Кнопка «Написать» пока выключена: композера нет. */
export function Sidebar({ accounts, folders, counts, selection, onSelectView, onSelectFolder }: SidebarProps) {
  const { t, locale, setLocale } = useI18n()
  const { mode, setMode } = useTheme()
  const [collapsedAccounts, setCollapsedAccounts] = useState<ReadonlySet<string>>(new Set())

  const activeView = selection.kind === 'view' ? selection.view : null
  const activeFolder = selection.kind === 'folder' ? selection.folderId : null

  const toggleAccount = (accountId: string) => {
    setCollapsedAccounts((current) => {
      const next = new Set(current)
      if (next.has(accountId)) next.delete(accountId)
      else next.add(accountId)
      return next
    })
  }

  return (
    <aside className="app-sidebar" aria-label={t('nav.mailbox')}>
      <div className="brand">
        <span className="brand-badge" aria-hidden="true">
          <Icon name="mail" size={19} />
        </span>
        <span className="brand-text">
          <span className="brand-title">{t('app.title')}</span>
          <span className="brand-subtitle">{t('app.subtitle')}</span>
        </span>
      </div>

      <button type="button" className="compose-button" disabled title={t('compose.disabled_hint')}>
        <Icon name="compose" size={17} />
        {t('compose.action')}
      </button>

      <div className="app-sidebar-scroll">
        <nav className="nav-section" aria-label={t('nav.views.label')}>
          <span className="nav-heading">{t('nav.views.label')}</span>
          {VIEWS.map((view) => {
            const active = activeView === view.id
            return (
              <button
                key={view.id}
                type="button"
                className={'nav-item' + (active ? ' is-active' : '')}
                aria-current={active ? 'page' : undefined}
                onClick={() => onSelectView(view.id)}
              >
                <span className="nav-icon">
                  <Icon name={view.icon} size={17} />
                </span>
                <span className="nav-label">{t(VIEW_LABELS[view.id])}</span>
                <span className="nav-count">{counts[view.id] > 0 ? counts[view.id] : ''}</span>
              </button>
            )
          })}
        </nav>

        <section className="nav-section" aria-label={t('nav.mailbox')}>
          <span className="nav-heading">{t('nav.mailbox')}</span>
          {accounts.map((account) => {
            const open = !collapsedAccounts.has(account.id)
            const accountFolders = folders.filter((folder) => folder.accountId === account.id)
            return (
              <div className="account-group" key={account.id}>
                <button
                  type="button"
                  className="account-header"
                  aria-expanded={open}
                  onClick={() => toggleAccount(account.id)}
                >
                  <span className={'account-dot ' + account.colorClass} aria-hidden="true" />
                  <span className="account-meta">
                    <span className="account-name">{account.name}</span>
                    <span className="account-address">{account.address}</span>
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
                      const active = activeFolder === folder.id
                      return (
                        <button
                          key={folder.id}
                          type="button"
                          className={'nav-item folder-item' + (active ? ' is-active' : '')}
                          aria-current={active ? 'page' : undefined}
                          onClick={() => onSelectFolder(folder.id)}
                        >
                          <span className="nav-icon">
                            <Icon name={FOLDER_ICONS[folder.role]} size={15} />
                          </span>
                          <span className="nav-label">{t(FOLDER_LABELS[folder.role])}</span>
                          <span className="nav-count">{folder.unread > 0 ? folder.unread : ''}</span>
                        </button>
                      )
                    })}
                  </div>
                ) : null}
              </div>
            )
          })}
        </section>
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
            title={t('lang.en')}
            onClick={() => setLocale('en')}
          >
            EN
          </button>
          <button
            type="button"
            className={'lang-button' + (locale === 'ru' ? ' is-active' : '')}
            aria-pressed={locale === 'ru'}
            aria-label={t('lang.ru')}
            title={t('lang.ru')}
            onClick={() => setLocale('ru')}
          >
            RU
          </button>
        </div>
      </div>
    </aside>
  )
}
