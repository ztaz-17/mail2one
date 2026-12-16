// Индивидуальные настройки интерфейса.
//
// Источник правды — сервер (профиль пользователя). localStorage остаётся
// быстрым кэшем: из него настройки читаются до входа и применяются сразу,
// а после входа серверные значения подтягиваются в PreferencesGate.

import { api } from './api'
import type { UiPreferences } from './api'

export type { UiPreferences }

// Отправляем изменение на сервер в фоне. Если запрос не прошёл (например,
// пользователь ещё не вошёл), локальное значение всё равно остаётся.
function persist(patch: UiPreferences): void {
  void api.savePreferences(patch).catch(() => undefined)
}

function storedThemeMode(): 'system' | 'light' | 'dark' {
  const value = localStorage.getItem('mail2one.theme')
  return value === 'light' || value === 'dark' ? value : 'system'
}

function storedLocale(): 'ru' | 'en' {
  const value = localStorage.getItem('mail2one.locale')
  if (value === 'ru' || value === 'en') return value
  return navigator.language.toLowerCase().startsWith('ru') ? 'ru' : 'en'
}

/** Текущие настройки из кэша: нужны для первого входа и миграции на сервер. */
export function readUiPreferences(): UiPreferences {
  return {
    page_size: readPageSize(),
    send_delay: readSendDelay(),
    idle_lock_minutes: readIdleLockMinutes(),
    sidebar_collapsed: readSidebarCollapsed(),
    send_shortcut: readSendShortcut(),
    reading_action: readReadingAction(),
    theme_mode: storedThemeMode(),
    locale: storedLocale()
  }
}

/** Применяет серверные настройки к локальному кэшу до отрисовки почты. */
export function applyUiPreferences(prefs: UiPreferences): void {
  if (typeof prefs.page_size === 'number' && PAGE_SIZES.includes(prefs.page_size)) {
    localStorage.setItem(PAGE_SIZE_KEY, String(prefs.page_size))
  }
  if (typeof prefs.send_delay === 'number' && Number.isFinite(prefs.send_delay) && prefs.send_delay >= 0) {
    localStorage.setItem(SEND_DELAY_KEY, String(Math.floor(prefs.send_delay)))
  }
  if (typeof prefs.idle_lock_minutes === 'number' && Number.isFinite(prefs.idle_lock_minutes) && prefs.idle_lock_minutes >= 0) {
    localStorage.setItem(IDLE_LOCK_KEY, String(prefs.idle_lock_minutes))
  }
  if (typeof prefs.sidebar_collapsed === 'boolean') {
    localStorage.setItem(SIDEBAR_COLLAPSED_KEY, prefs.sidebar_collapsed ? '1' : '0')
  }
  if (prefs.send_shortcut === 'ctrl-enter' || prefs.send_shortcut === 'enter') {
    localStorage.setItem(SEND_SHORTCUT_KEY, prefs.send_shortcut)
  }
  if (prefs.reading_action === 'next' || prefs.reading_action === 'list') {
    localStorage.setItem(READING_ACTION_KEY, prefs.reading_action)
  }
  // Автоблокировка перечитывает минуты по этому событию.
  window.dispatchEvent(new Event('mail2one:idle-lock'))
}

const PAGE_SIZE_KEY = 'mail2one.pageSize'
const PAGE_SIZES = [25, 50, 100, 200]

export function readPageSize(): number {
  const saved = Number(localStorage.getItem(PAGE_SIZE_KEY))
  return PAGE_SIZES.includes(saved) ? saved : 50
}

export function savePageSize(size: number): void {
  if (!PAGE_SIZES.includes(size)) return
  localStorage.setItem(PAGE_SIZE_KEY, String(size))
  persist({ page_size: size })
}

const SEND_DELAY_KEY = 'mail2one.sendDelay'

export function readSendDelay(): number {
  const raw = localStorage.getItem(SEND_DELAY_KEY)
  if (raw === null) return 30
  const saved = Number(raw)
  return Number.isFinite(saved) && saved >= 0 ? saved : 30
}

export function saveSendDelay(seconds: number): void {
  const value = Math.max(0, Math.floor(seconds))
  localStorage.setItem(SEND_DELAY_KEY, String(value))
  persist({ send_delay: value })
}


const IDLE_LOCK_KEY = 'mail2one.idleLockMinutes'
export const IDLE_LOCK_OPTIONS = [5, 15, 30, 60]

export function readIdleLockMinutes(): number {
  const raw = localStorage.getItem(IDLE_LOCK_KEY)
  if (raw === null) return 15
  const saved = Number(raw)
  return Number.isFinite(saved) && saved >= 0 ? saved : 15
}

export function saveIdleLockMinutes(minutes: number): void {
  localStorage.setItem(IDLE_LOCK_KEY, String(minutes))
  persist({ idle_lock_minutes: minutes })
  window.dispatchEvent(new Event('mail2one:idle-lock'))
}


const SIDEBAR_COLLAPSED_KEY = 'mail2one.sidebarCollapsed'

export function readSidebarCollapsed(): boolean {
  return localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1'
}

export function saveSidebarCollapsed(collapsed: boolean): void {
  localStorage.setItem(SIDEBAR_COLLAPSED_KEY, collapsed ? '1' : '0')
  persist({ sidebar_collapsed: collapsed })
}



const SEND_SHORTCUT_KEY = 'mail2one.sendShortcut'
export type SendShortcut = 'ctrl-enter' | 'enter'

export function readSendShortcut(): SendShortcut {
  return localStorage.getItem(SEND_SHORTCUT_KEY) === 'enter' ? 'enter' : 'ctrl-enter'
}

export function saveSendShortcut(value: SendShortcut): void {
  const next = value === 'enter' ? 'enter' : 'ctrl-enter'
  localStorage.setItem(SEND_SHORTCUT_KEY, next)
  persist({ send_shortcut: next })
}

const READING_ACTION_KEY = 'mail2one.readingAction'
export type ReadingAction = 'next' | 'list'

/** Куда переходить после удаления/переноса/спама/отложения открытого письма. */
export function readReadingAction(): ReadingAction {
  return localStorage.getItem(READING_ACTION_KEY) === 'list' ? 'list' : 'next'
}

export function saveReadingAction(value: ReadingAction): void {
  const next: ReadingAction = value === 'list' ? 'list' : 'next'
  localStorage.setItem(READING_ACTION_KEY, next)
  persist({ reading_action: next })
}
