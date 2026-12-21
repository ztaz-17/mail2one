// Тонкий HTTP-клиент mail2one. Прямых запросов к API вне этого файла нет.

const BASE = import.meta.env.BASE_URL // "/mail2one/"
const API_ROOT = BASE + 'api/v1'

export class ApiError extends Error {
  code: string
  status: number

  constructor(code: string, status: number, detail?: string) {
    super(detail || code)
    this.code = code
    this.status = status
  }
}

let csrfToken = ''

/** Токен CSRF приходит при входе и уходит в заголовке изменяющих запросов. */
export function setCSRFToken(token: string): void {
  csrfToken = token
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  headers.set('Accept', 'application/json')
  if (init.body && !(init.body instanceof FormData)) {
    headers.set('Content-Type', 'application/json')
  }
  if (csrfToken && init.method && init.method !== 'GET' && init.method !== 'HEAD') {
    headers.set('X-CSRF-Token', csrfToken)
  }
  const response = await fetch(API_ROOT + path, {
    credentials: 'same-origin',
    ...init,
    headers
  })
  if (!response.ok) {
    let code = 'common.internal'
    let detail = ''
    try {
      const body = (await response.json()) as { error?: string; detail?: string }
      if (body.error) code = body.error
      if (body.detail) detail = body.detail
    } catch {
      // тело не JSON, оставляем общий код
    }
    throw new ApiError(code, response.status, detail)
  }
  if (response.status === 204) return undefined as T
  return (await response.json()) as T
}

function apiErrorFromResponse(status: number, bodyText: string): ApiError {
  let code = 'common.internal'
  let detail = ''
  try {
    const body = JSON.parse(bodyText) as { error?: string; detail?: string }
    if (body.error) code = body.error
    if (body.detail) detail = body.detail
  } catch {
    // тело не JSON, оставляем общий код
  }
  if (status === 413) return new ApiError('files.too_large', status, '')
  return new ApiError(code, status, detail)
}

function xhrUpload<T>(path: string, form: FormData, onProgress?: (loaded: number, total: number) => void, signal?: AbortSignal): Promise<T> {
  // XHR, а не fetch: только он даёт событие upload.onprogress и отмену.
  return new Promise<T>((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', API_ROOT + path)
    xhr.withCredentials = true
    xhr.setRequestHeader('Accept', 'application/json')
    if (csrfToken) xhr.setRequestHeader('X-CSRF-Token', csrfToken)
    xhr.upload.onprogress = (event) => {
      if (!onProgress) return
      const total = event.lengthComputable ? event.total : 0
      onProgress(event.loaded, total)
    }
    const onAbort = () => xhr.abort()
    if (signal) {
      if (signal.aborted) {
        reject(new ApiError('files.cancelled', 0))
        return
      }
      signal.addEventListener('abort', onAbort, { once: true })
    }
    const cleanup = () => {
      if (signal) signal.removeEventListener('abort', onAbort)
    }
    xhr.onload = () => {
      cleanup()
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          resolve(JSON.parse(xhr.responseText) as T)
        } catch {
          reject(new ApiError('common.internal', xhr.status))
        }
        return
      }
      reject(apiErrorFromResponse(xhr.status, xhr.responseText))
    }
    xhr.onerror = () => {
      cleanup()
      reject(new ApiError('common.internal', 0))
    }
    xhr.onabort = () => {
      cleanup()
      reject(new ApiError('files.cancelled', 0))
    }
    xhr.ontimeout = () => {
      cleanup()
      reject(new ApiError('common.internal', 0))
    }
    xhr.send(form)
  })
}

export interface AuthInfo {
  login: string
}

export interface SessionInfo {
  authenticated: boolean
  has_password: boolean
  locked: boolean
  csrf?: string
  base_path: string
  sync_every: string
}

export interface UiPreferences {
  page_size?: number
  send_delay?: number
  idle_lock_minutes?: number
  sidebar_collapsed?: boolean
  send_shortcut?: 'ctrl-enter' | 'enter'
  reading_action?: 'next' | 'list'
  theme_mode?: 'system' | 'light' | 'dark'
  locale?: 'ru' | 'en'
}

