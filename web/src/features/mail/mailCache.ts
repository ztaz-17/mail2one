import type { Folder, Label, MessageFull, MessageSummary, VirtualFolder, VirtualRules } from '../../lib/api'
import { virtualRuleGroups } from '../../lib/virtual'

// Локальный кэш почты. Любое действие сначала применяется здесь: строки
// списка, открытое письмо и счётчики дерева меняются синхронно. Запрос в API
// уходит уже после этого; при ошибке MailPage перечитывает список, письмо и
// счётчики с сервера.

export type MailActionName =
  | 'trash'
  | 'delete_forever'
  | 'move'
  | 'spam'
  | 'not_spam'
  | 'mark_read'
  | 'mark_unread'
  | 'star'
  | 'unstar'
  | 'label_add'
  | 'label_remove'
  | 'label_change'
  | 'snooze'

export interface MailAction {
  action: MailActionName
  ids: number[]
  /** Папка-цель для move/spam/not_spam, либо id метки для label_add/label_remove. */
  folderId?: number
  labelAdd?: number[]
  labelRemove?: number[]
}

export type MailView =
  | { kind: 'folder'; id: number }
  | { kind: 'label'; id: number }
  | { kind: 'virtual'; id: string; rules?: VirtualRules }

export interface MailCacheSlice {
  folders: Folder[]
  labels: Label[]
  virtualFolders: VirtualFolder[]
  messages: MessageSummary[]
  searchResults: MessageSummary[] | null
  full: MessageFull | null
}

export interface MailMutationResult {
  folders: Folder[]
  labels: Label[]
  virtualFolders: VirtualFolder[]
  messages: MessageSummary[]
  searchResults: MessageSummary[] | null
  full: MessageFull | null
  /** id, которые ушли из base-списка (папка/метка/общая папка). */
  removedFromBase: number[]
  /** id, которые ушли из результатов поиска. */
  removedFromSearch: number[]
  /** Письмо стало подходить под текущую общую папку/метку, но строки ещё нет. */
  addedToBase: boolean
}

interface Snapshot {
  id: number
  folderID: number
  accountID: number
  folderName?: string
  role: string
  seen: boolean
  flagged: boolean
  hasAttach: boolean
  labelIDs: number[]
}

interface AfterSnapshot extends Snapshot {
  // Письмо отложено: из списков и общих папок оно скрыто, но папка/метки
  // продолжают его учитывать до наступления срока.
  hidden?: boolean
}

function snapshotOf(message: MessageSummary): Snapshot {
  return {
    id: message.id,
    folderID: message.folder_id,
    accountID: message.account_id,
    folderName: message.folder_name,
    role: message.folder_role || '',
    seen: message.seen,
    flagged: message.flagged,
    hasAttach: message.has_attach,
    labelIDs: message.labels.map((label) => label.id)
  }
}

function targetFolder(folders: Folder[], accountID: number, role: string): Folder | undefined {
  return folders.find((folder) => folder.account_id === accountID && folder.role === role)
}

function afterOf(before: Snapshot, action: MailAction, folders: Folder[]): AfterSnapshot | null {
  switch (action.action) {
    case 'trash': {
      // Письмо уже в Корзине — значит, действие означает «навсегда».
      if (before.role === 'trash') return null
      const target = targetFolder(folders, before.accountID, 'trash')
      if (!target) return null
      return { ...before, folderID: target.id, folderName: target.name, role: 'trash' }
    }
    case 'delete_forever':
      return null
    case 'move': {
      const target = folders.find((folder) => folder.id === action.folderId)
      if (!target) return null
      return { ...before, folderID: target.id, folderName: target.name, role: target.role, accountID: target.account_id }
    }
    case 'spam':
    case 'not_spam': {
      const role = action.action === 'spam' ? 'junk' : 'inbox'
      const target = targetFolder(folders, before.accountID, role)
      if (!target) return null
      return { ...before, folderID: target.id, folderName: target.name, role }
    }
    case 'mark_read':
      return { ...before, seen: true }
    case 'mark_unread':
      return { ...before, seen: false }
    case 'star':
      return { ...before, flagged: true }
    case 'unstar':
      return { ...before, flagged: false }
    case 'label_add':
    case 'label_remove':
    case 'label_change': {
      const add = action.labelAdd ?? (action.action === 'label_add' && action.folderId ? [action.folderId] : [])
      const remove = action.labelRemove ?? (action.action === 'label_remove' && action.folderId ? [action.folderId] : [])
      const next = new Set(before.labelIDs)
      for (const id of add) next.add(id)
      for (const id of remove) next.delete(id)
      return { ...before, labelIDs: [...next] }
    }
    case 'snooze':
      return { ...before, hidden: true }
    default:
      return before
  }
}

