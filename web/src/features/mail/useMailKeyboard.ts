import { useEffect, useRef, useState } from 'react'
import type { MutableRefObject } from 'react'
import { isMobileViewport } from '../../lib/viewport'
import type { Account, Folder, MessageSummary } from '../../lib/api'
import type { MailCacheSlice } from './mailCache'
import type { Selection } from './route'

export type NavLevel = 'tree' | 'list' | 'reading'

// Видимые пункты дерева в порядке отображения: общие папки, метки, ящики и
// раскрытые папки. Скрытые (свёрнутый ящик или свёрнутый сайдбар) не попадают.
function sidebarTreeItems(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>(
    '.app-sidebar .nav-item:not(.folder-item), .app-sidebar .label-nav, .app-sidebar .account-header, .app-sidebar .folder-item'
  )).filter((element) => element.offsetParent !== null)
}

function isThreePaneLayout(): boolean {
  return document.documentElement.dataset.layout === 'three-panes'
}

interface UseMailKeyboardOptions {
  navLevel: NavLevel
  setNavLevel: (level: NavLevel) => void
  selection: Selection | null
  selectionKey: string
  selectedId: number | null
  folders: Folder[]
  accounts: Account[]
  listMessages: MessageSummary[]
  hasMore: boolean
  searching: boolean
  loadingList: boolean
  loadingListRef: MutableRefObject<boolean>
  cache: MutableRefObject<MailCacheSlice>
  dialogOpen: boolean
  helpOpen: boolean
  setHelpOpen: (open: boolean) => void
  selectMessage: (id: number | null, options?: { replace?: boolean }) => void
  toggleSelect: (id: number) => void
  toggleFlagged: (flagged: boolean) => void
  toggleSeen: (seen: boolean) => void
  quickToggleStar: (message: MessageSummary) => void
  quickToggleSeen: (message: MessageSummary) => void
  deleteMessage: () => void
  quickDelete: (message: MessageSummary) => void
}

