import { useI18n } from '../../i18n'
import { Icon } from '../../components/icons'
import { MessageRow } from './MessageRow'
import type { MailAccount, MailMessage } from './types'
import '../../styles/mail.css'

interface MailListProps {
  title: string
  messages: MailMessage[]
  accounts: ReadonlyMap<string, MailAccount>
  selectedId: string | null
  emptyTitle: string
  emptyHint: string
  onSelect: (id: string) => void
  onToggleStar: (id: string) => void
}

/** Панель списка: заголовок с количеством и честная пометка демо-данных. */
export function MailList({
  title,
  messages,
  accounts,
  selectedId,
  emptyTitle,
  emptyHint,
  onSelect,
  onToggleStar
}: MailListProps) {
  const { t } = useI18n()

  return (
    <section className="mail-content" aria-label={t('mail.list.label')}>
      <header className="mail-header">
        <h1 className="mail-title">{title}</h1>
        <span className="mail-count" aria-label={t('mail.list.count_aria', { count: messages.length })}>
          {messages.length}
        </span>
        <span className="demo-badge" title={t('mail.list.demo_hint')}>
          {t('mail.list.demo')}
        </span>
      </header>

      {messages.length === 0 ? (
        <div className="mail-empty">
          <span className="mail-empty-icon" aria-hidden="true">
            <Icon name="inbox" size={24} />
          </span>
          <p className="mail-empty-title">{emptyTitle}</p>
          <p className="mail-empty-hint">{emptyHint}</p>
        </div>
      ) : (
        <ul className="mail-list" role="list" aria-label={t('mail.list.label')}>
          {messages.map((message) => {
            const account = accounts.get(message.accountId)
            if (!account) return null
            return (
              <MessageRow
                key={message.id}
                message={message}
                account={account}
                selected={selectedId === message.id}
                onSelect={onSelect}
                onToggleStar={onToggleStar}
              />
            )
          })}
        </ul>
      )}
    </section>
  )
}
