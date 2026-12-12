import { useCallback, useEffect, useMemo, useState } from 'react'
import { api } from '../../lib/api'
import { useI18n } from '../../i18n'
import { AppShell } from '../../components/layout/AppShell'
import { Sidebar } from '../../components/layout/Sidebar'
import { Topbar } from '../../components/layout/Topbar'
import type { ApiStatus } from '../../components/layout/Topbar'
import { MailList } from './MailList'
import { demoAccounts, demoMessages } from './demoData'
import { buildFolders, countViews, filterMessages } from './selection'
import { FOLDER_LABELS, VIEW_LABELS } from './labels'
import type { MailAccount, MailMessage, Selection, ViewId } from './types'

/**
 * Первый экран хаба. Данные демонстрационные, API используется только для
 * проверки связи: настоящий список появится вместе с кэшем и синхронизацией.
 */
export function MailPage() {
  const { t } = useI18n()
  const [selection, setSelection] = useState<Selection>({ kind: 'view', view: 'all' })
  const [query, setQuery] = useState('')
  const [messages, setMessages] = useState<MailMessage[]>(demoMessages)
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [status, setStatus] = useState<ApiStatus>('checking')

  useEffect(() => {
    let alive = true
    api
      .health()
      .then(() => {
        if (alive) setStatus('ok')
      })
      .catch(() => {
        if (alive) setStatus('down')
      })
    return () => {
      alive = false
    }
  }, [])

  const accountsById = useMemo(
    () => new Map<string, MailAccount>(demoAccounts.map((account) => [account.id, account])),
    []
  )
  const folders = useMemo(() => buildFolders(demoAccounts, messages), [messages])
  const counts = useMemo(() => countViews(messages), [messages])
  const visible = useMemo(() => filterMessages(messages, selection, query), [messages, selection, query])

  const title = useMemo(() => {
    if (query.trim()) return t('search.results')
    if (selection.kind === 'view') return t(VIEW_LABELS[selection.view])
    const folder = folders.find((item) => item.id === selection.folderId)
    if (!folder) return t('nav.views.all')
    const account = accountsById.get(folder.accountId)
    const folderName = t(FOLDER_LABELS[folder.role])
    return account ? `${folderName} · ${account.name}` : folderName
  }, [accountsById, folders, query, selection, t])

  const selectView = useCallback((view: ViewId) => {
    setSelection({ kind: 'view', view })
    setSelectedId(null)
  }, [])

  const selectFolder = useCallback((folderId: string) => {
    setSelection({ kind: 'folder', folderId })
    setSelectedId(null)
  }, [])

  const toggleStar = useCallback((id: string) => {
    setMessages((current) =>
      current.map((message) => (message.id === id ? { ...message, starred: !message.starred } : message))
    )
  }, [])

  const searching = query.trim().length > 0
  const emptyTitle = searching ? t('search.empty.title') : t('mail.empty.title')
  const emptyHint = searching ? t('search.empty.hint') : t('mail.empty.hint')

  return (
    <AppShell
      sidebar={
        <Sidebar
          accounts={demoAccounts}
          folders={folders}
          counts={counts}
          selection={selection}
          onSelectView={selectView}
          onSelectFolder={selectFolder}
        />
      }
      renderTopbar={(openSidebar) => (
        <Topbar
          query={query}
          onQueryChange={setQuery}
          status={status}
          onOpenSidebar={openSidebar}
        />
      )}
    >
      <MailList
        title={title}
        messages={visible}
        accounts={accountsById}
        selectedId={selectedId}
        emptyTitle={emptyTitle}
        emptyHint={emptyHint}
        onSelect={setSelectedId}
        onToggleStar={toggleStar}
      />
    </AppShell>
  )
}