export interface Account {
  id: number
  email: string
  name: string
  color: string
  enabled: boolean
  allow_external_images?: boolean
  auth_type?: 'oauth2' | string
  oauth_provider?: string
  imap_host?: string
  imap_port?: number
  imap_security?: string
  imap_user?: string
  smtp_host?: string
  smtp_port?: number
  smtp_security?: string
  smtp_user?: string
}

export interface OAuthProvider {
  id: string
  name: string
}

export interface OAuthCatalogProvider {
  id: string
  name: string
  configured: boolean
  has_secret: boolean
  client_id: string
  auth_url: string
  token_url: string
  userinfo_url: string
  scopes: string[]
  email_fields: string[]
  imap_host: string
  imap_port: number
  imap_security: string
  smtp_host: string
  smtp_port: number
  smtp_security: string
  token_auth: string
  userinfo_method: string
  extra_auth_params?: Record<string, string>
}

export interface OAuthProviderPayload {
  name: string
  client_id: string
  client_secret: string
  auth_url: string
  token_url: string
  userinfo_url: string
  scopes: string[]
  email_fields: string[]
  imap_host: string
  imap_port: number
  imap_security: string
  smtp_host: string
  smtp_port: number
  smtp_security: string
  token_auth: string
  userinfo_method: string
  extra_auth_params: Record<string, string>
}

export interface Folder {
  id: number
  account_id: number
  account_email: string
  name: string
  role: string
  total: number
  unread: number
}

export interface Label {
  id: number
  keyword: string
  name: string
  color: string
  system_key?: string
  count: number
  unread: number
}

export interface SearchScope {
  folderId?: number
  labelId?: number
  virtualId?: string
}

export interface MessageSummary {
  id: number
  message_id: string
  account_id: number
  folder_id: number
  uid: number
  subject: string
  from_name: string
  from_addr: string
  to: string
  date: string
  seen: boolean
  flagged: boolean
  has_attach: boolean
  snippet: string
  folder_name?: string
  folder_role?: string
  labels: Label[]
  thread_count?: number
}

export interface ThreadNode {
  message: MessageSummary
  children: ThreadNode[]
}

export interface Attachment {
  index: number
  filename: string
  content_type: string
  size: number
  inline: boolean
  blocked?: boolean
  url: string
}

export interface MailHeader {
  name: string
  value: string
}

export interface MessageFull extends MessageSummary {
  text: string
  html: string
  headers: MailHeader[]
  attachments: Attachment[]
  images_allowed: boolean
  has_remote_images?: boolean
  folder_role: string
}

export interface SyncStatus {
  running: boolean
  last_at: string
  last_error: string
  progress: string
}

export interface Settings {
  has_password: boolean
  locked: boolean
  sync_every: string
  base_path: string
  db_size: number
}

export interface ProtocolStatus {
  ok: boolean
  error?: string
  ms: number
}

export interface AccountCheck {
  imap: ProtocolStatus
  smtp: ProtocolStatus
}

export interface DiagnosisAccount {
  id: number
  email: string
  enabled: boolean
  imap_host: string
  smtp_host: string
  last_sync_at: string
  last_error: string
  last_error_at: string
}

export interface DiagnosticsView {
  server_time: string
  sync: { running: boolean; last_at: string; last_error: string; progress: string }
  accounts: DiagnosisAccount[]
  error_count: number
}

export interface AutoresponderConfig {
  enabled: boolean
  account_id: number
  subject: string
  body: string
  start_at: number
  end_at: number
  since: number
}

export interface Branding {
  title: string
  icon: string
}

export interface DetectedServer {
  host: string
  port: number
  security: string
  user: string
}

export interface DetectedAccount {
  imap: DetectedServer
  smtp: DetectedServer
}

export interface ReplyReminderConfig {
  enabled: boolean
  days: number
}

export interface Reminder {
  id: number
  message_id: string
  account_id: number
  recipients: string
  subject: string
  sent_at: string
  days: number
  reminded: boolean
}

export interface SenderListsConfig {
  deny: string[]
  allow: string[]
  since: number
}

export interface Contact {
  address: string
  name: string
  count: number
}

export interface MailTemplate {
  id: string
  title: string
  body: string
}

export interface Signature {
  id: string
  title: string
  body: string
  account_id?: number
  address?: string
  language?: string
  default: boolean
}

