import { test, expect, type Page, type Route } from '@playwright/test'
import fs from 'node:fs'
import path from 'node:path'

// Браузерный смоук на фикстурах: настоящий фронтенд, тема default из
// internal/themes, но API подменён. Проверяет сценарии, которые уже ломались:
// автоподгрузка и удаление всей страницы, поиск в разделе и выделение при
// фоновом событии, единое удаление без подтверждений, внешние ссылки,
// устаревший фоновый ответ и повтор после ошибки.

const repoRoot = path.resolve(process.cwd(), '..')
const themeDir = path.join(repoRoot, 'internal', 'themes', 'default')
const manifest = JSON.parse(fs.readFileSync(path.join(themeDir, 'theme.json'), 'utf8')) as {
  templates?: Record<string, string>
}
const templates = Object.fromEntries(
  Object.entries(manifest.templates ?? {}).map(([key, rel]) => [
    key,
    fs.readFileSync(path.join(themeDir, rel), 'utf8')
  ])
)
const THEME_MIME: Record<string, string> = {
  '.css': 'text/css; charset=utf-8',
  '.html': 'text/html; charset=utf-8',
  '.woff2': 'font/woff2'
}

interface SeedMessage {
  id: number
  folder_id?: number
  message_id?: string
  subject?: string
  from_name?: string
  from_addr?: string
  html?: string
  text?: string
  seen?: boolean
  flagged?: boolean
}

interface State {
  messages: (SeedMessage & { folder_id: number; seen: boolean; flagged: boolean })[]
  requests: { method: string; path: string; body: string; query: string }[]
  external: string[]
  listLoads: number
  delaySecondFirstPage: boolean
  failSecondPage: boolean
  threadNodes: Record<number, unknown[]>
  filesEnabled: boolean
  filesRetention: number
  uploadDelayMs: number
  oauthConfigured: string[]
  oauthProviderNames: Record<string, string>
  files: { id: number; folder_id: number; name: string; size: number; mime: string; retention_days?: number; created_at: string }[]
  trash: { id: number; folder_id: number; name: string; size: number; mime: string; retention_days?: number; created_at: string; deleted_at: string; delete_after: string }[]
  fileFolders: { id: number; parent_id: number; name: string; created_at: string }[]
  holdBulk: boolean
  bulkStarted: Promise<void>
  releaseBulk: () => void
  secondLoadStarted: () => void
  secondLoadPromise: Promise<void>
}

const OAUTH_CATALOG = [
  {
    id: 'google', name: 'Google', client_id: 'google-client-id',
    auth_url: 'https://accounts.google.com/o/oauth2/v2/auth', token_url: 'https://oauth2.googleapis.com/token',
    userinfo_url: 'https://openidconnect.googleapis.com/v1/userinfo',
    scopes: ['openid', 'email', 'https://mail.google.com/'], email_fields: ['email'],
    imap_host: 'imap.gmail.com', imap_port: 993, imap_security: 'ssl',
    smtp_host: 'smtp.gmail.com', smtp_port: 465, smtp_security: 'ssl',
    token_auth: 'form', userinfo_method: 'GET', extra_auth_params: { access_type: 'offline', prompt: 'consent' }
  },
  {
    id: 'yandex', name: 'Яндекс', client_id: '',
    auth_url: 'https://oauth.yandex.ru/authorize', token_url: 'https://oauth.yandex.ru/token',
    userinfo_url: 'https://login.yandex.ru/info?format=json',
    scopes: ['mail:imap_full', 'mail:smtp', 'login:email', 'login:info'], email_fields: ['default_email', 'email', 'emails'],
    imap_host: 'imap.yandex.ru', imap_port: 993, imap_security: 'ssl',
    smtp_host: 'smtp.yandex.ru', smtp_port: 465, smtp_security: 'ssl',
    token_auth: 'form', userinfo_method: 'GET'
  },
  {
    id: 'mailru', name: 'Mail.ru', client_id: '',
    auth_url: 'https://oauth.mail.ru/login', token_url: 'https://oauth.mail.ru/token',
    userinfo_url: 'https://oauth.mail.ru/api/v1/oidc/userinfo',
    scopes: ['openid', 'email', 'profile', 'mail.imap', 'offline_access'], email_fields: ['email', 'default_email', 'emails'],
    imap_host: 'imap.mail.ru', imap_port: 993, imap_security: 'ssl',
    smtp_host: 'smtp.mail.ru', smtp_port: 465, smtp_security: 'ssl',
    token_auth: 'basic', userinfo_method: 'POST', extra_auth_params: { prompt: 'consent' }
  },
  {
    id: 'outlook', name: 'Outlook / Microsoft 365', client_id: '',
    auth_url: 'https://login.microsoftonline.com/common/oauth2/v2.0/authorize',
    token_url: 'https://login.microsoftonline.com/common/oauth2/v2.0/token',
    userinfo_url: 'https://graph.microsoft.com/oidc/userinfo',
    scopes: ['openid', 'profile', 'email', 'offline_access', 'https://outlook.office.com/IMAP.AccessAsUser.All', 'https://outlook.office.com/SMTP.Send'],
    email_fields: ['email', 'preferred_username', 'upn'],
    imap_host: 'outlook.office365.com', imap_port: 993, imap_security: 'ssl',
    smtp_host: 'smtp.office365.com', smtp_port: 587, smtp_security: 'starttls',
    token_auth: 'form', userinfo_method: 'GET'
  }
]

const FOLDERS = [
  { id: 1, name: 'INBOX', role: 'inbox' },
  { id: 2, name: 'Trash', role: 'trash' },
  { id: 3, name: 'Drafts', role: 'drafts' }
]

function folderOf(id: number) {
  return FOLDERS.find((folder) => folder.id === id) ?? FOLDERS[0]
}

function summary(message: SeedMessage & { folder_id: number; seen: boolean; flagged: boolean }) {
  const folder = folderOf(message.folder_id)
  const date = new Date(Date.parse('2026-01-01T12:00:00Z') - message.id * 60_000).toISOString()
  return {
    id: message.id,
    message_id: message.message_id ?? `msg-${message.id}@test`,
    account_id: 1,
    folder_id: message.folder_id,
    uid: message.id,
    subject: message.subject ?? `Письмо ${message.id}`,
    from_name: message.from_name ?? 'Отправитель',
    from_addr: message.from_addr ?? 'sender@example.org',
    to: 'me@example.org',
    date,
    seen: message.seen,
    flagged: message.flagged,
    has_attach: false,
    snippet: 'Краткий текст письма',
    folder_name: folder.name,
    folder_role: folder.role,
    labels: []
  }
}

function full(message: SeedMessage & { folder_id: number; seen: boolean; flagged: boolean }) {
  return {
    ...summary(message),
    text: message.text ?? `Текст письма ${message.id}`,
    html: message.html ?? `<p>Тело письма ${message.id}</p>`,
    headers: [{ name: 'From', value: 'sender@example.org' }],
    attachments: [],
    images_allowed: true,
    has_remote_images: false
  }
}

function pageOf(list: ReturnType<typeof summary>[], beforeId: number, limit: number) {
  const sorted = [...list].sort((a, b) => b.id - a.id)
  const filtered = beforeId > 0 ? sorted.filter((item) => item.id < beforeId) : sorted
  return filtered.slice(0, limit)
}

