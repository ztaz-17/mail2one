import { useLayoutEffect, useRef } from 'react'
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

function shortThreadDate(raw: string, locale: string): string {
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return ''
  const now = new Date()
  const sameDay = date.getFullYear() === now.getFullYear() && date.getMonth() === now.getMonth() && date.getDate() === now.getDate()
  if (sameDay) return date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })
  if (date.getFullYear() === now.getFullYear()) return date.toLocaleDateString(locale, { day: 'numeric', month: 'short' })
  return date.toLocaleDateString(locale, { day: 'numeric', month: 'short', year: '2-digit' })
}

/**
 * Переписка списком: высота окна — пять строк, внутри прокрутка по всему
 * треду. Текущее письмо автоматически ставится по центру окна (у первого и
 * последнего письма прокрутка просто упирается в край).
 */
export function ThreadStrip({ nodes, currentId, currentFolderId, onOpen }: ThreadStripProps) {
  const { t, locale } = useI18n()
  const listRef = useRef<HTMLDivElement>(null)
  const flat = flattenThread(nodes)
  useLayoutEffect(() => {
    const list = listRef.current
    if (!list) return
    const current = list.querySelector<HTMLElement>('.reading-thread-row.is-current')
    if (!current) return
    const listRect = list.getBoundingClientRect()
    const rowRect = current.getBoundingClientRect()
    list.scrollTop += (rowRect.top + rowRect.height / 2) - (listRect.top + listRect.height / 2)
  }, [currentId, nodes])
  if (flat.length <= 1) return null

  return (
    <div className="reading-thread-block" role="navigation" aria-label={t('read.thread')} title={t('list.thread_count', { count: flat.length })}>
      <span className="reading-thread-title">
        {t('read.thread')}
        <span className="reading-thread-total">{flat.length}</span>
      </span>
      <div className="reading-thread-list" role="list" ref={listRef}>
        {flat.map((message) => {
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

