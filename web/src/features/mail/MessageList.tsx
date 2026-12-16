import { useEffect, useRef, useState } from 'react'
import { useI18n } from '../../i18n'
import { isMobileViewport, useIsMobileViewport } from '../../lib/viewport'
import { Icon } from '../../components/icons'
import type { IconName } from '../../components/icons'
import { useAppShell } from '../../components/layout/AppShell'
import type { Account, Folder, Label, MessageSummary, SyncStatus } from '../../lib/api'
import { formatListDate } from '../../lib/format'
import { labelDisplayName, userLabels } from '../../lib/labels'
import { labelColorProps } from '../../lib/colors'
import { groupFoldersByAccount } from '../../lib/folders'
import { MessageRow } from './MessageRow'
import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'

interface MessageListProps {
  title: string
  messages: MessageSummary[]
  total: number
  selectedId: number | null
  selectedIds: ReadonlySet<number>
  accounts: ReadonlyMap<number, Account>
  folders: Folder[]
  labels: Label[]
  sync: SyncStatus
  busy: boolean
  query: string
  loading: boolean
  // Показывать ли кнопку «Показать ещё». Обычно список грузится сам,
  // кнопка нужна только как запасной вариант после ошибки автозагрузки.
  showMore: boolean
  emptyTitle: string
  emptyHint: string
  onQueryChange: (query: string) => void
  onRefresh: () => void
  folderBulk: boolean
  onMarkAllRead: () => void
  onSelect: (id: number) => void
  onToggleStar: (message: MessageSummary) => void
  onToggleSeen: (message: MessageSummary) => void
  onDelete: (message: MessageSummary) => void
  onToggleSelect: (id: number) => void
  onToggleAll: () => void
  junkFolder: boolean
  onBulkAction: (action: string, folderId?: number) => void
  onReply: () => void
  onLoadMore: () => void
  /** Сенсор в конце списка для автоподгрузки; не зависит от вёрстки темы. */
  endRef?: (element: HTMLElement | null) => void
}

/**
 * Панель списка: заголовок, поиск, выбор писем и действия.
 *
 * Список плоский и без виртуализации: следующая страница грузится сама по
 * сенсору в конце списка, кнопка «Показать ещё» осталась запасным повтором
 * после ошибки. Высоты строк и прокрутка не пересчитываются на лету; это
 * сознательно проще прежней виртуализации, которая дёргала список при
 * подгрузке и ломала выбор.
 */