function matchesVirtual(rules: VirtualRules, snap: Snapshot): boolean | null {
  // Текст и отложенность не приходят в сводке списка: такие общие папки
  // не трогаем оптимистично, их досчитает сервер после действия.
  if (rules.snoozed || (rules.text && rules.text.trim())) return null
  const groups = virtualRuleGroups(rules)
  if (groups.state === 'read' && !snap.seen) return false
  if (groups.state === 'unread' && snap.seen) return false
  if (groups.flagged === 'yes' && !snap.flagged) return false
  if (groups.flagged === 'no' && snap.flagged) return false
  if (groups.attach === 'yes' && !snap.hasAttach) return false
  if (groups.attach === 'no' && snap.hasAttach) return false
  if (groups.roles.length > 0) {
    const role = snap.role || ''
    const ok = groups.roles.some((item) => item === role || (item === 'other' && role === ''))
    if (!ok) return false
  }
  if (groups.accounts.length > 0 && !groups.accounts.includes(snap.accountID)) return false
  if (groups.labels.length > 0 && !groups.labels.some((id) => snap.labelIDs.includes(id))) return false
  return true
}

function inBaseView(after: AfterSnapshot, view: MailView | null): boolean {
  if (after.hidden) return false
  if (!view) return true
  if (view.kind === 'folder') return after.folderID === view.id
  if (view.kind === 'label') return after.labelIDs.includes(view.id)
  if (!view.rules) return true
  const match = matchesVirtual(view.rules, after)
  return match === null ? true : match
}

const SEARCH_REMOVING: ReadonlySet<MailActionName> = new Set([
  'trash', 'delete_forever', 'move', 'spam', 'not_spam', 'snooze'
])

function labelListFor(ids: number[], cache: MailCacheSlice, previous: Label[]): Label[] {
  return ids.flatMap((id) => {
    const label = cache.labels.find((item) => item.id === id) ?? previous.find((item) => item.id === id)
    return label ? [label] : []
  })
}

export interface MailMutationInput {
  cache: MailCacheSlice
  action: MailAction
  view: MailView | null
  /** Запасные снимки, если письма нет в кэше списка (например, открытое письмо). */
  fallback?: MessageSummary[]
}

