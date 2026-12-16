import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { AppShell } from '../../components/layout/AppShell'
import { Icon } from '../../components/icons'
import { Sidebar } from '../../components/layout/Sidebar'
import { useAuth } from '../../app/AuthProvider'
import { useI18n } from '../../i18n'
import { api } from '../../lib/api'
import type {
  Account,
  Draft,
  Folder,
  Label,
  MessageFull,
  MessageSummary,
  SearchScope,
  SyncStatus,
  VirtualFolder
} from '../../lib/api'
import { MessageList } from './MessageList'
import { readPageSize, readReadingAction, readSendDelay } from '../../lib/preferences'
import { applyMailCacheMutation } from './mailCache'
import type { MailAction, MailCacheSlice, MailView, MailMutationResult } from './mailCache'
import { formatFullDate } from '../../lib/format'
import { folderLabel } from '../../lib/folders'
import { ReadingPane } from './ReadingPane'
import { ComposerPane } from './ComposerPane'
import type { ComposerInitial } from './ComposerPane'
import { PendingSendDialog } from './PendingSendDialog'
import { ExternalLinkDialog } from './ExternalLinkDialog'
import { SettingsDialog } from './SettingsDialog'
import { JournalPage } from './JournalPage'
import { RulesPage } from './RulesPage'
import { HotkeysHelpDialog } from './HotkeysHelpDialog'
import { mailRouteUrl, parseMailRoute } from './route'
import { isMobileViewport } from '../../lib/viewport'
import type { MailRoute, Selection } from './route'

const emptySync: SyncStatus = { running: false, last_at: '', last_error: '', progress: '' }

function threadKey(subject: string): string {
  let value = subject.trim().toLowerCase()
  let previous = ''
  while (previous !== value) {
    previous = value
    value = value.replace(/^(re|fwd?|fw|ответ|пересл)\s*(\[\d+\])?\s*:\s*/, '')
  }
  return value.replace(/\s+/g, ' ').trim()
}

type NavLevel = 'tree' | 'list' | 'reading'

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

// Поиск идёт в пределах открытого раздела. Явный оператор in: сам задаёт
// папку или роль, поэтому для него раздел не ограничиваем.
function searchScopeFor(selection: Selection | null, query: string): SearchScope {
  if (/(^|\s)in:/i.test(query)) return {}
  if (!selection) return {}
  if (selection.kind === 'folder') return { folderId: selection.id }
  if (selection.kind === 'label') return { labelId: selection.id }
  return { virtualId: selection.id }
}