async function openApp(page: Page, messages: SeedMessage[], options: { route?: string; delaySecondFirstPage?: boolean; failSecondPage?: boolean; threadNodes?: Record<number, unknown[]>; holdBulk?: boolean; filesEnabled?: boolean; uploadDelayMs?: number } = {}) {
  let releaseBulkGate!: () => void
  const bulkGate = new Promise<void>((resolve) => { releaseBulkGate = resolve })
  let markBulkStarted!: () => void
  const bulkStarted = new Promise<void>((resolve) => { markBulkStarted = resolve })
  let secondLoadStarted!: () => void
  const secondLoadPromise = new Promise<void>((resolve) => { secondLoadStarted = resolve })
  const state: State = {
    messages: messages.map((message) => ({
      ...message,
      folder_id: message.folder_id ?? 1,
      seen: message.seen ?? true,
      flagged: message.flagged ?? false
    })),
    requests: [],
    external: [],
    listLoads: 0,
    delaySecondFirstPage: options.delaySecondFirstPage ?? false,
    failSecondPage: options.failSecondPage ?? false,
    threadNodes: options.threadNodes ?? {},
    filesEnabled: options.filesEnabled ?? false,
    filesRetention: 30,
    uploadDelayMs: options.uploadDelayMs ?? 0,
    oauthConfigured: ['google'],
    oauthProviderNames: { google: 'Google' },
    files: [],
    trash: [],
    fileFolders: [],
    holdBulk: options.holdBulk ?? false,
    bulkStarted,
    releaseBulk: () => releaseBulkGate(),
    secondLoadStarted,
    secondLoadPromise
  }

  await page.addInitScript(() => {
    class FakeEventSource extends EventTarget {
      constructor(_url: string) { super(); (window as unknown as { __fakeES: EventTarget }).__fakeES = this }
      close() {}
    }
    ;(window as unknown as { EventSource: typeof EventSource }).EventSource = FakeEventSource as unknown as typeof EventSource
  })

  await page.route('**/*', async (route: Route) => {
    const request = route.request()
    const url = new URL(request.url())
    const base = 'http://127.0.0.1:5175'
    if (url.origin !== base) {
      state.external.push(request.url())
      await route.abort()
      return
    }
    if (!url.pathname.startsWith('/mail2one/api/v1/')) {
      await route.continue()
      return
    }
    const p = decodeURIComponent(url.pathname.slice('/mail2one/api/v1'.length))
    const method = request.method()
    const body = request.postData() ?? ''
    if (!(method === 'GET' && p.startsWith('/themes/default/files/'))) {
      state.requests.push({ method, path: p, body, query: url.search })
    }

    if (method === 'GET' && p.startsWith('/themes/default/files/')) {
      const rel = decodeURIComponent(p.slice('/themes/default/files/'.length))
      const file = path.join(themeDir, rel)
      if (!file.startsWith(themeDir) || !fs.existsSync(file)) {
        await route.fulfill({ status: 404, body: 'not found' })
        return
      }
      const ext = path.extname(file)
      await route.fulfill({ status: 200, contentType: THEME_MIME[ext] ?? 'application/octet-stream', body: fs.readFileSync(file) })
      return
    }

    const json = (data: unknown, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(data) })

    if (method === 'GET' && p === '/themes') {
      const css = '/api/v1/themes/default/files/theme.css?v=smoke'
      await json({
        themes: [{ ...manifest, css_url: css, active: true, preview_url: '' }],
        active: 'default',
        options: { density: 'normal', layout: '12+3' },
        manifest,
        css_url: css,
        templates
      })
      return
    }
    if (method === 'GET' && p === '/session') {
      await json({ authenticated: true, has_password: true, locked: false, csrf: 'smoke-csrf', base_path: '/mail2one', sync_every: '5m' })
      return
    }
    if (method === 'GET' && p === '/auth') { await json({ login: 'admin' }); return }
    if (method === 'GET' && p === '/branding') { await json({ title: 'mail2one', icon: '' }); return }
    if (method === 'GET' && p === '/preferences') {
      await json({ preferences: { page_size: 100, reading_action: 'list', send_delay: 0, idle_lock_minutes: 0, sidebar_collapsed: false, send_shortcut: 'ctrl-enter', theme_mode: 'light', locale: 'ru' } })
      return
    }
    if (method === 'PUT' && p === '/preferences') { await json({ preferences: {} }); return }
    if (method === 'GET' && p === '/accounts') {
      await json({ accounts: [{ id: 1, email: 'test@example.org', name: 'Test', color: 'blue', enabled: true, imap_host: 'imap.test', imap_port: 993, imap_security: 'ssl', imap_user: 'test@example.org', smtp_host: 'smtp.test', smtp_port: 465, smtp_security: 'ssl', smtp_user: 'test@example.org' }] })
      return
    }
    if (method === 'GET' && p === '/diagnostics') {
      await json({ server_time: '2026-01-01T12:00:00Z', sync: { running: false, last_at: '', last_error: '', progress: '' }, error_count: 0, accounts: [] })
      return
    }
    if (method === 'GET' && p === '/plugins') {
      await json({ plugins: [{ id: 'files', name: 'Облако', version: '1.0.0', description: 'Файловый сервер', icon: 'cloud', enabled: state.filesEnabled }] })
      return
    }
    if (method === 'PUT' && p === '/plugins/files') {
      const parsed = JSON.parse(body || '{}') as { enabled?: boolean }
      state.filesEnabled = Boolean(parsed.enabled)
      await json({ ok: true })
      return
    }
    if (p === '/files' && method === 'GET') {
      if (!state.filesEnabled) { await json({ error: 'files.disabled', detail: 'плагин выключен' }, 403); return }
      const folderId = Number(url.searchParams.get('folder_id') ?? 0)
      await json({
        folder_id: folderId,
        path: folderId === 0 ? [] : state.fileFolders.filter((f) => f.id === folderId),
        folders: state.fileFolders.filter((f) => f.parent_id === folderId),
        files: state.files.filter((f) => f.folder_id === folderId),
        usage: { used: state.files.reduce((sum, f) => sum + f.size, 0), quota: 20 * 1024 * 1024 * 1024, max_file: 1024 * 1024 * 1024 }
      })
      return
    }
    if (method === 'GET' && p === '/files/settings') {
      await json({ retention_days: state.filesRetention, max_attachment_bytes: 25 * 1024 * 1024 })
      return
    }
    if (method === 'PUT' && p === '/files/settings') {
      const parsed = JSON.parse(body || '{}') as { retention_days?: number }
      state.filesRetention = Number(parsed.retention_days ?? state.filesRetention)
      await json({ retention_days: state.filesRetention, removed: 0, max_attachment_bytes: 25 * 1024 * 1024 })
      return
    }
    if (method === 'POST' && p === '/files/attachments') {
      if (!state.filesEnabled) { await json({ error: 'files.disabled' }, 403); return }
      const raw = request.postDataBuffer()?.toString('utf8') ?? ''
      const match = /filename="([^"]+)"/.exec(raw)
      const id = state.files.length + 100
      const name = match?.[1] ?? 'attachment.bin'
      const file = { id, folder_id: 2, name, size: 30 * 1024 * 1024, mime: 'application/octet-stream', retention_days: state.filesRetention, created_at: '2026-01-01T12:00:00Z' }
      state.files.push(file)
      await json({
        file,
        link: { file_id: id, name, size: file.size, token: 'cloud-token-' + id, url: 'https://mail.unr.ru/api/v1/public/files/cloud-token-' + id, expires_at: '2027-01-20T10:00:00Z' }
      }, 201)
      return
    }
    if (method === 'POST' && p.startsWith('/files/') && p.endsWith('/link')) {
      if (!state.filesEnabled) { await json({ error: 'files.disabled' }, 403); return }
      const id = Number(p.split('/')[2])
      const file = state.files.find((item) => item.id === id)
      if (!file) { await json({ error: 'files.not_found' }, 404); return }
      await json({ file_id: id, name: file.name, size: file.size, token: 'cloud-token-' + id, url: 'https://mail.unr.ru/api/v1/public/files/cloud-token-' + id, expires_at: '2027-01-20T10:00:00Z' }, 201)
      return
    }
    if (method === 'POST' && p === '/files/upload') {
      if (!state.filesEnabled) { await json({ error: 'files.disabled' }, 403); return }
      const raw = request.postDataBuffer()?.toString('utf8') ?? ''
      const match = /filename="([^"]+)"/.exec(raw)
      if (state.uploadDelayMs > 0) await new Promise((resolve) => setTimeout(resolve, state.uploadDelayMs))
      const file = { id: state.files.length + 1, folder_id: 0, name: match?.[1] ?? 'file.txt', size: 5, mime: 'text/plain', retention_days: state.filesRetention, created_at: '2026-01-01T12:00:00Z' }
      state.files.push(file)
      await json(file, 201)
      return
    }
    if (method === 'PATCH' && p.startsWith('/files/') && !p.includes('/folders/')) {
      const id = Number(p.split('/')[2])
      const parsed = JSON.parse(body || '{}') as { name?: string; retention_days?: number }
      const file = state.files.find((item) => item.id === id)
      if (!file) { await json({ error: 'files.not_found' }, 404); return }
      if (parsed.name) file.name = parsed.name
      if (parsed.retention_days !== undefined) file.retention_days = parsed.retention_days
      await json(file)
      return
    }
    if (method === 'GET' && p === '/files/trash') {
      if (!state.filesEnabled) { await json({ error: 'files.disabled' }, 403); return }
      await json({ files: state.trash, quarantine_days: 30 })
      return
    }
    if (method === 'POST' && p.startsWith('/files/') && p.endsWith('/restore')) {
      const id = Number(p.split('/')[2])
      const item = state.trash.find((f) => f.id === id)
      if (!item) { await json({ error: 'files.not_found' }, 404); return }
      state.trash = state.trash.filter((f) => f.id !== id)
      const { deleted_at: _deleted, delete_after: _after, ...file } = item
      state.files.push(file)
      await json(file)
      return
    }
    if (method === 'DELETE' && p.startsWith('/files/')) {
      const id = Number(p.split('/').pop())
      const inTrash = state.trash.find((f) => f.id === id)
      if (inTrash) {
        state.trash = state.trash.filter((f) => f.id !== id)
        await json({ ok: true, trashed: false })
        return
      }
      const file = state.files.find((f) => f.id === id)
      if (file) {
        state.files = state.files.filter((f) => f.id !== id)
        state.trash.push({ ...file, deleted_at: '2026-01-02T12:00:00Z', delete_after: '2026-02-01T12:00:00Z' })
      }
      await json({ ok: true, trashed: true })
      return
    }
    if (method === 'GET' && p === '/oauth/providers') {
      await json({ providers: state.oauthConfigured.map((id) => ({ id, name: state.oauthProviderNames[id] ?? id })) })
      return
    }
    if (method === 'GET' && p === '/oauth/catalog') {
      await json({
        providers: OAUTH_CATALOG.map((provider) => {
          const configured = state.oauthConfigured.includes(provider.id)
          return { ...provider, configured, has_secret: configured, client_id: configured ? provider.client_id : '' }
        }),
        redirect_uri: 'https://mail.unr.ru/api/v1/oauth/callback'
      })
      return
    }
    if (method === 'PUT' && p.startsWith('/oauth/providers/')) {
      const id = p.slice('/oauth/providers/'.length)
      const payload = JSON.parse(body || '{}') as { name?: string; client_id?: string; client_secret?: string; auth_url?: string }
      if (!payload.client_id || !payload.auth_url) {
        await json({ error: 'oauth.invalid', detail: 'нужны поля провайдера' }, 400)
        return
      }
      if (!state.oauthConfigured.includes(id)) state.oauthConfigured.push(id)
      state.oauthProviderNames[id] = payload.name || id
      await json({ ok: true })
      return
    }
    if (method === 'POST' && p === '/oauth/start') {
      const payload = JSON.parse(body || '{}') as { provider?: string }
      await json({ url: `/mail2one/?settings=accounts&oauth=ok&provider=${payload.provider ?? 'google'}` })
      return
    }
    if (method === 'GET' && p === '/folders') {
      const folders = FOLDERS.map((folder) => {
        const rows = state.messages.filter((message) => message.folder_id === folder.id)
        return {
          id: folder.id,
          account_id: 1,
          account_email: 'test@example.org',
          name: folder.name,
          role: folder.role,
          total: rows.length,
          unread: rows.filter((message) => !message.seen).length
        }
      })
      await json({ folders })
      return
    }
    if (method === 'GET' && p === '/labels') { await json({ labels: [] }); return }
    if (method === 'GET' && p === '/virtual') {
      const inbox = state.messages.filter((message) => message.folder_id === 1)
      await json({ virtual: [{ id: 'custom:7', name: 'Все входящие', rules: { roles: ['inbox'] }, count: inbox.length, unread: inbox.filter((m) => !m.seen).length }] })
      return
    }
    if (method === 'GET' && p === '/sync/status') { await json({ running: false, last_at: '', last_error: '', progress: '' }); return }
    if (method === 'GET' && p === '/reminders') { await json({ reminders: [] }); return }
    if (method === 'GET' && p === '/templates') { await json({ templates: [] }); return }
    if (method === 'GET' && p === '/signatures') { await json({ signatures: [] }); return }
    if (method === 'GET' && p === '/contacts') { await json({ contacts: [] }); return }
    if (method === 'GET' && p === '/drafts') {
      const hasDraft = state.messages.some((message) => message.folder_id === 3)
      await json({ drafts: hasDraft ? [{ message_id: 'draft-1@test', account_id: 1, from_name: 'Я', from_addr: 'me@example.org', to: 'to@example.org', subject: 'Черновик с файлом', updated_at: '2026-01-01T10:00:00Z', status: 'saved', attempts: 0 }] : [] })
      return
    }
    if (method === 'GET' && p === '/drafts/draft-1@test') {
      await json({ message_id: 'draft-1@test', account_id: 1, from_name: 'Я', from_addr: 'me@example.org', to: 'to@example.org', cc_addrs: '', subject: 'Черновик с файлом', cc_addrs: '', bcc_addrs: '', text: 'Текст черновика', has_attachments: true, attachments: [{ index: 0, filename: 'отчёт.txt', content_type: 'text/plain', size: 6, url: '/mail2one/api/v1/drafts/draft-1%40test/attachments/0' }] })
      return
    }
    if (method === 'GET' && p === '/drafts/draft-1@test/attachments/0') {
      await route.fulfill({ status: 200, contentType: 'text/plain', body: 'данные' })
      return
    }
    if (method === 'POST' && p === '/drafts/save') {
      await json({ message_id: 'draft-new@test', account_id: 1, from_name: 'Test', from_addr: 'test@example.org', to: 'to@example.org', subject: 'HTML тест', updated_at: '2026-01-01T10:00:00Z', status: '', attempts: 0 })
      return
    }
    if (method === 'POST' && p === '/drafts/draft-new@test/send') {
      await json({ message_id: 'draft-new@test', account_id: 1, from_name: 'Test', from_addr: 'test@example.org', to: 'to@example.org', subject: 'HTML тест', updated_at: '2026-01-01T10:00:00Z', status: 'pending', attempts: 0 })
      return
    }
    if (method === 'POST' && /^\/drafts\/[^/]+\/send$/.test(p)) {
      await json({ message_id: decodeURIComponent(p.split('/')[2]), account_id: 1, from_name: 'Я', from_addr: 'me@example.org', to: 'to@example.org', subject: 'Черновик с файлом', updated_at: '2026-01-01T10:00:00Z', status: 'pending', scheduled_at: Math.floor(Date.now() / 1000) + 5, attempts: 0 })
      return
    }
    if (method === 'POST' && /^\/messages\/\d+\/draft$/.test(p)) {
      const id = Number(p.split('/')[2])
      const item = state.messages.find((message) => message.id === id)
      if (!item) { await json({ error: 'core.not_found' }, 404); return }
      await json({
        message_id: item.message_id ?? `moved-${id}@test`, account_id: 1,
        from_name: 'Test', from_addr: 'test@example.org',
        to: 'to@example.org', cc_addrs: 'copy@example.org', bcc_addrs: 'hidden@example.org',
        subject: item.subject ?? '', text: 'Тело перенесённого письма', html: '<p>Тело перенесённого письма</p>',
        has_attachments: false, attachments: [], cloud_attachments: []
      })
      return
    }
    if (method === 'GET' && p === '/messages') {
      const folderId = Number(url.searchParams.get('folder_id') ?? 0)
      const beforeId = Number(url.searchParams.get('before_id') ?? 0)
      const limit = Number(url.searchParams.get('limit') ?? 100)
      if (folderId === 1 && beforeId === 0) {
        state.listLoads += 1
        if (state.delaySecondFirstPage && state.listLoads === 2) {
          const snapshot = pageOf(state.messages.filter((m) => m.folder_id === folderId).map(summary), beforeId, limit)
          state.secondLoadStarted()
          await new Promise((resolve) => setTimeout(resolve, 1500))
          await json({ messages: snapshot })
          return
        }
      }
      if (beforeId > 0 && state.failSecondPage) {
        state.failSecondPage = false
        await json({ error: 'test' }, 500)
        return
      }
      const rows = pageOf(state.messages.filter((message) => message.folder_id === folderId).map(summary), beforeId, limit)
      await json({ messages: rows })
      return
    }
    const virtualMatch = p.match(/^\/virtual\/(.+)\/messages$/)
    if (method === 'GET' && virtualMatch) {
      const beforeId = Number(url.searchParams.get('before_id') ?? 0)
      const limit = Number(url.searchParams.get('limit') ?? 100)
      const inbox = state.messages.filter((message) => message.folder_id === 1).map(summary)
      await json({ messages: pageOf(inbox, beforeId, limit) })
      return
    }
    if (method === 'GET' && p === '/search') {
      const q = (url.searchParams.get('q') ?? '').toLowerCase()
      const virtualId = url.searchParams.get('virtual_id') ?? ''
      const terms = q.split(/\s+/).filter((term) => term && !term.includes(':'))
      let pool = state.messages
      if (/in:trash/.test(q)) pool = pool.filter((message) => message.folder_id === 2)
      else if (virtualId === 'custom:7') pool = pool.filter((message) => message.folder_id === 1)
      const matches = pool
        .filter((message) => terms.every((term) => `${message.subject ?? ''} ${message.text ?? ''}`.toLowerCase().includes(term)))
        .map(summary)
        .sort((a, b) => b.id - a.id)
      await json({ messages: matches.slice(0, 200) })
      return
    }
    const threadMatch = p.match(/^\/messages\/(\d+)\/thread$/)
    if (method === 'GET' && threadMatch) {
      await json({ nodes: state.threadNodes[Number(threadMatch[1])] ?? [] })
      return
    }
    const messageMatch = p.match(/^\/messages\/(\d+)$/)
    if (method === 'GET' && messageMatch) {
      const found = state.messages.find((message) => message.id === Number(messageMatch[1]))
      if (!found) { await json({ error: 'common.not_found' }, 404); return }
      await json(full(found))
      return
    }
    if (method === 'DELETE' && messageMatch) {
      const id = Number(messageMatch[1])
      state.messages = state.messages.filter((message) => message.id !== id)
      await json({ ok: true })
      return
    }
    const flagsMatch = p.match(/^\/messages\/(\d+)\/flags$/)
    if (method === 'POST' && flagsMatch) {
      const found = state.messages.find((message) => message.id === Number(flagsMatch[1]))
      const parsed = JSON.parse(body || '{}') as { seen?: boolean; flagged?: boolean }
      if (found) {
        if (typeof parsed.seen === 'boolean') found.seen = parsed.seen
        if (typeof parsed.flagged === 'boolean') found.flagged = parsed.flagged
      }
      await json({ ok: true })
      return
    }
    if (method === 'POST' && p === '/messages/bulk') {
      const parsed = JSON.parse(body || '{}') as { ids?: number[]; action?: string }
      if (state.holdBulk) {
        markBulkStarted()
        await bulkGate
      }
      if (parsed.action === 'delete') {
        const ids = new Set(parsed.ids ?? [])
        state.messages = state.messages.filter((message) => !ids.has(message.id))
      }
      await json({ updated: (parsed.ids ?? []).length, failed: 0, errors: null })
      return
    }
    if (method === 'GET') { await json({ messages: [], folders: [], labels: [], virtual: [], accounts: [], drafts: [], reminders: [] }); return }
    await json({ ok: true })
  })

  await page.goto(`/mail2one/${options.route ?? '?folder=1'}`)
  await expect(page.locator('.app-shell')).toBeVisible()
  return state
}