export function MessageList({
  title,
  messages,
  total,
  selectedId,
  selectedIds,
  accounts,
  folders,
  labels,
  sync,
  busy,
  query,
  loading,
  showMore,
  emptyTitle,
  emptyHint,
  onQueryChange,
  onRefresh,
  folderBulk,
  onMarkAllRead,
  onSelect,
  onToggleStar,
  onToggleSeen,
  onDelete,
  onToggleSelect,
  onToggleAll,
  junkFolder,
  onBulkAction,
  onReply,
  onLoadMore,
  endRef
}: MessageListProps) {
  const { t, locale } = useI18n()
  const { templates } = useTheme()
  const { openSidebar } = useAppShell()
  const mobile = useIsMobileViewport()
  const inputRef = useRef<HTMLInputElement>(null)
  const toggleSelectRef = useRef(onToggleSelect)
  toggleSelectRef.current = onToggleSelect
  const [moveOpen, setMoveOpen] = useState(false)
  const [labelOpen, setLabelOpen] = useState(false)
  const allSelected = messages.length > 0 && selectedIds.size === messages.length
  const selectedCount = selectedIds.size
  const hasSelection = selectedCount > 0
  const selectedMessages = hasSelection ? messages.filter((item) => selectedIds.has(item.id)) : []
  useEffect(() => {
    if (!hasSelection) {
      setLabelOpen(false)
      setMoveOpen(false)
    }
  }, [hasSelection])
  const selectedText = t('bulk.selected', { count: selectedCount })
  // Одна кнопка удаления: правило «в Корзину или навсегда» решает бэкенд по
  // роли папки каждого письма.
  const deleteTitle = t('actions.delete')
  // Состояния выбора: «Выбрать все» → «Выбрано: N». Клик при пустом или
  // частичном выборе выбирает все загруженные письма; когда выбраны все
  // (галочка стоит), клик снимает выбор. Частичный выбор показываем
  // прочерком в галочке.
  const selectLabel = hasSelection ? selectedText : t('bulk.select_all')
  const selectTitle = allSelected ? t('bulk.clear') : t('bulk.select_all')
  const selectBoxClass = allSelected ? 'is-checked' : hasSelection ? 'is-partial' : ''
  const hasUnreadSelected = selectedMessages.some((item) => !item.seen)
  const hasUnflaggedSelected = selectedMessages.some((item) => !item.flagged)
  const readAction = hasUnreadSelected ? 'mark_read' : 'mark_unread'
  const readTitle = t(hasSelection && !hasUnreadSelected ? 'actions.mark_unread' : 'actions.mark_read')
  // Иконка показывает действие: открытый конверт — пометить прочитанным,
  // закрытый — пометить непрочитанным.
  const readIcon: IconName = hasSelection && !hasUnreadSelected ? 'mail' : 'mail-open'
  const favAction = hasUnflaggedSelected ? 'star' : 'unstar'
  const favTitle = t(hasSelection && !hasUnflaggedSelected ? 'actions.unstar' : 'actions.star')
  // Звезда показывает действие: жёлтая залитая — добавить в избранное,
  // пустая — убрать из избранного.
  const favFilled = hasSelection && hasUnflaggedSelected
  const replyTitle = t('read.reply')
  const notSingleSelection = selectedCount !== 1
  const labelTitle = t('bulk.labels')
  const spamAction = junkFolder ? 'not_spam' : 'spam'
  const spamTitle = t(junkFolder ? 'actions.not_spam' : 'actions.spam')
  const spamIcon: IconName = junkFolder ? 'inbox' : 'alert'
  const moveGroups = groupFoldersByAccount(Array.from(accounts.values()), folders, t)
  const allSelectedHaveLabel = (labelID: number) =>
    selectedCount > 0 && selectedMessages.every((message) => message.labels.some((label) => label.id === labelID))
  // Служебные метки (ожидание/ошибка отправки) в массовом выборе не нужны:
  // это состояния черновиков, а не пользовательские метки.
  const pickerLabels = userLabels(labels)
  const labelItems = pickerLabels.map((label) => {
    const color = labelColorProps(label.color)
    return {
      id: label.id,
      name: labelDisplayName(label, t),
      colorClass: color.className,
      colorStyle: color.style,
      checked: allSelectedHaveLabel(label.id)
    }
  })
  const labelsEmpty = labelItems.length === 0

  // Меню перемещения и меток закрываются по клику вне, Escape, смене папки,
  // изменению выбора и после действия.
  useEffect(() => {
    setMoveOpen(false)
    setLabelOpen(false)
  }, [selectedIds, title])

  useEffect(() => {
    if (!moveOpen) return
    const onPointer = (event: PointerEvent) => {
      // Меню два: в шапке (десктоп) и в липкой панели (мобильный).
      // Проверяем именно то, внутри которого оказался клик, иначе первый
      // скрытый элемент закрывает видимое меню до click и тап уходит в строку.
      const target = event.target instanceof Element ? event.target : null
      if (!target?.closest('[data-menu="move"]')) setMoveOpen(false)
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      event.stopPropagation()
      setMoveOpen(false)
    }
    document.addEventListener('pointerdown', onPointer, true)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onPointer, true)
      document.removeEventListener('keydown', onKey)
    }
  }, [moveOpen])

  useEffect(() => {
    if (!labelOpen) return
    const onPointer = (event: PointerEvent) => {
      const target = event.target instanceof Element ? event.target : null
      if (!target?.closest('[data-menu="labels"]')) setLabelOpen(false)
    }
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      event.stopPropagation()
      setLabelOpen(false)
    }
    document.addEventListener('pointerdown', onPointer, true)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('pointerdown', onPointer, true)
      document.removeEventListener('keydown', onKey)
    }
  }, [labelOpen])

  let statusText = t('sync.never')
  if (sync.last_error) statusText = t('sync.failed', { error: sync.last_error })
  else if (busy || sync.running) statusText = t('sync.running', { progress: sync.progress || t('common.loading') })
  else if (sync.last_at && !sync.last_at.startsWith('0001')) statusText = t('sync.idle', { time: formatListDate(sync.last_at, locale) })

  // Долгое нажатие на строку на мобильном выбирает письмо, а не текст.
  // Пока выделение не начато, обычный тап открывает письмо; как только
  // выделение есть, тап по строке переключает выбор.
  useEffect(() => {
    const LONG_PRESS_MS = 450
    let timer: number | undefined
    let pressRow: HTMLElement | null = null
    let startX = 0
    let startY = 0
    let lastPointerType = ''
    let suppressClick = false
    let suppressTimer: number | undefined

    const stopPress = () => {
      if (timer !== undefined) {
        window.clearTimeout(timer)
        timer = undefined
      }
      if (pressRow) {
        pressRow.classList.remove('is-pressing')
        pressRow = null
      }
    }

    const onPointerDown = (event: PointerEvent) => {
      lastPointerType = event.pointerType
      if (event.pointerType === 'mouse' || !isMobileViewport()) return
      const target = event.target instanceof Element ? event.target : null
      const row = target?.closest<HTMLElement>('.mail-row')
      if (!row || !row.closest('.mail-list-pane')) return
      if (target?.closest('.row-check, .row-star')) return
      stopPress()
      pressRow = row
      startX = event.clientX
      startY = event.clientY
      row.classList.add('is-pressing')
      timer = window.setTimeout(() => {
        timer = undefined
        const activeRow = pressRow
        pressRow = null
        activeRow?.classList.remove('is-pressing')
        const id = Number(activeRow?.getAttribute('data-message-id'))
        if (!activeRow || !Number.isFinite(id)) return
        lastPointerType = 'touch'
        suppressClick = true
        if (suppressTimer !== undefined) window.clearTimeout(suppressTimer)
        suppressTimer = window.setTimeout(() => { suppressClick = false }, 500)
        window.getSelection()?.removeAllRanges()
        toggleSelectRef.current(id)
      }, LONG_PRESS_MS)
    }

    const onPointerMove = (event: PointerEvent) => {
      if (!pressRow) return
      if (Math.abs(event.clientX - startX) > 10 || Math.abs(event.clientY - startY) > 10) stopPress()
    }

    const onPointerUp = () => stopPress()
    const onPointerCancel = () => stopPress()

    // После долгого нажатия браузер всё равно шлёт click: не даём ему открыть письмо.
    const onClickCapture = (event: MouseEvent) => {
      if (!suppressClick) return
      const target = event.target instanceof Element ? event.target : null
      if (!target?.closest('.mail-row')) return
      event.preventDefault()
      event.stopPropagation()
      suppressClick = false
    }

    // На телефоне не показываем контекстное меню строки при долгом нажатии.
    const onContextMenu = (event: MouseEvent) => {
      if (!lastPointerType || lastPointerType === 'mouse' || !isMobileViewport()) return
      const target = event.target instanceof Element ? event.target : null
      if (target?.closest('.mail-row')) event.preventDefault()
    }

    document.addEventListener('pointerdown', onPointerDown, true)
    document.addEventListener('pointermove', onPointerMove, true)
    document.addEventListener('pointerup', onPointerUp, true)
    document.addEventListener('pointercancel', onPointerCancel, true)
    document.addEventListener('click', onClickCapture, true)
    document.addEventListener('contextmenu', onContextMenu, true)
    return () => {
      stopPress()
      if (suppressTimer !== undefined) window.clearTimeout(suppressTimer)
      document.removeEventListener('pointerdown', onPointerDown, true)
      document.removeEventListener('pointermove', onPointerMove, true)
      document.removeEventListener('pointerup', onPointerUp, true)
      document.removeEventListener('pointercancel', onPointerCancel, true)
      document.removeEventListener('click', onClickCapture, true)
      document.removeEventListener('contextmenu', onContextMenu, true)
    }
  }, [])

  // Выбранное письмо всегда видно в списке: клавиатура и переходы по
  // переписке не должны оставлять его за пределами прокрутки.
  useEffect(() => {
    if (selectedId === null) return
    const row = document.querySelector<HTMLElement>(
      '.mail-list [data-message-id="' + selectedId + '"]'
    )
    row?.scrollIntoView({ block: 'nearest' })
  }, [selectedId])

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null
      const inputType = (target as HTMLInputElement | null)?.type
      const typing = target && (
        target.isContentEditable ||
        target.tagName === 'TEXTAREA' ||
        (target.tagName === 'INPUT' && inputType !== 'checkbox' && inputType !== 'radio' && inputType !== 'button' && inputType !== 'submit')
      )
      if (event.key === '/' && !typing) {
        event.preventDefault()
        const input = document.querySelector<HTMLInputElement>('.list-search input')
        if (input) input.focus()
        else inputRef.current?.focus()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const selectRow = (id: number) => {
    if (mobile && hasSelection) {
      onToggleSelect(id)
      return
    }
    onSelect(id)
  }

  const rows = messages.map((message) => (
    <MessageRow
      key={message.id}
      message={message}
      account={accounts.get(message.account_id)}
      selected={selectedId === message.id}
      checked={selectedIds.has(message.id)}
      onSelect={selectRow}
      onToggleSelect={onToggleSelect}
      onToggleStar={onToggleStar}
      onToggleSeen={onToggleSeen}
      onDelete={onDelete}
    />
  ))
  const endSentinel = (
    <li
      ref={endRef}
      className="mail-list-end"
      aria-hidden="true"
      style={{ height: 1, listStyle: 'none', padding: 0, margin: 0 }}
    />
  )

  if (templates['message-list']) {
    const empty = messages.length === 0 ? (
      <div className="mail-empty">
        <span className="mail-empty-icon" aria-hidden="true">
          <Icon name="inbox" size={24} />
        </span>
        <p className="mail-empty-title">{loading ? t('common.loading') : emptyTitle}</p>
        {loading ? null : <p className="mail-empty-hint">{emptyHint}</p>}
      </div>
    ) : null
    const more = showMore ? (
      <div className="mail-list-more">
        <button type="button" className="ghost-button" onClick={onLoadMore} disabled={loading}>
          {loading ? t('common.loading') : t('actions.load_more')}
        </button>
      </div>
    ) : null
    const data = {
      title,
      total,
      query,
      allSelected,
      hasSelection,
      noSelection: !hasSelection,
      selectedText,
      selectLabel,
      selectTitle,
      deleteTitle,
      selectBoxClass,
      replyTitle,
      notSingleSelection,
      readTitle,
      readIcon,
      favTitle,
      favFilled,
      labelTitle,
      labelOpen,
      labelItems,
      labelsEmpty,
      spamTitle,
      spamIcon,
      moveOpen,
      moveGroups,
      folderBulk,
      busy,
      syncVisible: Boolean(sync.last_at) || Boolean(sync.last_error) || busy || sync.running,
      syncClass: sync.last_error ? 'is-error' : busy || sync.running ? 'is-busy' : '',
      refreshClass: busy ? 'spin' : '',
      moveClass: hasSelection ? '' : 'is-disabled',
      folders: folders.map((folder) => ({ id: folder.id, name: folder.name }))
    }
    return (
      <ThemeTemplate
        html={templates['message-list']}
        t={t}
        data={data}
        models={{ query: { value: query, onChange: onQueryChange } }}
        actions={{
          openSidebar: () => openSidebar(),
          toggleAll: () => onToggleAll(),
          toggleSelection: () => onToggleAll(),
          reply: () => onReply(),
          toggleRead: () => onBulkAction(readAction),
          toggleFavorite: () => onBulkAction(favAction),
          toggleLabels: () => {
            setMoveOpen(false)
            setLabelOpen((open) => !open)
          },
          chooseLabel: (_event, arg) => {
            const labelID = Number(arg)
            const label = labels.find((item) => item.id === labelID)
            if (!label) return
            const remove = allSelectedHaveLabel(labelID)
            setLabelOpen(false)
            onBulkAction(remove ? 'label_remove' : 'label_add', labelID)
          },
          toggleSpam: () => onBulkAction(spamAction),
          toggleMove: () => {
            setLabelOpen(false)
            setMoveOpen((open) => !open)
          },
          moveTo: (_event, arg) => {
            setMoveOpen(false)
            onBulkAction('move', Number(arg))
          },
          markRead: () => onBulkAction('mark_read'),
          markUnread: () => onBulkAction('mark_unread'),
          star: () => onBulkAction('star'),
          unstar: () => onBulkAction('unstar'),
          trash: () => onBulkAction('delete'),
          bulkMove: (_event, arg) => onBulkAction('move', Number(arg)),
          markAllRead: () => onMarkAllRead(),
          refresh: () => onRefresh()
        }}
        slots={{ rows: <>{rows}{endSentinel}</>, empty, more }}
      />
    )
  }

  const bulkActions = (
    <>

              <button
                type="button"
                className="icon-button"
                title={replyTitle}
                aria-label={replyTitle}
                disabled={notSingleSelection}
                onClick={onReply}
              >
                <Icon name="reply" size={16} />
              </button>
              <button
                type="button"
                className="icon-button"
                title={readTitle}
                aria-label={readTitle}
                disabled={!hasSelection}
                onClick={() => onBulkAction(readAction)}
              >
                <Icon name={readIcon} size={16} />
              </button>
              <button
                type="button"
                className="icon-button"
                title={favTitle}
                aria-label={favTitle}
                disabled={!hasSelection}
                onClick={() => onBulkAction(favAction)}
              >
                <Icon name="star" size={16} filled={favFilled} />
              </button>
              <div className="bulk-label" data-menu="labels">
                <button
                  type="button"
                  className="icon-button bulk-label-toggle"
                  title={labelTitle}
                  aria-label={labelTitle}
                  aria-expanded={labelOpen}
                  disabled={!hasSelection}
                  onClick={() => {
                    setMoveOpen(false)
                    setLabelOpen((open) => !open)
                  }}
                >
                  <Icon name="tag" size={16} />
                </button>
                {labelOpen ? (
                  <div className="bulk-label-menu">
                    {labelsEmpty ? (
                      <div className="bulk-label-empty">{t('labels.empty')}</div>
                    ) : (
                      labelItems.map((label) => (
                        <button
                          key={label.id}
                          type="button"
                          className={'bulk-label-item ' + label.colorClass + (label.checked ? ' is-checked' : '')}
                          style={label.colorStyle}
                          onClick={() => {
                            setLabelOpen(false)
                            onBulkAction(label.checked ? 'label_remove' : 'label_add', label.id)
                          }}
                        >
                          <span className="bulk-label-name">{label.name}</span>
                          {label.checked ? <Icon name="check" size={14} className="bulk-label-check" /> : null}
                        </button>
                      ))
                    )}
                  </div>
                ) : null}
              </div>
              <div className="bulk-move" data-menu="move">
                <button
                  type="button"
                  className="icon-button"
                  title={t('bulk.move')}
                  aria-label={t('bulk.move')}
                  aria-expanded={moveOpen}
                  disabled={!hasSelection}
                  onClick={() => setMoveOpen((open) => !open)}
                >
                  <Icon name="folder" size={16} />
                </button>
                {moveOpen ? (
                  <div className="bulk-move-menu">
                    {moveGroups.map((group) => (
                      <div key={group.account} className="bulk-move-group">
                        <div className="bulk-move-account">{group.account}</div>
                        {group.folders.map((folder) => (
                          <button
                            key={folder.id}
                            type="button"
                            className="label-picker-item"
                            onClick={() => {
                              setMoveOpen(false)
                              onBulkAction('move', folder.id)
                            }}
                          >
                            <Icon name="folder" size={14} />
                            <span>{folder.name}</span>
                          </button>
                        ))}
                      </div>
                    ))}
                  </div>
                ) : null}
              </div>
              <button
                type="button"
                className="icon-button"
                title={spamTitle}
                aria-label={spamTitle}
                disabled={!hasSelection}
                onClick={() => onBulkAction(spamAction)}
              >
                <Icon name={spamIcon} size={16} />
              </button>
              <button
                type="button"
                className="icon-button"
                title={deleteTitle}
                aria-label={deleteTitle}
                disabled={!hasSelection}
                onClick={() => onBulkAction('delete')}
              >
                <Icon name="trash" size={16} />
              </button>
    </>
  )

  return (
    <section className="mail-list-pane" aria-label={title}>
      <header className="list-pane-head">
        <button
          type="button"
          className="mobile-menu-button"
          aria-label={t('nav.mailbox')}
          onClick={openSidebar}
        >
          <Icon name="menu" size={18} />
        </button>
        <div className="list-title-row">
          <h1 className="mail-title">{title}</h1>
          <span className="mail-count">{total}</span>
          <label className="list-search">
            <Icon name="search" size={16} />
            <input
              ref={inputRef}
              type="search"
              value={query}
              onChange={(event) => onQueryChange(event.target.value)}
              placeholder={t('search.placeholder')}
              aria-label={t('search.label')}
              autoComplete="off"
              spellCheck={false}
            />
            <kbd className="search-shortcut" aria-hidden="true">/</kbd>
          </label>
        </div>
        <div className="list-toolbar">
          <button
            type="button"
            className="list-select"
            onClick={onToggleAll}
            title={selectTitle}
            aria-label={selectTitle}
            aria-pressed={hasSelection}
          >
            <span className={'row-check list-check' + (selectBoxClass ? ' ' + selectBoxClass : '')} aria-hidden="true" />
            <span className="list-select-label">{selectLabel}</span>
          </button>
          <div className="list-toolbar-actions list-toolbar-actions-desktop">{bulkActions}</div>
          <div className="list-toolbar-meta">
            <span className={'sync-state' + (sync.last_error ? ' is-error' : busy || sync.running ? ' is-busy' : '')} title={statusText} role="status" aria-label={statusText}>
              <span className="sync-dot" />
            </span>
            <button type="button" className="icon-button list-refresh" onClick={onRefresh} disabled={busy} title={t('actions.refresh')}>
              <Icon name="refresh" size={16} className={busy ? 'spin' : undefined} />
            </button>
          </div>
        </div>
      </header>
      {hasSelection ? (
        <div className="list-selection-bar">
          {bulkActions}
        </div>
      ) : null}
      {messages.length === 0 ? (
        <>
          <div className="mail-empty">
            <span className="mail-empty-icon" aria-hidden="true">
              <Icon name="inbox" size={24} />
            </span>
            <p className="mail-empty-title">{loading ? t('common.loading') : emptyTitle}</p>
            {loading ? null : <p className="mail-empty-hint">{emptyHint}</p>}
          </div>
          <div ref={endRef} className="mail-list-end" aria-hidden="true" style={{ height: 1 }} />
        </>
      ) : (
        <ul className="mail-list" role="list">
          {rows}
          {endSentinel}
        </ul>
      )}
      {showMore ? (
        <div className="mail-list-more">
          <button type="button" className="ghost-button" onClick={onLoadMore} disabled={loading}>
            {loading ? t('common.loading') : t('actions.load_more')}
          </button>
        </div>
      ) : null}
    </section>
  )
}