export interface Draft {
  message_id: string
  account_id: number
  from_name: string
  from_addr: string
  to: string
  cc_addrs?: string
  bcc_addrs?: string
  subject: string
  updated_at: string
  scheduled_at?: number
  status?: string
  attempts: number
  last_error?: string
}

export interface DraftAttachment {
  index: number
  filename: string
  content_type: string
  size: number
  url: string
}

export interface CloudAttachment {
  file_id: number
  name: string
  size: number
  token: string
  url: string
  created_at?: string
  expires_at?: string
}

export interface FilesSettings {
  retention_days: number
  max_attachment_bytes: number
}

export interface DraftContent extends Draft {
  text: string
  html?: string
  has_attachments: boolean
  attachments: DraftAttachment[]
  cloud_attachments?: CloudAttachment[]
}

export interface RuleConditions {
  from: string
  subject: string
  text: string
  has_attach?: boolean | null
}

export interface RuleAction {
  type: string
  label_id?: number
  folder_id?: number
}

export interface Rule {
  id: number
  name: string
  enabled: boolean
  account_id: number
  stop: boolean
  conditions: RuleConditions
  actions: RuleAction[]
}

export interface RulePreview {
  matches: number
  samples: MessageSummary[]
}

export interface RuleApplyResult {
  matched: number
  applied: number
  failed: number
  errors: string[] | null
}

export interface VirtualRules {
  state?: '' | 'read' | 'unread'
  flagged_state?: '' | 'yes' | 'no'
  attach_state?: '' | 'yes' | 'no'
  roles?: string[]
  account_ids?: number[]
  label_ids?: number[]
  images?: '' | 'immediate' | 'on_demand'
  // Старые поля: приходят у сохранённых папок до миграции.
  scope?: string
  unread?: boolean
  flagged?: boolean
  has_attach?: boolean
  text?: string
  account_id?: number
  role?: string
  snoozed?: boolean
}

export interface VirtualFolder {
  id: string
  name?: string
  title_key?: string
  builtin?: boolean
  rules: VirtualRules
  count: number
  unread: number
}

export interface PluginInfo {
  id: string
  name: string
  version: string
  description?: string
  icon?: string
  perms?: string[]
  enabled: boolean
}

export interface FilesFolder {
  id: number
  parent_id: number
  name: string
  created_at?: string
}

export interface FilesFile {
  id: number
  folder_id: number
  name: string
  size: number
  mime: string
  retention_days?: number
  deleted_at?: string
  delete_after?: string
  created_at: string
  updated_at?: string
}

export interface FilesUsage {
  used: number
  quota: number
  max_file: number
}

export interface FilesList {
  folder_id: number
  path: FilesFolder[]
  folders: FilesFolder[]
  files: FilesFile[]
  usage: FilesUsage
}

export interface JournalEntry {
  id: number
  at: string
  kind: string
  account_id: number
  message: string
  detail: string
}

