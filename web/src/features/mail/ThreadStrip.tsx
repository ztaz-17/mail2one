import { useI18n } from '../../i18n'
import type { MessageSummary, ThreadNode } from '../../lib/api'
import { formatFullDate } from '../../lib/format'

export function countThreadMessages(nodes: ThreadNode[] | undefined): number {
  let count = 0
  const walk = (list: ThreadNode[]) => {
    for (const node of list) {
      count += 1
      walk(node.children ?? [])
    }
  }
  walk(nodes ?? [])
  return count
}

interface ThreadStripProps {
  nodes: ThreadNode[]
  currentId: number
  currentFolderId?: number
  onOpen: (id: number) => void
}

/** Плоский порядок писем переписки: корень, затем его ветки. */
function flattenThread(nodes: ThreadNode[]): MessageSummary[] {
  const out: MessageSummary[] = []
  const walk = (list: ThreadNode[]) => {
    for (const node of list) {
      out.push(node.message)
      walk(node.children ?? [])
    }
  }
  walk(nodes)
  return out
}

/**
 * Окно из 5 писем вокруг текущего:
 * - текущее первое: оно и 4 следующих;
 * - текущее последнее: 4 предыдущих и оно;
 * - в середине: 2 до, текущее, 2 после.
 */
export function threadWindow<T>(items: T[], currentIndex: number, max = 5): T[] {
  if (items.length <= max) return items
  if (currentIndex < 0) return items.slice(0, max)
  const start = Math.max(0, Math.min(currentIndex - Math.floor(max / 2), items.length - max))
  return items.slice(start, start + max)
}

function shortThreadDate(raw: string, locale: string): string {
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return ''
  const now = new Date()
  const sameDay = date.getFullYear() === now.getFullYear() && date.getMonth() === now.getMonth() && date.getDate() === now.getDate()
  if (sameDay) return date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })
  if (date.getFullYear() === now.getFullYear()) return date.toLocaleDateString(locale, { day: 'numeric', month: 'short' })
  return date.toLocaleDateString(locale, { day: 'numeric', month: 'short', year: '2-digit' })
}

/** Переписка в одну строку: до 5 писем, текущее по возможности в центре. */
export function ThreadStrip({ nodes, currentId, currentFolderId, onOpen }: ThreadStripProps) {
  const { t, locale } = useI18n()
  const flat = flattenThread(nodes)
  if (flat.length <= 1) return null
  const currentIndex = flat.findIndex((message) => message.id === currentId)
  const visible = threadWindow(flat, currentIndex, 5)

  return (
    <div className="reading-thread-block" role="navigation" aria-label={t('read.thread')} title={t('list.thread_count', { count: flat.length })}>
      <span className="reading-thread-title">
        {t('read.thread')}
        <span className="reading-thread-total">{flat.length}</span>
      </span>
      <div className="reading-thread-list" role="list">
        {visible.map((message) => {
          const isCurrent = message.id === currentId
          const folder = message.folder_name && (currentFolderId === undefined || message.folder_id !== currentFolderId)
            ? message.folder_name
            : ''
          const fullTitle = [
            message.from_name || message.from_addr,
            message.subject || t('list.no_subject'),
            formatFullDate(message.date, locale),
            folder
          ].filter(Boolean).join(' · ')
          return (
            <button
              key={message.id}
              type="button"
              role="listitem"
              className={'reading-thread-row' + (isCurrent ? ' is-current' : '')}
              data-message-id={message.id}
              aria-current={isCurrent ? 'true' : undefined}
              title={fullTitle}
              onClick={() => { if (!isCurrent) onOpen(message.id) }}
            >
              {folder ? <span className="reading-thread-folder">{folder}</span> : null}
              <span className="reading-thread-from">{message.from_name || message.from_addr}</span>
              <span className="reading-thread-subj">{message.subject || t('list.no_subject')}</span>
              <span className="reading-thread-date">{shortThreadDate(message.date, locale)}</span>
            </button>
          )
        })}
      </div>
    </div>
  )
}