test('автоподгрузка по сенсору и удаление всех загруженных строк', async ({ page }) => {
  const state = await openApp(page, Array.from({ length: 120 }, (_, index) => ({ id: index + 1, subject: `Письмо ${index + 1}` })))
  await expect(page.locator('.mail-row')).toHaveCount(100)
  await page.evaluate(() => { const list = document.querySelector<HTMLElement>('.mail-list'); if (list) list.scrollTop = list.scrollHeight })
  await expect(page.locator('.mail-row')).toHaveCount(120)
  expect(state.requests.some((r) => r.path === '/messages' && r.query.includes('before_id=') && !r.query.includes('before_id=0'))).toBe(true)

  // Свежий экран: удаляем все 100 загруженных, сенсор должен сам догрузить 20.
  await page.goto('/mail2one/?folder=1')
  await expect(page.locator('.mail-row')).toHaveCount(100)
  await page.locator('.mail-list-pane .list-select, .mail-list-pane .list-toolbar > .row-check').first().click()
  await expect(page.locator('.mail-row.is-checked')).toHaveCount(100)
  const bulkDelete = page.locator('.mail-list-pane .list-toolbar-actions button[title="Удалить"]').first()
  await bulkDelete.click()
  await expect(page.locator('.mail-row')).toHaveCount(20)
  await expect(page.locator('.mail-empty-title')).toBeHidden()
  expect(state.requests.some((r) => r.method === 'POST' && r.path === '/messages/bulk' && r.body.includes('"action":"delete"'))).toBe(true)
})

