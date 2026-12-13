import { Icon } from '../icons'
import type { IconName } from '../icons'
import type { Account, Folder, Label, VirtualFolder } from '../../lib/api'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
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
  onSelectFolder: (folderId: number) => void
  onSelectLabel: (labelId: number) => void
  onSelectVirtual: (virtualId: string) => void
  onOpenSettings: () => void
  onOpenJournal: () => void
  onOpenRules: () => void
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

/** Дерево настоящих ящиков и папок вместо демо-заглушек. */
export function Sidebar({
  accounts,
  folders,
  labels,
  virtualFolders,
  activeFolderId,
  activeLabelId,
  activeVirtualId,
  onSelectFolder,
  onSelectLabel,
  onSelectVirtual,
  onOpenSettings,
  onOpenJournal,
  onOpenRules,
  onLogout
}: SidebarProps) {
  const { t, locale, setLocale } = useI18n()
  const { mode, setMode } = useTheme()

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

      <div className="app-sidebar-scroll">
        <div className="nav-heading">{t('nav.mailbox')}</div>
        {accounts.map((account) => {
          const accountFolders = folders
            .filter((folder) => folder.account_id === account.id)
            .sort((a, b) => folderOrder(a) - folderOrder(b) || a.name.localeCompare(b.name))
          return (
            <div className="account-group" key={account.id}>
              <div className="account-header account-static">
                <span className="account-meta">
                  <span className="account-name">{account.email}</span>
                </span>
              </div>
              <div className="account-folders">
                {accountFolders.map((folder) => {
                  const active = folder.id === activeFolderId
                  return (
                    <button
                      key={folder.id}
                      type="button"
                      className={'nav-item folder-item' + (active ? ' is-active' : '')}
                      aria-current={active ? 'page' : undefined}
                      onClick={() => onSelectFolder(folder.id)}
                      title={folder.name}
                    >
                      <span className="nav-icon">
                        <Icon name={FOLDER_ICONS[folder.role] ?? 'folder'} size={15} />
                      </span>
                      <span className="nav-label">{folderLabel(folder, t)}</span>
                      <span className="nav-count">{folder.unread > 0 ? folder.unread : ''}</span>
                    </button>
                  )
                })}
              </div>
            </div>
          )
        })}

        <div className="nav-section">
          <div className="nav-heading">{t('virtual.title')}</div>
          {virtualFolders.map((item) => {
            const active = activeVirtualId === item.id
            const label = item.builtin && item.title_key ? t(item.title_key) : (item.name ?? item.id)
            return (
              <button
                key={item.id}
                type="button"
                className={'nav-item' + (active ? ' is-active' : '')}
                aria-current={active ? 'page' : undefined}
                onClick={() => onSelectVirtual(item.id)}
                title={label}
              >
                <span className="nav-icon">
                  <Icon name="search" size={15} />
                </span>
                <span className="nav-label">{label}</span>
              </button>
            )
          })}
        </div>

        <div className="nav-section">
          <div className="nav-heading">{t('labels.title')}</div>
          {labels.length === 0 ? (
            <p className="sidebar-hint">{t('labels.empty')}</p>
          ) : (
            labels.map((label) => {
              const active = activeLabelId === label.id
              return (
                <button
                  key={label.id}
                  type="button"
                  className={'nav-item' + (active ? ' is-active' : '')}
                  aria-current={active ? 'page' : undefined}
                  onClick={() => onSelectLabel(label.id)}
                  title={label.keyword}
                >
                  <span className="nav-icon">
                    <span className={'label-dot color-' + label.color} aria-hidden="true" />
                  </span>
                  <span className="nav-label">{label.name}</span>
                </button>
              )
            })
          )}
        </div>
      </div>

      <div className="sidebar-actions">
        <button type="button" className="sidebar-action" onClick={onOpenSettings} title={t('actions.settings')}>
          <Icon name="settings" size={16} />
          <span>{t('actions.settings')}</span>
        </button>
        <button type="button" className="sidebar-action" onClick={onOpenJournal} title={t('actions.journal')}>
          <Icon name="journal" size={16} />
          <span>{t('actions.journal')}</span>
        </button>
        <button type="button" className="sidebar-action" onClick={onOpenRules} title={t('actions.rules')}>
          <Icon name="filter" size={16} />
          <span>{t('actions.rules')}</span>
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
