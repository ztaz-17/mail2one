import { useTheme } from '../../theme'
import { ThemeTemplate } from '../../theme/Template'
import { useI18n } from '../../i18n'
import { labelDisplayName } from '../../lib/labels'
import { labelColorProps } from '../../lib/colors'
import { Icon } from '../../components/icons'
import type { Account, MessageSummary } from '../../lib/api'
import { formatRelativeDate } from '../../lib/format'

interface MessageRowProps {
  message: MessageSummary
  account: Account | undefined
  selected: boolean
  checked: boolean
  onSelect: (id: number) => void
  onToggleSelect: (id: number) => void
  onToggleStar: (message: MessageSummary) => void
  onToggleSeen: (message: MessageSummary) => void
  onDelete: (message: MessageSummary) => void
}

/** Строка в духе прототипа: полоски меток, отправитель, тема, ящик, время, быстрые действия. */
export function MessageRow({
  message,
  account,
  selected,
  checked,
  onSelect,
  onToggleSelect,
  onToggleStar,
  onToggleSeen,
  onDelete
}: MessageRowProps) {
  const { t, locale } = useI18n()
  const { templates } = useTheme()
  const fromName = message.from_name || message.from_addr || t('list.no_subject')
  const time = formatRelativeDate(message.date, locale)
  const label = `${message.seen ? '' : t('list.unread') + ' '}${message.subject || t('list.no_subject')} — ${fromName}`

  if (templates['message-row']) {
    const rowClass = [
      message.seen ? '' : 'is-unread',
      selected ? 'is-selected' : '',
      checked ? 'is-checked' : ''
    ].filter(Boolean).join(' ')
    const data = {
      id: message.id,
      rowClass,
      checked,
      fromName,
      fromAddr: message.from_addr ? '<' + message.from_addr + '>' : '',
      subject: message.subject || t('list.no_subject'),
      snippet: message.snippet,
      accountEmail: account?.email ?? '',
      unread: !message.seen,
      time,
      hasAttach: message.has_attach,
      flagged: message.flagged,
      starFilled: message.flagged,
      accountColor: account?.color || 'var(--color-primary)',
      threadCount: message.thread_count && message.thread_count > 1 ? message.thread_count : 0,
      threadLabel: message.thread_count && message.thread_count > 1 ? t('list.thread_count', { count: message.thread_count }) : '',
      labels: message.labels.map((item) => {
        const color = labelColorProps(item.color)
        return { id: item.id, name: labelDisplayName(item, t), colorClass: color.className, colorStyle: color.style }
      }),
      starIcon: 'star',
      starClass: message.flagged ? 'is-on' : '',
      starTitle: message.flagged ? t('actions.unstar') : t('actions.star'),
      seenIcon: message.seen ? 'mail' : 'mail-open',
      seenTitle: message.seen ? t('actions.mark_unread') : t('actions.mark_read'),
      deleteTitle: t('actions.delete')
    }
    const actions = {
      select: () => onSelect(message.id),
      toggleSelect: (event?: { stopPropagation?: () => void }) => {
        event?.stopPropagation?.()
        onToggleSelect(message.id)
      },
      toggleStar: (event?: { stopPropagation?: () => void }) => {
        event?.stopPropagation?.()
        onToggleStar(message)
      },
      toggleSeen: (event?: { stopPropagation?: () => void }) => {
        event?.stopPropagation?.()
        onToggleSeen(message)
      },
      delete: () => onDelete(message)
    }
    return <ThemeTemplate html={templates['message-row']} t={t} data={data} actions={actions} />
  }

  return (
    <li data-message-id={message.id} className={'mail-row' + (message.seen ? '' : ' is-unread') + (selected ? ' is-selected' : '') + (checked ? ' is-checked' : '')}>
      <input
        type="checkbox"
        className="row-check"
        checked={checked}
        onChange={() => onToggleSelect(message.id)}
        onClick={(event) => event.stopPropagation()}
        aria-label={label}
      />
      <span className="row-bars" aria-hidden="true">
        {message.labels.map((item) => {
          const color = labelColorProps(item.color)
          return <span key={item.id} className={'row-bar ' + color.className} style={color.style} title={item.name} />
        })}
      </span>
      <button type="button" className="row-main" aria-label={label} onClick={() => onSelect(message.id)}>
        <span className="row-dot" aria-hidden="true" />
        <span className="row-content">
          <span className="row-line">
            <span className="row-from">{fromName}</span>
            {message.from_addr ? <span className="row-addr">&lt;{message.from_addr}&gt;</span> : null}
            {message.has_attach ? (
              <span className="row-attach" title={t('read.attachments')}>
                <Icon name="paperclip" size={13} />
              </span>
            ) : null}
            {message.thread_count && message.thread_count > 1 ? (
              <span className="row-thread" title={t('list.thread_count', { count: message.thread_count })}>
                {message.thread_count}
              </span>
            ) : null}
            {message.labels.slice(0, 2).map((item) => {
              const color = labelColorProps(item.color)
              return (
                <span className={'row-label ' + color.className} style={color.style} key={item.id} title={labelDisplayName(item, t)}>
                  {labelDisplayName(item, t)}
                </span>
              )
            })}
          </span>
          <span className="row-subject">{message.subject || t('list.no_subject')}</span>
          <span className="row-snippet">{message.snippet}</span>
        </span>
      </button>
      <span className="row-side">
        <span className="row-account" style={{ color: account?.color || 'var(--color-primary)' }}>{account?.email ?? ''}</span>
        <span className="row-time">{time}</span>
        <span className="row-actions">
          <button
            type="button"
            className={'row-action' + (message.flagged ? ' is-on' : '')}
            aria-label={message.flagged ? t('actions.unstar') : t('actions.star')}
            title={message.flagged ? t('actions.unstar') : t('actions.star')}
            onClick={(event) => {
              event.stopPropagation()
              onToggleStar(message)
            }}
          >
            <Icon name="star" size={15} filled={message.flagged} />
          </button>
          <button
            type="button"
            className="row-action"
            aria-label={message.seen ? t('actions.mark_unread') : t('actions.mark_read')}
            title={message.seen ? t('actions.mark_unread') : t('actions.mark_read')}
            onClick={(event) => {
              event.stopPropagation()
              onToggleSeen(message)
            }}
          >
            <Icon name={message.seen ? 'mail' : 'mail-open'} size={15} />
          </button>
          <button
            type="button"
            className="row-action row-action-danger"
            aria-label={t('actions.delete')}
            title={t('actions.delete')}
            onClick={(event) => {
              event.stopPropagation()
              onDelete(message)
            }}
          >
            <Icon name="trash" size={15} />
          </button>
        </span>
      </span>
    </li>
  )
}
