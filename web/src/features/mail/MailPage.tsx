import { useCallback, useEffect, useMemo, useState } from 'react'
import { AppShell } from '../../components/layout/AppShell'
import { Sidebar } from '../../components/layout/Sidebar'
import { Topbar } from '../../components/layout/Topbar'
import { useAuth } from '../../app/AuthProvider'
import { useI18n } from '../../i18n'
import { api } from '../../lib/api'
import type { Account, Folder, MessageFull, MessageSummary, SyncStatus } from '../../lib/api'
import { MessageList } from './MessageList'
import { ReadingPane } from './ReadingPane'
import { ComposeDialog } from './ComposeDialog'
import { SettingsDialog } from './SettingsDialog'
import { JournalDialog } from './JournalDialog'
import './styles.css'

const PAGE_SIZE = 50

const emptySync: SyncStatus = { running: false, last_at: '', last_error: '', progress: '' }

/** Экран почты: дерево настоящих папок, список писем и панель чтения. */
export function MailPage() {
  const { t } = useI18n()
  const { logout } = useAuth()
  const [accounts, setAccounts] = useState<Account[]>([])
  const [folders, setFolders] = useState<Folder[]>([])
  const [activeFolderId, setActiveFolderId] = useState<number | null>(null)
  const [messages, setMessages] = useState<MessageSummary[]>([])
  const [hasMore, setHasMore] = useState(false)
  const [loadingList, setLoadingList] = useState(false)
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const [full, setFull] = useState<MessageFull | null>(null)
  const [fullLoading, setFullLoading] = useState(false)
  const [query, setQuery] = useState('')
  const [sync, setSync] = useState<SyncStatus>(emptySync)
  const [busy, setBusy] = useState(false)
  const [composeOpen, setComposeOpen] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [journalOpen, setJournalOpen] = useState(false)
  const [toast, setToast] = useState('')

  const showToast = useCallback((message: string) => setToast(message), [])

  const loadFolders = useCallback(async () => {
    const [folderRes, accountRes] = await Promise.all([api.folders(), api.accounts()])
    setFolders(folderRes.folders)
    setAccounts(accountRes.accounts)
    setActiveFolderId((previous) => {
      if (previous !== null && folderRes.folders.some((folder) => folder.id === previous)) {
        return previous
      }
      return folderRes.folders.find((folder) => folder.role === 'inbox')?.id ?? folderRes.folders[0]?.id ?? null
    })
  }, [])

  const loadMessages = useCallback(async (folderId: number, beforeId: number) => {
    setLoadingList(true)
    try {
      const result = await api.messages(folderId, beforeId, PAGE_SIZE)
      setMessages((previous) => (beforeId > 0 ? [...previous, ...result.messages] : result.messages))
      setHasMore(result.messages.length === PAGE_SIZE)
    } finally {
      setLoadingList(false)
    }
  }, [])

  // Первый запуск: папки и состояние синхронизации.
  useEffect(() => {
    let alive = true
    loadFolders()
      .then(() => api.syncStatus())
      .then((status) => {
        if (!alive) return
        setSync(status)
        if (status.running) setBusy(true)
      })
      .catch(() => {
        if (alive) showToast(t('common.error'))
      })
    return () => {
      alive = false
    }
  }, [loadFolders, showToast, t])

  // Смена папки: чистим выбор и грузим первую страницу.
  useEffect(() => {
    if (activeFolderId === null) return
    setSelectedId(null)
    setFull(null)
    loadMessages(activeFolderId, 0).catch(() => showToast(t('common.error')))
  }, [activeFolderId, loadMessages, showToast, t])

  // Открытие письма.
  useEffect(() => {
    if (selectedId === null) {
      setFull(null)
      return
    }
    let alive = true
    setFullLoading(true)
    api
      .message(selectedId)
      .then((message) => {
        if (alive) setFull(message)
      })
      .catch(() => {
        if (alive) showToast(t('common.error'))
      })
      .finally(() => {
        if (alive) setFullLoading(false)
      })
    return () => {
      alive = false
    }
  }, [selectedId, showToast, t])

  // Пока идёт синхронизация, опрашиваем состояние и обновляем списки.
  useEffect(() => {
    if (!busy) return
    const timer = window.setInterval(async () => {
      try {
        const status = await api.syncStatus()
        setSync(status)
        if (!status.running) {
          window.clearInterval(timer)
          setBusy(false)
          await loadFolders()
          if (activeFolderId !== null) await loadMessages(activeFolderId, 0)
        }
      } catch {
        window.clearInterval(timer)
        setBusy(false)
      }
    }, 2000)
    return () => window.clearInterval(timer)
  }, [busy, activeFolderId, loadFolders, loadMessages])

  useEffect(() => {
    if (!toast) return
    const timer = window.setTimeout(() => setToast(''), 4000)
    return () => window.clearTimeout(timer)
  }, [toast])

  const startSync = async () => {
    setBusy(true)
    setSync((previous) => ({ ...previous, running: true, last_error: '' }))
    try {
      await api.sync()
    } catch {
      setBusy(false)
      showToast(t('common.error'))
    }
  }

  const loadMore = () => {
    if (activeFolderId === null || messages.length === 0) return
    const last = messages[messages.length - 1]
    void loadMessages(activeFolderId, last.id)
  }

  const visibleMessages = useMemo(() => {
    const needle = query.trim().toLowerCase()
    if (!needle) return messages
    return messages.filter((message) =>
      [message.subject, message.from_name, message.from_addr, message.snippet].some((value) =>
        (value || '').toLowerCase().includes(needle)
      )
    )
  }, [messages, query])

  const account = accounts[0]

  return (
    <AppShell
      sidebar={
        <Sidebar
          accounts={accounts}
          folders={folders}
          activeFolderId={activeFolderId}
          onSelectFolder={setActiveFolderId}
          onOpenSettings={() => setSettingsOpen(true)}
          onOpenJournal={() => setJournalOpen(true)}
          onLogout={() => void logout()}
        />
      }
      renderTopbar={(openSidebar) => (
        <Topbar
          query={query}
          onQueryChange={setQuery}
          sync={sync}
          busy={busy}
          onRefresh={() => void startSync()}
          onCompose={() => setComposeOpen(true)}
          onOpenSidebar={openSidebar}
        />
      )}
    >
      <div className={'mail-workspace' + (selectedId !== null ? ' has-selection' : '')}>
        <MessageList
          messages={visibleMessages}
          selectedId={selectedId}
          loading={loadingList}
          hasMore={hasMore && !query}
          emptyTitle={t('list.empty.title')}
          emptyHint={t('list.empty.hint')}
          onSelect={setSelectedId}
          onLoadMore={loadMore}
        />
        <ReadingPane message={full} loading={fullLoading} onBack={() => setSelectedId(null)} />
      </div>

      {composeOpen && account ? (
        <ComposeDialog
          account={account}
          onClose={() => setComposeOpen(false)}
          onSent={() => {
            setComposeOpen(false)
            showToast(t('compose.sent'))
          }}
        />
      ) : null}
      {settingsOpen ? (
        <SettingsDialog
          accounts={accounts}
          onClose={() => setSettingsOpen(false)}
          onMessage={showToast}
        />
      ) : null}
      {journalOpen ? <JournalDialog onClose={() => setJournalOpen(false)} /> : null}
      {toast ? <div className="toast" role="status">{toast}</div> : null}
    </AppShell>
  )
}