export const api = {
  branding: () => request<Branding>('/branding'),
  saveBranding: (payload: Branding) =>
    request<Branding>('/branding', { method: 'PUT', body: JSON.stringify(payload) }),
  session: () => request<SessionInfo>('/session'),
  preferences: () => request<{ preferences: UiPreferences }>('/preferences'),
  savePreferences: (patch: UiPreferences) =>
    request<{ preferences: UiPreferences }>('/preferences', { method: 'PUT', body: JSON.stringify(patch) }),
  auth: () => request<AuthInfo>('/auth'),
  saveLogin: (login: string) =>
    request<AuthInfo>('/auth', { method: 'PUT', body: JSON.stringify({ login }) }),
  login: (loginName: string, password: string) =>
    request<{ authenticated: boolean; csrf: string }>('/login', {
      method: 'POST',
      body: JSON.stringify({ login: loginName, password })
    }),
  logout: () => request<{ ok: boolean }>('/logout', { method: 'POST' }),
  sessionAfterLogout: () => request<SessionInfo>('/session'),
  changePassword: (current: string, next: string) =>
    request<{ authenticated: boolean; csrf: string; has_password: boolean }>('/password', {
      method: 'POST',
      body: JSON.stringify({ current, next })
    }),
  settings: () => request<Settings>('/settings'),
  contacts: (query: string, limit = 8) =>
    request<{ contacts: Contact[] }>(`/contacts?q=${encodeURIComponent(query)}&limit=${limit}`),
  diagnostics: () => request<DiagnosticsView>('/diagnostics'),
  checkAccount: (id: number) => request<AccountCheck>(`/diagnostics/${id}/check`, { method: 'POST' }),
  replyReminder: () => request<ReplyReminderConfig>('/reply-reminder'),
  saveReplyReminder: (payload: ReplyReminderConfig) =>
    request<ReplyReminderConfig>('/reply-reminder', { method: 'PUT', body: JSON.stringify(payload) }),
  reminders: () => request<{ reminders: Reminder[] }>('/reminders'),
  dismissReminder: (id: number) =>
    request<{ ok: boolean }>(`/reminders/${id}/dismiss`, { method: 'POST' }),
  senderLists: () => request<SenderListsConfig>('/sender-lists'),
  saveSenderLists: (payload: Partial<SenderListsConfig>) =>
    request<SenderListsConfig>('/sender-lists', { method: 'PUT', body: JSON.stringify(payload) }),
  autoresponder: () => request<AutoresponderConfig>('/autoresponder'),
  saveAutoresponder: (payload: Partial<AutoresponderConfig>) =>
    request<AutoresponderConfig>('/autoresponder', { method: 'PUT', body: JSON.stringify(payload) }),
  templates: () => request<{ templates: MailTemplate[] }>('/templates'),
  saveTemplates: (templates: MailTemplate[]) =>
    request<{ templates: MailTemplate[] }>('/templates', { method: 'PUT', body: JSON.stringify({ templates }) }),
  signatures: () => request<{ signatures: Signature[] }>('/signatures'),
  saveSignatures: (signatures: Signature[]) =>
    request<{ signatures: Signature[] }>('/signatures', { method: 'PUT', body: JSON.stringify({ signatures }) }),
  accounts: () => request<{ accounts: Account[] }>('/accounts'),
  oauthProviders: () => request<{ providers: OAuthProvider[] }>('/oauth/providers'),
  oauthCatalog: () => request<{ providers: OAuthCatalogProvider[]; redirect_uri: string }>('/oauth/catalog'),
  oauthSaveProvider: (id: string, provider: OAuthProviderPayload) =>
    request<{ ok: boolean }>(`/oauth/providers/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(provider)
    }),
  plugins: () => request<{ plugins: PluginInfo[] }>('/plugins'),
  setPlugin: (id: string, enabled: boolean) =>
    request<{ ok: boolean }>(`/plugins/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify({ enabled })
    }),
  filesList: (folderId = 0) => request<FilesList>(`/files?folder_id=${folderId}`),
  filesCreateFolder: (name: string, parentId: number) =>
    request<FilesFolder>('/files/folders', {
      method: 'POST',
      body: JSON.stringify({ name, parent_id: parentId })
    }),
  filesRenameFolder: (id: number, name: string) =>
    request<FilesFolder>(`/files/folders/${id}`, { method: 'PATCH', body: JSON.stringify({ name }) }),
  filesDeleteFolder: (id: number) =>
    request<{ ok: boolean }>(`/files/folders/${id}`, { method: 'DELETE' }),
  filesUpload: (folderId: number, file: File, onProgress?: (loaded: number, total: number) => void, signal?: AbortSignal) => {
    const form = new FormData()
    form.append('folder_id', String(folderId))
    form.append('file', file)
    return xhrUpload<FilesFile>('/files/upload', form, onProgress, signal)
  },
  filesAttachmentsUpload: (file: File, locale: string, onProgress?: (loaded: number, total: number) => void, signal?: AbortSignal) => {
    const form = new FormData()
    form.append('file', file)
    return xhrUpload<{ file: FilesFile; link: CloudAttachment }>(`/files/attachments?locale=${encodeURIComponent(locale)}`, form, onProgress, signal)
  },
  filesCreateLink: (id: number) => request<CloudAttachment>(`/files/${id}/link`, { method: 'POST' }),
  filesSettings: () => request<FilesSettings>('/files/settings'),
  saveFilesSettings: (retentionDays: number) =>
    request<{ retention_days: number; removed: number; purged?: number; quarantine_days?: number; max_attachment_bytes: number }>('/files/settings', {
      method: 'PUT',
      body: JSON.stringify({ retention_days: retentionDays })
    }),
  filesRename: (id: number, name: string, retentionDays?: number) =>
    request<FilesFile>(`/files/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(retentionDays === undefined ? { name } : { name, retention_days: retentionDays })
    }),
  filesDelete: (id: number) => request<{ ok: boolean; trashed?: boolean }>(`/files/${id}`, { method: 'DELETE' }),
  filesTrash: () => request<{ files: FilesFile[]; quarantine_days: number }>('/files/trash'),
  filesRestore: (id: number) => request<FilesFile>(`/files/${id}/restore`, { method: 'POST' }),
  filesDownloadURL: (id: number) => `${import.meta.env.BASE_URL}api/v1/files/${id}/download`,
  oauthStart: (provider: string, accountId?: number) =>
    request<{ url: string }>('/oauth/start', {
      method: 'POST',
      body: JSON.stringify(accountId ? { provider, account_id: accountId } : { provider })
    }),
  detectAccount: (email: string) =>
    request<DetectedAccount>('/accounts/detect', { method: 'POST', body: JSON.stringify({ email }) }),
  addAccount: (payload: Record<string, unknown>) =>
    request<Account>('/accounts', { method: 'POST', body: JSON.stringify(payload) }),
  updateAccount: (id: number, payload: { name: string; color: string; enabled?: boolean; allow_external_images?: boolean }) =>
    request<Account>(`/accounts/${id}`, { method: 'PATCH', body: JSON.stringify(payload) }),
  updateAccountSettings: (id: number, payload: Record<string, unknown>) =>
    request<Account>(`/accounts/${id}/settings`, { method: 'PUT', body: JSON.stringify(payload) }),
  testAccount: (id: number) => request<{ ok: boolean }>(`/accounts/${id}/test`, { method: 'POST' }),
  syncAccount: (id: number) => request<{ ok: boolean }>(`/accounts/${id}/sync`, { method: 'POST' }),
  deleteAccount: (id: number) => request<{ ok: boolean }>(`/accounts/${id}`, { method: 'DELETE' }),
  folders: () => request<{ folders: Folder[] }>('/folders'),
  createFolder: (accountID: number, name: string) =>
    request<{ ok: boolean }>('/folders', {
      method: 'POST',
      body: JSON.stringify({ account_id: accountID, name })
    }),
  setFolderRole: (id: number, role: string) =>
    request<{ ok: boolean }>(`/folders/${id}/role`, {
      method: 'PATCH',
      body: JSON.stringify({ role })
    }),
  renameFolder: (id: number, name: string) =>
    request<{ ok: boolean }>(`/folders/${id}`, {
      method: 'PATCH',
      body: JSON.stringify({ name })
    }),
  deleteFolder: (id: number, nonempty: boolean) =>
    request<{ ok: boolean }>(`/folders/${id}${nonempty ? '?nonempty=1' : ''}`, { method: 'DELETE' }),
  messages: (folderId: number, beforeId = 0, limit = 50, beforeDate = 0) =>
    request<{ messages: MessageSummary[] }>(
      `/messages?folder_id=${folderId}&before_id=${beforeId}&before_date=${beforeDate}&limit=${limit}`
    ),
  message: (id: number, allowImages = false, virtualId?: string) => {
    const params = new URLSearchParams()
    if (allowImages) params.set('images', '1')
    if (virtualId) params.set('virtual', virtualId)
    const query = params.toString()
    return request<MessageFull>(`/messages/${id}${query ? '?' + query : ''}`)
  },
  thread: (id: number) => request<{ nodes: ThreadNode[] }>(`/messages/${id}/thread`),
  unsubscribeOneClick: (id: number, url: string) =>
    request<{ ok: boolean }>(`/messages/${id}/unsubscribe`, { method: 'POST', body: JSON.stringify({ url }) }),
  snoozeMessage: (id: number, until: number) =>
    request<{ ok: boolean }>(`/messages/${id}/snooze`, { method: 'POST', body: JSON.stringify({ until }) }),
  unsnoozeMessage: (id: number) =>
    request<{ ok: boolean }>(`/messages/${id}/snooze`, { method: 'DELETE' }),
  journalExportURL: (kind = '') =>
    `${import.meta.env.BASE_URL}api/v1/journal/export${kind ? `?kind=${encodeURIComponent(kind)}` : ''}`,
  messageRawURL: (id: number) => `${import.meta.env.BASE_URL}api/v1/messages/${id}/raw`,
  messageAttachmentsURL: (id: number) => `${import.meta.env.BASE_URL}api/v1/messages/${id}/attachments.zip`,
  sync: () => request<{ started: boolean }>('/sync', { method: 'POST' }),
  syncStatus: () => request<SyncStatus>('/sync/status'),
  search: (query: string, limit = 50, scope: SearchScope = {}) => {
    const params = new URLSearchParams({ q: query, limit: String(limit) })
    if (scope.folderId) params.set('folder_id', String(scope.folderId))
    if (scope.labelId) params.set('label_id', String(scope.labelId))
    if (scope.virtualId) params.set('virtual_id', scope.virtualId)
    return request<{ messages: MessageSummary[] }>(`/search?${params.toString()}`)
  },
  themes: () => request<ThemesResponse>('/themes'),
  installTheme: (file: File) => {
    const form = new FormData()
    form.append('file', file)
    return request<ThemeManifest>('/themes/install', { method: 'POST', body: form })
  },
  activateTheme: (id: string) =>
    request<{ ok: boolean }>('/themes/active', { method: 'PUT', body: JSON.stringify({ id }) }),
  setThemeOptions: (id: string, options: Record<string, string | boolean>) =>
    request<{ ok: boolean }>('/themes/options', {
      method: 'PUT',
      body: JSON.stringify({ id, options })
    }),
  deleteTheme: (id: string) => request<{ ok: boolean }>(`/themes/${id}`, { method: 'DELETE' }),
  themeDownloadURL: (id: string) => `${import.meta.env.BASE_URL}api/v1/themes/${encodeURIComponent(id)}/download`,
  themeFileURL: (path: string) => `${import.meta.env.BASE_URL}${path.replace(/^\//, '')}`,
  rules: () => request<{ rules: Rule[] }>('/rules'),
  reorderRules: (ids: number[]) =>
    request<{ ok: boolean }>('/rules/reorder', { method: 'POST', body: JSON.stringify({ ids }) }),
  createRule: (payload: Record<string, unknown>) =>
    request<Rule>('/rules', { method: 'POST', body: JSON.stringify(payload) }),
  updateRule: (id: number, payload: Record<string, unknown>) =>
    request<Rule>(`/rules/${id}`, { method: 'PUT', body: JSON.stringify(payload) }),
  deleteRule: (id: number) => request<{ ok: boolean }>(`/rules/${id}`, { method: 'DELETE' }),
  setRuleEnabled: (id: number, enabled: boolean) =>
    request<{ ok: boolean }>(`/rules/${id}`, { method: 'PATCH', body: JSON.stringify({ enabled }) }),
  previewRule: (id: number) => request<RulePreview>(`/rules/${id}/preview`),
  applyRule: (id: number) => request<RuleApplyResult>(`/rules/${id}/apply`, { method: 'POST' }),
  virtualFolders: () => request<{ virtual: VirtualFolder[] }>('/virtual'),
  updateVirtualFolder: (id: string, payload: Record<string, unknown>) =>
    request<VirtualFolder>(`/virtual/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload)
    }),
  createVirtualFolder: (payload: Record<string, unknown>) =>
    request<VirtualFolder>('/virtual', { method: 'POST', body: JSON.stringify(payload) }),
  deleteVirtualFolder: (id: string) =>
    request<{ ok: boolean }>(`/virtual/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  reorderVirtualFolders: (ids: string[]) =>
    request<{ ok: boolean }>('/virtual/order', { method: 'POST', body: JSON.stringify({ ids }) }),
  virtualMessages: (id: string, beforeId = 0, limit = 50, beforeDate = 0) =>
    request<{ messages: MessageSummary[] }>(
      `/virtual/${encodeURIComponent(id)}/messages?before_id=${beforeId}&before_date=${beforeDate}&limit=${limit}`
    ),
  labels: () => request<{ labels: Label[] }>('/labels'),
  createLabel: (name: string, keyword: string, color: string) =>
    request<Label>('/labels', { method: 'POST', body: JSON.stringify({ name, keyword, color }) }),
  updateLabel: (id: number, payload: { color?: string; name?: string }) =>
    request<{ ok: boolean }>(`/labels/${id}`, { method: 'PATCH', body: JSON.stringify(payload) }),
  updateLabelColor: (id: number, color: string) =>
    request<{ ok: boolean }>(`/labels/${id}`, { method: 'PATCH', body: JSON.stringify({ color }) }),
  deleteLabel: (id: number) => request<{ ok: boolean }>(`/labels/${id}`, { method: 'DELETE' }),
  labelMessages: (labelId: number, beforeId = 0, limit = 50, beforeDate = 0) =>
    request<{ messages: MessageSummary[] }>(
      `/labels/${labelId}/messages?before_id=${beforeId}&before_date=${beforeDate}&limit=${limit}`
    ),
  setFlags: (id: number, flags: { seen?: boolean; flagged?: boolean }) =>
    request<{ ok: boolean }>(`/messages/${id}/flags`, {
      method: 'POST',
      body: JSON.stringify(flags)
    }),
  moveMessage: (id: number, folderId: number) =>
    request<{ ok: boolean }>(`/messages/${id}/move`, {
      method: 'POST',
      body: JSON.stringify({ folder_id: folderId })
    }),
  deleteMessage: (id: number) =>
    request<{ ok: boolean }>(`/messages/${id}`, { method: 'DELETE' }),
  bulkFolder: (folderId: number, action: 'mark_read') =>
    request<{ updated: number; failed: number; errors: string[] }>(`/folders/${folderId}/bulk`, {
      method: 'POST',
      body: JSON.stringify({ action })
    }),
  bulkAction: (ids: number[], action: string, folderId = 0) =>
    request<{ updated: number; failed: number; errors: string[] | null }>('/messages/bulk', {
      method: 'POST',
      body: JSON.stringify({ ids, action, folder_id: folderId })
    }),
  setMessageLabels: (id: number, add: number[], remove: number[]) =>
    request<{ ok: boolean }>(`/messages/${id}/labels`, {
      method: 'POST',
      body: JSON.stringify({ add, remove })
    }),
  journal: (limit = 100, kind = '') =>
    request<{ entries: JournalEntry[] }>(`/journal?limit=${limit}&kind=${encodeURIComponent(kind)}`),
  clearJournal: () => request<{ ok: boolean; removed: number }>('/journal', { method: 'DELETE' }),
  send: (form: FormData) =>
    request<{ ok: boolean }>('/send', { method: 'POST', body: form }),
  saveDraft: (form: FormData) => request<Draft>('/drafts/save', { method: 'POST', body: form }),
  drafts: () => request<{ drafts: Draft[] }>('/drafts'),
  draftContent: (id: string) => request<DraftContent>(`/drafts/${encodeURIComponent(id)}`),
  messageAsDraft: (id: number) => request<DraftContent>(`/messages/${id}/draft`, { method: 'POST' }),
  sendDraft: (id: string, scheduledAt?: number) =>
    request<Draft>(`/drafts/${encodeURIComponent(id)}/send`, {
      method: 'POST',
      body: JSON.stringify({ scheduled_at: scheduledAt ?? 0 })
    }),
  cancelDraft: (id: string) =>
    request<{ ok: boolean }>(`/drafts/${encodeURIComponent(id)}/cancel`, { method: 'POST' }),
  deleteDraft: (id: string) =>
    request<{ ok: boolean }>(`/drafts/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

/** Абсолютный адрес скачивания вложения или картинки. */
export function absoluteURL(path: string): string {
  if (/^https?:\/\//i.test(path)) return path
  return path.startsWith('/') ? path : BASE + path
}

export interface ThemeOptionValue {
  value: string
  label: string
}

export interface ThemeOption {
  type: 'select' | 'boolean'
  title: string
  default: string | boolean
  values?: ThemeOptionValue[]
}

export interface ThemeManifest {
  id: string
  name: string
  version: string
  author?: string
  description?: string
  css: string
  preview?: string
  options?: Record<string, ThemeOption>
}

export interface ThemeInfo extends ThemeManifest {
  preview_url?: string
  css_url: string
  active: boolean
}

export interface ThemesResponse {
  themes: ThemeInfo[]
  active: string
  options: Record<string, string | boolean>
  manifest: ThemeManifest
  css_url: string
  templates: Record<string, string>
}
