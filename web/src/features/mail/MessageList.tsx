import { useI18n } from '../../i18n'
import { Icon } from '../../components/icons'
import type { MessageSummary } from '../../lib/api'
import { MessageRow } from './MessageRow'

interface MessageListProps {
  messages: MessageSummary[]
  selectedId: number | null
  loading: boolean
  hasMore: boolean
  emptyTitle: string
  emptyHint: string
  onSelect: (id: number) => void
  onLoadMore: () => void
}

/** Панель списка писем выбранной папки. */
export function MessageList({
  messages,
  selectedId,
  loading,
  hasMore,
  emptyTitle,
  emptyHint,
  onSelect,
  onLoadMore
}: MessageListProps) {
  const { t } = useI18n()

  return (
    <section className="mail-list-pane" aria-label={t('search.label')}>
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
              selected={selectedId === message.id}
              onSelect={onSelect}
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