test('поиск в разделе и выделение переживают фоновое событие', async ({ page }) => {
  const inbox = Array.from({ length: 8 }, (_, index) => ({ id: 100 + index, folder_id: 1, subject: `Bybit: вход ${index + 1}` }))
  const trash = Array.from({ length: 3 }, (_, index) => ({ id: 200 + index, folder_id: 2, subject: `Bybit: корзина ${index + 1}` }))
  const state = await openApp(page, [...inbox, ...trash, { id: 1, folder_id: 1, subject: 'Обычное письмо' }], { route: '?virtual=custom:7' })
  await expect(page.locator('.mail-row')).toHaveCount(9)
  await page.locator('.list-search input').fill('bybit')
  await expect(page.locator('.mail-row')).toHaveCount(8)
  expect(state.requests.some((r) => r.path === '/search' && r.query.includes('virtual_id=custom%3A7'))).toBe(true)

  await page.evaluate(() => {
    const rows = [...document.querySelectorAll('.mail-row')]
    for (const row of rows.slice(-4)) {
      const box = row.querySelector<HTMLElement>('.row-check')
      if (box && box.getAttribute('aria-checked') !== 'true') box.click()
    }
  })
  await expect(page.locator('.mail-row.is-checked')).toHaveCount(4)
  await page.evaluate(() => {
    const source = (window as unknown as { __fakeES?: EventTarget }).__fakeES
    source?.dispatchEvent(new Event('mail'))
  })
  await page.waitForTimeout(900)
  await expect(page.locator('.mail-row')).toHaveCount(8)
  await expect(page.locator('.mail-row.is-checked')).toHaveCount(4)

  await page.locator('.list-search input').fill('in:trash bybit')
  await expect(page.locator('.mail-row')).toHaveCount(3)
})

test('единое удаление без подтверждений', async ({ page }) => {
  const dialogs: string[] = []
  page.on('dialog', async (dialog) => { dialogs.push(dialog.message()); await dialog.dismiss() })
  const state = await openApp(page, [
    { id: 1, subject: 'Входящее 1' },
    { id: 2, subject: 'Входящее 2' },
    { id: 3, subject: 'Входящее 3' },
    { id: 4, subject: 'Входящее 4' },
    { id: 5, subject: 'Входящее 5' },
    { id: 11, folder_id: 2, subject: 'В корзине 1' },
    { id: 12, folder_id: 2, subject: 'В корзине 2' }
  ])
  await expect(page.locator('.mail-row')).toHaveCount(5)
  await expect(page.locator('.mail-row .row-action-danger').first()).toHaveAttribute('title', 'Удалить')
  await page.evaluate(() => { document.querySelector<HTMLElement>('.mail-row .row-action-danger')?.click() })
  await expect(page.locator('.mail-row')).toHaveCount(4)
  await expect(page.locator('.toast')).toContainText('Письмо удалено')
  expect(state.requests.some((r) => r.method === 'DELETE' && r.path.startsWith('/messages/') && !r.query.includes('permanent'))).toBe(true)
  expect(await page.locator('body').innerText()).not.toContain('Удалить навсегда')
  expect(await page.locator('body').innerText()).not.toContain('Очистить папку')

  // То же действие в Корзине: запрос тот же, без отдельного permanent.
  await page.goto('/mail2one/?folder=2')
  await expect(page.locator('.mail-row')).toHaveCount(2)
  await page.evaluate(() => { document.querySelector<HTMLElement>('.mail-row .row-action-danger')?.click() })
  await expect(page.locator('.mail-row')).toHaveCount(1)
  expect(state.requests.filter((r) => r.method === 'DELETE' && r.path.startsWith('/messages/')).length).toBe(2)

  // Из открытого письма: кнопка удаления без confirm.
  await page.goto('/mail2one/?folder=1&message=2')
  await expect(page.locator('.reading-pane .delete-button')).toBeVisible()
  await page.locator('.reading-pane .delete-button').click()
  await expect.poll(() => state.requests.filter((r) => r.method === 'DELETE').length).toBe(3)
  expect(dialogs).toEqual([])
  expect(state.messages.some((message) => message.id === 2)).toBe(false)
})

test('внешняя ссылка: настоящий домен и отмена по Esc', async ({ page }) => {
  const state = await openApp(page, [
    { id: 1, subject: 'Рассылка', html: '<p><a href="https://phish.example/subscribe">Подтвердить подписку</a></p>' }
  ], { route: '?folder=1&message=1' })
  await expect(page.locator('.reading-pane .mail-html')).toBeVisible()
  await page.evaluate(() => {
    const host = document.querySelector('.reading-pane .mail-html')
    const anchor = host?.shadowRoot?.querySelector('a')
    anchor?.click()
  })
  const dialog = page.locator('.external-link-dialog')
  await expect(dialog).toBeVisible()
  await expect(dialog.locator('strong')).toHaveText('phish.example')
  await expect(dialog.locator('.dialog-foot a')).toHaveAttribute('href', 'https://phish.example/subscribe')
  expect(state.external).toEqual([])
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  expect(state.external).toEqual([])
})

test('устаревший фоновый ответ не откатывает звезду', async ({ page }) => {
  const state = await openApp(page, [
    { id: 1, subject: 'Письмо 1', flagged: false },
    { id: 2, subject: 'Письмо 2', flagged: false },
    { id: 3, subject: 'Письмо 3', flagged: false },
    { id: 4, subject: 'Письмо 4', flagged: false }
  ], { delaySecondFirstPage: true })
  await expect(page.locator('.mail-row')).toHaveCount(4)
  await page.evaluate(() => {
    const source = (window as unknown as { __fakeES?: EventTarget }).__fakeES
    source?.dispatchEvent(new Event('mail'))
  })
  await state.secondLoadPromise
  await page.evaluate(() => {
    const row = document.querySelector('.mail-row')
    const star = row?.querySelector<HTMLElement>('.row-star, .row-actions .row-action')
    star?.click()
  })
  const starClass = async () => page.evaluate(() => {
    const row = document.querySelector('.mail-row')
    return row?.querySelector('.row-star, .row-actions .row-action')?.className ?? ''
  })
  await expect.poll(starClass).toMatch(/is-on|is-flagged/)
  await page.waitForTimeout(1100)
  expect(await starClass()).toMatch(/is-on|is-flagged/)
  await expect.poll(() => state.listLoads).toBeGreaterThanOrEqual(3)
  expect(state.messages.find((message) => message.id === 4)?.flagged).toBe(true)
})

test('ошибка автоподгрузки показывает кнопку и повторяет загрузку', async ({ page }) => {
  const state = await openApp(page, Array.from({ length: 120 }, (_, index) => ({ id: index + 1 })), { failSecondPage: true })
  await expect(page.locator('.mail-row')).toHaveCount(100)
  await page.evaluate(() => { const list = document.querySelector<HTMLElement>('.mail-list'); if (list) list.scrollTop = list.scrollHeight })
  const more = page.locator('.mail-list-more button')
  await expect(more).toBeVisible()
  await more.click()
  await expect(page.locator('.mail-row')).toHaveCount(120)
  await expect(more).toBeHidden()
  expect(state.requests.some((r) => r.path === '/messages' && r.query.includes('before_id=0'))).toBe(true)
})

test('черновик с вложением сразу открывается в композере с файлом', async ({ page }) => {
  const state = await openApp(page, [
    { id: 10, folder_id: 3, message_id: 'draft-1@test', subject: 'Черновик с файлом' }
  ], { route: '?folder=3&message=10' })
  const composer = page.locator('.compose-pane')
  await expect(composer).toBeVisible()
  await expect(page.locator('.reading-draft')).toHaveCount(0)
  await expect(composer.locator('.compose-file-name')).toHaveText('отчёт.txt')
  await expect(composer.locator('.compose-file-size')).not.toHaveText('')
  // У черновика своё «От кого» — при открытии его не перезаписываем ящиком.
  await expect(composer.locator('.compose-sender-input')).toHaveValue('Я <me@example.org>')
  expect(state.requests.some((r) => r.method === 'GET' && r.path === '/drafts/draft-1@test/attachments/0')).toBe(true)
})

test('Облако: общий срок применяется только к новым загрузкам', async ({ page }) => {
  const state = await openApp(page, [{ id: 1 }], { route: '?files=1', filesEnabled: true })
  state.files.push({ id: 70, folder_id: 0, name: 'старый.txt', size: 10, mime: 'text/plain', retention_days: 30, created_at: '2026-01-01T12:00:00Z' })
  await page.reload()
  // Меняем общий срок на 90: старый файл сохраняет свои 30 дней.
  await page.locator('.files-retention select').selectOption('90')
  await expect.poll(() => state.filesRetention).toBe(90)
  const oldRow = page.locator('.files-file-row').filter({ hasText: 'старый.txt' })
  await expect(oldRow.locator('.files-delete-at')).toContainText('31 янв')
  // Новый файл при загрузке получает текущий общий срок 90 дней.
  await page.locator('.files-upload-input').setInputFiles({ name: 'новый.txt', mimeType: 'text/plain', buffer: Buffer.from('new') })
  await expect.poll(() => state.files.find((file) => file.name === 'новый.txt')?.retention_days).toBe(90)
  const newRow = page.locator('.files-file-row').filter({ hasText: 'новый.txt' })
  await expect(newRow.locator('.files-delete-at')).toContainText('1 апр')
})

