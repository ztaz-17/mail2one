import { Icon } from '../icons'
import { useI18n } from '../../i18n'

export type ApiStatus = 'checking' | 'ok' | 'down'

interface TopbarProps {
  query: string
  onQueryChange: (query: string) => void
  status: ApiStatus
  onOpenSidebar: () => void
}

/** Топбар: поиск по списку и состояние связи с API. */
export function Topbar({ query, onQueryChange, status, onOpenSidebar }: TopbarProps) {
  const { t } = useI18n()
  const statusText =
    status === 'ok' ? t('status.api_ok') : status === 'down' ? t('status.api_down') : t('health.checking')
  const statusClass = status === 'ok' ? ' is-ok' : status === 'down' ? ' is-down' : ''

  return (
    <header className="topbar">
      <button
        type="button"
        className="mobile-menu-button"
        aria-label={t('menu.open')}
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

      <span className="topbar-spacer" />

      <span className={'status' + statusClass} role="status" title={statusText}>
        <span className="status-dot" aria-hidden="true" />
        <span className="status-label">{statusText}</span>
      </span>
    </header>
  )
}
