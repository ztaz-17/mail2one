import { useEffect, useRef } from 'react'
import { useI18n } from '../../i18n'
import { useIsMobileViewport } from '../../lib/viewport'
import { Icon } from '../../components/icons'
import { useAppShell } from '../../components/layout/AppShell'
import type { Account, Folder, Label, MessageSummary, SyncStatus } from '../../lib/api'
import { formatListDate } from '../../lib/format'
import { MessageRow } from './MessageRow'
import { MessageListBulkActions } from './MessageListBulkActions'
import { useBulkActions } from './useBulkActions'
import { useListLongPressSelection } from './useListLongPressSelection'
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
  draftsFolder: boolean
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
  draftsFolder,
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
  useListLongPressSelection(onToggleSelect)
  const bulk = useBulkActions({
    messages,
    selectedIds,
    labels,
    folders,
    accounts,
    junkFolder,
    draftsFolder,
    title,
    onBulkAction
  })
  const {
    allSelected,
    hasSelection,
    selectedText,
    selectLabel,
    selectTitle,
    deleteTitle,
    selectBoxClass,
    replyTitle,
    replyIcon,
    isDrafts,
    notSingleSelection,
    readAction,
    readTitle,
    readIcon,
    favAction,
    favTitle,
    favFilled,
    labelTitle,
    labelOpen,
    labelItems,
    labelsEmpty,
    spamAction,
    spamTitle,
    spamIcon,
    moveOpen,
    moveGroups,
    toggleLabels,
    chooseLabel,
    toggleMove,
    moveTo
  } = bulk
  const bulkActions = <MessageListBulkActions bulk={bulk} onBulkAction={onBulkAction} onReply={onReply} />

  let statusText = t('sync.never')
  if (sync.last_error) statusText = t('sync.failed', { error: sync.last_error })
  else if (busy || sync.running) statusText = t('sync.running', { progress: sync.progress || t('common.loading') })
  else if (sync.last_at && !sync.last_at.startsWith('0001')) statusText = t('sync.idle', { time: formatListDate(sync.last_at, locale) })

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
      replyIcon,
      isDrafts,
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
          toggleLabels: () => toggleLabels(),
          chooseLabel: (_event, arg) => chooseLabel(Number(arg)),
          toggleSpam: () => onBulkAction(spamAction),
          toggleMove: () => toggleMove(),
          moveTo: (_event, arg) => moveTo(Number(arg)),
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