test('Черновики: в массовой панели «Отправить» вместо «Ответить» и нет «В спам»', async ({ page }) => {
  const state = await openApp(page, [{ id: 10, folder_id: 3, message_id: 'draft-1@test', subject: 'Черновик с файлом' }], { route: '?folder=3' })
  await page.locator('.mail-row').first().locator('.row-check').click()
  await expect(page.locator('.list-toolbar-actions button[title="Отправить"]').first()).toBeVisible()
  await expect(page.locator('button[title="В спам"]')).toHaveCount(0)
  await expect(page.locator('button[title="Не спам"]')).toHaveCount(0)
  await expect(page.locator('button[title="Ответить"]')).toHaveCount(0)
  await page.locator('.list-toolbar-actions button[title="Отправить"]').first().click()
  await expect.poll(() => state.requests.some((r) => r.method === 'POST' && r.path === '/drafts/draft-1@test/send')).toBe(true)
})

test('Черновики: письмо, перенесённое из другой папки, открывается в редакторе', async ({ page }) => {
  const state = await openApp(page, [
    { id: 11, folder_id: 3, message_id: 'moved-1@test', subject: 'Перенесено из отправленных' }
  ], { route: '?folder=3' })
  // В /drafts лежит другой черновик; у перенесённого письма записи drafts нет.
  await page.locator('.mail-row').filter({ hasText: 'Перенесено из отправленных' }).first().click()
  const composer = page.locator('.compose-pane')
  await expect(composer).toBeVisible()
  await expect(page.locator('.reading-pane').filter({ hasText: 'Перенесено из отправленных' })).toHaveCount(0)
  await expect(state.requests.some((r) => r.method === 'POST' && r.path === '/messages/11/draft')).toBe(true)
  const field = (label: string) => composer.locator('.compose-row').filter({ hasText: label }).locator('input').first()
  await expect(field('Кому')).toHaveValue('to@example.org')
  await expect(field('Тема')).toHaveValue('Перенесено из отправленных')
  await expect(composer.locator('.compose-sender-input')).toHaveValue('Test <test@example.org>')
  await expect(composer.locator('.compose-cc-row input')).toHaveValue('copy@example.org')
  await expect(composer.locator('.compose-bcc-row input')).toHaveValue('hidden@example.org')
  await expect(composer.locator('.rich-editor')).toContainText('Тело перенесённого письма')
  // Свой отправитель черновика сохраняется при открытии.
  await expect(composer.locator('.compose-sender-input')).toHaveValue('Test <test@example.org>')
})

test('черновик из списка открывается сразу в редакторе', async ({ page }) => {
  await openApp(page, [{ id: 10, folder_id: 3, message_id: 'draft-1@test', subject: 'Черновик с файлом' }], { route: '?folder=3' })
  await page.locator('.mail-row').first().click()
  await expect(page.locator('.compose-pane')).toBeVisible()
  await expect(page.locator('.reading-draft')).toHaveCount(0)
})

test('Письмо: компактная форма, отправитель из ящика, копия и скрытая', async ({ page }) => {
  const state = await openApp(page, [{ id: 1 }], { filesEnabled: true })
  await page.locator('.app-sidebar .compose-button').click()
  const composer = page.locator('.compose-pane')
  await expect(composer).toBeVisible()
  // Отправитель собран из настроек ящика, но поле можно редактировать.
  const sender = composer.locator('.compose-sender-input')
  await expect(sender).toHaveValue('Test <test@example.org>')
  await expect(composer.locator('.compose-mailbox')).toHaveValue('1')
  await expect(composer.locator('.compose-row-label').filter({ hasText: 'От кого' })).toBeVisible()
  await expect(composer.locator('.compose-attach-row')).toContainText('Прикрепить файл')
  await expect(composer.locator('.compose-attach-row')).toContainText('Из облака')
  // Композер занимает всё поле просмотра письма, но не перекрывает сайдбар
  // и не растягивается fixed-слоем на весь экран.
  const paneLayout = await page.evaluate(() => {
    const pane = document.querySelector('.compose-pane')
    const ws = document.querySelector('.mail-workspace')
    if (!pane || !ws) return null
    const pb = pane.getBoundingClientRect()
    const wb = ws.getBoundingClientRect()
    return {
      position: getComputedStyle(pane).position,
      paneX: pb.x, paneY: pb.y, paneW: pb.width, paneH: pb.height,
      wsX: wb.x, wsY: wb.y, wsW: wb.width, wsH: wb.height,
      sidebarVisible: Boolean(document.querySelector('.app-sidebar')?.getBoundingClientRect().width)
    }
  })
  expect(paneLayout).not.toBeNull()
  expect(paneLayout!.position).not.toBe('fixed')
  expect(paneLayout!.sidebarVisible).toBe(true)
  expect(paneLayout!.paneH).toBeGreaterThan(paneLayout!.wsH - 4)
  expect(Math.abs((paneLayout!.paneX + paneLayout!.paneW) - (paneLayout!.wsX + paneLayout!.wsW))).toBeLessThan(4)
  // Ссылки «копия» и «скрытая» раскрывают поля ниже; крестик прячет поле.
  await composer.locator('button.compose-link').filter({ hasText: 'копия' }).click()
  const ccRow = composer.locator('.compose-cc-row')
  await expect(ccRow).toBeVisible()
  await ccRow.locator('input').fill('copy@example.org')
  await composer.locator('button.compose-link').filter({ hasText: 'скрытая' }).click()
  const bccRow = composer.locator('.compose-bcc-row')
  await expect(bccRow).toBeVisible()
  await bccRow.locator('input').fill('hidden@example.org')
  await ccRow.locator('.compose-extra-close').click()
  await expect(composer.locator('.compose-cc-row')).toHaveCount(0)
  await expect(composer.locator('button.compose-link').filter({ hasText: 'копия' })).toBeVisible()
  await composer.locator('button.compose-link').filter({ hasText: 'копия' }).click()
  await composer.locator('.compose-cc-row input').fill('copy@example.org')
  // Тема и получатель на месте, вложения выше редактора, кнопки в нужном порядке.
  const field = (label: string) => composer.locator('.compose-row').filter({ hasText: label }).locator('input').first()
  await field('Кому').fill('to@example.org')
  await field('Тема').fill('Компактная форма')
  await sender.fill('Свой <custom@example.org>')
  const order = await composer.evaluate((el) => {
    const subject = el.querySelector('.compose-subject-row')?.getBoundingClientRect().top ?? 0
    const attach = el.querySelector('.compose-attach-row')?.getBoundingClientRect().top ?? 0
    const toolbar = el.querySelector('.rich-editor-toolbar')?.getBoundingClientRect().top ?? 0
    const editor = el.querySelector('.rich-editor')?.getBoundingClientRect().top ?? 0
    const subjectInput = el.querySelector('.compose-subject-row input')?.getBoundingClientRect()
    const editorRect = el.querySelector('.rich-editor')?.getBoundingClientRect()
    const buttons = [...el.querySelectorAll('.compose-pane-foot > .send-actions > button, .compose-pane-foot > .send-actions > details > summary, .compose-pane-foot > button')].map((item) => item.textContent?.trim() || item.getAttribute('aria-label') || '')
    return { subject, attach, toolbar, editor, buttons, subjectRight: subjectInput?.right ?? 0, editorRight: editorRect?.right ?? 0 }
  })
  expect(order.subject).toBeLessThan(order.attach)
  expect(order.attach).toBeLessThan(order.toolbar)
  expect(order.toolbar).toBeLessThan(order.editor)
  expect(Math.abs(order.subjectRight - order.editorRight)).toBeLessThan(3)
  expect(order.buttons).toEqual(['Отправить', 'Отправить позже', 'Сохранить', 'Отмена'])
  await composer.locator('.rich-editor').click()
  const editorFocus = await composer.locator('.rich-editor').evaluate((el) => {
    const cs = getComputedStyle(el)
    return { border: cs.borderTopColor, shadow: cs.boxShadow, outline: cs.outlineStyle }
  })
  expect(editorFocus.border).not.toBe('rgb(20, 99, 214)')
  expect(editorFocus.shadow).not.toContain('20, 99, 214')
  expect(editorFocus.outline).toBe('none')
  await composer.locator('.compose-pane-foot button').filter({ hasText: 'Сохранить' }).click()
  await expect.poll(() => state.requests.some((r) => r.method === 'POST' && r.path === '/drafts/save')).toBe(true)
  const saved = state.requests.find((r) => r.method === 'POST' && r.path === '/drafts/save')
  expect(saved?.body).toContain('name="bcc"')
  expect(saved?.body).toContain('hidden@example.org')
  expect(saved?.body).toContain('name="cc"')
  expect(saved?.body).toContain('copy@example.org')
  expect(saved?.body).toContain('name="from_name"')
  expect(saved?.body).toContain('Свой')
  expect(saved?.body).toContain('name="from_addr"')
  expect(saved?.body).toContain('custom@example.org')
  await expect(composer).toHaveCount(0)
})

test('HTML-композер: форматирование и HTML в черновике', async ({ page }) => {
  const state = await openApp(page, [{ id: 1, subject: 'Письмо' }])
  await page.locator('.app-sidebar .compose-button').click()
  const composer = page.locator('.compose-pane')
  await expect(composer).toBeVisible()
  const field = (label: string) => composer.locator('.compose-row').filter({ hasText: label }).locator('input').first()
  await field('Кому').fill('to@example.org')
  await field('Тема').fill('HTML тест')
  const editor = composer.locator('.rich-editor')
  await editor.click()
  await editor.pressSequentially('Привет, мир')
  await page.evaluate(() => {
    const node = document.querySelector<HTMLElement>('.rich-editor')
    if (!node) return
    node.focus()
    const range = document.createRange()
    range.selectNodeContents(node)
    const selection = window.getSelection()
    selection?.removeAllRanges()
    selection?.addRange(range)
  })
  await composer.locator('.rich-editor-button[title="Жирный"]').click()
  const formatted = await editor.innerHTML()
  expect(formatted).toMatch(/<(b|strong)|font-weight/)
  await composer.locator('.compose-pane-foot button[type="submit"]').click()
  await expect.poll(() => state.requests.some((r) => r.method === 'POST' && r.path === '/drafts/save')).toBe(true)
  const saved = state.requests.find((r) => r.method === 'POST' && r.path === '/drafts/save')
  expect(saved?.body).toContain('name="html"')
  expect(saved?.body).toMatch(/<b>|<strong>|font-weight/)
})

