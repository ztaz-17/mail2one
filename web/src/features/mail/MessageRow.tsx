import { formatListDate, initials } from '../../lib/format'
import { useI18n } from '../../i18n'
import { Icon } from '../../components/icons'
import type { MailAccount, MailMessage } from './types'

interface MessageRowProps {
  message: MailMessage
  account: MailAccount
  selected: boolean
  onSelect: (id: string) => void
  onToggleStar: (id: string) => void
}

/** Строка списка: ящик, отправитель, тема, начало текста, время и звезда. */
export function MessageRow({ message, account, selected, onSelect, onToggleStar }: MessageRowProps) {
  const { t, locale } = useI18n()
  const time = formatListDate(message.at, locale)
  const starLabel = message.starred ? t('mail.row.unstar') : t('mail.row.star')
  const rowLabel = `${message.unread ? t('mail.row.unread') + ' · ' : ''}${message.subject} — ${message.fromName}`

  return (
    <li
      className={
        'mail-row' +
        (message.unread ? ' is-unread' : '') +
        (selected ? ' is-selected' : '')
      }
    >
      <button
        type="button"
        className="mail-row-main"
        aria-label={rowLabel}
        onClick={() => onSelect(message.id)}
      >
        <span className={'mail-avatar ' + account.colorClass} aria-hidden="true">
          {initials(message.fromName)}
        </span>
        <span className="mail-body">
          <span className="mail-top">
            <span className="unread-dot" aria-hidden="true" />
            <span className="mail-from">{message.fromName}</span>
            {message.hasAttachment ? (
              <span className="mail-attachment" title={t('mail.row.attachment')}>
                <Icon name="paperclip" size={14} />
              </span>
            ) : null}
            <span className="mail-time">{time}</span>
          </span>
          <span className="mail-subject">{message.subject}</span>
          <span className="mail-snippet">{message.snippet}</span>
        </span>
      </button>
      <button
        type="button"
        className={'mail-star' + (message.starred ? ' is-on' : '')}
        aria-pressed={message.starred}
        aria-label={starLabel}
        title={starLabel}
        onClick={() => onToggleStar(message.id)}
      >
        <Icon name="star" size={16} filled={message.starred} />
      </button>
    </li>
  )
}
