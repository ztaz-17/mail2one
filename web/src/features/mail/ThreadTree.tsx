import { useState } from 'react'
import { Icon } from '../../components/icons'
import { useI18n } from '../../i18n'
import type { ThreadNode } from '../../lib/api'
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

interface ThreadTreeProps {
  nodes: ThreadNode[]
  currentId: number
  currentFolderId?: number
  onOpen: (id: number) => void
}

// Дерево переписки: вложенность по References/In-Reply-To, ветки сворачиваются.
// Корневые письма идут сверху, ответы - с отступом; письма из других папок
// помечены названием папки.
export function ThreadTree({ nodes, currentId, currentFolderId, onOpen }: ThreadTreeProps) {
  const { t, locale } = useI18n()
  const [collapsed, setCollapsed] = useState<Set<number>>(new Set())

  const toggle = (id: number) => {
    setCollapsed((current) => {
      const next = new Set(current)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  const renderNode = (node: ThreadNode, depth: number) => {
    const message = node.message
    const children = node.children ?? []
    const hasChildren = children.length > 0
    const isCollapsed = collapsed.has(message.id)
    const isCurrent = message.id === currentId
    const folder = message.folder_name && (currentFolderId === undefined || message.folder_id !== currentFolderId)
      ? message.folder_name
      : ''
    return (
      <li className="thread-node" key={message.id}>
        <div className="thread-row" style={{ paddingLeft: depth * 16 }}>
          {hasChildren ? (
            <button
              type="button"
              className="thread-toggle"
              aria-expanded={!isCollapsed}
              aria-label={t(isCollapsed ? 'read.thread_expand' : 'read.thread_collapse')}
              title={t(isCollapsed ? 'read.thread_expand' : 'read.thread_collapse')}
              onClick={() => toggle(message.id)}
            >
              <Icon name={isCollapsed ? 'chevron-right' : 'chevron-down'} size={14} />
            </button>
          ) : (
            <span className="thread-toggle-spacer" aria-hidden="true" />
          )}
          <button
            type="button"
            className={'reading-thread-item' + (isCurrent ? ' is-current' : '')}
            aria-current={isCurrent ? 'true' : undefined}
            title={folder ? message.subject + ' · ' + folder : message.subject}
            onClick={() => onOpen(message.id)}
          >
            <span className="reading-thread-from">{message.from_name || message.from_addr}</span>
            <span className="reading-thread-date">{formatFullDate(message.date, locale)}</span>
            <span className="reading-thread-subj">{message.subject || t('list.no_subject')}</span>
            {folder ? <span className="reading-thread-folder">{folder}</span> : null}
          </button>
        </div>
        {hasChildren && !isCollapsed ? (
          <ul className="thread-children">
            {children.map((child) => renderNode(child, depth + 1))}
          </ul>
        ) : null}
      </li>
    )
  }

  return (
    <ul className="thread-tree" role="tree" aria-label={t('read.thread')}>
      {nodes.map((node) => renderNode(node, 0))}
    </ul>
  )
}