test('переписка: весь список с прокруткой, пять строк по высоте, текущее в центре', async ({ page }) => {
  const byId = (id: number, folderId = 1, subject = `Письмо ${id}`) =>
    summary({ id, folder_id: folderId, subject, seen: true, flagged: false })
  const nodes = Array.from({ length: 8 }, (_, index) => {
    const id = index + 1
    return { message: byId(id, id === 2 ? 2 : 1), children: [] }
  })
  const threadNodes = Object.fromEntries(nodes.map((node) => [node.message.id, nodes]))
  const messages = Array.from({ length: 8 }, (_, index) => ({ id: index + 1, folder_id: 1, subject: `Письмо ${index + 1}` }))
  await openApp(page, messages, { route: '?folder=1&message=5', threadNodes })
  const rowIds = () => page.locator('.reading-thread-row').evaluateAll((els) => els.map((el) => el.getAttribute('data-message-id')))
  await expect(page.locator('.reading-thread-row')).toHaveCount(8)
  expect(await rowIds()).toEqual(['1', '2', '3', '4', '5', '6', '7', '8'])
  await expect(page.locator('.reading-thread-row.is-current')).toHaveAttribute('data-message-id', '5')
  // Строки идут списком, каждая в одну линию; список прокручивается и текущее в центре.
  const listInfo = () => page.evaluate(() => {
    const list = document.querySelector<HTMLElement>('.reading-thread-list')
    const current = document.querySelector<HTMLElement>('.reading-thread-row.is-current')
    if (!list || !current) return null
    const lr = list.getBoundingClientRect()
    const cr = current.getBoundingClientRect()
    return {
      scrollTop: Math.round(list.scrollTop),
      scrollHeight: Math.round(list.scrollHeight),
      clientHeight: Math.round(list.clientHeight),
      centerDelta: Math.round((cr.top + cr.height / 2) - (lr.top + lr.height / 2)),
      rowHeight: Math.round(cr.height)
    }
  })
  const mid = await listInfo()
  expect(mid).not.toBeNull()
  expect(mid!.scrollHeight).toBeGreaterThan(mid!.clientHeight)
  expect(Math.abs(mid!.centerDelta)).toBeLessThanOrEqual(2)
  expect(mid!.rowHeight).toBeLessThanOrEqual(32)
  // Текущее первое: прокрутка вверху.
  await page.goto('/mail2one/?folder=1&message=1')
  await expect(page.locator('.reading-thread-row')).toHaveCount(8)
  const first = await listInfo()
  expect(first!.scrollTop).toBe(0)
  await expect(page.locator('.reading-thread-row[data-message-id="2"] .reading-thread-folder')).toHaveText('Trash')
  // Текущее последнее: прокрутка внизу, строка видна.
  await page.goto('/mail2one/?folder=1&message=8')
  await expect(page.locator('.reading-thread-row.is-current')).toHaveAttribute('data-message-id', '8')
  const last = await listInfo()
  expect(last!.scrollTop + last!.clientHeight).toBeGreaterThanOrEqual(last!.scrollHeight - 1)
  expect(last!.centerDelta).toBeGreaterThan(0)
  // Клик по другому письму открывает его, текущее становится в центр.
  await page.locator('.reading-thread-row[data-message-id="6"]').click()
  await expect(page).toHaveURL(/message=6/)
  await expect(page.locator('.reading-thread-row.is-current')).toHaveAttribute('data-message-id', '6')
  await expect.poll(async () => {
    const info = await listInfo()
    return info ? Math.abs(info.centerDelta) : 99
  }).toBeLessThanOrEqual(2)
})

test('широкое письмо вписывается в узкую панель и на телефоне, и в десктопном окне', async ({ page }) => {
  await page.setViewportSize({ width: 932, height: 900 })
  await openApp(page, [
    { id: 1, subject: 'Широкое письмо', html: '<div style="width:700px;height:40px;background:#ddd">Широкий блок</div>' }
  ], { route: '?folder=1&message=1' })
  await expect(page.locator('.reading-pane .mail-html')).toBeVisible()
  const fitInfo = () => page.evaluate(() => {
    const host = document.querySelector<HTMLElement>('.reading-pane .mail-html')
    const root = host?.shadowRoot
    const fit = root?.querySelector<HTMLElement>('.mail-fit')
    const content = root?.querySelector<HTMLElement>('.mail-content')
    const fitRect = fit?.getBoundingClientRect()
    const contentRect = content?.getBoundingClientRect()
    return {
      transform: content?.style.transform ?? '',
      width: content?.style.width ?? '',
      contentRight: contentRect?.right ?? 0,
      fitRight: fitRect?.right ?? 0,
      docSW: document.documentElement.scrollWidth,
      vw: window.innerWidth
    }
  })
  // 932px: десктопная раскладка, но панель чтения уже 700px-рассылки.
  await expect.poll(async () => (await fitInfo()).transform).not.toBe('')
  let info = await fitInfo()
  expect(info.contentRight).toBeLessThanOrEqual(info.fitRight + 2)
  expect(info.docSW).toBeLessThanOrEqual(info.vw)
  // Телефон: тот же масштаб, но уже под 390px.
  await page.setViewportSize({ width: 390, height: 844 })
  await expect.poll(async () => {
    const next = await fitInfo()
    return next.transform !== '' && next.contentRight <= next.fitRight + 2
  }).toBe(true)
  info = await fitInfo()
  expect(info.docSW).toBeLessThanOrEqual(info.vw)
})

test('удаление в Корзине не блокирует другие папки', async ({ page }) => {
  const state = await openApp(page, [
    { id: 1, subject: 'Входящее 1' },
    { id: 2, subject: 'Входящее 2' },
    { id: 11, folder_id: 2, subject: 'Корзина 1' },
    { id: 12, folder_id: 2, subject: 'Корзина 2' },
    { id: 13, folder_id: 2, subject: 'Корзина 3' }
  ], { route: '?folder=2', holdBulk: true })
  await expect(page.locator('.mail-row')).toHaveCount(3)
  await page.locator('.mail-list-pane .list-select, .mail-list-pane .list-toolbar > .row-check').first().click()
  await expect(page.locator('.mail-row.is-checked')).toHaveCount(3)
  await page.locator('.mail-list-pane .list-toolbar-actions button[title="Удалить"]').first().click()
  await state.bulkStarted
  // Удаление ещё висит в API; переходим в другой раздел и ждём его список.
  await page.locator('.app-sidebar .nav-item').filter({ hasText: 'Все входящие' }).first().click()
  await expect(page.locator('.mail-row')).toHaveCount(2)
  await expect(page.locator('.mail-row').first()).toContainText('Входящее')
  // После завершения удаления список не должен опустеть или откатиться.
  state.releaseBulk()
  await page.waitForTimeout(800)
  await expect(page.locator('.mail-row')).toHaveCount(2)
})

test('название ящика в списке окрашено в цвет ящика', async ({ page }) => {
  await openApp(page, [{ id: 1, subject: 'Письмо с цветным ящиком' }])
  const account = page.locator('.mail-row .row-account').first()
  await expect(account).toHaveText('test@example.org')
  const color = await account.evaluate((el) => getComputedStyle(el).color)
  expect(color).toBe('rgb(0, 0, 255)')
})

test('OAuth: две кнопки рядом, пресеты заполняют поля, Mail.ru сохраняется и подключается', async ({ page }) => {
  const state = await openApp(page, [{ id: 1 }], { route: '?settings=accounts' })
  const buttons = page.locator('.account-add-row button')
  await expect(buttons).toHaveCount(2)
  const layout = await buttons.evaluateAll((els) => els.map((el) => {
    const rect = el.getBoundingClientRect()
    return { text: el.textContent?.trim(), top: Math.round(rect.top), left: Math.round(rect.left) }
  }))
  expect(layout.map((item) => item.text)).toEqual(['Подключить ящик', 'Подключить ящик OAuth'])
  expect(layout[0].top).toBe(layout[1].top)
  expect(layout[0].left).toBeLessThan(layout[1].left)
  await page.locator('.account-add-oauth').click()
  await expect(page.locator('.oauth-form')).toBeVisible()
  await page.locator('.oauth-form button').filter({ hasText: 'Добавить поставщика' }).click()
  await expect(page.locator('.oauth-add-form')).toBeVisible()
  const form = page.locator('.oauth-add-form')
  const row = (label: string) => form.locator('.oauth-field-row').filter({ hasText: label })
  const field = (label: string) => row(label).locator('input, select').first()
  const preset = row('Поставщик').locator('select')
  expect(await preset.locator('option').evaluateAll((els) => els.map((el) => el.textContent))).toEqual([
    'Google', 'Яндекс', 'Mail.ru', 'Outlook / Microsoft 365', 'Свой провайдер'
  ])
  await preset.selectOption('mailru')
  await expect(field('ID провайдера')).toHaveValue('mailru')
  await expect(field('Название')).toHaveValue('Mail.ru')
  await expect(field('Auth URL')).toHaveValue('https://oauth.mail.ru/login')
  await expect(field('Token URL')).toHaveValue('https://oauth.mail.ru/token')
  await expect(field('Userinfo URL')).toHaveValue('https://oauth.mail.ru/api/v1/oidc/userinfo')
  await expect(field('Scopes')).toHaveValue(/mail\.imap/)
  await expect(field('Авторизация token endpoint')).toHaveValue('basic')
  await expect(field('Метод userinfo')).toHaveValue('POST')
  const imap = form.locator('.account-form-row-server').filter({ hasText: 'IMAP' })
  const smtp = form.locator('.account-form-row-server').filter({ hasText: 'SMTP' })
  await expect(imap.locator('input').nth(0)).toHaveValue('imap.mail.ru')
  await expect(imap.locator('input').nth(1)).toHaveValue('993')
  await expect(smtp.locator('input').nth(0)).toHaveValue('smtp.mail.ru')
  await expect(smtp.locator('input').nth(1)).toHaveValue('465')
  await expect(form).toContainText('https://mail.unr.ru/api/v1/oauth/callback')
  // «Свой провайдер» очищает поля для ручного ввода.
  await preset.selectOption('__custom__')
  await expect(field('ID провайдера')).toHaveValue('')
  await expect(field('Auth URL')).toHaveValue('')
  await preset.selectOption('mailru')
  await expect(field('Auth URL')).toHaveValue('https://oauth.mail.ru/login')
  await row('Client ID').locator('input').fill('mailru-client-id')
  await form.locator('input[type="password"]').fill('mailru-secret')
  await form.locator('button[type="submit"]').click()
  await expect.poll(() => state.requests.find((r) => r.method === 'PUT' && r.path === '/oauth/providers/mailru')?.body ?? '').toContain('"client_id":"mailru-client-id"')
  const saved = JSON.parse(state.requests.find((r) => r.method === 'PUT' && r.path === '/oauth/providers/mailru')?.body ?? '{}')
  expect(saved).toMatchObject({
    name: 'Mail.ru', auth_url: 'https://oauth.mail.ru/login', token_url: 'https://oauth.mail.ru/token',
    imap_host: 'imap.mail.ru', smtp_host: 'smtp.mail.ru', token_auth: 'basic', userinfo_method: 'POST',
    client_secret: 'mailru-secret'
  })
  expect(saved.scopes).toContain('mail.imap')
  await expect(page.locator('.oauth-provider-row')).toHaveCount(2)
  await page.locator('.oauth-provider-row').filter({ hasText: 'Mail.ru' }).locator('button').click()
  await page.waitForURL(/oauth=ok/)
  await expect(page.locator('.toast')).toContainText('OAuth')
  const start = state.requests.find((r) => r.method === 'POST' && r.path === '/oauth/start')
  expect(start?.body).toContain('"provider":"mailru"')
  await expect(page.locator('.oauth-form')).toHaveCount(0)
})

