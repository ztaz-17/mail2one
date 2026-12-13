import { useCallback, useEffect, useMemo, useState } from 'react'
import { AppShell } from '../../components/layout/AppShell'
import { Sidebar } from '../../components/layout/Sidebar'
import { Topbar } from '../../components/layout/Topbar'
import { useAuth } from '../../app/AuthProvider'
import { useI18n } from '../../i18n'
import { api } from '../../lib/api'
import type {
  Account,
  Folder,
  Label,
  MessageFull,
  MessageSummary,
  SyncStatus,
  VirtualFolder
} from '../../lib/api'
import { MessageList } from './MessageList'
import { ReadingPane } from './ReadingPane'
import { ComposeDialog } from './ComposeDialog'
import { SettingsDialog } from './SettingsDialog'
import { JournalDialog } from './JournalDialog'
import './styles.css'

const PAGE_SIZE = 50

const emptySync: SyncStatus = { running: false, last_at: '', last_error: '', progress: '' }

type Selection =
  | { kind: 'folder'; id: number }
  | { kind: 'label'; id: number }
  | { kind: 'virtual'; id: string }

/** Экран почты: папки и метки слева, список писем и чтение справа. */
export function MailPage() {
  const { t } = useI18n()
  const { logout } = useAuth()
  const [accounts, setAccounts] = useState<Account[]>([])
  const [folders, setFolders] = useState<Folder[]>([])
  const [labels, setLabels] = useState<Label[]>([])
  const [virtualFolders, setVirtualFolders] = useState<VirtualFolder[]>([])
  const [selection, setSelection] = useState<Selection | null>(null)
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
    setSelection((previous) => {
      if (previous && previous.kind === 'folder' && folderRes.folders.some((f) => f.id === previous.id)) {
        return previous
      }
      if (previous) return previous
      const inbox = folderRes.folders.find((folder) => folder.role === 'inbox')
      if (inbox) return { kind: 'folder', id: inbox.id }
      const first = folderRes.folders[0]
      return first ? { kind: 'folder', id: first.id } : null
    })
  }, [])

  const loadLabels = useCallback(async () => {
    const result = await api.labels()
    setLabels(result.labels)
  }, [])

  const loadVirtual = useCallback(async () => {
    const result = await api.virtualFolders()
    setVirtualFolders(result.virtual)
  }, [])

  const loadPage = useCallback(async (target: Selection, beforeId: number) => {
    setLoadingList(true)
    try {
      let result
      if (target.kind === 'folder') {
        result = await api.messages(target.id, beforeId, PAGE_SIZE)
      } else if (target.kind === 'label') {
        result = await api.labelMessages(target.id, beforeId, PAGE_SIZE)
      } else {
        result = await api.virtualMessages(target.id, beforeId, PAGE_SIZE)
      }
      setMessages((previous) => (beforeId > 0 ? [...previous, ...result.messages] : result.messages))
      setHasMore(result.messages.length === PAGE_SIZE)
    } finally {
      setLoadingList(false)
    }
  }, [])

  useEffect(() => {
    let alive = true
    Promise.all([loadFolders(), loadLabels(), loadVirtual()])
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
  }, [loadFolders, loadLabels, loadVirtual, showToast, t])

  useEffect(() => {
    if (!selection) return
    setSelectedId(null)
    setFull(null)
    loadPage(selection, 0).catch(() => showToast(t('common.error')))
  }, [selection, loadPage, showToast, t])

  useEffect(() => {
    if (selectedId === null) {
      setFull(null)
      return
    }
    let alive = true
    setFullLoading(true)
    api
      .message(selectedId)
      .then(async (message) => {
        if (!alive) return
        setFull(message)
        // Открытие письма помечает его прочитанным, как в обычной почте.
        if (!message.seen) {
          try {
            await api.setFlags(message.id, { seen: true })
            setFull((current) => (current && current.id === message.id ? { ...current, seen: true } : current))
            setMessages((current) =>
              current.map((item) => (item.id === message.id ? { ...item, seen: true } : item))
            )
            void loadFolders()
          } catch {
            // Не мешаем чтению, если сервер не принял пометку.
          }
        }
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
  }, [selectedId, loadFolders, showToast, t])

  useEffect(() => {
    if (!busy) return
    const timer = window.setInterval(async () => {
      try {
        const status = await api.syncStatus()
        setSync(status)
        if (!status.running) {
          window.clearInterval(timer)
          setBusy(false)
          await Promise.all([loadFolders(), loadLabels(), loadVirtual()])
          if (selection) await loadPage(selection, 0)
        }
      } catch {
        window.clearInterval(timer)
        setBusy(false)
      }
    }, 2000)
    return () => window.clearInterval(timer)
  }, [busy, selection, loadFolders, loadLabels, loadVirtual, loadPage])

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
    if (!selection || messages.length === 0) return
    const last = messages[messages.length - 1]
    void loadPage(selection, last.id)
  }

  const refreshAfterAction = async () => {
    if (!full) return
    try {
      const refreshed = await api.message(full.id)
      setFull(refreshed)
      setMessages((current) =>
        current.map((item) => (item.id === refreshed.id ? { ...item, ...refreshed } : item))
      )
    } catch {
      showToast(t('common.error'))
    }
    void loadFolders()
    if (selection?.kind === 'label') {
      void loadPage(selection, 0)
    }
  }

  const toggleSeen = async (seen: boolean) => {
    if (!full) return
    try {
      await api.setFlags(full.id, { seen })
      await refreshAfterAction()
    } catch {
      showToast(t('common.error'))
    }
  }

  const toggleFlagged = async (flagged: boolean) => {
    if (!full) return
    try {
      await api.setFlags(full.id, { flagged })
      await refreshAfterAction()
    } catch {
      showToast(t('common.error'))
    }
  }

  const applyLabels = async (add: number[], remove: number[]) => {
    if (!full) return
    try {
      await api.setMessageLabels(full.id, add, remove)
      await refreshAfterAction()
    } catch {
      showToast(t('common.error'))
    }
  }

  const moveMessage = async (folderId: number) => {
    if (!full) return
    try {
      await api.moveMessage(full.id, folderId)
      showToast(t('actions.moved'))
      setSelectedId(null)
      setFull(null)
      setBusy(true)
      setSync((previous) => ({ ...previous, running: true }))
      await loadFolders()
      if (selection) await loadPage(selection, 0)
    } catch {
      showToast(t('common.error'))
    }
  }

  const deleteMessage = async (permanent: boolean) => {
    if (!full) return
    const question = permanent ? t('confirm.delete_forever') : t('confirm.delete')
    if (!window.confirm(question)) return
    try {
      await api.deleteMessage(full.id, permanent)
      showToast(permanent ? t('actions.deleted_forever') : t('actions.deleted'))
      setSelectedId(null)
      setFull(null)
      setBusy(true)
      setSync((previous) => ({ ...previous, running: true }))
      await loadFolders()
      if (selection) await loadPage(selection, 0)
    } catch {
      showToast(t('common.error'))
    }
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

  const title = useMemo(() => {
    if (!selection) return t('common.loading')
    if (selection.kind === 'label') {
      return labels.find((label) => label.id === selection.id)?.name ?? t('labels.title')
    }
    if (selection.kind === 'virtual') {
      const item = virtualFolders.find((folder) => folder.id === selection.id)
      if (!item) return t('virtual.title')
      return item.builtin && item.title_key ? t(item.title_key) : (item.name ?? item.id)
    }
    const folder = folders.find((item) => item.id === selection.id)
    if (!folder) return t('common.loading')
    const key = 'folder.' + folder.role
    const roleLabel = t(key)
    const folderLabel = roleLabel === key ? folder.name : roleLabel
    return folder.account_email ? `${folderLabel} · ${folder.account_email}` : folderLabel
  }, [selection, labels, virtualFolders, folders, t])

  const account = accounts[0]

  return (
    <AppShell
      sidebar={
        <Sidebar
          accounts={accounts}
          folders={folders}
          labels={labels}
          virtualFolders={virtualFolders}
          activeFolderId={selection?.kind === 'folder' ? selection.id : null}
          activeLabelId={selection?.kind === 'label' ? selection.id : null}
          activeVirtualId={selection?.kind === 'virtual' ? selection.id : null}
          onSelectFolder={(id) => setSelection({ kind: 'folder', id })}
          onSelectLabel={(id) => setSelection({ kind: 'label', id })}
          onSelectVirtual={(id) => setSelection({ kind: 'virtual', id })}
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
          title={title}
          messages={visibleMessages}
          selectedId={selectedId}
          loading={loadingList}
          hasMore={hasMore && !query}
          emptyTitle={t('list.empty.title')}
          emptyHint={t('list.empty.hint')}
          onSelect={setSelectedId}
          onLoadMore={loadMore}
        />
        <ReadingPane
          message={full}
          loading={fullLoading}
          labels={labels}
          folders={folders.filter((folder) => folder.account_id === full?.account_id)}
          onBack={() => setSelectedId(null)}
          onToggleSeen={(seen) => void toggleSeen(seen)}
          onToggleFlagged={(flagged) => void toggleFlagged(flagged)}
          onSetLabels={(add, remove) => void applyLabels(add, remove)}
          onMove={(folderId) => void moveMessage(folderId)}
          onDelete={(permanent) => void deleteMessage(permanent)}
        />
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
          labels={labels}
          virtualFolders={virtualFolders}
          onClose={() => setSettingsOpen(false)}
          onMessage={showToast}
          onLabelsChanged={() => void loadLabels()}
          onVirtualChanged={() => void loadVirtual()}
        />
      ) : null}
      {journalOpen ? <JournalDialog onClose={() => setJournalOpen(false)} /> : null}
      {toast ? <div className="toast" role="status">{toast}</div> : null}
    </AppShell>
  )
}
