import { useEffect, useRef } from 'react'
import { useI18n } from '../../i18n'
import { Icon } from '../../components/icons'
import type { Account, Folder, MessageSummary } from '../../lib/api'
import { MessageRow } from './MessageRow'

interface MessageListProps {
  title: string
  messages: MessageSummary[]
  total: number
  selectedId: number | null
  selectedIds: ReadonlySet<number>
  accounts: ReadonlyMap<number, Account>
  folders: Folder[]
  loading: boolean
  hasMore: boolean
  emptyTitle: string
  emptyHint: string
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
      className="row-check"
      checked={checked}
      onChange={onChange}
      aria-label={label}
    />
  )
}

/** Панель списка: заголовок со счётчиком, выбор писем и массовые действия. */
export function MessageList({
  title,
  messages,
  total,
  selectedId,
  selectedIds,
  accounts,
  folders,
  loading,
  hasMore,
  emptyTitle,
  emptyHint,
  onSelect,
  onToggleStar,
  onToggleSeen,
  onDelete,
  onToggleSelect,
  onToggleAll,
  onBulkAction,
  onLoadMore
}: MessageListProps) {
  const { t } = useI18n()
  const allSelected = messages.length > 0 && selectedIds.size === messages.length
  const selectedCount = selectedIds.size

  return (
    <section className="mail-list-pane" aria-label={title}>
      <header className="list-head">
        <span className="list-select">
          <SelectAllCheckbox
            checked={allSelected}
            indeterminate={selectedCount > 0 && !allSelected}
            onChange={onToggleAll}
            label={t('bulk.select_all')}
          />
        </span>
        <h1 className="mail-title">{title}</h1>
        <span className="mail-count">{total}</span>
      </header>
      {selectedCount > 0 ? (
        <div className="bulk-bar">
          <span className="bulk-count">{t('bulk.selected', { count: selectedCount })}</span>
          <div className="bulk-actions">
            <button type="button" className="icon-button" title={t('actions.mark_read')} onClick={() => onBulkAction('mark_read')}>
              <Icon name="inbox" size={15} />
            </button>
            <button type="button" className="icon-button" title={t('actions.mark_unread')} onClick={() => onBulkAction('mark_unread')}>
              <Icon name="circle" size={15} />
            </button>
            <button type="button" className="icon-button" title={t('actions.star')} onClick={() => onBulkAction('star')}>
              <Icon name="star" size={15} />
            </button>
            <button type="button" className="icon-button" title={t('actions.unstar')} onClick={() => onBulkAction('unstar')}>
              <Icon name="star" size={15} filled />
            </button>
            <details className="bulk-move">
              <summary className="icon-button" title={t('bulk.move')} aria-label={t('bulk.move')}>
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
            <button type="button" className="icon-button" title={t('actions.delete')} onClick={() => onBulkAction('trash')}>
              <Icon name="trash" size={15} />
            </button>
            <button type="button" className="ghost-button bulk-clear" onClick={() => selectedIds.forEach((id) => onToggleSelect(id))}>
              {t('bulk.clear')}
            </button>
          </div>
        </div>
      ) : null}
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
          {messages.map((message) => (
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
          ))}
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