/** Экран почты: папки и метки слева, список писем и чтение справа. */
export function MailPage() {
  const { t, locale } = useI18n()
  const { logout } = useAuth()
  const [accounts, setAccounts] = useState<Account[]>([])
  const [folders, setFolders] = useState<Folder[]>([])
  const [labels, setLabels] = useState<Label[]>([])
  const [virtualFolders, setVirtualFolders] = useState<VirtualFolder[]>([])
  const location = useLocation()
  const navigate = useNavigate()
  const route = useMemo(() => parseMailRoute(location.search), [location.search])
  const selection = route.selection
  const selectedId = route.messageId
  const query = route.query
  const settingsOpen = route.settings !== null
  const journalOpen = route.journal === true
  const rulesOpen = route.rules === true
  const section = route.settings || 'appearance'
  const selectionKey = selection ? selection.kind + ':' + selection.id : ''
  // Текущий вид для локального кэша: папка, метка или общая папка.
  const mailView = useMemo<MailView | null>(() => {
    if (!selection) return null
    if (selection.kind === 'virtual') {
      const virtual = virtualFolders.find((item) => item.id === selection.id)
      return { kind: 'virtual', id: selection.id, rules: virtual?.rules }
    }
    return { kind: selection.kind, id: selection.id }
  }, [selection, virtualFolders])
  const [messages, setMessages] = useState<MessageSummary[]>([])
  const [hasMore, setHasMore] = useState(false)
  // Кнопка «Показать ещё» — только запасной вариант: если автоподгрузка
  // упала, показываем её, чтобы можно было повторить запрос вручную.
  const [autoLoadFailed, setAutoLoadFailed] = useState(false)
  const [loadingList, setLoadingList] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const requestSeqRef = useRef(0)
  const loadingListRef = useRef(false)
  // Курсор последней загруженной страницы для «Показать ещё» и автоподгрузки.
  // Храним его отдельно от списка: после удаления строк курсор остаётся
  // прежним, и следующая страница грузится после него, а не с начала.
  const loadCursorRef = useRef<{ id: number; date: number } | null>(null)
  // Письма, которые уже убраны оптимистично, но запрос на удаление/перенос
  // ещё летит. Их нельзя возвращать в список из устаревшего ответа.
  const pendingRemovalsRef = useRef<Set<number>>(new Set())
  const loadingMoreRef = useRef(false)
  const [full, setFull] = useState<MessageFull | null>(null)
  const [fullLoading, setFullLoading] = useState(false)
  const [searchResults, setSearchResults] = useState<MessageSummary[] | null>(null)
  // Зеркало кэша в ref: несколько действий подряд видят уже применённые
  // локальные изменения, не дожидаясь ререндера.
  const cacheRef = useRef<MailCacheSlice>({ folders, labels, virtualFolders, messages, searchResults, full })
  cacheRef.current = { folders, labels, virtualFolders, messages, searchResults, full }
  // Пока локальное действие летит в API, фоновые обновления не должны
  // перетирать оптимистичные строки и счётчики. Их откладываем до завершения.
  const pendingActionsRef = useRef(0)
  const deferredRefreshRef = useRef(false)
  // Клавиатурная навигация на десктопе: дерево -> список -> письмо.
  const [navLevel, setNavLevel] = useState<NavLevel>(() =>
    isMobileViewport() ? 'list' : selectedId !== null ? 'reading' : 'tree'
  )
  const [listFocusId, setListFocusId] = useState<number | null>(selectedId)
  const [listFocusTick, setListFocusTick] = useState(0)
  const navLevelRef = useRef<NavLevel>(navLevel)
  navLevelRef.current = navLevel
  const listFocusIdRef = useRef<number | null>(selectedId)
  listFocusIdRef.current = listFocusId
  const listFocusPendingRef = useRef(false)
  const listFocusKeyRef = useRef<string | null>(null)
  const lastListIndexRef = useRef(0)
  const [pullHint, setPullHint] = useState<{ kind: 'refresh' | 'next'; visible: boolean; ready: boolean; busy: boolean; hasNext: boolean } | null>(null)
  const pullHintRef = useRef<HTMLDivElement>(null)
  const nextSlideRef = useRef<number | null>(null)
  const [selectedIds, setSelectedIds] = useState<ReadonlySet<number>>(new Set())
  const [pendingSend, setPendingSend] = useState<Draft | null>(null)
  const [drafts, setDrafts] = useState<Draft[]>([])
  const [composerInitial, setComposerInitial] = useState<ComposerInitial | null>(null)
  const [helpOpen, setHelpOpen] = useState(false)
  const [externalLink, setExternalLink] = useState<{ url: string; host: string } | null>(null)
  const [pageSize, setPageSize] = useState(readPageSize)
  const [sync, setSync] = useState<SyncStatus>(emptySync)
  const [busy, setBusy] = useState(false)
  const [composeOpen, setComposeOpen] = useState(false)
  const [toast, setToast] = useState('')
  const [branding, setBranding] = useState({ title: 'mail2one', icon: '' })
  const [loginName, setLoginName] = useState('admin')

  const showToast = useCallback((message: string) => setToast(message), [])

  const go = useCallback((patch: Partial<MailRoute>, options?: { replace?: boolean }) => {
    const next: MailRoute = { ...route, ...patch }
    const url = mailRouteUrl(next)
    if (url === mailRouteUrl(route)) return
    navigate(url, options)
  }, [navigate, route])

  const selectMessage = useCallback((id: number | null, options?: { replace?: boolean }) => {
    if (id === route.messageId) return
    go({ messageId: id }, options)
  }, [go, route.messageId])

  useEffect(() => {
    document.title = branding.title || 'mail2one'
  }, [branding.title])

  const loadFolders = useCallback(async () => {
    const [folderRes, accountRes] = await Promise.all([api.folders(), api.accounts()])
    setFolders(folderRes.folders)
    setAccounts(accountRes.accounts)
  }, [])

  const loadLabels = useCallback(async () => {
    const result = await api.labels()
    setLabels(result.labels)
  }, [])

  const loadDrafts = useCallback(async () => {
    try {
      const result = await api.drafts()
      setDrafts(result.drafts)
    } catch {
      // черновики не критичны для списка
    }
  }, [])

  const loadVirtual = useCallback(async () => {
    const result = await api.virtualFolders()
    setVirtualFolders(result.virtual)
    return result.virtual
  }, [])

  const loadPage = useCallback(async (target: Selection, beforeId: number, beforeDate = 0) => {
    const seq = ++requestSeqRef.current
    // Снимок удаляемых писем на момент запроса: если ответ пришёл уже после
    // оптимистичного удаления, он не должен воскрешать строки.
    const removedAtStart = new Set(pendingRemovalsRef.current)
    if (beforeId === 0) {
      loadCursorRef.current = null
      setAutoLoadFailed(false)
      setLoadingList(true)
      loadingListRef.current = true
    }
    try {
      let result
      if (target.kind === 'folder') {
        result = await api.messages(target.id, beforeId, pageSize, beforeDate)
      } else if (target.kind === 'label') {
        result = await api.labelMessages(target.id, beforeId, pageSize, beforeDate)
      } else {
        result = await api.virtualMessages(target.id, beforeId, pageSize, beforeDate)
      }
      // Пока запрос летел, пользователь мог выбрать другую папку или
      // запустить подгрузку заново. Устаревший ответ не должен портить список.
      if (seq !== requestSeqRef.current) return
      const lastRaw = result.messages[result.messages.length - 1]
      if (lastRaw) {
        const timestamp = Math.floor(new Date(lastRaw.date).getTime() / 1000)
        loadCursorRef.current = {
          id: lastRaw.id,
          date: Number.isFinite(timestamp) && timestamp > 0 ? timestamp : 0
        }
      } else {
        loadCursorRef.current = null
      }
      const visible = result.messages.filter(
        (item) => !removedAtStart.has(item.id) && !pendingRemovalsRef.current.has(item.id)
      )
      setMessages((previous) => {
        if (beforeId === 0) return visible
        const seen = new Set(previous.map((item) => item.id))
        return [...previous, ...visible.filter((item) => !seen.has(item.id))]
      })
      setHasMore(result.messages.length === pageSize)
    } finally {
      if (seq === requestSeqRef.current && beforeId === 0) {
        setLoadingList(false)
        loadingListRef.current = false
      }
    }
  }, [pageSize])

  const updateMessageEverywhere = (updated: MessageSummary) => {
    setMessages((current) => current.map((item) => (item.id === updated.id ? { ...item, ...updated } : item)))
    setSearchResults((current) =>
      current ? current.map((item) => (item.id === updated.id ? { ...item, ...updated } : item)) : current
    )
  }

  // Закрыть открытое письмо сразу и в state, и в ref-кэше.
  const closeReading = () => {
    setFull(null)
    cacheRef.current = { ...cacheRef.current, full: null }
  }

  // Обновить часть кэша и синхронно положить его в ref.
  const updateCache = (patch: Partial<MailCacheSlice>) => {
    const before = cacheRef.current
    const next = { ...before, ...patch }
    cacheRef.current = next
    if (next.folders !== before.folders) setFolders(next.folders)
    if (next.labels !== before.labels) setLabels(next.labels)
    if (next.virtualFolders !== before.virtualFolders) setVirtualFolders(next.virtualFolders)
    if (next.messages !== before.messages) setMessages(next.messages)
    if (next.searchResults !== before.searchResults) setSearchResults(next.searchResults)
    if (next.full !== before.full) setFull(next.full)
    return next
  }

  // Единая точка локального изменения почты: строки списка, открытое письмо,
  // папки, метки и общие папки меняются одним синхронным проходом.
  const applyLocalAction = (action: MailAction, fallback: MessageSummary[] = []): MailMutationResult => {
    const before = cacheRef.current
    const result = applyMailCacheMutation({ cache: before, action, view: mailView, fallback })
    updateCache({
      folders: result.folders,
      labels: result.labels,
      virtualFolders: result.virtualFolders,
      messages: result.messages,
      searchResults: result.searchResults,
      full: result.full
    })
    return result
  }

  useEffect(() => {
    let alive = true
    api
      .branding()
      .then((brand) => setBranding(brand))
      .catch(() => undefined)
    api
      .auth()
      .then((info) => setLoginName(info.login))
      .catch(() => undefined)
    Promise.all([loadFolders(), loadLabels(), loadVirtual(), loadDrafts()])
      .then(() => api.syncStatus())
      .then((status) => {
        if (!alive) return
        setSync(status)
        if (status.running) setBusy(true)
      })
      .catch(() => {
        if (alive) showToast(t('common.error'))
      })
    return () => {
      alive = false
    }
  }, [loadFolders, loadLabels, loadVirtual, loadDrafts, showToast, t])

  // Если в адресе нет выбранной папки, открываем первую общую папку.
  // Заменяем адрес, чтобы обновление страницы оставалось на том же месте.
  useEffect(() => {
    if (route.selection || route.journal || route.rules || virtualFolders.length === 0) return
    const first = virtualFolders[0]
    navigate(mailRouteUrl({
      selection: { kind: 'virtual', id: first.id },
      messageId: route.messageId,
      query: route.query,
      settings: route.settings,
      journal: route.journal,
      rules: route.rules
    }), { replace: true })
  }, [route.selection, route.messageId, route.query, route.settings, route.journal, route.rules, virtualFolders, navigate])

  // Старый адрес с удалённой папкой, меткой или общей папкой возвращает на главную.
  useEffect(() => {
    if (!selection) return
    if (selection.kind === 'folder' && folders.length > 0 && !folders.some((item) => item.id === selection.id)) {
      navigate('/', { replace: true })
    } else if (selection.kind === 'label' && labels.length > 0 && !labels.some((item) => item.id === selection.id)) {
      navigate('/', { replace: true })
    } else if (selection.kind === 'virtual' && virtualFolders.length > 0 && !virtualFolders.some((item) => item.id === selection.id)) {
      navigate('/', { replace: true })
    }
  }, [selection, folders, labels, virtualFolders, navigate])

  useEffect(() => {
    if (!selection) return
    setSelectedIds(new Set())
    loadPage(selection, 0).catch(() => showToast(t('common.error')))
    // selectionKey, а не объект selection: иначе открытие письма или
    // переключение настроек перезагружало бы список с первой страницы.
  }, [selectionKey, loadPage, showToast, t])

  // После обновления списка или удаления в выбранных не должно оставаться
  // писем, которых уже нет на экране. В поиске экран — это результаты поиска,
  // а не базовый список папки: фоновое обновление папки не должно сбрасывать
  // выделение в результатах.
  useEffect(() => {
    setSelectedIds((current) => {
      if (current.size === 0) return current
      const list = searchResults ?? messages
      const present = new Set(list.map((item) => item.id))
      const next = new Set<number>()
      for (const id of current) if (present.has(id)) next.add(id)
      return next.size === current.size ? current : next
    })
  }, [messages, searchResults])

  useEffect(() => {
    if (selectedId === null) {
      setFull(null)
      return
    }
    let alive = true
    setFullLoading(true)
    api
      .message(selectedId)
      .then((message) => {
        if (!alive) return
        // Открытое письмо сразу кладём в кэш, чтобы локальное действие видело
        // его целиком, даже если строки в списке ещё нет.
        cacheRef.current = { ...cacheRef.current, full: message }
        setFull(message)
        // Открытие письма помечает его прочитанным, как в обычной почте.
        if (message.seen) return
        runMailAction({
          action: { action: 'mark_read', ids: [message.id] },
          fallback: [message],
          execute: async () => {
            await api.setFlags(message.id, { seen: true })
            return 0
          },
          failureToast: null,
          resyncMessageID: message.id,
          // Если общая папка ещё не загрузилась (прямая ссылка), после чтения
          // перечитаем список, чтобы строка ушла из «Непрочитанного».
          reconcileList: mailView?.kind === 'virtual' && !mailView.rules
        })
      })
      .catch(() => {
        if (alive) showToast(t('common.error'))
      })
      .finally(() => {
        if (alive) setFullLoading(false)
      })
    return () => {
      alive = false
    }
  }, [selectedId, loadFolders, showToast, t])

  useEffect(() => {
    if (!busy) return
    const timer = window.setInterval(async () => {
      try {
        const status = await api.syncStatus()
        setSync(status)
        if (!status.running) {
          window.clearInterval(timer)
          setBusy(false)
          if (pendingActionsRef.current > 0) {
            deferredRefreshRef.current = true
          } else {
            await Promise.all([loadFolders(), loadLabels(), loadVirtual()])
            if (selection) await loadPage(selection, 0)
          }
        }
      } catch {
        window.clearInterval(timer)
        setBusy(false)
      }
    }, 2000)
    return () => window.clearInterval(timer)
  }, [busy, selectionKey, loadFolders, loadLabels, loadVirtual, loadPage])

  // Живые события: IDLE на сервере присылает mail/sync, плюс запасной
  // опрос статуса синхронизации, если поток SSE через прокси не проходит.
  const syncAtRef = useRef(sync.last_at)
  syncAtRef.current = sync.last_at
  const listLengthRef = useRef(messages.length)
  listLengthRef.current = messages.length
  useEffect(() => {
    let timer: number | undefined
    let disposed = false
    const refresh = () => {
      if (disposed) return
      // Пока локальное действие летит в API, не перетираем его строки и
      // счётчики: отложим обновление до завершения действия.
      if (pendingActionsRef.current > 0) {
        deferredRefreshRef.current = true
        return
      }
      if (timer) window.clearTimeout(timer)
      timer = window.setTimeout(() => {
        if (pendingActionsRef.current > 0) {
          deferredRefreshRef.current = true
          return
        }
        void Promise.all([loadFolders(), loadLabels(), loadVirtual()])
          .then(async () => {
            // Если пользователь уже догрузил длинный список, не сбрасываем
            // его на первую страницу; обновляем только счётчики.
            if (selection && listLengthRef.current <= pageSize) await loadPage(selection, 0)
          })
          .catch(() => undefined)
      }, 500)
    }
    let source: EventSource | null = null
    if (typeof EventSource !== 'undefined') {
      source = new EventSource(`${import.meta.env.BASE_URL}api/v1/events`)
      source.addEventListener('mail', refresh)
      source.addEventListener('sync', refresh)
    }
    const poll = window.setInterval(async () => {
      try {
        const status = await api.syncStatus()
        if (status.last_at && status.last_at !== syncAtRef.current) {
          syncAtRef.current = status.last_at
          refresh()
        }
      } catch {
        // сеть недоступна: следующий опрос повторит
      }
    }, 7000)
    return () => {
      disposed = true
      source?.close()
      window.clearInterval(poll)
      if (timer) window.clearTimeout(timer)
    }
  }, [selectionKey, pageSize, loadFolders, loadLabels, loadVirtual, loadPage])

  useEffect(() => {
    const needle = query.trim()
    if (needle.length < 2) {
      setSearchResults(null)
      return
    }
    let alive = true
    const timer = window.setTimeout(() => {
      const removedAtStart = new Set(pendingRemovalsRef.current)
      api
        .search(needle, 200, searchScopeFor(selection, needle))
        .then((result) => {
          if (!alive) return
          setSearchResults(
            result.messages.filter(
              (item) => !removedAtStart.has(item.id) && !pendingRemovalsRef.current.has(item.id)
            )
          )
        })
        .catch(() => {
          if (alive) showToast(t('common.error'))
        })
    }, 300)
    return () => {
      alive = false
      window.clearTimeout(timer)
    }
  }, [query, selectionKey, showToast, t])

  useEffect(() => {
    let alive = true
    api
      .reminders()
      .then((result) => {
        if (!alive) return
        const fresh = result.reminders.filter((item) => !item.reminded)
        if (fresh.length > 0) {
          showToast(t('reminders.toast', { count: fresh.length }))
          for (const item of fresh) void api.dismissReminder(item.id).catch(() => undefined)
        }
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [showToast, t])

  useEffect(() => {
    if (!toast) return
    const timer = window.setTimeout(() => setToast(''), 4000)
    return () => window.clearTimeout(timer)
  }, [toast])

  const startSync = async () => {
    setBusy(true)
    setSync((previous) => ({ ...previous, running: true, last_error: '' }))
    try {
      await api.sync()
    } catch {
      setBusy(false)
      showToast(t('common.error'))
    }
  }

  // Следующая страница: на десктопе и на мобильном её можно догрузить
  // кнопкой или автоматически при прокрутке/опустошении списка. Курсор
  // хранится отдельно от строк, поэтому удаление всех загруженных писем не
  // мешает загрузить следующую страницу.
  const loadMore = async () => {
    if (!selection || !hasMore) return
    if (loadingMoreRef.current || loadingList || loadingListRef.current) return
    loadingMoreRef.current = true
    setLoadingMore(true)
    const cursor = loadCursorRef.current
    const fallback = messages[messages.length - 1]
    let beforeId = cursor?.id ?? fallback?.id ?? 0
    let beforeDate = cursor?.date ?? 0
    if (!cursor && fallback) {
      const timestamp = Math.floor(new Date(fallback.date).getTime() / 1000)
      beforeDate = Number.isFinite(timestamp) && timestamp > 0 ? timestamp : 0
    }
    if (beforeId === 0) {
      // Курсора нет (например, список только что опустел) — начнём с первой
      // страницы, чтобы не оставить папку пустой.
      beforeDate = 0
    }
    try {
      await loadPage(selection, beforeId, beforeDate)
      setAutoLoadFailed(false)
    } catch {
      setAutoLoadFailed(true)
      showToast(t('common.error'))
    } finally {
      loadingMoreRef.current = false
      setLoadingMore(false)
    }
  }

  const markRemovedPending = (ids: Iterable<number>) => {
    for (const id of ids) pendingRemovalsRef.current.add(id)
  }

  const clearRemovedPending = (ids: Iterable<number>) => {
    for (const id of ids) pendingRemovalsRef.current.delete(id)
  }

  // Единая ошибка действия: сообщаем и перечитываем письмо, список и все
  // счётчики, чтобы интерфейс не остался с оптимистичным, но неверным кэшем.
  const resyncAfterFailure = async (messageID: number | null = null) => {
    const routeNow = parseMailRoute(window.location.search)
    const currentID = messageID ?? routeNow.messageId
    const jobs: Promise<unknown>[] = [loadFolders(), loadLabels(), loadVirtual()]
    if (routeNow.selection) jobs.push(loadPage(routeNow.selection, 0))
    if (cacheRef.current.searchResults !== null) jobs.push(refreshSearch())
    if (currentID !== null) {
      jobs.push(
        api
          .message(currentID)
          .then((refreshed) => {
            setFull(refreshed)
            cacheRef.current = { ...cacheRef.current, full: refreshed }
            updateMessageEverywhere(refreshed)
          })
          .catch(() => {
            setFull(null)
            cacheRef.current = { ...cacheRef.current, full: null }
          })
      )
    }
    await Promise.allSettled(jobs)
  }

  interface OptimisticActionOptions {
    /** Синхронно применить действие к локальному кэшу. */
    local: () => { removedIds: Iterable<number>; addedToBase?: boolean }
    /** Запрос к API; вернуть число неудачных писем (0 — всё хорошо). */
    execute: () => Promise<number>
    /** Что сделать сразу после локального изменения (например, открыть следующее письмо). */
    onLocal?: (removed: ReadonlySet<number>) => void
    onSuccess?: () => void
    onFailure?: () => void
    /** null — не показывать тост (например, при тихом чтении письма). */
    failureToast?: string | null
    successToast?: string
    /** Какое письмо перечитать при ошибке; null/undefined — текущее из адреса. */
    resyncMessageID?: number | null
    /** Перечитать текущий список после успеха (для папок и добавления строк). */
    reconcileList?: boolean
  }

  interface MailActionRunOptions extends Omit<OptimisticActionOptions, 'local'> {
    action: MailAction
    fallback?: MessageSummary[]
  }

  // Общий жизненный цикл локального действия:
  // 1) применить к кэшу; 2) пометить исчезнувшие строки; 3) отправить запрос;
  // 4) при успехе перечитать счётчики; 5) при ошибке перечитать списки,
  // письмо и счётчики. Фоновые обновления на время запроса откладываются.
  const runOptimisticAction = (opts: OptimisticActionOptions) => {
    pendingActionsRef.current += 1
    const outcome = opts.local()
    const removed = new Set(outcome.removedIds)
    if (removed.size > 0) markRemovedPending(removed)
    opts.onLocal?.(removed)
    void (async () => {
      let failed = 0
      try {
        failed = await opts.execute()
      } catch {
        failed = 1
      }
      try {
        if (failed > 0) {
          if (removed.size > 0) clearRemovedPending(removed)
          opts.onFailure?.()
          if (opts.failureToast !== null) {
            showToast(opts.failureToast ?? t('common.error'))
          }
          await resyncAfterFailure(opts.resyncMessageID ?? null)
        } else {
          if (removed.size > 0) clearRemovedPending(removed)
          opts.onSuccess?.()
          if (opts.successToast) showToast(opts.successToast)
          void loadFolders()
          void loadLabels()
          void loadVirtual()
          if (opts.reconcileList || outcome.addedToBase) {
            const routeNow = parseMailRoute(window.location.search)
            if (routeNow.selection) void loadPage(routeNow.selection, 0)
          }
          if (cacheRef.current.searchResults !== null) void refreshSearch()
        }
      } finally {
        pendingActionsRef.current = Math.max(0, pendingActionsRef.current - 1)
        // Если во время запроса пришло событие синхронизации, применяем его
        // сейчас, когда локальное действие уже завершилось.
        if (pendingActionsRef.current === 0 && deferredRefreshRef.current) {
          deferredRefreshRef.current = false
          void (async () => {
            await Promise.all([loadFolders(), loadLabels(), loadVirtual()])
            const routeNow = parseMailRoute(window.location.search)
            if (routeNow.selection && listLengthRef.current <= pageSize) await loadPage(routeNow.selection, 0)
            if (cacheRef.current.searchResults !== null) await refreshSearch()
          })()
        }
      }
    })()
  }

  const runMailAction = (opts: MailActionRunOptions) => {
    const { action, fallback, ...rest } = opts
    runOptimisticAction({
      ...rest,
      local: () => {
        const result = applyLocalAction(action, fallback)
        return {
          removedIds: new Set([...result.removedFromBase, ...result.removedFromSearch]),
          addedToBase: result.addedToBase
        }
      }
    })
  }

  const toggleSeen = (seen: boolean) => {
    if (!full) return
    const current = full
    runMailAction({
      action: { action: seen ? 'mark_read' : 'mark_unread', ids: [current.id] },
      fallback: [current],
      execute: async () => {
        await api.setFlags(current.id, { seen })
        return 0
      },
      resyncMessageID: current.id
    })
  }

  const toggleFlagged = (flagged: boolean) => {
    if (!full) return
    const current = full
    runMailAction({
      action: { action: flagged ? 'star' : 'unstar', ids: [current.id] },
      fallback: [current],
      execute: async () => {
        await api.setFlags(current.id, { flagged })
        return 0
      },
      resyncMessageID: current.id
    })
  }

  const applyLabels = (add: number[], remove: number[]) => {
    if (!full) return
    const current = full
    runMailAction({
      action: { action: 'label_change', ids: [current.id], labelAdd: add, labelRemove: remove },
      fallback: [current],
      execute: async () => {
        await api.setMessageLabels(current.id, add, remove)
        return 0
      },
      resyncMessageID: current.id
    })
  }

  const pickNextAfter = (id: number): number | null => {
    const list = cacheRef.current.searchResults ?? cacheRef.current.messages
    const index = list.findIndex((item) => item.id === id)
    if (index < 0) return null
    return (list[index + 1] ?? list[index - 1] ?? null)?.id ?? null
  }

  // «В спам» из письма: в Спам (junk) или обратно во Входящие, если письмо
  // уже в Спаме. Перенос идёт тем же путём, что и из меню «В папку».
  const spamMessage = (message: MessageFull) => {
    const role = message.folder_role === 'junk' ? 'inbox' : 'junk'
    const target = folders.find((folder) => folder.account_id === message.account_id && folder.role === role)
    if (!target) {
      showToast(t('common.error'))
      return
    }
    moveMessage(target.id)
  }

  const moveMessage = (folderId: number) => {
    if (!full) return
    const current = full
    const next = readReadingAction() === 'list' ? null : pickNextAfter(current.id)
    runMailAction({
      action: { action: 'move', ids: [current.id], folderId },
      fallback: [current],
      execute: async () => {
        await api.moveMessage(current.id, folderId)
        return 0
      },
      onLocal: () => {
        selectMessage(next, { replace: true })
        closeReading()
      },
      onFailure: () => {
        selectMessage(current.id, { replace: true })
      },
      resyncMessageID: current.id,
      successToast: t('actions.moved')
    })
  }

  const deleteMessage = (permanent: boolean) => {
    if (!full) return
    // Одно письмо в Корзину — без вопроса; навсегда — всегда спрашиваем.
    if (permanent && !window.confirm(t('confirm.delete_forever'))) return
    const current = full
    const next = readReadingAction() === 'list' ? null : pickNextAfter(current.id)
    runMailAction({
      action: { action: permanent ? 'delete_forever' : 'trash', ids: [current.id] },
      fallback: [current],
      execute: async () => {
        await api.deleteMessage(current.id, permanent)
        return 0
      },
      onLocal: () => {
        selectMessage(next, { replace: true })
        closeReading()
      },
      onFailure: () => {
        selectMessage(current.id, { replace: true })
      },
      resyncMessageID: current.id,
      successToast: permanent ? t('actions.deleted_forever') : t('actions.deleted')
    })
  }

  const markAllRead = () => {
    if (!selection || selection.kind !== 'folder') return
    const folderID = selection.id
    let updated = 0
    runOptimisticAction({
      local: () => {
        const unread = cacheRef.current.messages.filter((message) => !message.seen && message.folder_id === folderID)
        if (unread.length > 0) {
          applyLocalAction({ action: 'mark_read', ids: unread.map((message) => message.id) })
        }
        // В папке могли быть и незагруженные непрочитанные: её счётчик обнуляем
        // сразу, а общие папки и метки уточнит сервер после успеха.
        const cache = cacheRef.current
        const folder = cache.folders.find((item) => item.id === folderID)
        if (folder && folder.unread > 0) {
          updateCache({
            folders: cache.folders.map((item) => (item.id === folderID ? { ...item, unread: 0 } : item))
          })
        }
        return { removedIds: [] }
      },
      execute: async () => {
        const result = await api.bulkFolder(folderID, 'mark_read')
        updated = result.updated
        return 0
      },
      onSuccess: () => showToast(t('bulk.all_read', { count: updated })),
      resyncMessageID: null,
      reconcileList: true
    })
  }

  const emptyFolder = () => {
    if (!selection || selection.kind !== 'folder') return
    if (!window.confirm(t('confirm.empty_folder'))) return
    const folderID = selection.id
    let updated = 0
    runOptimisticAction({
      local: () => {
        const rows = cacheRef.current.messages.filter((message) => message.folder_id === folderID)
        const ids = rows.map((message) => message.id)
        let removed = ids
        if (ids.length > 0) {
          const result = applyLocalAction({ action: 'delete_forever', ids })
          removed = [...new Set([...ids, ...result.removedFromBase, ...result.removedFromSearch])]
        }
        // Папка очищается целиком, включая ещё не загруженные страницы.
        const cache = cacheRef.current
        updateCache({
          folders: cache.folders.map((item) => (item.id === folderID ? { ...item, total: 0, unread: 0 } : item))
        })
        return { removedIds: removed }
      },
      execute: async () => {
        const result = await api.bulkFolder(folderID, 'empty')
        updated = result.updated
        return 0
      },
      onSuccess: () => showToast(t('bulk.emptied', { count: updated })),
      resyncMessageID: null,
      reconcileList: true
    })
  }

  const displayedMessages = searchResults ?? messages
  const searching = searchResults !== null
  // Список плоский: одна строка — одно письмо. Так выбор, массовые операции,
  // подгрузка и прокрутка считают одни и те же письма. Переписка темы
  // показывается в панели чтения (threadMessages).
  const listMessages = displayedMessages
  const listTotal = searchResults
    ? searchResults.length
    : selection?.kind === 'folder'
      ? (folders.find((folder) => folder.id === selection.id)?.total ?? messages.length)
      : selection?.kind === 'label'
        ? (labels.find((label) => label.id === selection.id)?.count ?? messages.length)
        : (virtualFolders.find((item) => item.id === selection?.id)?.count ?? messages.length)

  const refreshSearch = async () => {
    const needle = query.trim()
    if (needle.length < 2) return
    try {
      const removedAtStart = new Set(pendingRemovalsRef.current)
      const result = await api.search(needle, 200, searchScopeFor(selection, needle))
      setSearchResults(
        result.messages.filter(
          (item) => !removedAtStart.has(item.id) && !pendingRemovalsRef.current.has(item.id)
        )
      )
    } catch {
      // список поиска обновится следующим запросом
    }
  }

  const title = useMemo(() => {
    if (searching) return t('search.results') + ': ' + query.trim()
    if (!selection) return t('list.title')
    if (selection.kind === 'label') {
      return labels.find((label) => label.id === selection.id)?.name ?? t('labels.title')
    }
    if (selection.kind === 'virtual') {
      const item = virtualFolders.find((folder) => folder.id === selection.id)
      if (!item) return t('virtual.title')
      return item.name ?? item.id
    }
    const folder = folders.find((item) => item.id === selection.id)
    if (!folder) return t('common.loading')
    return folderLabel(folder, t)
  }, [selection, labels, virtualFolders, folders, searching, query, t])

  const accountsMap = useMemo(
    () => new Map(accounts.map((item) => [item.id, item])),
    [accounts]
  )
  const junkFolder = selection?.kind === 'folder' && folders.find((item) => item.id === selection.id)?.role === 'junk'

  const quickToggleStar = (message: MessageSummary) => {
    const flagged = !message.flagged
    runMailAction({
      action: { action: flagged ? 'star' : 'unstar', ids: [message.id] },
      fallback: [message],
      execute: async () => {
        await api.setFlags(message.id, { flagged })
        return 0
      }
    })
  }

  const quickToggleSeen = (message: MessageSummary) => {
    const seen = !message.seen
    runMailAction({
      action: { action: seen ? 'mark_read' : 'mark_unread', ids: [message.id] },
      fallback: [message],
      execute: async () => {
        await api.setFlags(message.id, { seen })
        return 0
      }
    })
  }

  const toggleSelect = (id: number) => {
    setSelectedIds((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  // Совместимость со старым шаблоном списка: клик по галочке переключает выбор.
  const toggleSelectAll = () => {
    setSelectedIds((current) => {
      if (current.size === listMessages.length) return new Set()
      return new Set(listMessages.map((message) => message.id))
    })
  }

  // Массовые действия: локальный кэш и счётчики меняются сразу, затем запрос
  // уходит в API по частям (бэкенд принимает не больше 200 id за раз). При
  // ошибке перечитываем список, письмо и счётчики с сервера.
  const bulkAction = (action: string, folderId = 0) => {
    const ids = [...selectedIds]
    if (ids.length === 0) return
    const cache = cacheRef.current
    const displayed = cache.searchResults ?? cache.messages
    const selectedList = ids
      .map((id) =>
        displayed.find((message) => message.id === id) ??
        cache.messages.find((message) => message.id === id) ??
        (cache.full && cache.full.id === id ? cache.full : undefined)
      )
      .filter((message): message is MessageSummary => Boolean(message))
    // Единая кнопка удаления: письма из Корзины удаляем навсегда, остальные
    // перемещаем в Корзину. Роль папки приходит в сводке письма.
    const trashIds = action === 'trash'
      ? selectedList.filter((message) => message.folder_role === 'trash').map((message) => message.id)
      : []
    const trashSet = new Set(trashIds)
    const otherIds = ids.filter((id) => !trashSet.has(id))
    if (action === 'trash') {
      if (trashIds.length > 0 && otherIds.length > 0) {
        if (!window.confirm(t('confirm.delete_mixed', { trash: trashIds.length, other: otherIds.length }))) return
      } else if (trashIds.length > 0) {
        const text = trashIds.length > 1
          ? t('confirm.delete_forever_many', { count: trashIds.length })
          : t('confirm.delete_forever')
        if (!window.confirm(text)) return
      } else if (ids.length > 1) {
        // Одно письмо в Корзину отправляем без вопроса; несколько — спрашиваем.
        if (!window.confirm(t('confirm.delete_many', { count: ids.length }))) return
      }
    }
    const removing = action === 'trash' || action === 'move' || action === 'spam' || action === 'not_spam'
    const fullBefore = cache.full
    let closedFullID: number | null = null
    const groups: { action: string; ids: number[] }[] = action === 'trash'
      ? [
          ...(trashIds.length > 0 ? [{ action: 'delete_forever', ids: trashIds }] : []),
          ...(otherIds.length > 0 ? [{ action: 'trash', ids: otherIds }] : [])
        ]
      : [{ action, ids }]
    runMailAction({
      action: { action: action as MailAction['action'], ids, folderId },
      fallback: selectedList,
      execute: async () => {
        let failed = 0
        for (const group of groups) {
          for (let offset = 0; offset < group.ids.length; offset += 200) {
            const chunk = group.ids.slice(offset, offset + 200)
            try {
              const result = await api.bulkAction(chunk, group.action, folderId)
              failed += result.failed
            } catch {
              failed += chunk.length
            }
          }
        }
        return failed
      },
      onLocal: (removed) => {
        // Удаление/перенос из открытого письма закрывает его; действия с
        // флагами и метками оставляют письмо открытым, даже если строка ушла
        // из «Непрочитанного» или «Важного».
        if (removing && fullBefore && removed.has(fullBefore.id)) {
          closedFullID = fullBefore.id
          selectMessage(null, { replace: true })
          closeReading()
        }
      },
      onFailure: () => {
        if (closedFullID !== null) selectMessage(closedFullID, { replace: true })
      },
      resyncMessageID: fullBefore?.id ?? null
    })
    setSelectedIds(new Set())
  }

  const quickDelete = (message: MessageSummary) => {
    // В Корзине то же действие означает «удалить навсегда».
    const permanent = message.folder_role === 'trash'
    if (permanent && !window.confirm(t('confirm.delete_forever'))) return
    const wasSelected = selectedId === message.id
    const next = wasSelected && readReadingAction() === 'list' ? null : pickNextAfter(message.id)
    runMailAction({
      action: { action: permanent ? 'delete_forever' : 'trash', ids: [message.id] },
      fallback: [message],
      execute: async () => {
        await api.deleteMessage(message.id, permanent)
        return 0
      },
      onLocal: () => {
        if (wasSelected) {
          selectMessage(next, { replace: true })
          closeReading()
        }
      },
      onFailure: () => {
        if (wasSelected) selectMessage(message.id, { replace: true })
      },
      resyncMessageID: wasSelected ? message.id : null,
      successToast: permanent ? t('actions.deleted_forever') : t('actions.deleted')
    })
  }

  // Ссылки в HTML-письме (Shadow DOM): не пускаем переход сразу. Показываем
  // модалку с настоящим доменом, даже если текст ссылки выглядит безобидно.
  useEffect(() => {
    const onEmailLink = (event: MouseEvent) => {
      if (event.type === 'auxclick' && event.button !== 1) return
      const path = event.composedPath()
      let anchor: HTMLAnchorElement | null = null
      for (const node of path) {
        if (node instanceof HTMLAnchorElement) {
          anchor = node
          break
        }
      }
      if (!anchor) return
      const root = anchor.getRootNode()
      const host = root instanceof ShadowRoot ? root.host : null
      if (!(host instanceof HTMLElement) || !host.classList.contains('mail-html')) return
      const raw = (anchor.getAttribute('href') || '').trim()
      if (!raw || raw.startsWith('#')) return
      let target: URL
      try {
        target = new URL(anchor.href, window.location.href)
      } catch {
        event.preventDefault()
        event.stopImmediatePropagation()
        return
      }
      const scheme = target.protocol.toLowerCase()
      if (scheme !== 'http:' && scheme !== 'https:') {
        // mailto:/tel: не открывают сайт; остальные схемы (javascript:, data:,
        // vbscript: и т.п.) не пускаем совсем.
        if (scheme !== 'mailto:' && scheme !== 'tel:') {
          event.preventDefault()
          event.stopImmediatePropagation()
        }
        return
      }
      if (!target.hostname) {
        event.preventDefault()
        event.stopImmediatePropagation()
        return
      }
      event.preventDefault()
      event.stopImmediatePropagation()
      setExternalLink({ url: target.href, host: target.hostname })
    }
    window.addEventListener('click', onEmailLink, true)
    window.addEventListener('auxclick', onEmailLink, true)
    return () => {
      window.removeEventListener('click', onEmailLink, true)
      window.removeEventListener('auxclick', onEmailLink, true)
    }
  }, [])

  // ------------------------------------------------------------------------
  // Клавиатурная навигация на десктопе: дерево -> список -> письмо.
  // Уровень хранится явно, а фокус ставится на реальные кнопки дерева,
  // строки списка и элементы письма. На мобильном старое поведение не трогаем.
  // ------------------------------------------------------------------------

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
    const dialogOpen = settingsOpen || rulesOpen || journalOpen || composeOpen || helpOpen || pendingSend !== null || externalLink !== null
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
        deleteMessage(current.folder_role === 'trash')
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

  const threadMessages = useMemo(() => {
    if (!full) return []
    const key = threadKey(full.subject)
    const items = displayedMessages.filter((item) => item.account_id === full.account_id && threadKey(item.subject) === key)
    if (!items.some((item) => item.id === full.id)) items.push(full)
    return items.sort((a, b) => new Date(a.date).getTime() - new Date(b.date).getTime())
  }, [full, displayedMessages])

  const loadImages = async (message: MessageFull) => {
    try {
      const updated = await api.message(message.id, true)
      setFull(updated)
    } catch {
      showToast(t('common.error'))
    }
  }

  const snoozeMessage = (message: MessageFull, until: number) => {
    const next = readReadingAction() === 'list' ? null : pickNextAfter(message.id)
    runMailAction({
      action: { action: 'snooze', ids: [message.id] },
      fallback: [message],
      execute: async () => {
        await api.snoozeMessage(message.id, until)
        return 0
      },
      onLocal: () => {
        selectMessage(next, { replace: true })
        setFull(null)
      },
      onFailure: () => {
        selectMessage(message.id, { replace: true })
      },
      resyncMessageID: message.id,
      successToast: t('read.snoozed')
    })
  }

  const saveAsTemplate = async (message: MessageFull) => {
    const body = message.text.trim()
    if (!body) {
      showToast(t('templates.empty_body'))
      throw new Error('empty template body')
    }
    try {
      const current = await api.templates()
      const title = (message.subject || t('templates.untitled')).trim().slice(0, 120)
      if (current.templates.some((item) => item.title === title && item.body === body)) {
        showToast(t('templates.already'))
        return
      }
      await api.saveTemplates([...current.templates, { id: '', title, body }])
      showToast(t('templates.saved_from_mail'))
    } catch {
      showToast(t('common.error'))
      throw new Error('save template failed')
    }
  }

  const oneClickUnsubscribe = async (message: MessageFull, url: string) => {
    try {
      await api.unsubscribeOneClick(message.id, url)
      showToast(t('read.unsubscribed'))
    } catch {
      showToast(t('common.error'))
      throw new Error('unsubscribe failed')
    }
  }

  const openUnsubscribe = (message: MessageFull, url: string, mailto: string) => {
    if (url) {
      window.open(url, '_blank', 'noopener,noreferrer')
      return
    }
    if (!mailto) return
    const account = accounts.find((item) => item.id === message.account_id) ?? accounts[0]
    if (!account) return
    setComposerInitial({
      message_id: '',
      account_id: account.id,
      from_name: account.name || account.email,
      from_addr: account.email,
      to: mailto,
      subject: 'unsubscribe',
      text: ''
    })
    setComposeOpen(true)
  }

  const forwardAttachments = (message: MessageFull) =>
    message.attachments
      .filter((item) => !item.blocked)
      .map((item) => ({
        filename: item.filename || 'attachment',
        url: item.url,
        content_type: item.content_type
      }))

  const openForwardAttachment = (message: MessageFull) => {
    const account = accounts.find((item) => item.id === message.account_id) ?? accounts[0]
    if (!account) return
    const base = (message.subject || 'message').replace(/[\\/:*?"<>|]+/g, '_').slice(0, 80) || 'message'
    setComposerInitial({
      message_id: '',
      account_id: account.id,
      from_name: account.name || account.email,
      from_addr: account.email,
      to: '',
      cc: '',
      subject: 'Fwd: ' + (message.subject || ''),
      text: '',
      attachments: [{ filename: base + '.eml', url: api.messageRawURL(message.id), content_type: 'message/rfc822' }]
    })
    setComposeOpen(true)
  }

  const openReply = (message: MessageFull, mode: 'reply' | 'replyAll' | 'forward') => {
    const account = accounts.find((item) => item.id === message.account_id) ?? accounts[0]
    if (!account) return
    const emailPattern = /[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}/gi
    const own = account.email.trim().toLowerCase()
    const addresses: string[] = []
    const seen = new Set<string>()
    const addAddresses = (value: string) => {
      for (const match of value.matchAll(emailPattern)) {
        const address = match[0].trim()
        const key = address.toLowerCase()
        if (!address || key === own || seen.has(key)) continue
        seen.add(key)
        addresses.push(address)
      }
    }
    let to = ''
    if (mode !== 'forward') {
      if (mode === 'replyAll') {
        addAddresses(message.from_addr)
        addAddresses(message.to)
        const cc = message.headers.find((header) => header.name.toLowerCase() === 'cc')?.value ?? ''
        addAddresses(cc)
      } else {
        to = message.from_addr || ''
      }
      if (mode === 'replyAll') to = addresses.join(', ')
    }
    const base = message.subject.trim()
    const subject = mode === 'forward'
      ? (/^(fwd?|fw):/i.test(base) ? base : 'Fwd: ' + base)
      : (/^re:/i.test(base) ? base : 'Re: ' + base)
    const original = message.text || message.snippet || ''
    const fromLine = message.from_name ? message.from_name + ' <' + message.from_addr + '>' : message.from_addr
    let text = ''
    if (mode === 'forward') {
      text = '\n\n' + t('compose.forward_intro') + '\n' +
        t('compose.forward_from') + ': ' + fromLine + '\n' +
        t('compose.forward_to') + ': ' + message.to + '\n' +
        t('compose.forward_date') + ': ' + formatFullDate(message.date, locale) + '\n' +
        t('compose.forward_subject') + ': ' + message.subject + '\n\n' + original
    } else {
      const quoted = original.split(/\r?\n/).map((line) => line ? '> ' + line : '>').join('\n')
      text = '\n\n' + t('compose.reply_quote', { date: formatFullDate(message.date, locale), from: fromLine }) + '\n' + quoted
    }
    setComposerInitial({
      message_id: '',
      account_id: account.id,
      from_name: account.name || account.email,
      from_addr: account.email,
      to,
      cc: '',
      subject,
      text,
      attachments: mode === 'forward' ? forwardAttachments(message) : []
    })
    setComposeOpen(true)
  }

  // «Ответить» в тулбаре: активно только при одном выбранном письме.
  const replyToSelected = () => {
    if (selectedIds.size !== 1) return
    const targetID = [...selectedIds][0]
    void (async () => {
      try {
        const message = full && full.id === targetID ? full : await api.message(targetID)
        openReply(message, 'reply')
        setSelectedIds(new Set())
      } catch {
        showToast(t('common.error'))
      }
    })()
  }

  const openDraft = async (draft: Draft) => {
    try {
      const content = await api.draftContent(draft.message_id)
      if (content.has_attachments) {
        showToast(t('draft.edit_attachments'))
        return
      }
      setComposerInitial({
        message_id: content.message_id,
        account_id: content.account_id,
        from_name: content.from_name,
        from_addr: content.from_addr,
        to: content.to,
        cc: content.cc_addrs ?? '',
        subject: content.subject,
        text: content.text
      })
      setComposeOpen(true)
    } catch {
      showToast(t('common.error'))
    }
  }

  const cancelDraftSend = async (draft: Draft) => {
    try {
      await api.cancelDraft(draft.message_id)
      showToast(t('compose.send_cancelled'))
      await loadDrafts()
      await loadFolders()
    } catch {
      showToast(t('common.error'))
    }
  }

  const sendDraftNow = async (draft: Draft) => {
    try {
      const at = Math.floor(Date.now() / 1000) + readSendDelay()
      const result = await api.sendDraft(draft.message_id, at)
      setPendingSend(result)
      await loadDrafts()
    } catch {
      showToast(t('common.error'))
    }
  }

  const removeDraft = async (draft: Draft) => {
    if (!window.confirm(t('draft.delete_confirm'))) return
    try {
      await api.deleteDraft(draft.message_id)
      selectMessage(null, { replace: true })
      showToast(t('draft.deleted'))
      await loadDrafts()
      await loadFolders()
    } catch {
      showToast(t('common.error'))
    }
  }

  // Автоподгрузка на десктопе и мобильном: когда список докручен почти до
  // низа, а также когда после удаления строк список опустел или стал короче
  // экрана, запрашиваем следующую страницу сами. На десктопе прокручивается
  // сам .mail-list, на мобильном и в некоторых темах — .mail-list-pane,
  // поэтому выбираем реальный контейнер с прокруткой.
  const autoLoadMore = useCallback(() => {
    if (searching || autoLoadFailed) return
    if (!hasMore || loadingMore || loadingList || loadingMoreRef.current || loadingListRef.current || !selection) return
    const pane = document.querySelector<HTMLElement>('.mail-list-pane')
    if (!pane || pane.offsetParent === null || pane.clientHeight === 0) return
    const list = pane.querySelector<HTMLElement>('.mail-list')
    const scroller = list && list.scrollHeight > list.clientHeight + 1 ? list : pane
    if (scroller.scrollHeight <= scroller.clientHeight + 260) {
      // Список пуст или короче экрана: следующая страница нужна сразу.
      void loadMore()
      return
    }
    if (scroller.scrollTop + scroller.clientHeight >= scroller.scrollHeight - 260) void loadMore()
  }, [searching, autoLoadFailed, hasMore, loadingMore, loadingList, selection, loadMore])

  useEffect(() => {
    let frame = 0
    const onScroll = (event: Event) => {
      const target = event.target
      if (!(target instanceof HTMLElement) || !target.closest('.mail-list-pane')) return
      if (frame) window.cancelAnimationFrame(frame)
      frame = window.requestAnimationFrame(() => {
        frame = 0
        autoLoadMore()
      })
    }
    document.addEventListener('scroll', onScroll, true)
    return () => {
      document.removeEventListener('scroll', onScroll, true)
      if (frame) window.cancelAnimationFrame(frame)
    }
  }, [autoLoadMore])

  // Если список у низа или опустел (например, удалили все загруженные
  // письма), догружаем следующую страницу. Работает и на десктопе, и на
  // мобильном; при возврате из письма в список эффект срабатывает заново.
  useEffect(() => {
    const id = window.requestAnimationFrame(() => autoLoadMore())
    return () => window.cancelAnimationFrame(id)
  }, [messages.length, loadingMore, loadingList, hasMore, searching, autoLoadMore, navLevel])

  // Следующее письмо в текущем списке: по нему свайп вверх в конце письма.
  const nextMessageId = useMemo(() => {
    if (!full) return null
    const index = listMessages.findIndex((item) => item.id === full.id)
    if (index < 0 || index + 1 >= listMessages.length) return null
    return listMessages[index + 1].id
  }, [full, listMessages])

  // Каждое новое письмо открываем с начала, а не с места прокрутки прошлого.
  // Если письмо открыто свайпом вверх в конце, проводим карусель: старое
  // уезжает вверх, новое въезжает снизу.
  useLayoutEffect(() => {
    const pane = document.querySelector<HTMLElement>('.reading-pane')
    if (!full) {
      nextSlideRef.current = null
      pane?.classList.remove('is-next-out', 'is-next-in', 'is-open-in')
      return
    }
    if (!pane) return
    pane.scrollTop = 0
    if (nextSlideRef.current === full.id) {
      nextSlideRef.current = null
      pane.classList.remove('is-next-out', 'is-next-in', 'is-open-in')
      // Перезапуск анимации на случай, если класс уже был.
      void pane.offsetWidth
      pane.classList.add('is-next-in')
      const timer = window.setTimeout(() => pane.classList.remove('is-next-in'), 340)
      return () => window.clearTimeout(timer)
    }
    nextSlideRef.current = null
    pane.classList.remove('is-next-out', 'is-next-in', 'is-open-in')
    // Письмо, открытое из списка или после действия, мягко приподнимается.
    void pane.offsetWidth
    pane.classList.add('is-open-in')
    const timer = window.setTimeout(() => pane.classList.remove('is-open-in'), 300)
    return () => window.clearTimeout(timer)
  }, [full?.id])

  const pullBusyRef = useRef(false)

  const releasePull = (pane: HTMLElement | null) => {
    if (!pane) return
    pane.classList.remove('is-pulling')
    pane.style.setProperty('--pull-offset', '0px')
  }

  const refreshByPull = async (pane: HTMLElement | null) => {
    if (pullBusyRef.current) return
    pullBusyRef.current = true
    try {
      if (pendingActionsRef.current > 0) {
        deferredRefreshRef.current = true
      } else {
        await Promise.all([loadFolders(), loadLabels(), loadVirtual()])
        const routeNow = parseMailRoute(window.location.search)
        if (routeNow.selection) await loadPage(routeNow.selection, 0)
      }
      void startSync()
    } catch {
      showToast(t('common.error'))
    } finally {
      pullBusyRef.current = false
      releasePull(pane)
      setPullHint(null)
    }
  }

  const openNextByPull = (id: number, pane: HTMLElement | null) => {
    setPullHint(null)
    nextSlideRef.current = id
    if (pane) {
      pane.classList.remove('is-pulling')
      pane.style.setProperty('--pull-offset', '0px')
      pane.style.setProperty('--reading-slide', `${pane.clientHeight || window.innerHeight}px`)
      pane.classList.add('is-next-out')
    }
    selectMessage(id, { replace: true })
  }

  const pullRef = useRef({
    nextId: null as number | null,
    refresh: (_pane: HTMLElement | null) => undefined as void,
    openNext: (_id: number, _pane: HTMLElement | null) => undefined as void
  })
  pullRef.current.nextId = nextMessageId
  pullRef.current.refresh = (pane) => void refreshByPull(pane)
  pullRef.current.openNext = (id, pane) => openNextByPull(id, pane)

  useEffect(() => {
    const TRIGGER = 72
    const HOLD = 46
    let kind: 'refresh' | 'next' | null = null
    let pane: HTMLElement | null = null
    let startX = 0
    let startY = 0
    let pull = 0
    let active = false
    let phase = { kind: null as 'refresh' | 'next' | null, visible: false, ready: false, hasNext: false }

    const setPhase = (next: typeof phase, busy = false) => {
      if (!next.kind) return
      if (phase.kind === next.kind && phase.visible === next.visible && phase.ready === next.ready && phase.hasNext === next.hasNext && !busy) return
      phase = next
      setPullHint({ kind: next.kind, visible: next.visible, ready: next.ready, busy, hasNext: next.hasNext })
    }

    const positionHint = (target: HTMLElement, targetKind: 'refresh' | 'next', abs: number) => {
      const el = pullHintRef.current
      if (!el) return
      const h = el.offsetHeight || 18
      const pr = target.getBoundingClientRect()
      if (targetKind === 'next') {
        el.style.top = 'auto'
        el.style.bottom = `${Math.max(8, window.innerHeight - pr.bottom + Math.max(0, (abs - h) / 2))}px`
        return
      }
      el.style.bottom = 'auto'
      if (target.classList.contains('mail-list-pane')) {
        const head = target.querySelector('.list-pane-head')?.getBoundingClientRect()
        const top = head ? head.bottom : pr.top
        el.style.top = `${top + Math.max(2, (abs - h) / 2)}px`
      } else {
        el.style.top = `${pr.top + Math.max(2, (abs - h) / 2)}px`
      }
    }

    const applyPull = (target: HTMLElement, targetKind: 'refresh' | 'next', px: number) => {
      target.classList.add('is-pulling')
      target.style.setProperty('--pull-offset', `${targetKind === 'next' ? -px : px}px`)
      positionHint(target, targetKind, px)
    }

    const cancelGesture = () => {
      releasePull(pane)
      active = false
      kind = null
      pane = null
      pull = 0
      phase = { kind: null, visible: false, ready: false, hasNext: false }
      setPullHint(null)
    }

    const isInteractive = (event: TouchEvent) => {
      const path = typeof event.composedPath === 'function' ? event.composedPath() : []
      for (const node of path) {
        if (!(node instanceof Element)) continue
        if (node.matches('a, button, input, textarea, select, summary, label')) return true
      }
      return false
    }

    const onStart = (event: TouchEvent) => {
      if (!isMobileViewport() || pullBusyRef.current || event.touches.length !== 1) return
      const target = event.target instanceof Element ? event.target : null
      if (!target) return
      const list = target.closest<HTMLElement>('.mail-list-pane')
      const reading = target.closest<HTMLElement>('.reading-pane')
      if (list) {
        if (target.closest('.row-check, .row-star, .list-toolbar, .list-search, .list-selection-bar, .mail-list-more')) return
        if (list.scrollTop > 0) return
        if (isInteractive(event) && !target.closest('.row-main')) return
        kind = 'refresh'
        pane = list
      } else if (reading) {
        const atTop = reading.scrollTop <= 0
        const atBottom = reading.scrollTop + reading.clientHeight >= reading.scrollHeight - 2
        if (!atTop && !atBottom) return
        if (target.closest('.reading-toolbar, .reading-quote-toggle, .reading-note, .reading-back, .reading-recipients')) return
        // Шапка, вложения и тело письма: тянем за любое место, кроме кнопок
        // тулбара. Ссылки и кнопки в теле не блокируют жест, иначе в рассылке
        // не за что потянуть.
        kind = atTop && atBottom ? null : atBottom ? 'next' : 'refresh'
        pane = reading
      } else {
        return
      }
      active = true
      startX = event.touches[0].clientX
      startY = event.touches[0].clientY
      pull = 0
      phase = { kind: null, visible: false, ready: false, hasNext: false }
      setPullHint(null)
    }

    const onMove = (event: TouchEvent) => {
      if (!active || !pane || event.touches.length !== 1) return
      const dx = event.touches[0].clientX - startX
      const dy = event.touches[0].clientY - startY
      if (Math.abs(dx) > Math.abs(dy) && Math.abs(dx) > 12) {
        cancelGesture()
        return
      }
      if (!kind) {
        if (Math.abs(dy) < 6) return
        kind = dy < 0 ? 'next' : 'refresh'
      }
      if (kind === 'refresh' && dy <= 0) {
        cancelGesture()
        return
      }
      if (kind === 'next' && dy >= 0) {
        cancelGesture()
        return
      }
      pull = Math.abs(dy)
      if (pull < 6) return
      if (event.cancelable) event.preventDefault()
      const resisted = pull <= TRIGGER ? pull : TRIGGER + (pull - TRIGGER) * 0.35
      const px = Math.min(resisted, 140)
      applyPull(pane, kind, px)
      const ready = pull >= TRIGGER
      const visible = px > 8
      const hasNext = kind === 'next' ? Boolean(pullRef.current.nextId) : false
      if (ready && !phase.ready && typeof navigator.vibrate === 'function') navigator.vibrate(8)
      setPhase({ kind, visible, ready, hasNext })
    }

    const onEnd = () => {
      if (!active) return
      const activePane = pane
      const activeKind = kind
      const dist = pull
      const armed = dist >= TRIGGER
      active = false
      kind = null
      pane = null
      pull = 0
      if (!activePane || !activeKind || !armed) {
        releasePull(activePane)
        phase = { kind: null, visible: false, ready: false, hasNext: false }
        setPullHint(null)
        return
      }
      if (typeof navigator.vibrate === 'function') navigator.vibrate(12)
      if (activeKind === 'refresh') {
        if (pullBusyRef.current) {
          releasePull(activePane)
          setPullHint(null)
          return
        }
        activePane.classList.add('is-pulling')
        activePane.style.setProperty('--pull-offset', `${HOLD}px`)
        positionHint(activePane, 'refresh', HOLD)
        phase = { kind: 'refresh', visible: true, ready: true, hasNext: false }
        setPullHint({ kind: 'refresh', visible: true, ready: true, busy: true, hasNext: false })
        pullRef.current.refresh(activePane)
        return
      }
      const nextId = pullRef.current.nextId
      if (nextId) {
        pullRef.current.openNext(nextId, activePane)
      } else {
        releasePull(activePane)
        phase = { kind: null, visible: false, ready: false, hasNext: false }
        setPullHint(null)
      }
    }

    const onCancel = () => {
      if (!active) return
      cancelGesture()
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
    }
  }, [])

  let pullHintText = ''
  if (pullHint?.visible) {
    if (pullHint.busy) {
      pullHintText = t('pull.refreshing')
    } else if (pullHint.kind === 'refresh') {
      pullHintText = t(pullHint.ready ? 'pull.release_refresh' : 'pull.refresh')
    } else if (pullHint.ready) {
      pullHintText = pullHint.hasNext ? t('pull.release_next') : t('pull.last')
    } else {
      pullHintText = t('pull.next')
    }
  }

  return (
    <AppShell
      sidebar={
        <Sidebar
          accounts={accounts}
          folders={folders}
          labels={labels}
          virtualFolders={virtualFolders}
          activeFolderId={selection?.kind === 'folder' ? selection.id : null}
          activeLabelId={selection?.kind === 'label' ? selection.id : null}
          activeVirtualId={selection?.kind === 'virtual' ? selection.id : null}
          brandTitle={branding.title}
          brandIcon={branding.icon}
          loginName={loginName}
          settingsOpen={settingsOpen}
          journalOpen={journalOpen}
          rulesOpen={rulesOpen}
          onSelectFolder={(id) => {
            if (composeOpen) {
              // Уходим из композера в дерево: закрываем его, несохранённый
              // черновик сохранится при размонтировании.
              setComposeOpen(false)
              setComposerInitial(null)
            }
            setSearchResults(null)
            go({ selection: { kind: 'folder', id }, messageId: null, query: '', settings: null, journal: false, rules: false })
            enterListView(null, 'folder:' + id)
          }}
          onSelectLabel={(id) => {
            if (composeOpen) {
              setComposeOpen(false)
              setComposerInitial(null)
            }
            setSearchResults(null)
            go({ selection: { kind: 'label', id }, messageId: null, query: '', settings: null, journal: false, rules: false })
            enterListView(null, 'label:' + id)
          }}
          onSelectVirtual={(id) => {
            if (composeOpen) {
              setComposeOpen(false)
              setComposerInitial(null)
            }
            setSearchResults(null)
            go({ selection: { kind: 'virtual', id }, messageId: null, query: '', settings: null, journal: false, rules: false })
            enterListView(null, 'virtual:' + id)
          }}
          onCompose={() => {
            if (settingsOpen || journalOpen || rulesOpen) go({ settings: null, journal: false, rules: false }, { replace: true })
            setComposerInitial(null)
            setComposeOpen(true)
          }}
          onOpenSettings={() => go({ settings: section, journal: false, rules: false })}
          onOpenJournal={() => go({ journal: true, settings: null, rules: false })}
          onOpenRules={() => go({ rules: true, settings: null, journal: false })}
          onOpenHelp={() => setHelpOpen(true)}
          onLogout={() => void logout()}
        />
      }
    >
      {settingsOpen ? (
        <SettingsDialog
          accounts={accounts}
          folders={folders}
          labels={labels}
          virtualFolders={virtualFolders}
          section={section}
          onSectionChange={(next) => go({ settings: next }, { replace: true })}
          onClose={() => go({ settings: null }, { replace: true })}
          onMessage={showToast}
          onLabelsChanged={() => void loadLabels()}
          onVirtualChanged={() => void loadVirtual()}
          onAccountsChanged={() => void loadFolders()}
          onBrandingChanged={(brand) => setBranding(brand)}
          loginName={loginName}
          onLoginChanged={setLoginName}
          onPageSizeChanged={(size) => {
            setPageSize(size)
            if (selection) void loadPage(selection, 0)
          }}
        />
      ) : journalOpen ? (
        <JournalPage onClose={() => go({ journal: false }, { replace: true })} onMessage={showToast} />
      ) : rulesOpen ? (
        <RulesPage
          accounts={accounts}
          labels={labels}
          folders={folders}
          onClose={() => go({ rules: false }, { replace: true })}
          onMessage={showToast}
        />
      ) : (
      <div className={'mail-workspace' + (selectedId !== null ? ' has-selection' : '') + (composeOpen ? ' is-composing' : '')}>
        <MessageList
          title={title}
          messages={listMessages}
          total={listTotal}
          selectedId={selectedId}
          selectedIds={selectedIds}
          accounts={accountsMap}
          folders={folders}
          labels={labels}
          sync={sync}
          busy={busy}
          query={query}
          loading={loadingList || loadingMore}
          showMore={hasMore && !searching && autoLoadFailed}
          emptyTitle={searching ? t('search.empty.title') : t('list.empty.title')}
          emptyHint={searching ? t('search.empty.hint') : t('list.empty.hint')}
          onQueryChange={(value) => go({ query: value }, { replace: true })}
          onRefresh={() => void startSync()}
          folderBulk={selection?.kind === 'folder'}
          canEmptyFolder={selection?.kind === 'folder' && ['trash', 'junk'].includes(folders.find((item) => item.id === selection.id)?.role ?? '')}
          onMarkAllRead={() => void markAllRead()}
          onEmptyFolder={() => void emptyFolder()}
          onSelect={(id) => openMessage(id)}
          onToggleStar={(message) => void quickToggleStar(message)}
          onToggleSeen={(message) => void quickToggleSeen(message)}
          onDelete={(message) => void quickDelete(message)}
          onToggleSelect={toggleSelect}
          onToggleAll={toggleSelectAll}
          junkFolder={junkFolder}
          onBulkAction={(action, folderId) => void bulkAction(action, folderId)}
          onReply={replyToSelected}
          onLoadMore={() => void loadMore()}
        />
        {composeOpen ? (
          <ComposerPane
            accounts={accounts}
            initial={composerInitial ?? undefined}
            onClose={() => { setComposeOpen(false); setComposerInitial(null) }}
            onScheduled={(draft) => {
              setComposeOpen(false)
              setPendingSend(draft)
              // Письмо уже отправлено или поставлено в очередь: сразу
              // обновляем счётчики папок и текущий список, не ждём синка.
              void loadFolders()
              void loadLabels()
              void loadVirtual()
              const routeNow = parseMailRoute(window.location.search)
              if (routeNow.selection && listLengthRef.current <= pageSize) {
                void loadPage(routeNow.selection, 0)
              }
              if (cacheRef.current.searchResults !== null) void refreshSearch()
            }}
          />
        ) : (
          <ReadingPane
            message={full}
            loading={fullLoading}
            labels={labels}
            folders={folders}
          accounts={accounts}
            onBack={() => backToListFromReading()}
            onToggleSeen={(seen) => void toggleSeen(seen)}
            onToggleFlagged={(flagged) => void toggleFlagged(flagged)}
            onSetLabels={(add, remove) => void applyLabels(add, remove)}
            onMove={(folderId) => void moveMessage(folderId)}
            onSpam={(message) => spamMessage(message)}
            onDelete={(permanent) => void deleteMessage(permanent)}
            onReply={(message) => openReply(message, 'reply')}
            onReplyAll={(message) => openReply(message, 'replyAll')}
            onForward={(message) => openReply(message, 'forward')}
            onUnsubscribe={(message, url, mailto) => openUnsubscribe(message, url, mailto)}
            onOneClickUnsubscribe={oneClickUnsubscribe}
            thread={threadMessages}
            onOpenThreadMessage={(id) => openMessage(id)}
            onSnooze={(message, until) => void snoozeMessage(message, until)}
            onLoadImages={(message) => void loadImages(message)}
            onSaveAsTemplate={saveAsTemplate}
            onForwardAttachment={openForwardAttachment}
            draft={drafts.find((item) => item.message_id === full?.message_id)}
            onEditDraft={(draft) => void openDraft(draft)}
            onCancelDraftSend={(draft) => void cancelDraftSend(draft)}
            onSendDraft={(draft) => void sendDraftNow(draft)}
            onDeleteDraft={(draft) => void removeDraft(draft)}
          />
        )}
      </div>
      )}

      {helpOpen ? <HotkeysHelpDialog onClose={() => setHelpOpen(false)} /> : null}
      {externalLink ? (
        <ExternalLinkDialog
          url={externalLink.url}
          host={externalLink.host}
          onCancel={() => setExternalLink(null)}
        />
      ) : null}
      {pendingSend ? (
        <PendingSendDialog
          draft={pendingSend}
          onClose={() => setPendingSend(null)}
          onMessage={showToast}
        />
      ) : null}
      <div
        ref={pullHintRef}
        className={'pull-hint pull-hint-' + (pullHint?.kind ?? 'refresh') + (pullHint?.visible ? ' is-visible' : '') + (pullHint?.ready ? ' is-ready' : '') + (pullHint?.busy ? ' is-busy' : '')}
        role="status"
        aria-live="polite"
      >
        {pullHint?.visible ? (
          <>
            <span className="pull-hint-icon" aria-hidden="true"><Icon name={pullHint.kind === 'refresh' ? 'refresh' : 'chevron-up'} size={15} /></span>
            <span>{pullHintText}</span>
          </>
        ) : null}
      </div>
      {toast ? <div className="toast" role="status">{toast}</div> : null}
    </AppShell>
  )
}
