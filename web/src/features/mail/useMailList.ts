import { useCallback, useEffect, useRef, useState } from 'react'
import type { MutableRefObject } from 'react'
import { api } from '../../lib/api'
import type { MessageSummary, SearchScope } from '../../lib/api'
import type { Selection } from './route'

// Единый слой списка: строки, результаты поиска, выделение, пагинация,
// автоподгрузка и защита от устаревших ответов. Компонент MailPage больше не
// держит эти состояния по отдельности.

function searchScopeFor(selection: Selection | null, query: string): SearchScope {
  // Явный оператор in: сам задаёт папку или роль, поэтому раздел не ограничиваем.
  if (/(^|\s)in:/i.test(query)) return {}
  if (!selection) return {}
  if (selection.kind === 'folder') return { folderId: selection.id }
  if (selection.kind === 'label') return { labelId: selection.id }
  return { virtualId: selection.id }
}

interface UseMailListOptions {
  selection: Selection | null
  selectionKey: string
  query: string
  pageSize: number
  navLevel: string
  pendingActionsRef: MutableRefObject<number>
  // Счётчики незавершённых действий по видам (selectionKey). Пока действие
  // идёт в Корзине, переход в другую папку должен загружать её список сразу,
  // а не ждать окончания удаления.
  pendingActionViewsRef: MutableRefObject<Map<string, number>>
  deferredRefreshRef: MutableRefObject<boolean>
  showError: () => void
}

