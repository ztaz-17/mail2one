import { useCallback, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { useI18n } from '../../i18n'
import '../../styles/shell.css'
import '../../styles/sidebar.css'

interface AppShellProps {
  sidebar: ReactNode
  /** Топбар получает функцию открытия сайдбара: на мобильном это меню. */
  renderTopbar: (openSidebar: () => void) => ReactNode
  children: ReactNode
}

/**
 * Каркас приложения: сайдбар слева, основная колонка с топбаром и контентом.
 * На узком экране сайдбар выезжает поверх списка и закрывается по Escape.
 */
export function AppShell({ sidebar, renderTopbar, children }: AppShellProps) {
  const { t } = useI18n()
  const [sidebarOpen, setSidebarOpen] = useState(false)

  const closeSidebar = useCallback(() => setSidebarOpen(false), [])

  useEffect(() => {
    if (!sidebarOpen) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') closeSidebar()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [sidebarOpen, closeSidebar])

  return (
    <div className={'app-shell' + (sidebarOpen ? ' is-sidebar-open' : '')}>
      {sidebarOpen ? (
        <button
          type="button"
          className="sidebar-backdrop"
          aria-label={t('menu.close')}
          onClick={closeSidebar}
        />
      ) : null}
      {sidebar}
      <div className="app-main">
        {renderTopbar(() => setSidebarOpen(true))}
        {children}
      </div>
    </div>
  )
}
