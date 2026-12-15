import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { AppShell } from '../../components/layout/AppShell'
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
  SyncStatus,
  VirtualFolder
} from '../../lib/api'
import { MessageList } from './MessageList'
import { readPageSize, readSendDelay } from '../../lib/preferences'
import { formatFullDate } from '../../lib/format'
import { folderLabel } from '../../lib/folders'
import { ReadingPane } from './ReadingPane'
import { ComposerPane } from './ComposerPane'
import type { ComposerInitial } from './ComposerPane'
import { PendingSendDialog } from './PendingSendDialog'
import { SettingsDialog } from './SettingsDialog'
import { JournalPage } from './JournalPage'
import { RulesPage } from './RulesPage'
import { HotkeysHelpDialog } from './HotkeysHelpDialog'
import { mailRouteUrl, parseMailRoute } from './route'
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
  const [messages, setMessages] = useState<MessageSummary[]>([])
  const [hasMore, setHasMore] = useState(false)
  const [loadingList, setLoadingList] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const requestSeqRef = useRef(0)
  // Письма, которые уже убраны оптимистично, но запрос на удаление/перенос
  // ещё летит. Их нельзя возвращать в список из устаревшего ответа.
  const pendingRemovalsRef = useRef<Set<number>>(new Set())
  const loadingMoreRef = useRef(false)
  const [full, setFull] = useState<MessageFull | null>(null)
  const [fullLoading, setFullLoading] = useState(false)
  const [searchResults, setSearchResults] = useState<MessageSummary[] | null>(null)
  const [selectedIds, setSelectedIds] = useState<ReadonlySet<number>>(new Set())
  const [pendingSend, setPendingSend] = useState<Draft | null>(null)
  const [drafts, setDrafts] = useState<Draft[]>([])
  const [composerInitial, setComposerInitial] = useState<ComposerInitial | null>(null)
  const [helpOpen, setHelpOpen] = useState(false)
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
    if (beforeId === 0) setLoadingList(true)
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
      if (seq === requestSeqRef.current && beforeId === 0) setLoadingList(false)
    }
  }, [pageSize])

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
  // писем, которых уже нет на экране.
  useEffect(() => {
    setSelectedIds((current) => {
      if (current.size === 0) return current
      const present = new Set(messages.map((item) => item.id))
      const next = new Set<number>()
      for (const id of current) if (present.has(id)) next.add(id)
      return next.size === current.size ? current : next
    })
  }, [messages])

  useEffect(() => {
    if (selectedId === null) {
      setFull(null)
      return
    }
    let alive = true
    setFullLoading(true)
    api
      .message(selectedId)
      .then(async (message) => {
        if (!alive) return
        setFull(message)
        // Открытие письма помечает его прочитанным, как в обычной почте.
        if (!message.seen) {
          try {
            await api.setFlags(message.id, { seen: true })
            setFull((current) => (current && current.id === message.id ? { ...current, seen: true } : current))
            setMessages((current) =>
              current.map((item) => (item.id === message.id ? { ...item, seen: true } : item))
            )
            void loadFolders()
          } catch {
            // Не мешаем чтению, если сервер не принял пометку.
          }
        }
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
          await Promise.all([loadFolders(), loadLabels(), loadVirtual()])
          if (selection) await loadPage(selection, 0)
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
      if (timer) window.clearTimeout(timer)
      timer = window.setTimeout(() => {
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

  const searchFolderID = selection?.kind === 'folder' ? selection.id : 0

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
        .search(needle, 200, searchFolderID)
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
  }, [query, searchFolderID, showToast, t])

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

  // Подгружаем только по кнопке «Показать ещё»: один запрос за раз,
  // без гонок с автопрокруткой и без дублей.
  const loadMore = async () => {
    if (!selection || messages.length === 0 || !hasMore) return
    if (loadingMoreRef.current || loadingList) return
    loadingMoreRef.current = true
    setLoadingMore(true)
    const last = messages[messages.length - 1]
    const date = Math.floor(new Date(last.date).getTime() / 1000)
    try {
      await loadPage(selection, last.id, Number.isFinite(date) && date > 0 ? date : 0)
    } catch {
      showToast(t('common.error'))
    } finally {
      loadingMoreRef.current = false
      setLoadingMore(false)
    }
  }

  const updateMessageEverywhere = (updated: MessageSummary) => {
    setMessages((current) => current.map((item) => (item.id === updated.id ? { ...item, ...updated } : item)))
    setSearchResults((current) =>
      current ? current.map((item) => (item.id === updated.id ? { ...item, ...updated } : item)) : current
    )
  }

  // Локальный патч списка/поиска: интерфейс меняется сразу, запрос уходит в фон.
  const patchMessages = (ids: ReadonlySet<number>, patch: (message: MessageSummary) => MessageSummary | null) => {
    const apply = (list: MessageSummary[]) =>
      list.flatMap((item) => {
        if (!ids.has(item.id)) return [item]
        const next = patch(item)
        return next ? [next] : []
      })
    setMessages(apply)
    setSearchResults((current) => (current ? apply(current) : current))
  }

  const markRemovedPending = (ids: Iterable<number>) => {
    for (const id of ids) pendingRemovalsRef.current.add(id)
  }

  const clearRemovedPending = (ids: Iterable<number>) => {
    for (const id of ids) pendingRemovalsRef.current.delete(id)
  }

  // Ошибка фонового действия: сообщаем и перечитываем письмо, список и дерево,
  // чтобы интерфейс не остался с оптимистичным, но неверным состоянием.
  const resyncAfterFailure = async (messageID: number | null) => {
    if (messageID !== null) {
      try {
        const refreshed = await api.message(messageID)
        setFull(refreshed)
        updateMessageEverywhere({ ...refreshed })
      } catch {
        setFull(null)
      }
    }
    if (selection) {
      try {
        await loadPage(selection, 0)
      } catch {
        // список обновится при следующем опросе
      }
    }
    void loadFolders()
    void loadLabels()
    void loadVirtual()
    if (searching) void refreshSearch()
  }

  const refreshAfterAction = async () => {
    if (!full) return
    try {
      const refreshed = await api.message(full.id)
      setFull(refreshed)
      setMessages((current) =>
        current.map((item) => (item.id === refreshed.id ? { ...item, ...refreshed } : item))
      )
    } catch {
      showToast(t('common.error'))
    }
    void loadFolders()
    void loadLabels()
    void loadVirtual()
    if (searching) {
      void refreshSearch()
    }
    if (selection?.kind === 'label') {
      void loadPage(selection, 0)
    }
  }

  const toggleSeen = (seen: boolean) => {
    if (!full) return
    const current = full
    setFull({ ...current, seen })
    updateMessageEverywhere({ ...current, seen })
    void api
      .setFlags(current.id, { seen })
      .then(() => {
        void loadFolders()
        void loadVirtual()
      })
      .catch(() => {
        showToast(t('common.error'))
        void resyncAfterFailure(current.id)
      })
  }

  const toggleFlagged = (flagged: boolean) => {
    if (!full) return
    const current = full
    setFull({ ...current, flagged })
    updateMessageEverywhere({ ...current, flagged })
    void api
      .setFlags(current.id, { flagged })
      .then(() => {
        void loadLabels()
      })
      .catch(() => {
        showToast(t('common.error'))
        void resyncAfterFailure(current.id)
      })
  }

  const applyLabels = async (add: number[], remove: number[]) => {
    if (!full) return
    try {
      await api.setMessageLabels(full.id, add, remove)
      await refreshAfterAction()
    } catch {
      showToast(t('common.error'))
    }
  }

  const pickNextAfter = (id: number): number | null => {
    const list = searchResults ?? messages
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
    const next = pickNextAfter(current.id)
    markRemovedPending([current.id])
    patchMessages(new Set([current.id]), () => null)
    selectMessage(next, { replace: true })
    setFull(null)
    void api
      .moveMessage(current.id, folderId)
      .then(() => {
        clearRemovedPending([current.id])
        showToast(t('actions.moved'))
        void loadFolders()
        void loadVirtual()
        void loadLabels()
        if (searching) void refreshSearch()
      })
      .catch(() => {
        clearRemovedPending([current.id])
        showToast(t('common.error'))
        selectMessage(current.id, { replace: true })
        void resyncAfterFailure(current.id)
        if (searching) void refreshSearch()
      })
  }

  const deleteMessage = (permanent: boolean) => {
    if (!full) return
    // Одно письмо в Корзину — без вопроса; навсегда — всегда спрашиваем.
    if (permanent && !window.confirm(t('confirm.delete_forever'))) return
    const current = full
    const next = pickNextAfter(current.id)
    markRemovedPending([current.id])
    patchMessages(new Set([current.id]), () => null)
    selectMessage(next, { replace: true })
    setFull(null)
    void api
      .deleteMessage(current.id, permanent)
      .then(() => {
        clearRemovedPending([current.id])
        showToast(permanent ? t('actions.deleted_forever') : t('actions.deleted'))
        void loadFolders()
        void loadVirtual()
        if (searching) void refreshSearch()
      })
      .catch(() => {
        clearRemovedPending([current.id])
        showToast(t('common.error'))
        selectMessage(current.id, { replace: true })
        void resyncAfterFailure(current.id)
        if (searching) void refreshSearch()
      })
  }

  const markAllRead = async () => {
    if (!selection || selection.kind !== 'folder') return
    try {
      const result = await api.bulkFolder(selection.id, 'mark_read')
      showToast(t('bulk.all_read', { count: result.updated }))
      await loadFolders()
      await loadPage(selection, 0)
    } catch {
      showToast(t('common.error'))
    }
  }

  const emptyFolder = async () => {
    if (!selection || selection.kind !== 'folder') return
    if (!window.confirm(t('confirm.empty_folder'))) return
    try {
      const result = await api.bulkFolder(selection.id, 'empty')
      showToast(t('bulk.emptied', { count: result.updated }))
      await loadFolders()
      await loadPage(selection, 0)
      await loadVirtual()
    } catch {
      showToast(t('common.error'))
    }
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
      const result = await api.search(needle, 200, searchFolderID)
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
    updateMessageEverywhere({ ...message, flagged })
    if (full?.id === message.id) setFull({ ...full, flagged })
    void api
      .setFlags(message.id, { flagged })
      .catch(() => {
        showToast(t('common.error'))
        void resyncAfterFailure(message.id)
      })
  }

  const quickToggleSeen = (message: MessageSummary) => {
    const seen = !message.seen
    updateMessageEverywhere({ ...message, seen })
    if (full?.id === message.id) setFull({ ...full, seen })
    void api
      .setFlags(message.id, { seen })
      .then(() => {
        void loadFolders()
        void loadVirtual()
      })
      .catch(() => {
        showToast(t('common.error'))
        void resyncAfterFailure(message.id)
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

  // Массовые действия: сначала меняем кэш/экран, потом отправляем в API по
  // частям (бэкенд принимает не больше 200 id за раз). При ошибке сообщаем и
  // перечитываем список, письмо и дерево.
  const bulkAction = (action: string, folderId = 0) => {
    const ids = [...selectedIds]
    if (ids.length === 0) return
    // Одно письмо в Корзину отправляем без вопроса, несколько — спрашиваем.
    if (action === 'trash' && ids.length > 1 && !window.confirm(t('confirm.delete_many', { count: ids.length }))) return
    const idSet = new Set(ids)
    const removes = action === 'trash' || action === 'move' || action === 'spam' || action === 'not_spam'
    if (removes) {
      markRemovedPending(ids)
      patchMessages(idSet, () => null)
      if (full && idSet.has(full.id)) {
        selectMessage(null, { replace: true })
        setFull(null)
      }
    } else if (action === 'mark_read' || action === 'mark_unread') {
      const seen = action === 'mark_read'
      patchMessages(idSet, (item) => ({ ...item, seen }))
      if (full && idSet.has(full.id)) setFull({ ...full, seen })
    } else if (action === 'star' || action === 'unstar') {
      const flagged = action === 'star'
      patchMessages(idSet, (item) => ({ ...item, flagged }))
      if (full && idSet.has(full.id)) setFull({ ...full, flagged })
    } else if (action === 'label_add' || action === 'label_remove') {
      const label = labels.find((item) => item.id === folderId)
      if (label) {
        patchMessages(idSet, (item) => ({
          ...item,
          labels: action === 'label_add'
            ? (item.labels.some((current) => current.id === label.id) ? item.labels : [...item.labels, label])
            : item.labels.filter((current) => current.id !== label.id)
        }))
        if (full && idSet.has(full.id)) {
          setFull({
            ...full,
            labels: action === 'label_add'
              ? (full.labels.some((current) => current.id === label.id) ? full.labels : [...full.labels, label])
              : full.labels.filter((current) => current.id !== label.id)
          })
        }
      }
    }
    setSelectedIds(new Set())

    void (async () => {
      let failed = 0
      for (let offset = 0; offset < ids.length; offset += 200) {
        try {
          const result = await api.bulkAction(ids.slice(offset, offset + 200), action, folderId)
          failed += result.failed
        } catch {
          failed += Math.min(200, ids.length - offset)
        }
      }
      if (removes) clearRemovedPending(ids)
      if (failed > 0) {
        showToast(t('common.error'))
        await resyncAfterFailure(full && idSet.has(full.id) ? null : selectedId)
        if (searching) void refreshSearch()
        return
      }
      void loadFolders()
      void loadLabels()
      void loadVirtual()
      if (searching) void refreshSearch()
    })()
  }

  const quickDelete = (message: MessageSummary) => {
    const next = pickNextAfter(message.id)
    markRemovedPending([message.id])
    if (selectedId === message.id) {
      selectMessage(next, { replace: true })
      setFull(null)
    }
    patchMessages(new Set([message.id]), () => null)
    void api
      .deleteMessage(message.id, false)
      .then(() => {
        clearRemovedPending([message.id])
        showToast(t('actions.deleted'))
        void loadFolders()
        void loadVirtual()
      })
      .catch(() => {
        clearRemovedPending([message.id])
        showToast(t('common.error'))
        selectMessage(message.id, { replace: true })
        void resyncAfterFailure(message.id)
        if (searching) void refreshSearch()
      })
  }

  const hotkeys = useRef({
    messages: [] as MessageSummary[],
    selectedId: null as number | null,
    dialogsOpen: false,
    helpOpen: false
  })
  hotkeys.current = {
    messages: listMessages,
    selectedId,
    dialogsOpen: settingsOpen || rulesOpen || journalOpen || composeOpen || helpOpen,
    helpOpen
  }
  const hotkeyActions = useRef({
    select: (id: number | null) => selectMessage(id, { replace: true }),
    clear: () => {
      selectMessage(null, { replace: true })
      setFull(null)
    },
    star: quickToggleStar,
    seen: quickToggleSeen,
    del: quickDelete
  })
  hotkeyActions.current = {
    select: (id) => selectMessage(id, { replace: true }),
    clear: () => {
      selectMessage(null, { replace: true })
      setFull(null)
    },
    star: quickToggleStar,
    seen: quickToggleSeen,
    del: quickDelete
  }

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.ctrlKey || event.metaKey || event.altKey) return
      const target = event.target as HTMLElement | null
      const inputType = (target as HTMLInputElement | null)?.type
      const typing = target && (
        target.isContentEditable ||
        target.tagName === 'TEXTAREA' ||
        (target.tagName === 'INPUT' && inputType !== 'checkbox' && inputType !== 'radio' && inputType !== 'button' && inputType !== 'submit')
      )
      if (event.key === '?' && !typing && !hotkeys.current.dialogsOpen && !hotkeys.current.helpOpen) {
        event.preventDefault()
        setHelpOpen(true)
        return
      }
      if (event.key === 'Escape' && hotkeys.current.helpOpen) {
        event.preventDefault()
        setHelpOpen(false)
        return
      }
      if (typing || hotkeys.current.dialogsOpen) return
      const list = hotkeys.current.messages
      const current = hotkeys.current.selectedId
      const index = list.findIndex((item) => item.id === current)
      const focus = (id: number) => {
        hotkeyActions.current.select(id)
        requestAnimationFrame(() => {
          document.querySelector('[data-message-id="' + id + '"]')?.scrollIntoView({ block: 'nearest' })
        })
      }
      switch (event.key) {
        case 'j':
        case 'ArrowDown': {
          const next = list[Math.min(index + 1, list.length - 1)]
          if (next) {
            event.preventDefault()
            focus(next.id)
          }
          break
        }
        case 'k':
        case 'ArrowUp': {
          const next = list[Math.max(index - 1, 0)]
          if (next) {
            event.preventDefault()
            focus(next.id)
          }
          break
        }
        case 'Enter': {
          if (current != null) {
            event.preventDefault()
            focus(current)
          }
          break
        }
        case 'u': {
          const message = list.find((item) => item.id === current)
          if (message) {
            event.preventDefault()
            void hotkeyActions.current.seen(message)
          }
          break
        }
        case 's': {
          const message = list.find((item) => item.id === current)
          if (message) {
            event.preventDefault()
            void hotkeyActions.current.star(message)
          }
          break
        }
        case 'Delete':
        case 'Backspace': {
          const message = list.find((item) => item.id === current)
          if (message) {
            event.preventDefault()
            void hotkeyActions.current.del(message)
          }
          break
        }
        case 'Escape': {
          event.preventDefault()
          hotkeyActions.current.clear()
          break
        }
      }
    }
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
    const next = pickNextAfter(message.id)
    patchMessages(new Set([message.id]), () => null)
    selectMessage(next, { replace: true })
    setFull(null)
    void api
      .snoozeMessage(message.id, until)
      .then(() => {
        showToast(t('read.snoozed'))
        void loadVirtual()
        void loadFolders()
      })
      .catch(() => {
        showToast(t('common.error'))
        selectMessage(message.id, { replace: true })
        void resyncAfterFailure(message.id)
        if (searching) void refreshSearch()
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
          }}
          onSelectLabel={(id) => {
            if (composeOpen) {
              setComposeOpen(false)
              setComposerInitial(null)
            }
            setSearchResults(null)
            go({ selection: { kind: 'label', id }, messageId: null, query: '', settings: null, journal: false, rules: false })
          }}
          onSelectVirtual={(id) => {
            if (composeOpen) {
              setComposeOpen(false)
              setComposerInitial(null)
            }
            setSearchResults(null)
            go({ selection: { kind: 'virtual', id }, messageId: null, query: '', settings: null, journal: false, rules: false })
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
          hasMore={hasMore && !searching}
          emptyTitle={searching ? t('search.empty.title') : t('list.empty.title')}
          emptyHint={searching ? t('search.empty.hint') : t('list.empty.hint')}
          onQueryChange={(value) => go({ query: value }, { replace: true })}
          onRefresh={() => void startSync()}
          folderBulk={selection?.kind === 'folder'}
          canEmptyFolder={selection?.kind === 'folder' && ['trash', 'junk'].includes(folders.find((item) => item.id === selection.id)?.role ?? '')}
          onMarkAllRead={() => void markAllRead()}
          onEmptyFolder={() => void emptyFolder()}
          onCompose={() => {
            if (settingsOpen || journalOpen || rulesOpen) go({ settings: null, journal: false, rules: false }, { replace: true })
            setComposerInitial(null)
            setComposeOpen(true)
          }}
          onSelect={(id) => selectMessage(id)}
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
              void loadFolders()
            }}
          />
        ) : (
          <ReadingPane
            message={full}
            loading={fullLoading}
            labels={labels}
            folders={folders}
          accounts={accounts}
            onBack={() => selectMessage(null, { replace: true })}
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
            onOpenThreadMessage={(id) => selectMessage(id)}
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
      {pendingSend ? (
        <PendingSendDialog
          draft={pendingSend}
          onClose={() => setPendingSend(null)}
          onMessage={showToast}
        />
      ) : null}
      {toast ? <div className="toast" role="status">{toast}</div> : null}
    </AppShell>
  )
}
