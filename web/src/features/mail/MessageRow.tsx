import { useI18n } from '../../i18n'
import { Icon } from '../../components/icons'
import type { MessageSummary } from '../../lib/api'
import { formatListDate } from '../../lib/format'

interface MessageRowProps {
  message: MessageSummary
  selected: boolean
  onSelect: (id: number) => void
}

function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  if (parts.length === 0) return '?'
  return parts.slice(0, 2).map((part) => part[0] ?? '').join('').toUpperCase()
}

/** Строка письма: отправитель, тема, начало текста, метки и звёздочка. */
export function MessageRow({ message, selected, onSelect }: MessageRowProps) {
  const { t, locale } = useI18n()
  const fromName = message.from_name || message.from_addr || '—'
  const time = formatListDate(message.date, locale)
  const label = `${message.seen ? '' : t('list.unread') + ' '}${message.subject || t('list.no_subject')} — ${fromName}`

  return (
    <li className={'mail-row' + (message.seen ? '' : ' is-unread') + (selected ? ' is-selected' : '')}>
      <button type="button" className="mail-row-main" aria-label={label} onClick={() => onSelect(message.id)}>
        <span className="mail-avatar account-mail" aria-hidden="true">{initials(fromName)}</span>
        <span className="mail-body">
          <span className="mail-top">
            <span className="unread-dot" aria-hidden="true" />
            <span className="mail-from">{fromName}</span>
            {message.has_attach ? (
              <span className="mail-attachment" title={t('read.attachments')}>
                <Icon name="paperclip" size={14} />
              </span>
            ) : null}
            {message.labels.length > 0 ? (
              <span className="mail-labels">
                {message.labels.map((item) => (
                  <span key={item.id} className={'label-dot color-' + item.color} title={item.name} />
                ))}
              </span>
            ) : null}
            {message.flagged ? (
              <span className="mail-starred" title={t('actions.star')}>
                <Icon name="star" size={13} filled />
              </span>
            ) : null}
            <span className="mail-time">{time}</span>
          </span>
          <span className="mail-subject">{message.subject || t('list.no_subject')}</span>
          <span className="mail-snippet">{message.snippet}</span>
        </span>
      </button>
    </li>
  )
}