// Клавиатурная навигация на десктопе: дерево → список → письмо. Уровень
// хранится явно, фокус ставится на реальные кнопки дерева, строки списка и
// элементы письма. На мобильном логика выключена, чтобы не мешать полям и
// свайпам.
export function useMailKeyboard({
  navLevel,
  setNavLevel,
  selection,
  selectionKey,
  selectedId,
  folders,
  accounts,
  listMessages,
  hasMore,
  searching,
  loadingList,
  loadingListRef,
  cache: cacheRef,
  dialogOpen,
  helpOpen,
  setHelpOpen,
  selectMessage,
  toggleSelect,
  toggleFlagged,
  toggleSeen,
  quickToggleStar,
  quickToggleSeen,
  deleteMessage,
  quickDelete
}: UseMailKeyboardOptions) {
  const navLevelRef = useRef<NavLevel>(navLevel)
  navLevelRef.current = navLevel
  const [listFocusId, setListFocusId] = useState<number | null>(selectedId)
  const [listFocusTick, setListFocusTick] = useState(0)
  const listFocusIdRef = useRef<number | null>(selectedId)
  listFocusIdRef.current = listFocusId
  const listFocusPendingRef = useRef(false)
  const listFocusKeyRef = useRef<string | null>(null)
  const lastListIndexRef = useRef(0)

  const focusTreeIndex = (index: number) => {
    const items = sidebarTreeItems()
    if (items.length === 0) return
    const next = Math.max(0, Math.min(index, items.length - 1))
    items[next].focus({ preventScroll: true })
    items[next].scrollIntoView({ block: 'nearest' })
  }

  // Индекс активного пункта дерева: выбранная папка/метка/общая папка, а если
  // папка скрыта в свёрнутом ящике — сам ящик.
  const activeTreeIndex = (items: HTMLElement[]) => {
    const active = items.findIndex((item) => item.classList.contains('is-active'))
    if (active >= 0) return active
    if (selection?.kind === 'folder') {
      const folder = folders.find((item) => item.id === selection.id)
      const account = accounts.find((item) => item.id === folder?.account_id)
      if (account) {
        const index = items.findIndex((item) =>
          item.classList.contains('account-header') &&
          (item.querySelector('.account-name')?.textContent || '').trim() === account.email
        )
        if (index >= 0) return index
      }
    }
    return 0
  }

  const currentTreeIndex = (items: HTMLElement[]) => {
    const focused = document.activeElement as HTMLElement | null
    const index = focused ? items.indexOf(focused) : -1
    return index >= 0 ? index : activeTreeIndex(items)
  }

  const sidebarIsCollapsed = () => Boolean(document.querySelector('.app-shell.is-sidebar-collapsed'))

  const focusTreeForSelection = (delay = 0) => {
    const run = () => {
      const items = sidebarTreeItems()
      if (items.length === 0) return
      focusTreeIndex(activeTreeIndex(items))
    }
    if (delay > 0) window.setTimeout(run, delay)
    else run()
  }

  const enterTree = () => {
    if (isMobileViewport()) return
    setNavLevel('tree')
    listFocusPendingRef.current = false
    listFocusKeyRef.current = null
    if (sidebarIsCollapsed()) {
      document.querySelector<HTMLElement>('.sidebar-toggle')?.click()
      focusTreeForSelection(120)
      return
    }
    focusTreeForSelection()
  }

  const moveTree = (delta: number) => {
    const items = sidebarTreeItems()
    if (items.length === 0) {
      if (sidebarIsCollapsed()) {
        document.querySelector<HTMLElement>('.sidebar-toggle')?.click()
        focusTreeForSelection(120)
      }
      return
    }
    focusTreeIndex(currentTreeIndex(items) + delta)
  }

  const treeLeft = () => {
    const items = sidebarTreeItems()
    if (items.length === 0) return
    const item = items[currentTreeIndex(items)]
    if (item.classList.contains('account-header')) {
      const open = Boolean(item.querySelector('.account-chevron.is-open')) || item.getAttribute('aria-expanded') === 'true'
      if (open) {
        item.click()
        requestAnimationFrame(() => { if (item.isConnected) item.focus({ preventScroll: true }) })
      }
      return
    }
    if (item.classList.contains('folder-item')) {
      const parent = item.closest('.account-group')?.querySelector<HTMLElement>('.account-header')
      if (parent) {
        parent.focus({ preventScroll: true })
        parent.scrollIntoView({ block: 'nearest' })
      }
    }
  }

  // Enter/вправо по дереву: ящик раскрывается/сворачивается и остаётся на
  // уровне дерева; папка, метка или общая папка открывают список (уровень 2).
  const activateTreeItem = (item: HTMLElement, key: 'enter' | 'right') => {
    if (!item.classList.contains('account-header')) {
      item.click()
      return
    }
    const open = Boolean(item.querySelector('.account-chevron.is-open')) || item.getAttribute('aria-expanded') === 'true'
    if (key === 'right' && open) {
      const first = item.closest('.account-group')?.querySelector<HTMLElement>('.folder-item')
      if (first) {
        first.focus({ preventScroll: true })
        first.scrollIntoView({ block: 'nearest' })
      }
      return
    }
    item.click()
    requestAnimationFrame(() => { if (item.isConnected) item.focus({ preventScroll: true }) })
  }

  const enterListView = (preferredId: number | null = null, expectedKey: string | null = null, resetIndex = true) => {
    if (isMobileViewport()) return
    setNavLevel('list')
    setListFocusId(preferredId)
    listFocusIdRef.current = preferredId
    if (resetIndex) lastListIndexRef.current = 0
    listFocusPendingRef.current = true
    listFocusKeyRef.current = expectedKey
    setListFocusTick((value) => value + 1)
  }

  const markListFocusPending = () => {
    listFocusPendingRef.current = true
    listFocusKeyRef.current = selectionKey
    setListFocusTick((value) => value + 1)
  }

  const moveListFocus = (delta: number) => {
    const list = cacheRef.current.searchResults ?? cacheRef.current.messages
    if (list.length === 0) return
    const focusedRow = document.activeElement?.closest?.('.mail-row') as HTMLElement | null
    const focusedID = focusedRow ? Number(focusedRow.getAttribute('data-message-id')) : null
    let current = listFocusIdRef.current
    if (focusedID !== null && Number.isFinite(focusedID) && list.some((item) => item.id === focusedID)) {
      current = focusedID
    }
    if (current === null || !list.some((item) => item.id === current)) {
      current = selectedId !== null && list.some((item) => item.id === selectedId) ? selectedId : null
    }
    let index = current === null ? -1 : list.findIndex((item) => item.id === current)
    if (index < 0) index = delta > 0 ? -1 : list.length
    const next = list[index + delta]
    if (!next) return
    lastListIndexRef.current = list.findIndex((item) => item.id === next.id)
    listFocusIdRef.current = next.id
    setListFocusId(next.id)
    listFocusPendingRef.current = true
    listFocusKeyRef.current = selectionKey
    setListFocusTick((value) => value + 1)
  }

  const openMessage = (id: number) => {
    const list = cacheRef.current.searchResults ?? cacheRef.current.messages
    const index = list.findIndex((item) => item.id === id)
    if (index >= 0) {
      lastListIndexRef.current = index
      listFocusIdRef.current = id
      setListFocusId(id)
    }
    listFocusPendingRef.current = false
    listFocusKeyRef.current = null
    setNavLevel('reading')
    selectMessage(id)
  }

  const openFocusedListMessage = () => {
    const list = cacheRef.current.searchResults ?? cacheRef.current.messages
    const focusedRow = document.activeElement?.closest?.('.mail-row') as HTMLElement | null
    const focusedID = focusedRow ? Number(focusedRow.getAttribute('data-message-id')) : null
    let target: number | null = null
    if (focusedID !== null && Number.isFinite(focusedID) && list.some((item) => item.id === focusedID)) {
      target = focusedID
    }
    if (target === null && listFocusIdRef.current !== null && list.some((item) => item.id === listFocusIdRef.current)) {
      target = listFocusIdRef.current
    }
    if (target === null && selectedId !== null && list.some((item) => item.id === selectedId)) {
      target = selectedId
    }
    if (target === null && list.length > 0) target = list[0].id
    if (target === null) return
    openMessage(target)
  }

  const backToListFromReading = () => {
    if (isMobileViewport()) {
      // На телефоне письмо занимает весь экран: «назад» просто закрывает его.
      selectMessage(null, { replace: true })
      return
    }
    const preferred = selectedId ?? listFocusIdRef.current
    if (!isThreePaneLayout()) {
      // В 12+3 список и письмо занимают одно место, поэтому возвращаем список.
      selectMessage(null, { replace: true })
    }
    setNavLevel('list')
    listFocusIdRef.current = preferred
    setListFocusId(preferred)
    listFocusPendingRef.current = true
    listFocusKeyRef.current = selectionKey
    setListFocusTick((value) => value + 1)
  }

  const focusedListMessage = (): MessageSummary | null => {
    const list = cacheRef.current.searchResults ?? cacheRef.current.messages
    const row = document.activeElement?.closest?.('.mail-row') as HTMLElement | null
    const rowID = row ? Number(row.getAttribute('data-message-id')) : null
    const candidates: (number | null)[] = [rowID, listFocusIdRef.current, selectedId]
    for (const id of candidates) {
      if (id === null || !Number.isFinite(id)) continue
      const found = list.find((item) => item.id === id)
      if (found) return found
    }
    const current = cacheRef.current.full
    if (current && selectedId !== null && current.id === selectedId) return current
    return null
  }

  const moveReading = (delta: number) => {
    const list = cacheRef.current.searchResults ?? cacheRef.current.messages
    if (list.length === 0) return
    let index = selectedId === null ? -1 : list.findIndex((item) => item.id === selectedId)
    if (index < 0) index = delta > 0 ? -1 : list.length
    const next = list[index + delta]
    if (!next) return
    lastListIndexRef.current = list.findIndex((item) => item.id === next.id)
    listFocusIdRef.current = next.id
    setListFocusId(next.id)
    listFocusPendingRef.current = false
    listFocusKeyRef.current = null
    setNavLevel('reading')
    selectMessage(next.id)
  }

  // Фокус в списке ставим после загрузки страницы или после возврата из письма.
  useEffect(() => {
    if (isMobileViewport()) return
    if (navLevel !== 'list') {
      if (navLevel === 'reading') {
        listFocusPendingRef.current = false
        listFocusKeyRef.current = null
      }
      return
    }
    if (!listFocusPendingRef.current) return
    if (loadingListRef.current || loadingList) return
    if (listFocusKeyRef.current !== null && listFocusKeyRef.current !== selectionKey) return
    const active = document.activeElement as HTMLElement | null
    if (active && active !== document.body) {
      if (active.closest('input, textarea, select, [contenteditable="true"], .settings-page, .dialog, .compose-pane')) {
        listFocusPendingRef.current = false
        listFocusKeyRef.current = null
        return
      }
      if (active.closest('.mail-list-pane') && !active.closest('.mail-row')) {
        listFocusPendingRef.current = false
        listFocusKeyRef.current = null
        return
      }
    }
    let target = listFocusIdRef.current
    if (target === null || !listMessages.some((item) => item.id === target)) {
      target = null
      if (listMessages.length > 0) {
        const index = Math.max(0, Math.min(lastListIndexRef.current, listMessages.length - 1))
        target = listMessages[index]?.id ?? null
      }
      if (target === null && selectedId !== null && listMessages.some((item) => item.id === selectedId)) {
        target = selectedId
      }
      if (target === null) target = listMessages[0]?.id ?? null
    }
    if (target === null) {
      // Список опустел после удаления, но сервер ещё может отдать следующую
      // страницу: дождёмся автоподгрузки, чтобы фокус перешёл на её первую строку.
      if (hasMore && !searching) return
      listFocusPendingRef.current = false
      listFocusKeyRef.current = null
      return
    }
    const row = document.querySelector<HTMLElement>('.mail-list-pane .mail-row[data-message-id="' + target + '"]')
    const button = row?.querySelector<HTMLElement>('.row-main')
    if (!button) return
    const index = listMessages.findIndex((item) => item.id === target)
    if (index >= 0) lastListIndexRef.current = index
    listFocusIdRef.current = target
    setListFocusId(target)
    button.focus({ preventScroll: true })
    row?.scrollIntoView({ block: 'nearest' })
    listFocusPendingRef.current = false
    listFocusKeyRef.current = null
  }, [listMessages, loadingList, navLevel, selectionKey, selectedId, listFocusTick, listFocusId, hasMore, searching])

  // Если письмо закрыли (последнее удалили, нажали «К списку», назад в
  // браузере), на десктопе возвращаемся на уровень списка.
  useEffect(() => {
    if (isMobileViewport()) return
    if (selectedId !== null) return
    if (navLevelRef.current !== 'reading') return
    setNavLevel('list')
    listFocusPendingRef.current = true
    listFocusKeyRef.current = selectionKey
    setListFocusTick((value) => value + 1)
  }, [selectedId, selectionKey])

  // Клик мышью тоже выбирает уровень: по дереву ходим стрелками, по списку —
  // стрелками, внутри письма — стрелками.
  useEffect(() => {
    const onPointerDown = (event: PointerEvent) => {
      if (isMobileViewport()) return
      const target = event.target as HTMLElement | null
      if (!target) return
      if (target.closest('.settings-page, .dialog, .compose-pane')) return
      if (target.closest('.app-sidebar')) {
        if (target.closest('.account-header')) {
          setNavLevel('tree')
          listFocusPendingRef.current = false
          listFocusKeyRef.current = null
        }
        return
      }
      if (target.closest('.mail-list-pane')) {
        if (target.closest('.row-main')) return
        setNavLevel('list')
        listFocusPendingRef.current = false
        listFocusKeyRef.current = null
        return
      }
      if (target.closest('.reading-pane')) {
        setNavLevel('reading')
        listFocusPendingRef.current = false
        listFocusKeyRef.current = null
      }
    }
    window.addEventListener('pointerdown', onPointerDown, true)
    return () => window.removeEventListener('pointerdown', onPointerDown, true)
  }, [])

  const keyNavRef = useRef<(event: KeyboardEvent) => void>(() => undefined)
  keyNavRef.current = (event: KeyboardEvent) => {
    if (event.ctrlKey || event.metaKey || event.altKey) return
    const target = event.target as HTMLElement | null
    const inputType = (target as HTMLInputElement | null)?.type
    const typing = Boolean(target && (
      target.isContentEditable ||
      target.tagName === 'TEXTAREA' ||
      target.tagName === 'SELECT' ||
      (target.tagName === 'INPUT' && inputType !== 'checkbox' && inputType !== 'radio' && inputType !== 'button' && inputType !== 'submit')
    ))
    if (event.key === '?' && !typing && !dialogOpen) {
      event.preventDefault()
      setHelpOpen(true)
      return
    }
    if (event.key === 'Escape' && helpOpen) {
      event.preventDefault()
      setHelpOpen(false)
      return
    }
    if (typing || dialogOpen) {
      if (event.key === 'Escape' && target?.closest('.list-search')) {
        event.preventDefault()
        target.blur()
        setNavLevel('list')
        listFocusPendingRef.current = true
        listFocusKeyRef.current = selectionKey
        setListFocusTick((value) => value + 1)
      }
      return
    }
    if (isMobileViewport()) return

    if (event.key === ' ' && navLevelRef.current === 'list' && target?.closest('.mail-row .row-main')) {
      // Пробел в списке выделяет письмо под курсором (чекбокс).
      // На кнопках управления (чекбокс, звезда, конверт) оставляем
      // родное действие пробела, чтобы не переключать две вещи сразу.
      event.preventDefault()
      if (event.repeat) return
      const message = focusedListMessage()
      if (!message) return
      markListFocusPending()
      toggleSelect(message.id)
      return
    }

    if (event.key === '/') {
      // Поиск живёт на уровне списка; из письма в 12+3 он скрыт.
      if (navLevelRef.current !== 'reading' || isThreePaneLayout()) {
        setNavLevel('list')
        listFocusPendingRef.current = false
        listFocusKeyRef.current = null
      }
      return
    }

    const level = navLevelRef.current
    const key = event.key
    const down = key === 'ArrowDown' || key === 'j'
    const up = key === 'ArrowUp' || key === 'k'
    if (down || up) {
      event.preventDefault()
      if (level === 'tree') moveTree(down ? 1 : -1)
      else if (level === 'list') moveListFocus(down ? 1 : -1)
      else moveReading(down ? 1 : -1)
      return
    }

    if (key === 'ArrowRight' || key === 'Enter') {
      const navItem = target?.closest('.app-sidebar .nav-item, .app-sidebar .label-nav, .app-sidebar .account-header, .app-sidebar .folder-item, .mail-row .row-main')
      const interactive = target?.closest('button, a, summary, input, select, textarea, [role="button"], [role="menuitem"], [role="checkbox"]')
      if (level === 'tree') {
        // Enter на посторонней кнопке (тема, настройки) не перехватываем.
        if (key === 'Enter' && interactive && !navItem) return
        event.preventDefault()
        const items = sidebarTreeItems()
        if (items.length === 0) return
        const item = items[currentTreeIndex(items)]
        if (item) activateTreeItem(item, key === 'Enter' ? 'enter' : 'right')
      } else if (level === 'list') {
        if (key === 'Enter' && interactive && !navItem) return
        event.preventDefault()
        openFocusedListMessage()
      }
      // На уровне письма Enter оставляем браузеру: это кнопки, ссылки, меню.
      return
    }

    if (key === 'ArrowLeft' || key === 'Backspace') {
      event.preventDefault()
      if (level === 'tree') treeLeft()
      else if (level === 'list') enterTree()
      else backToListFromReading()
      return
    }

    if (key === 's' || key === 'u') {
      if (level === 'reading') {
        const current = cacheRef.current.full
        if (!current) return
        event.preventDefault()
        if (key === 's') toggleFlagged(!current.flagged)
        else toggleSeen(!current.seen)
      } else if (level === 'list') {
        const message = focusedListMessage()
        if (!message) return
        event.preventDefault()
        markListFocusPending()
        if (key === 's') quickToggleStar(message)
        else quickToggleSeen(message)
      }
      return
    }

    if (key === 'Delete') {
      if (level === 'reading') {
        const current = cacheRef.current.full
        if (!current) return
        event.preventDefault()
        deleteMessage()
      } else if (level === 'list') {
        const message = focusedListMessage()
        if (!message) return
        event.preventDefault()
        markListFocusPending()
        quickDelete(message)
      }
      return
    }

    if (key === 'Escape') {
      if (level === 'reading') {
        event.preventDefault()
        backToListFromReading()
      } else if (level === 'list') {
        event.preventDefault()
        enterTree()
      }
    }
  }

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => keyNavRef.current(event)
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])


  return {
    enterTree,
    moveTree,
    treeLeft,
    activateTreeItem,
    enterListView,
    markListFocusPending,
    moveListFocus,
    openMessage,
    openFocusedListMessage,
    backToListFromReading,
    focusedListMessage,
    moveReading
  }
}