test('OAuth: свой провайдер со всеми полями сохраняется вручную', async ({ page }) => {
  const state = await openApp(page, [{ id: 1 }], { route: '?settings=accounts' })
  await page.locator('.account-add-oauth').click()
  await page.locator('.oauth-form button').filter({ hasText: 'Добавить поставщика' }).click()
  const form = page.locator('.oauth-add-form')
  const row = (label: string) => form.locator('.oauth-field-row').filter({ hasText: label })
  const fill = (label: string, value: string) => row(label).locator('input').first().fill(value)
  await row('Поставщик').locator('select').selectOption('__custom__')
  await fill('ID провайдера', 'myprovider')
  await fill('Название', 'My Provider')
  await fill('Client ID', 'my-client')
  await form.locator('input[type="password"]').fill('my-secret')
  await fill('Auth URL', 'https://auth.example.org/authorize')
  await fill('Token URL', 'https://auth.example.org/token')
  await fill('Userinfo URL', 'https://auth.example.org/userinfo')
  await fill('Scopes', 'openid email mail')
  await fill('Поля email', 'email, preferred_username')
  await fill('Доп. параметры', 'prompt=consent')
  const imap = form.locator('.account-form-row-server').filter({ hasText: 'IMAP' })
  const smtp = form.locator('.account-form-row-server').filter({ hasText: 'SMTP' })
  await imap.locator('input').nth(0).fill('imap.example.org')
  await imap.locator('input').nth(1).fill('993')
  await smtp.locator('input').nth(0).fill('smtp.example.org')
  await smtp.locator('input').nth(1).fill('587')
  await smtp.locator('select').selectOption('starttls')
  await form.locator('button[type="submit"]').click()
  await expect.poll(() => state.requests.find((r) => r.method === 'PUT' && r.path === '/oauth/providers/myprovider')?.body ?? '').toContain('"auth_url":"https://auth.example.org/authorize"')
  const saved = JSON.parse(state.requests.find((r) => r.method === 'PUT' && r.path === '/oauth/providers/myprovider')?.body ?? '{}')
  expect(saved).toMatchObject({
    name: 'My Provider', client_id: 'my-client', client_secret: 'my-secret',
    auth_url: 'https://auth.example.org/authorize', token_url: 'https://auth.example.org/token',
    userinfo_url: 'https://auth.example.org/userinfo',
    imap_host: 'imap.example.org', imap_port: 993, imap_security: 'ssl',
    smtp_host: 'smtp.example.org', smtp_port: 587, smtp_security: 'starttls',
    token_auth: 'form', userinfo_method: 'GET', extra_auth_params: { prompt: 'consent' }
  })
  expect(saved.scopes).toEqual(['openid', 'email', 'mail'])
  expect(saved.email_fields).toEqual(['email', 'preferred_username'])
  await expect(page.locator('.oauth-provider-row')).toHaveCount(2)
  await expect(page.locator('.oauth-provider-row').filter({ hasText: 'My Provider' })).toHaveCount(1)
})

test('общая папка: настройка картинок сохраняется', async ({ page }) => {
  const state = await openApp(page, [{ id: 1 }], { route: '?settings=virtual' })
  await page.locator('.virtual-row .folder-row-action').first().click()
  const toggle = page.locator('.vf-form .image-setting-row input[type=checkbox]')
  await expect(toggle).toBeChecked()
  await toggle.uncheck()
  await page.locator('.vf-form button[type="submit"]').click()
  await expect.poll(() => {
    const save = state.requests.find((r) => r.method === 'PUT' && r.path.startsWith('/virtual/'))
    return save?.body ?? ''
  }).toContain('"images":"on_demand"')
})

test('Облако: плагин включается в настройках, файл загружается и виден', async ({ page }) => {
  const state = await openApp(page, [{ id: 1 }], { route: '?settings=plugins' })
  const toggle = page.locator('.plugin-row input[type=checkbox]')
  await expect(toggle).not.toBeChecked()
  await toggle.check()
  await expect.poll(() => state.filesEnabled).toBe(true)
  expect(state.requests.some((r) => r.method === 'PUT' && r.path === '/plugins/files')).toBe(true)
  await expect(page.locator('.app-sidebar .nav-item').filter({ hasText: 'Облако' })).toBeVisible()
  await page.locator('.app-sidebar .nav-item').filter({ hasText: 'Облако' }).click()
  await expect(page.locator('.files-page')).toBeVisible()
  await page.locator('.files-upload-input').setInputFiles({ name: 'отчёт.txt', mimeType: 'text/plain', buffer: Buffer.from('hello') })
  await expect(page.locator('.files-file-row')).toHaveCount(1)
  await expect(page.locator('.files-file-row')).toContainText('отчёт.txt')
})

test('Облако: показывает прогресс загрузки и лимиты 20 ГиБ / 1 ГиБ', async ({ page }) => {
  await openApp(page, [{ id: 1 }], { route: '?files=1', filesEnabled: true, uploadDelayMs: 700 })
  await expect(page.locator('.files-usage-limit')).toContainText('1.00 GB')
  await expect(page.locator('.files-usage-text')).toContainText('20.00 GB')
  await page.locator('.files-upload-input').setInputFiles({ name: 'большой.txt', mimeType: 'text/plain', buffer: Buffer.alloc(4096, 'x') })
  const progress = page.locator('.files-upload-progress')
  await expect(progress).toBeVisible()
  await expect(progress).toContainText('большой.txt')
  await expect(page.locator('.files-upload-progress-bar')).toHaveAttribute('role', 'progressbar')
  await expect(page.locator('.files-upload-progress-meta')).toContainText('%')
  await expect(page.locator('.files-file-row')).toContainText('большой.txt')
  await expect(progress).toHaveCount(0)
})

test('Облако: файлы можно перетащить в окно', async ({ page }) => {
  await openApp(page, [{ id: 1 }], { route: '?files=1', filesEnabled: true })
  const transfer = await page.evaluateHandle(() => {
    const data = new DataTransfer()
    data.items.add(new File(['drop me'], 'перетащен.txt', { type: 'text/plain' }))
    return data
  })
  await page.dispatchEvent('.files-page', 'dragenter', { dataTransfer: transfer })
  await expect(page.locator('.files-dropzone')).toBeVisible()
  await page.dispatchEvent('.files-page', 'drop', { dataTransfer: transfer })
  await expect(page.locator('.files-dropzone')).toHaveCount(0)
  await expect(page.locator('.files-file-row')).toContainText('перетащен.txt')
})

test('Облако: загрузка и прогресс переживают уход в другую вкладку приложения', async ({ page }) => {
  await openApp(page, [{ id: 1 }], { route: '?files=1', filesEnabled: true, uploadDelayMs: 1200 })
  await page.locator('.files-upload-input').setInputFiles({ name: 'долгий.txt', mimeType: 'text/plain', buffer: Buffer.alloc(4096, 'x') })
  await expect(page.locator('.files-upload-progress')).toBeVisible()
  await page.locator('.app-sidebar .nav-item').filter({ hasText: 'Все входящие' }).first().click()
  await expect(page.locator('.mail-workspace')).toBeVisible()
  await expect(page.locator('.files-upload-progress')).toBeHidden()
  await page.locator('.app-sidebar .nav-item').filter({ hasText: 'Облако' }).click()
  await expect(page.locator('.files-upload-progress')).toBeVisible()
  await expect(page.locator('.files-file-row')).toContainText('долгий.txt')
  await expect(page.locator('.files-upload-progress')).toHaveCount(0)
})