export function useMailList({
  selection,
  selectionKey,
  query,
  pageSize,
  navLevel,
  pendingActionsRef,
  pendingActionViewsRef,
  deferredRefreshRef,
  showError
}: UseMailListOptions) {
  const [messages, setMessages] = useState<MessageSummary[]>([])
  const [searchResults, setSearchResults] = useState<MessageSummary[] | null>(null)
  const [selectedIds, setSelectedIds] = useState<ReadonlySet<number>>(new Set())
  const [hasMore, setHasMore] = useState(false)
  // Кнопка «Показать ещё» — только запасной вариант: если автоподгрузка
  // упала, показываем её, чтобы можно было повторить запрос вручную.
  const [autoLoadFailed, setAutoLoadFailed] = useState(false)
  // Сенсор в конце списка: по нему работает автоподгрузка, без поиска
  // скролл-контейнера по DOM и без привязки к вёрстке темы.
  const [listEndEl, setListEndEl] = useState<HTMLElement | null>(null)
  // Тик после завершения локального действия: сенсор снова проверяет, не
  // пора ли догрузить следующую страницу (например, после удаления всех строк).
  const [autoLoadTick, setAutoLoadTick] = useState(0)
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
  // Версия локальных изменений списка. Ответ сервера, начатый до действия,
  // не должен перетирать оптимистичные строки и счётчики.
  const cacheEpochRef = useRef(0)
  const listRefreshPendingRef = useRef(false)

  const markRemovedPending = useCallback((ids: Iterable<number>) => {
    for (const id of ids) pendingRemovalsRef.current.add(id)
  }, [])

  const clearRemovedPending = useCallback((ids: Iterable<number>) => {
    for (const id of ids) pendingRemovalsRef.current.delete(id)
  }, [])

  const pendingOnView = useCallback(
    (viewKey: string) => (pendingActionViewsRef.current.get(viewKey) ?? 0) > 0,
    [pendingActionViewsRef]
  )

  const bumpEpoch = useCallback(() => {
    cacheEpochRef.current += 1
  }, [])

  const notifyActionDone = useCallback(() => {
    setAutoLoadTick((tick) => tick + 1)
  }, [])

  const loadPage = useCallback(async (target: Selection, beforeId: number, beforeDate = 0) => {
    const seq = ++requestSeqRef.current
    // Снимок удаляемых писем на момент запроса: если ответ пришёл уже после
    // оптимистичного удаления, он не должен воскрешать строки.
    const removedAtStart = new Set(pendingRemovalsRef.current)
    const epochAtStart = cacheEpochRef.current
    const targetKey = target.kind + ':' + target.id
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
      // Пока запрос летел, локальное действие уже изменило строки или его
      // запрос ещё не завершился на сервере: старый ответ для этого же вида
      // не применяем. Но если действие идёт в другом виде (например, удаляем
      // в Корзине, а открыли Входящие), список нового вида грузим сразу.
      if (epochAtStart !== cacheEpochRef.current || pendingOnView(targetKey)) {
        if (beforeId === 0) {
          listRefreshPendingRef.current = true
          if (pendingActionsRef.current > 0) {
            // Перечитаем первую страницу, когда действие завершится.
            deferredRefreshRef.current = true
          } else {
            listRefreshPendingRef.current = false
            void loadPage(target, 0)
          }
        }
        return
      }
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
  }, [pageSize, pendingActionsRef, pendingOnView, listRefreshPendingRef, deferredRefreshRef])

  const refreshSearch = async () => {
    const needle = query.trim()
    if (needle.length < 2) return
    try {
      const removedAtStart = new Set(pendingRemovalsRef.current)
      const epochAtStart = cacheEpochRef.current
      const viewKey = selection ? selection.kind + ':' + selection.id : ''
      const result = await api.search(needle, 200, searchScopeFor(selection, needle))
      if (epochAtStart !== cacheEpochRef.current || pendingOnView(viewKey)) return
      setSearchResults(
        result.messages.filter(
          (item) => !removedAtStart.has(item.id) && !pendingRemovalsRef.current.has(item.id)
        )
      )
    } catch {
      // список поиска обновится следующим запросом
    }
  }

  // Поиск идёт в пределах открытого раздела. Если локальное действие изменило
  // кэш, пока запрос летел, старый ответ не ставим, а повторяем запрос.
  useEffect(() => {
    const needle = query.trim()
    if (needle.length < 2) {
      setSearchResults(null)
      return
    }
    let alive = true
    let retry: number | undefined
    const viewKey = selection ? selection.kind + ':' + selection.id : ''
    const globalQuery = /(^|\s)in:/i.test(needle)
    const runSearch = () => {
      const removedAtStart = new Set(pendingRemovalsRef.current)
      const epochAtStart = cacheEpochRef.current
      api
        .search(needle, 200, searchScopeFor(selection, needle))
        .then((result) => {
          if (!alive) return
          const blocked = epochAtStart !== cacheEpochRef.current || pendingOnView(viewKey) ||
            (globalQuery && pendingActionsRef.current > 0)
          if (blocked) {
            if (retry) window.clearTimeout(retry)
            retry = window.setTimeout(() => {
              retry = undefined
              if (alive) runSearch()
            }, 250)
            return
          }
          setSearchResults(
            result.messages.filter(
              (item) => !removedAtStart.has(item.id) && !pendingRemovalsRef.current.has(item.id)
            )
          )
        })
        .catch(() => {
          if (alive) showError()
        })
    }
    const timer = window.setTimeout(runSearch, 300)
    return () => {
      alive = false
      window.clearTimeout(timer)
      if (retry) window.clearTimeout(retry)
    }
  }, [query, selection, selectionKey, pendingActionsRef, pendingOnView, showError])

  // Если выбранная папка или метка пропала, список очищается.
  useEffect(() => {
    setSelectedIds(new Set())
    // selectionKey, а не объект selection: иначе открытие письма или
    // переключение настроек перезагружало бы список с первой страницы.
  }, [selectionKey])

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

  const displayedMessages = searchResults ?? messages
  const searching = searchResults !== null
  const listMessages = displayedMessages

  // Следующая страница: на десктопе и на мобильном её можно догрузить
  // кнопкой или автоматически. Курсор хранится отдельно от строк, поэтому
  // удаление всех загруженных писем не мешает загрузить следующую страницу.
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
    if (beforeId === 0) beforeDate = 0
    try {
      await loadPage(selection, beforeId, beforeDate)
      setAutoLoadFailed(false)
    } catch {
      setAutoLoadFailed(true)
      showError()
    } finally {
      loadingMoreRef.current = false
      setLoadingMore(false)
    }
  }

  // Автоподгрузка по сенсору в конце списка. Не ищем скролл-контейнер по DOM:
  // сенсор сам оказывается в зоне видимости, когда список докручен до низа,
  // опустел или стал короче экрана.
  const autoLoadMore = useCallback(() => {
    if (searching || autoLoadFailed || pendingOnView(selectionKey)) return
    if (!hasMore || loadingMore || loadingList || loadingMoreRef.current || loadingListRef.current || !selection) return
    if (!listEndEl || listEndEl.offsetParent === null) return
    const rect = listEndEl.getBoundingClientRect()
    if (rect.top <= window.innerHeight + 260) void loadMore()
  }, [searching, autoLoadFailed, hasMore, loadingMore, loadingList, selection, selectionKey, loadMore, listEndEl, pendingOnView])

  // Наблюдатель нужен как сигнал прокрутки: сенсор въехал в экран — пробуем
  // догрузить. Основную проверку делает autoLoadMore по координатам сенсора.
  useEffect(() => {
    if (!listEndEl || typeof IntersectionObserver === 'undefined') return
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((entry) => entry.isIntersecting)) autoLoadMore()
    }, { rootMargin: '300px 0px' })
    observer.observe(listEndEl)
    return () => observer.disconnect()
  }, [listEndEl, autoLoadMore])

  // Если после добавления страницы или удаления строк сенсор всё ещё виден,
  // догружаем дальше. Срабатывает и при возврате из письма в список.
  useEffect(() => {
    const id = window.requestAnimationFrame(() => autoLoadMore())
    return () => window.cancelAnimationFrame(id)
  }, [messages.length, loadingMore, loadingList, hasMore, searching, autoLoadMore, navLevel, listEndEl, autoLoadTick])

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

  return {
    messages,
    setMessages,
    searchResults,
    setSearchResults,
    selectedIds,
    setSelectedIds,
    hasMore,
    loadingList,
    loadingListRef,
    loadingMore,
    autoLoadFailed,
    listEndEl,
    setListEndEl,
    loadPage,
    loadMore,
    refreshSearch,
    displayedMessages,
    searching,
    listMessages,
    toggleSelect,
    toggleSelectAll,
    markRemovedPending,
    clearRemovedPending,
    bumpEpoch,
    notifyActionDone,
    listRefreshPendingRef
  }
}