export function applyMailCacheMutation(input: MailMutationInput): MailMutationResult {
  const { cache, action, view } = input
  const ids = [...new Set(action.ids)]
  if (ids.length === 0) {
    return {
      folders: cache.folders,
      labels: cache.labels,
      virtualFolders: cache.virtualFolders,
      messages: cache.messages,
      searchResults: cache.searchResults,
      full: cache.full,
      removedFromBase: [],
      removedFromSearch: [],
      addedToBase: false
    }
  }

  // Самые свежие версии писем: открытое письмо важнее строки списка.
  const byID = new Map<number, MessageSummary>()
  for (const message of input.fallback ?? []) byID.set(message.id, message)
  for (const message of cache.messages) byID.set(message.id, message)
  for (const message of cache.searchResults ?? []) byID.set(message.id, message)
  if (cache.full) byID.set(cache.full.id, cache.full)

  const planned: { before: Snapshot; after: AfterSnapshot | null }[] = []
  for (const id of ids) {
    const message = byID.get(id)
    if (!message) continue
    const before = snapshotOf(message)
    planned.push({ before, after: afterOf(before, action, cache.folders) })
  }
  if (planned.length === 0) {
    return {
      folders: cache.folders,
      labels: cache.labels,
      virtualFolders: cache.virtualFolders,
      messages: cache.messages,
      searchResults: cache.searchResults,
      full: cache.full,
      removedFromBase: [],
      removedFromSearch: [],
      addedToBase: false
    }
  }

  // --- Папки -----------------------------------------------------------------
  const folderMap = new Map(cache.folders.map((folder) => [folder.id, { ...folder }]))
  let foldersChanged = false
  const bumpFolder = (id: number, total: number, unread: number) => {
    const folder = folderMap.get(id)
    if (!folder) return
    folder.total = Math.max(0, folder.total + total)
    folder.unread = Math.max(0, folder.unread + unread)
    foldersChanged = true
  }

  // --- Метки -----------------------------------------------------------------
  const labelMap = new Map(cache.labels.map((label) => [label.id, { ...label }]))
  let labelsChanged = false
  const bumpLabel = (id: number, count: number, unread: number) => {
    const label = labelMap.get(id)
    if (!label) return
    label.count = Math.max(0, label.count + count)
    label.unread = Math.max(0, label.unread + unread)
    labelsChanged = true
  }

  // --- Общие папки -----------------------------------------------------------
  const virtualMap = new Map(cache.virtualFolders.map((folder) => [folder.id, { ...folder }]))
  let virtualsChanged = false
  const bumpVirtual = (id: string, total: number, unread: number) => {
    const folder = virtualMap.get(id)
    if (!folder) return
    folder.count = Math.max(0, folder.count + total)
    folder.unread = Math.max(0, folder.unread + unread)
    virtualsChanged = true
  }

  for (const { before, after } of planned) {
    const hidden = Boolean(after?.hidden)
    if (hidden) {
      // Отложенное письмо остаётся в папке и на метках, но скрывается из
      // общих папок до срока.
    } else if (!after) {
      bumpFolder(before.folderID, -1, before.seen ? 0 : -1)
    } else if (after.folderID !== before.folderID) {
      bumpFolder(before.folderID, -1, before.seen ? 0 : -1)
      bumpFolder(after.folderID, 1, after.seen ? 0 : 1)
    } else if (after.seen !== before.seen) {
      bumpFolder(before.folderID, 0, before.seen ? 1 : -1)
    }

    if (!hidden) {
      const beforeLabels = new Set(before.labelIDs)
      const afterLabels = new Set(after ? after.labelIDs : [])
      for (const id of beforeLabels) {
        if (!afterLabels.has(id)) bumpLabel(id, -1, before.seen ? 0 : -1)
      }
      for (const id of afterLabels) {
        if (!beforeLabels.has(id)) bumpLabel(id, 1, after && !after.seen ? 1 : 0)
      }
      if (after && after.seen !== before.seen) {
        for (const id of beforeLabels) {
          if (afterLabels.has(id)) bumpLabel(id, 0, before.seen ? 1 : -1)
        }
      }
    }

    for (const virtual of cache.virtualFolders) {
      const beforeMatch = matchesVirtual(virtual.rules, before)
      if (beforeMatch === null) continue
      const afterMatch = after && !hidden ? matchesVirtual(virtual.rules, after) : false
      if (afterMatch === null) continue
      if (beforeMatch && !afterMatch) {
        bumpVirtual(virtual.id, -1, before.seen ? 0 : -1)
      } else if (!beforeMatch && afterMatch) {
        bumpVirtual(virtual.id, 1, after && !after.seen ? 1 : 0)
      } else if (beforeMatch && afterMatch && after && before.seen !== after.seen) {
        bumpVirtual(virtual.id, 0, before.seen ? 1 : -1)
      }
    }
  }

  // --- Строки списка ---------------------------------------------------------
  const afterByID = new Map<number, AfterSnapshot | null>()
  for (const { before, after } of planned) afterByID.set(before.id, after)
  const labelsChangedAction =
    action.action === 'label_add' || action.action === 'label_remove' || action.action === 'label_change'

  const rowFor = (row: MessageSummary, after: AfterSnapshot): MessageSummary => ({
    ...row,
    seen: after.seen,
    flagged: after.flagged,
    labels: labelsChangedAction ? labelListFor(after.labelIDs, cache, row.labels) : row.labels,
    folder_id: after.folderID,
    folder_role: after.role,
    folder_name: after.folderName ?? row.folder_name,
    account_id: after.accountID
  })

  let messagesChanged = false
  const nextMessages: MessageSummary[] = []
  const baseIDs = new Set<number>()
  for (const row of cache.messages) {
    baseIDs.add(row.id)
    if (!afterByID.has(row.id)) {
      nextMessages.push(row)
      continue
    }
    const after = afterByID.get(row.id)
    if (after && inBaseView(after, view)) {
      const next = rowFor(row, after)
      if (next.seen !== row.seen || next.flagged !== row.flagged || next.labels !== row.labels ||
        next.folder_id !== row.folder_id || next.folder_role !== row.folder_role ||
        next.folder_name !== row.folder_name || next.account_id !== row.account_id) {
        messagesChanged = true
      }
      nextMessages.push(next)
    } else {
      messagesChanged = true
    }
  }
  let addedToBase = false
  for (const { before, after } of planned) {
    if (!baseIDs.has(before.id) && after && inBaseView(after, view)) addedToBase = true
  }
  const removedFromBase = planned
    .filter(({ before }) => baseIDs.has(before.id))
    .filter(({ before }) => {
      const after = afterByID.get(before.id)
      return !after || !inBaseView(after, view)
    })
    .map(({ before }) => before.id)

  let searchChanged = false
  let nextSearch: MessageSummary[] | null = cache.searchResults
  const removedFromSearch: number[] = []
  if (cache.searchResults) {
    const next: MessageSummary[] = []
    for (const row of cache.searchResults) {
      if (!afterByID.has(row.id)) {
        next.push(row)
        continue
      }
      const after = afterByID.get(row.id)
      const remove = !after || after.hidden || SEARCH_REMOVING.has(action.action)
      if (remove) {
        removedFromSearch.push(row.id)
        searchChanged = true
        continue
      }
      const patched = rowFor(row, after)
      if (patched.seen !== row.seen || patched.flagged !== row.flagged || patched.labels !== row.labels ||
        patched.folder_id !== row.folder_id || patched.folder_role !== row.folder_role ||
        patched.folder_name !== row.folder_name) {
        searchChanged = true
      }
      next.push(patched)
    }
    if (searchChanged) nextSearch = next
  }

  // --- Открытое письмо -------------------------------------------------------
  let nextFull = cache.full
  let fullChanged = false
  if (cache.full) {
    const after = afterByID.get(cache.full.id)
    if (afterByID.has(cache.full.id)) {
      if (!after || after.hidden) {
        nextFull = null
        fullChanged = true
      } else {
        const labels = labelsChangedAction
          ? labelListFor(after.labelIDs, cache, cache.full.labels)
          : cache.full.labels
        const changed = cache.full.seen !== after.seen || cache.full.flagged !== after.flagged ||
          cache.full.labels !== labels || cache.full.folder_id !== after.folderID ||
          cache.full.folder_role !== after.role || cache.full.folder_name !== (after.folderName ?? cache.full.folder_name) ||
          cache.full.account_id !== after.accountID
        if (changed) {
          nextFull = {
            ...cache.full,
            seen: after.seen,
            flagged: after.flagged,
            labels,
            folder_id: after.folderID,
            folder_role: after.role,
            folder_name: after.folderName ?? cache.full.folder_name,
            account_id: after.accountID
          }
          fullChanged = true
        }
      }
    }
  }

  return {
    folders: foldersChanged ? cache.folders.map((folder) => folderMap.get(folder.id) ?? folder) : cache.folders,
    labels: labelsChanged ? cache.labels.map((label) => labelMap.get(label.id) ?? label) : cache.labels,
    virtualFolders: virtualsChanged ? cache.virtualFolders.map((folder) => virtualMap.get(folder.id) ?? folder) : cache.virtualFolders,
    messages: messagesChanged ? nextMessages : cache.messages,
    searchResults: nextSearch ?? cache.searchResults,
    full: fullChanged ? nextFull : cache.full,
    removedFromBase,
    removedFromSearch,
    addedToBase
  }
}
