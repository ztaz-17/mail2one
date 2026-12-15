import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import { Icon } from '../icons'
import type { ReactNode } from 'react'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { readSidebarCollapsed, saveSidebarCollapsed } from '../../lib/preferences'
import { ThemeTemplate } from '../../theme/Template'

interface AppShellContextValue {
  openSidebar: () => void
  closeSidebar: () => void
  toggleSidebar: () => void
}

const AppShellContext = createContext<AppShellContextValue | null>(null)

/** Доступ к мобильному сайдбару из панели списка. */
export function useAppShell(): AppShellContextValue {
  const value = useContext(AppShellContext)
  if (!value) throw new Error('useAppShell вне AppShell')
  return value
}

interface AppShellProps {
  sidebar: ReactNode
  children: ReactNode
}

/**
 * Каркас приложения: сайдбар слева и основная колонка.
 * На узком экране сайдбар выезжает поверх списка и закрывается по Escape.
 */
export function AppShell({ sidebar, children }: AppShellProps) {
  const { t } = useI18n()
  const { templates } = useTheme()
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const [sidebarCollapsed, setSidebarCollapsed] = useState(readSidebarCollapsed)

  const closeSidebar = useCallback(() => setSidebarOpen(false), [])
  const flipDesktop = useCallback(() => {
    setSidebarCollapsed((previous) => {
      const next = !previous
      saveSidebarCollapsed(next)
      return next
    })
  }, [])
  const openSidebar = useCallback(() => {
    if (typeof window !== 'undefined' && window.matchMedia('(max-width: 900px)').matches) {
      setSidebarOpen(true)
      return
    }
    flipDesktop()
  }, [flipDesktop])
  // Кнопка-гамбургер: на широком экране сворачивает/разворачивает меню,
  // на узком — открывает и закрывает выезжающее меню.
  const toggleSidebar = useCallback(() => {
    if (typeof window !== 'undefined' && window.matchMedia('(max-width: 900px)').matches) {
      setSidebarOpen((previous) => !previous)
      return
    }
    flipDesktop()
  }, [flipDesktop])

  useEffect(() => {
    if (!sidebarOpen) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') closeSidebar()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [sidebarOpen, closeSidebar])

  const context = useMemo(() => ({ openSidebar, closeSidebar, toggleSidebar }), [openSidebar, closeSidebar, toggleSidebar])

  if (templates['app-shell']) {
    return (
      <AppShellContext.Provider value={context}>
        <ThemeTemplate
          html={templates['app-shell']}
          t={t}
          data={{ sidebarOpen, sidebarState: sidebarCollapsed ? 'collapsed' : 'expanded' }}
          actions={{ closeSidebar: () => closeSidebar(), toggleSidebar: () => toggleSidebar() }}
          slots={{ sidebar, content: children }}
        />
      </AppShellContext.Provider>
    )
  }

  return (
    <AppShellContext.Provider value={context}>
      <div className={'app-shell' + (sidebarOpen ? ' is-sidebar-open' : '') + (sidebarCollapsed ? ' is-sidebar-collapsed' : '')}>
        {sidebarOpen ? (
          <button
            type="button"
            className="sidebar-backdrop"
            aria-label={t('menu.close')}
            onClick={closeSidebar}
          />
        ) : null}
        <button
          type="button"
          className="sidebar-toggle"
          aria-label={t('menu.open')}
          title={t('menu.open')}
          aria-expanded={!sidebarCollapsed}
          onClick={toggleSidebar}
        >
          <Icon name="menu" size={18} />
        </button>
        {sidebar}
        <div className="app-main">{children}</div>
      </div>
    </AppShellContext.Provider>
  )
}
