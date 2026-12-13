import { Icon } from '../icons'
import { useI18n } from '../../i18n'
import type { SyncStatus } from '../../lib/api'
import { formatListDate } from '../../lib/format'

interface TopbarProps {
  query: string
  onQueryChange: (query: string) => void
  sync: SyncStatus
  busy: boolean
  onRefresh: () => void
  onCompose: () => void
  onOpenSidebar: () => void
}

/** Топбар: поиск, состояние синхронизации, обновление и кнопка письма. */
export function Topbar({
  query,
  onQueryChange,
  sync,
  busy,
  onRefresh,
  onCompose,
  onOpenSidebar
}: TopbarProps) {
  const { t, locale } = useI18n()

  let statusText = t('sync.never')
  if (sync.last_error) {
    statusText = t('sync.failed', { error: sync.last_error })
  } else if (busy || sync.running) {
    statusText = t('sync.running', { progress: sync.progress || t('common.loading') })
  } else if (sync.last_at && !sync.last_at.startsWith('0001')) {
    statusText = t('sync.idle', { time: formatListDate(sync.last_at, locale) })
  }

  return (
    <header className="topbar">
      <button
        type="button"
        className="mobile-menu-button"
        aria-label={t('nav.mailbox')}
        onClick={onOpenSidebar}
      >
        <Icon name="menu" size={18} />
      </button>

      <label className="search-field">
        <Icon name="search" size={16} />
        <input
          type="search"
          value={query}
          onChange={(event) => onQueryChange(event.target.value)}
          placeholder={t('search.placeholder')}
          aria-label={t('search.label')}
          autoComplete="off"
          spellCheck={false}
        />
      </label>

      <span className={'sync-state' + (sync.last_error ? ' is-error' : busy || sync.running ? ' is-busy' : '')}>
        {statusText}
      </span>

      <button type="button" className="topbar-button" onClick={onRefresh} disabled={busy} title={t('actions.refresh')}>
        <Icon name="refresh" size={17} className={busy ? 'spin' : undefined} />
      </button>
      <button type="button" className="compose-button compose-topbar" onClick={onCompose}>
        <Icon name="compose" size={16} />
        <span>{t('actions.compose')}</span>
      </button>
    </header>
  )
}
