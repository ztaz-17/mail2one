import { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react'
import { Icon } from '../icons'
import type { ReactNode } from 'react'
import { useI18n } from '../../i18n'
import { useTheme } from '../../theme'
import { readSidebarCollapsed, saveSidebarCollapsed } from '../../lib/preferences'
import { isMobileViewport } from '../../lib/viewport'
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
    if (isMobileViewport()) {
      setSidebarOpen(true)
      return
    }
    flipDesktop()
  }, [flipDesktop])
  // Кнопка-гамбургер: на широком экране сворачивает/разворачивает меню,
  // на узком — открывает и закрывает выезжающее меню.
  const toggleSidebar = useCallback(() => {
    if (isMobileViewport()) {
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

  // Свайп вправо открывает меню на мобильном: от левого края или по
  // списку/письму. Панель едет за пальцем, при отпускании открывается
  // или пружинит обратно.
  useEffect(() => {
    const EDGE = 32
    const TRIGGER = 60
    let active = false
    let dragging = false
    let startX = 0
    let startY = 0
    let dx = 0
    let shell: HTMLElement | null = null
    let sidebar: HTMLElement | null = null
    let returnTimer: number | undefined

    const cleanup = () => {
      if (returnTimer !== undefined) {
        window.clearTimeout(returnTimer)
        returnTimer = undefined
      }
      if (shell) {
        shell.classList.remove('is-sidebar-swiping', 'is-sidebar-dragging')
        shell.style.removeProperty('--sidebar-swipe')
      }
      active = false
      dragging = false
      shell = null
      sidebar = null
    }

    const onStart = (event: TouchEvent) => {
      if (!isMobileViewport() || event.touches.length !== 1) return
      const root = document.querySelector<HTMLElement>('.app-shell')
      if (!root || root.classList.contains('is-sidebar-open')) return
      const touch = event.touches[0]
      const target = event.target instanceof Element ? event.target : null
      const fromEdge = touch.clientX <= EDGE
      const inMail = Boolean(target?.closest('.mail-list-pane, .reading-pane')) && !target?.closest(
        'input, textarea, select, summary, .row-check, .row-star, .list-toolbar, .list-search, .list-selection-bar, .reading-toolbar, .reading-back, .reading-recipients'
      )
      if (!fromEdge && !inMail) return
      const panel = root.querySelector<HTMLElement>('.app-sidebar')
      if (!panel) return
      active = true
      dragging = false
      startX = touch.clientX
      startY = touch.clientY
      dx = 0
      shell = root
      sidebar = panel
    }

    const onMove = (event: TouchEvent) => {
      if (!active || !shell || !sidebar || event.touches.length !== 1) return
      const touch = event.touches[0]
      const moveX = touch.clientX - startX
      const moveY = touch.clientY - startY
      if (!dragging) {
        if (Math.abs(moveX) < 8 && Math.abs(moveY) < 8) return
        if (moveX <= 0 || Math.abs(moveY) > Math.abs(moveX)) {
          active = false
          shell = null
          sidebar = null
          return
        }
        dragging = true
        if (returnTimer !== undefined) {
          window.clearTimeout(returnTimer)
          returnTimer = undefined
        }
        shell.classList.add('is-sidebar-swiping', 'is-sidebar-dragging')
        shell.style.setProperty('--sidebar-swipe', '0px')
      }
      if (event.cancelable) event.preventDefault()
      const width = sidebar.getBoundingClientRect().width + 16
      dx = Math.max(0, Math.min(moveX, width))
      shell.style.setProperty('--sidebar-swipe', `${dx}px`)
    }

    const onEnd = () => {
      if (!active || !shell) return
      const target = shell
      const armed = dragging && dx >= TRIGGER
      active = false
      if (dragging && armed) {
        target.classList.remove('is-sidebar-swiping', 'is-sidebar-dragging')
        target.style.removeProperty('--sidebar-swipe')
        dragging = false
        shell = null
        sidebar = null
        openSidebar()
        return
      }
      if (dragging) {
        target.style.setProperty('--sidebar-swipe', '0px')
        target.classList.remove('is-sidebar-dragging')
        dragging = false
        if (returnTimer !== undefined) window.clearTimeout(returnTimer)
        returnTimer = window.setTimeout(() => {
          target.classList.remove('is-sidebar-swiping', 'is-sidebar-dragging')
          target.style.removeProperty('--sidebar-swipe')
            returnTimer = undefined
        }, 260)
        shell = null
        sidebar = null
        return
      }
      cleanup()
    }

    const onCancel = () => {
      if (active) cleanup()
    }

    document.addEventListener('touchstart', onStart, { passive: true })
    document.addEventListener('touchmove', onMove, { passive: false })
    document.addEventListener('touchend', onEnd, { passive: true })
    document.addEventListener('touchcancel', onCancel, { passive: true })
    return () => {
      document.removeEventListener('touchstart', onStart)
      document.removeEventListener('touchmove', onMove)
      document.removeEventListener('touchend', onEnd)
      document.removeEventListener('touchcancel', onCancel)
      cleanup()
    }
  }, [openSidebar])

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
        <button
          type="button"
          className="sidebar-backdrop"
          aria-label={t('menu.close')}
          onClick={closeSidebar}
        />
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
