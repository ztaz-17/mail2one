import { useEffect, useRef } from 'react'
import { useI18n } from '../../i18n'
import { Icon } from '../../components/icons'
import { useAppShell } from '../../components/layout/AppShell'
import type { Account, Folder, MessageSummary, SyncStatus } from '../../lib/api'
import { formatListDate } from '../../lib/format'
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
  sync: SyncStatus
  busy: boolean
  query: string
  loading: boolean
  hasMore: boolean
  emptyTitle: string
  emptyHint: string
  onQueryChange: (query: string) => void
  onRefresh: () => void
  onCompose: () => void
  folderBulk: boolean
  canEmptyFolder: boolean
  onMarkAllRead: () => void
  onEmptyFolder: () => void
  onSelect: (id: number) => void
  onToggleStar: (message: MessageSummary) => void
  onToggleSeen: (message: MessageSummary) => void
  onDelete: (message: MessageSummary) => void
  onToggleSelect: (id: number) => void
  onToggleAll: () => void
  onBulkAction: (action: string, folderId?: number) => void
  onLoadMore: () => void
}

function SelectAllCheckbox({ checked, indeterminate, onChange, label }: {
  checked: boolean
  indeterminate: boolean
  onChange: () => void
  label: string
}) {
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = indeterminate
  }, [indeterminate])
  return (
    <input
      ref={ref}
      type="checkbox"
      className="row-check list-check"
      checked={checked}
      onChange={onChange}
      aria-label={label}
    />
  )
}

/**
 * Панель списка: заголовок, поиск, выбор писем и действия.
 *
 * Список плоский и без виртуализации: страницы грузятся только кнопкой
 * «Показать ещё», поэтому высоты строк и прокрутка не пересчитываются на лету.
 * Это сознательно проще прежней виртуализации, которая дёргала список при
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
  sync,
  busy,
  query,
  loading,
  hasMore,
  emptyTitle,
  emptyHint,
  onQueryChange,
  onRefresh,
  onCompose,
  folderBulk,
  canEmptyFolder,
  onMarkAllRead,
  onEmptyFolder,
  onSelect,
  onToggleStar,
  onToggleSeen,
  onDelete,
  onToggleSelect,
  onToggleAll,
  onBulkAction,
  onLoadMore
}: MessageListProps) {
  const { t, locale } = useI18n()
  const { templates } = useTheme()
  const { openSidebar } = useAppShell()
  const inputRef = useRef<HTMLInputElement>(null)
  const allSelected = messages.length > 0 && selectedIds.size === messages.length
  const selectedCount = selectedIds.size
  const hasSelection = selectedCount > 0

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

  const rows = messages.map((message) => (
    <MessageRow
      key={message.id}
      message={message}
      account={accounts.get(message.account_id)}
      selected={selectedId === message.id}
      checked={selectedIds.has(message.id)}
      onSelect={onSelect}
      onToggleSelect={onToggleSelect}
      onToggleStar={onToggleStar}
      onToggleSeen={onToggleSeen}
      onDelete={onDelete}
    />
  ))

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
    const more = hasMore ? (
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
      selectedText: t('bulk.selected', { count: selectedCount }),
      folderBulk,
      canEmptyFolder,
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
          compose: () => onCompose(),
          toggleAll: () => onToggleAll(),
          markRead: () => onBulkAction('mark_read'),
          markUnread: () => onBulkAction('mark_unread'),
          star: () => onBulkAction('star'),
          unstar: () => onBulkAction('unstar'),
          trash: () => onBulkAction('trash'),
          bulkMove: (_event, arg) => onBulkAction('move', Number(arg)),
          markAllRead: () => onMarkAllRead(),
          emptyFolder: () => onEmptyFolder(),
          refresh: () => onRefresh()
        }}
        slots={{ rows: <>{rows}</>, empty, more }}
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
          <button
            type="button"
            className="compose-button compose-mobile"
            onClick={onCompose}
            aria-label={t('actions.compose')}
          >
            <Icon name="compose" size={17} />
          </button>
        </div>
        <div className="list-toolbar">
          <SelectAllCheckbox
            checked={allSelected}
            indeterminate={hasSelection && !allSelected}
            onChange={onToggleAll}
            label={t('bulk.select_all')}
          />
          {hasSelection ? <span className="list-toolbar-count">{t('bulk.selected', { count: selectedCount })}</span> : null}
          <div className="list-toolbar-actions">
            {folderBulk ? (
              <button type="button" className="icon-button" title={t('bulk.mark_all_read')} onClick={onMarkAllRead}>
                <Icon name="check" size={15} />
              </button>
            ) : null}
            {canEmptyFolder ? (
              <button type="button" className="icon-button row-action-danger" title={t('bulk.empty_folder')} onClick={onEmptyFolder}>
                <Icon name="trash" size={15} />
              </button>
            ) : null}
            <button type="button" className="icon-button" title={t('actions.mark_read')} disabled={!hasSelection} onClick={() => onBulkAction('mark_read')}>
              <Icon name="inbox" size={15} />
            </button>
            <button type="button" className="icon-button" title={t('actions.mark_unread')} disabled={!hasSelection} onClick={() => onBulkAction('mark_unread')}>
              <Icon name="circle" size={15} />
            </button>
            <button type="button" className="icon-button" title={t('actions.star')} disabled={!hasSelection} onClick={() => onBulkAction('star')}>
              <Icon name="star" size={15} />
            </button>
            <button type="button" className="icon-button" title={t('actions.unstar')} disabled={!hasSelection} onClick={() => onBulkAction('unstar')}>
              <Icon name="star" size={15} filled />
            </button>
            <details className={'bulk-move' + (hasSelection ? '' : ' is-disabled')}>
              <summary className="icon-button" title={t('bulk.move')} aria-label={t('bulk.move')} aria-disabled={!hasSelection}>
                <Icon name="folder" size={15} />
              </summary>
              <div className="label-picker-list">
                {folders.map((folder) => (
                  <button
                    key={folder.id}
                    type="button"
                    className="label-picker-item"
                    onClick={() => onBulkAction('move', folder.id)}
                  >
                    <Icon name="folder" size={14} />
                    <span>{folder.name}</span>
                  </button>
                ))}
              </div>
            </details>
            <button type="button" className="icon-button" title={t('actions.delete')} disabled={!hasSelection} onClick={() => onBulkAction('trash')}>
              <Icon name="trash" size={15} />
            </button>
          </div>
          <span className={'sync-state' + (sync.last_error ? ' is-error' : busy || sync.running ? ' is-busy' : '')} title={statusText} role="status" aria-label={statusText}>
            <span className="sync-dot" />
          </span>
          <button type="button" className="icon-button list-refresh" onClick={onRefresh} disabled={busy} title={t('actions.refresh')}>
            <Icon name="refresh" size={16} className={busy ? 'spin' : undefined} />
          </button>
        </div>
      </header>
      {messages.length === 0 ? (
        <div className="mail-empty">
          <span className="mail-empty-icon" aria-hidden="true">
            <Icon name="inbox" size={24} />
          </span>
          <p className="mail-empty-title">{loading ? t('common.loading') : emptyTitle}</p>
          {loading ? null : <p className="mail-empty-hint">{emptyHint}</p>}
        </div>
      ) : (
        <ul className="mail-list" role="list">
          {rows}
        </ul>
      )}
      {hasMore ? (
        <div className="mail-list-more">
          <button type="button" className="ghost-button" onClick={onLoadMore} disabled={loading}>
            {loading ? t('common.loading') : t('actions.load_more')}
          </button>
        </div>
      ) : null}
    </section>
  )
}