test('Облако: после перезагрузки посреди загрузки показывает, что она прервалась', async ({ page }) => {
  await openApp(page, [{ id: 1 }], { route: '?files=1', filesEnabled: true, uploadDelayMs: 1500 })
  await page.locator('.files-upload-input').setInputFiles({ name: 'обрыв.txt', mimeType: 'text/plain', buffer: Buffer.alloc(4096, 'x') })
  await expect(page.locator('.files-upload-progress')).toBeVisible()
  await page.reload()
  await expect(page.locator('.files-page')).toBeVisible()
  await expect(page.locator('.files-error')).toContainText('Прошлая загрузка прервалась')
  await expect(page.locator('.files-error')).toContainText('обрыв.txt')
})

test('Облако: срок хранения вложений сохраняется', async ({ page }) => {
  const state = await openApp(page, [{ id: 1 }], { route: '?files=1', filesEnabled: true })
  const select = page.locator('.files-retention select')
  await expect(select).toHaveValue('30')
  await select.selectOption('90')
  await expect.poll(() => state.filesRetention).toBe(90)
  const save = state.requests.find((r) => r.method === 'PUT' && r.path === '/files/settings')
  expect(save?.body).toContain('"retention_days":90')
})

test('Письмо: вложения больше 25 МБ автоматически уходят в облако и вставляются ссылкой', async ({ page }) => {
  const state = await openApp(page, [{ id: 1, subject: 'Письмо' }], { filesEnabled: true })
  await page.locator('.app-sidebar .compose-button').click()
  const composer = page.locator('.compose-pane')
  await expect(composer).toBeVisible()
  const field = (label: string) => composer.locator('.compose-row').filter({ hasText: label }).locator('input').first()
  await field('Кому').fill('to@example.org')
  await field('Тема').fill('Большое вложение')
  // 26 МБ: больше лимита 25 МБ, поэтому файл должен уйти в облако.
  await composer.locator('input[type="file"]').setInputFiles({
    name: 'большой.bin', mimeType: 'application/octet-stream', buffer: Buffer.alloc(26 * 1024 * 1024, 7)
  })
  await expect(composer.locator('.compose-cloud-files .compose-file.is-cloud')).toContainText('большой.bin')
  await expect(composer.locator('.compose-cloud-files .compose-file.is-cloud')).toContainText('до')
  expect(await composer.locator('.compose-files:not(.compose-cloud-files) .compose-file').count()).toBe(0)
  await composer.locator('.compose-pane-foot button[type="submit"]').click()
  await expect.poll(() => state.requests.some((r) => r.method === 'POST' && r.path === '/drafts/save')).toBe(true)
  const saved = state.requests.find((r) => r.method === 'POST' && r.path === '/drafts/save')
  expect(saved?.body).toContain('name="cloud_attachments"')
  expect(saved?.body).toContain('cloud-token-')
  expect(saved?.body).not.toContain('filename="большой.bin"')
})

test('Письмо: файл из облака вставляется плашкой через «Из облака»', async ({ page }) => {
  const state = await openApp(page, [{ id: 1, subject: 'Письмо' }], { filesEnabled: true })
  state.files.push({ id: 77, folder_id: 0, name: 'из-облака.pdf', size: 2048, mime: 'application/pdf', created_at: '2026-01-01T12:00:00Z' })
  await page.locator('.app-sidebar .compose-button').click()
  const composer = page.locator('.compose-pane')
  await expect(composer).toBeVisible()
  await composer.locator('.compose-attach-row button').filter({ hasText: 'Из облака' }).click()
  await expect(page.locator('.cloud-picker')).toBeVisible()
  await page.locator('.cloud-picker-row').filter({ hasText: 'из-облака.pdf' }).click()
  await page.locator('.cloud-picker-foot .primary-button').click()
  await expect(composer.locator('.compose-cloud-files .compose-file.is-cloud')).toContainText('из-облака.pdf')
  expect(state.requests.some((r) => r.method === 'POST' && r.path === '/files/77/link')).toBe(true)
})

test('Облако: срок файла меняется в редактировании, дата удаления в таблице', async ({ page }) => {
  const state = await openApp(page, [{ id: 1 }], { route: '?files=1', filesEnabled: true })
  state.files.push({ id: 50, folder_id: 0, name: 'отчёт.pdf', size: 2048, mime: 'application/pdf', retention_days: 30, created_at: '2026-01-01T12:00:00Z' })
  await page.reload()
  await expect(page.locator('.files-table-head')).toContainText('Удаление')
  const row = page.locator('.files-file-row').filter({ hasText: 'отчёт.pdf' })
  // Глобальный срок 30 дней: дата удаления = создан + 30.
  await expect(row.locator('.files-delete-at')).toContainText('31 янв')
  await row.locator('.files-row-actions button').first().click()
  const form = row.locator('.files-rename-form')
  // «Как в облаке» больше нет: у файла всегда конкретный срок.
  await expect(form.locator('select option')).toHaveText(['30 дней', '90 дней', '180 дней', '360 дней', 'Не удалять'])
  await form.locator('select').selectOption('0')
  await form.locator('button[type="submit"]').click()
  await expect.poll(() => {
    const file = state.files.find((item) => item.id === 50)
    return file?.retention_days
  }).toBe(0)
  await expect(row.locator('.files-delete-at')).toContainText('Не удаляется')
  // Убираем файл из мока, чтобы не мешал следующим тестам.
  state.files = state.files.filter((item) => item.id !== 50)
})

test('Письмо: автосохранения нет, кнопка Сохранить сохраняет черновик', async ({ page }) => {
  const state = await openApp(page, [{ id: 1, subject: 'Письмо' }])
  await page.locator('.app-sidebar .compose-button').click()
  const composer = page.locator('.compose-pane')
  await expect(composer).toBeVisible()
  const field = (label: string) => composer.locator('.compose-row').filter({ hasText: label }).locator('input').first()
  await field('Кому').fill('to@example.org')
  await field('Тема').fill('Ручное сохранение')
  await composer.locator('.rich-editor').click()
  await composer.locator('.rich-editor').pressSequentially('Текст для сохранения')
  // Ждём дольше старого интервала автосохранения: запроса быть не должно.
  await page.waitForTimeout(5600)
  expect(state.requests.some((r) => r.method === 'POST' && r.path === '/drafts/save')).toBe(false)
  await composer.locator('.compose-pane-foot button').filter({ hasText: 'Сохранить' }).click()
  await expect.poll(() => state.requests.some((r) => r.method === 'POST' && r.path === '/drafts/save')).toBe(true)
  const saved = state.requests.find((r) => r.method === 'POST' && r.path === '/drafts/save')
  expect(saved?.body).toContain('Текст для сохранения')
  // «Сохранить» сохраняет и закрывает форму.
  await expect(composer).toHaveCount(0)
})

test('Письмо: меню «Отправить позже» закрывается по клику вне и по Esc', async ({ page }) => {
  await openApp(page, [{ id: 1, subject: 'Письмо' }])
  await page.locator('.app-sidebar .compose-button').click()
  const composer = page.locator('.compose-pane')
  await expect(composer).toBeVisible()
  const details = composer.locator('details.send-later')
  await details.locator('summary').click()
  expect(await details.evaluate((el) => (el as HTMLDetailsElement).open)).toBe(true)
  await composer.locator('.compose-row').filter({ hasText: 'Тема' }).locator('input').click()
  expect(await details.evaluate((el) => (el as HTMLDetailsElement).open)).toBe(false)
  await details.locator('summary').click()
  await page.keyboard.press('Escape')
  expect(await details.evaluate((el) => (el as HTMLDetailsElement).open)).toBe(false)
})

test('Облако: удаление в корзину, восстановление и удаление навсегда', async ({ page }) => {
  const state = await openApp(page, [{ id: 1 }], { route: '?files=1', filesEnabled: true })
  page.on('dialog', (dialog) => void dialog.accept())
  state.files.push({ id: 60, folder_id: 0, name: 'в-корзину.txt', size: 100, mime: 'text/plain', retention_days: 30, created_at: '2026-01-01T12:00:00Z' })
  await page.reload()
  const row = page.locator('.files-file-row').filter({ hasText: 'в-корзину.txt' })
  await row.locator('.files-row-actions button').nth(1).click()
  await expect.poll(() => state.trash.length).toBe(1)
  await page.locator('.files-actions button').filter({ hasText: 'Корзина' }).click()
  const trashRow = page.locator('.files-trash-row').filter({ hasText: 'в-корзину.txt' })
  await expect(trashRow).toBeVisible()
  await expect(trashRow).toContainText('1 февр')
  await trashRow.locator('.files-restore').click()
  await expect(page.locator('.files-state')).toContainText('Корзина пуста')
  await page.locator('.files-actions button').filter({ hasText: 'К файлам' }).click()
  await expect(page.locator('.files-file-row').filter({ hasText: 'в-корзину.txt' })).toBeVisible()
  // Ещё раз в корзину и удаляем навсегда.
  await page.locator('.files-file-row').filter({ hasText: 'в-корзину.txt' }).locator('.files-row-actions button').nth(1).click()
  await expect.poll(() => state.trash.length).toBe(1)
  await page.locator('.files-actions button').filter({ hasText: 'Корзина' }).click()
  await page.locator('.files-trash-row').filter({ hasText: 'в-корзину.txt' }).locator('.files-purge').click()
  await expect(page.locator('.files-state')).toContainText('Корзина пуста')
  expect(state.files.some((file) => file.id === 60)).toBe(false)
  expect(state.trash.some((file) => file.id === 60)).toBe(false)
})

test('Облако: при выключенном плагине страница предлагает его включить', async ({ page }) => {
  await openApp(page, [{ id: 1 }], { route: '?files=1' })
  await expect(page.locator('.files-state')).toContainText('Плагин «Облако» выключен')
  await page.locator('.files-state .primary-button').click()
  await expect(page.locator('.plugin-row')).toBeVisible()
})
