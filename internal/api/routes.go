package api

import (
	"io"
	"net/http"
	"runtime"
)

// version версия сборки. Меняется при релизе.
const version = "0.1.0-stage0"

// routes описывает маршруты версии v1.
func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.handleRoot)
	// Внутренний API для sync-процесса (loopback, наружу не проксируется web).
	mux.HandleFunc("GET /internal/sync/plan", s.internalWrap(s.handleInternalSyncPlan))
	mux.HandleFunc("POST /internal/sync/folder", s.internalWrap(s.handleInternalSyncFolder))
	mux.HandleFunc("POST /internal/sync/bodies", s.internalWrap(s.handleInternalSyncBodies))
	mux.HandleFunc("POST /internal/sync/finish", s.internalWrap(s.handleInternalSyncFinish))
	mux.HandleFunc("POST /internal/sync/state", s.internalWrap(s.handleInternalSyncState))
	mux.HandleFunc("GET /internal/accounts/{id}/config", s.internalWrap(s.handleInternalAccountConfig))
	mux.HandleFunc("GET /internal/actions/next", s.internalWrap(s.handleInternalActionsNext))
	mux.HandleFunc("POST /internal/actions/complete", s.internalWrap(s.handleInternalActionsComplete))
	mux.HandleFunc("POST /internal/actions/fail", s.internalWrap(s.handleInternalActionsFail))
	mux.HandleFunc("POST /internal/actions/labels-local-only", s.internalWrap(s.handleInternalLabelsLocalOnly))

	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/version", s.handleVersion)
	mux.HandleFunc("GET /api/v1/themes", s.wrap(s.handleThemes))
	mux.HandleFunc("GET /api/v1/themes/{id}/files/{path...}", s.wrap(s.handleThemeFile))

	mux.HandleFunc("GET /api/v1/branding", s.authRequired(s.wrap(s.handleBranding)))
	mux.HandleFunc("PUT /api/v1/branding", s.authRequired(s.wrap(s.handleSaveBranding)))
	mux.HandleFunc("GET /api/v1/session", s.wrap(s.handleSession))
	mux.HandleFunc("GET /api/v1/preferences", s.authRequired(s.wrap(s.handlePreferences)))
	mux.HandleFunc("PUT /api/v1/preferences", s.authRequired(s.wrap(s.handleSavePreferences)))
	mux.HandleFunc("GET /api/v1/auth", s.authRequired(s.wrap(s.handleLoginInfo)))
	mux.HandleFunc("PUT /api/v1/auth", s.authRequired(s.wrap(s.handleSaveLogin)))
	mux.HandleFunc("POST /api/v1/login", s.wrap(s.handleLogin))
	// OAuth: список провайдеров и старт только для вошедшего пользователя,
	// callback принимает редирект провайдера и проверяет state+PKCE.
	mux.HandleFunc("GET /api/v1/oauth/providers", s.authRequired(s.wrap(s.handleOAuthProviders)))
	mux.HandleFunc("GET /api/v1/oauth/catalog", s.authRequired(s.wrap(s.handleOAuthCatalog)))
	mux.HandleFunc("PUT /api/v1/oauth/providers/{id}", s.authRequired(s.wrap(s.handleOAuthSaveProvider)))
	mux.HandleFunc("POST /api/v1/oauth/start", s.authRequired(s.wrap(s.handleOAuthStart)))
	mux.HandleFunc("GET /api/v1/oauth/callback", s.wrap(s.handleOAuthCallback))
	// Публичная ссылка на файл облака: без сессии, токен и срок проверяет core.
	mux.HandleFunc("GET /api/v1/public/files/{token}", s.wrap(s.handlePublicFileDownload))

	// Плагины и файловый сервер «Облако». GET читает web, изменения уходят в core.
	mux.HandleFunc("GET /api/v1/plugins", s.authRequired(s.wrap(s.handlePlugins)))
	mux.HandleFunc("PUT /api/v1/plugins/{id}", s.authRequired(s.wrap(s.handlePluginToggle)))
	mux.HandleFunc("GET /api/v1/files", s.authRequired(s.wrap(s.handleFilesList)))
	mux.HandleFunc("GET /api/v1/files/settings", s.authRequired(s.wrap(s.handleFilesSettings)))
	mux.HandleFunc("PUT /api/v1/files/settings", s.authRequired(s.wrap(s.handleSaveFilesSettings)))
	mux.HandleFunc("GET /api/v1/files/trash", s.authRequired(s.wrap(s.handleFilesTrash)))
	mux.HandleFunc("POST /api/v1/files/{id}/restore", s.authRequired(s.wrap(s.handleFileRestore)))
	mux.HandleFunc("POST /api/v1/files/upload", s.authRequired(s.wrap(s.handleFileUpload)))
	mux.HandleFunc("POST /api/v1/files/attachments", s.authRequired(s.wrap(s.handleFileAttachmentUpload)))
	mux.HandleFunc("POST /api/v1/files/{id}/link", s.authRequired(s.wrap(s.handleFileCreateLink)))
	mux.HandleFunc("POST /api/v1/files/folders", s.authRequired(s.wrap(s.handleFileFolderCreate)))
	mux.HandleFunc("PATCH /api/v1/files/folders/{id}", s.authRequired(s.wrap(s.handleFileFolderRename)))
	mux.HandleFunc("DELETE /api/v1/files/folders/{id}", s.authRequired(s.wrap(s.handleFileFolderDelete)))
	mux.HandleFunc("PATCH /api/v1/files/{id}", s.authRequired(s.wrap(s.handleFileRename)))
	mux.HandleFunc("DELETE /api/v1/files/{id}", s.authRequired(s.wrap(s.handleFileDelete)))
	mux.HandleFunc("GET /api/v1/files/{id}/download", s.authRequired(s.wrap(s.handleFileDownload)))
	mux.HandleFunc("POST /api/v1/logout", s.authRequired(s.wrap(s.handleLogout)))
	mux.HandleFunc("POST /api/v1/password", s.authRequired(s.wrap(s.handleChangePassword)))

	mux.HandleFunc("GET /api/v1/settings", s.authRequired(s.wrap(s.handleSettings)))
	mux.HandleFunc("GET /api/v1/signatures", s.authRequired(s.wrap(s.handleSignatures)))
	mux.HandleFunc("PUT /api/v1/signatures", s.authRequired(s.wrap(s.handleSaveSignatures)))
	mux.HandleFunc("GET /api/v1/templates", s.authRequired(s.wrap(s.handleTemplates)))
	mux.HandleFunc("PUT /api/v1/templates", s.authRequired(s.wrap(s.handleSaveTemplates)))
	mux.HandleFunc("GET /api/v1/autoresponder", s.authRequired(s.wrap(s.handleAutoresponder)))
	mux.HandleFunc("PUT /api/v1/autoresponder", s.authRequired(s.wrap(s.handleSaveAutoresponder)))
	mux.HandleFunc("GET /api/v1/reply-reminder", s.authRequired(s.wrap(s.handleReplyReminder)))
	mux.HandleFunc("PUT /api/v1/reply-reminder", s.authRequired(s.wrap(s.handleSaveReplyReminder)))
	mux.HandleFunc("GET /api/v1/reminders", s.authRequired(s.wrap(s.handleReminders)))
	mux.HandleFunc("POST /api/v1/reminders/{id}/dismiss", s.authRequired(s.wrap(s.handleDismissReminder)))
	mux.HandleFunc("GET /api/v1/sender-lists", s.authRequired(s.wrap(s.handleSenderLists)))
	mux.HandleFunc("PUT /api/v1/sender-lists", s.authRequired(s.wrap(s.handleSaveSenderLists)))
	mux.HandleFunc("POST /api/v1/themes/install", s.authRequired(s.wrap(s.handleInstallTheme)))
	mux.HandleFunc("PUT /api/v1/themes/active", s.authRequired(s.wrap(s.handleActivateTheme)))
	mux.HandleFunc("PUT /api/v1/themes/options", s.authRequired(s.wrap(s.handleThemeOptions)))
	mux.HandleFunc("GET /api/v1/themes/{id}/download", s.authRequired(s.wrap(s.handleDownloadTheme)))
	mux.HandleFunc("DELETE /api/v1/themes/{id}", s.authRequired(s.wrap(s.handleDeleteTheme)))
	mux.HandleFunc("GET /api/v1/accounts", s.authRequired(s.wrap(s.handleAccounts)))
	mux.HandleFunc("POST /api/v1/accounts/detect", s.authRequired(s.wrap(s.handleDetectAccount)))
	mux.HandleFunc("POST /api/v1/accounts", s.authRequired(s.wrap(s.handleAddAccount)))
	mux.HandleFunc("PATCH /api/v1/accounts/{id}", s.authRequired(s.wrap(s.handleUpdateAccount)))
	mux.HandleFunc("PUT /api/v1/accounts/{id}/settings", s.authRequired(s.wrap(s.handleUpdateAccountSettings)))
	mux.HandleFunc("POST /api/v1/accounts/{id}/test", s.authRequired(s.wrap(s.handleTestAccount)))
	mux.HandleFunc("POST /api/v1/accounts/{id}/sync", s.authRequired(s.wrap(s.handleSyncAccount)))
	mux.HandleFunc("DELETE /api/v1/accounts/{id}", s.authRequired(s.wrap(s.handleDeleteAccount)))
	mux.HandleFunc("GET /api/v1/folders", s.authRequired(s.wrap(s.handleFolders)))
	mux.HandleFunc("POST /api/v1/folders", s.authRequired(s.wrap(s.handleCreateFolder)))
	mux.HandleFunc("PATCH /api/v1/folders/{id}", s.authRequired(s.wrap(s.handleRenameFolder)))
	mux.HandleFunc("PATCH /api/v1/folders/{id}/role", s.authRequired(s.wrap(s.handleFolderRole)))
	mux.HandleFunc("DELETE /api/v1/folders/{id}", s.authRequired(s.wrap(s.handleDeleteFolder)))
	mux.HandleFunc("GET /api/v1/messages", s.authRequired(s.wrap(s.handleMessages)))
	mux.HandleFunc("POST /api/v1/messages/bulk", s.authRequired(s.wrap(s.handleBulkMessageAction)))
	mux.HandleFunc("POST /api/v1/folders/{id}/bulk", s.authRequired(s.wrap(s.handleBulkFolderAction)))
	mux.HandleFunc("GET /api/v1/messages/{id}", s.authRequired(s.wrap(s.handleMessage)))
	// Локальный прокси внешних картинок: ссылки подписаны core, загрузка идёт
	// из web-процесса только для вошедшего пользователя.
	mux.HandleFunc("GET /api/v1/proxy/image", s.authRequired(s.wrap(s.handleProxyImage)))
	mux.HandleFunc("GET /api/v1/messages/{id}/thread", s.authRequired(s.wrap(s.handleThread)))
	mux.HandleFunc("POST /api/v1/messages/{id}/unsubscribe", s.authRequired(s.wrap(s.handleUnsubscribeOneClick)))
	mux.HandleFunc("POST /api/v1/messages/{id}/snooze", s.authRequired(s.wrap(s.handleSnoozeMessage)))
	mux.HandleFunc("DELETE /api/v1/messages/{id}/snooze", s.authRequired(s.wrap(s.handleUnsnoozeMessage)))
	mux.HandleFunc("GET /api/v1/messages/{id}/raw", s.authRequired(s.wrap(s.handleMessageRaw)))
	mux.HandleFunc("GET /api/v1/messages/{id}/attachments.zip", s.authRequired(s.wrap(s.handleMessageAttachmentsZip)))
	mux.HandleFunc("GET /api/v1/messages/{id}/attachments/{index}", s.authRequired(s.wrap(s.handleAttachment)))
	mux.HandleFunc("GET /api/v1/messages/{id}/cid/{cid}", s.authRequired(s.wrap(s.handleCID)))
	mux.HandleFunc("POST /api/v1/sync", s.authRequired(s.wrap(s.handleSync)))
	mux.HandleFunc("GET /api/v1/sync/status", s.authRequired(s.wrap(s.handleSyncStatus)))
	mux.HandleFunc("GET /api/v1/diagnostics", s.authRequired(s.wrap(s.handleDiagnostics)))
	mux.HandleFunc("POST /api/v1/diagnostics/{id}/check", s.authRequired(s.wrap(s.handleCheckAccount)))
	mux.HandleFunc("GET /api/v1/events", s.authRequired(s.wrap(s.handleEvents)))
	mux.HandleFunc("GET /api/v1/journal", s.authRequired(s.wrap(s.handleJournal)))
	mux.HandleFunc("DELETE /api/v1/journal", s.authRequired(s.wrap(s.handleClearJournal)))
	mux.HandleFunc("GET /api/v1/journal/export", s.authRequired(s.wrap(s.handleJournalExport)))
	mux.HandleFunc("GET /api/v1/search", s.authRequired(s.wrap(s.handleSearch)))
	mux.HandleFunc("GET /api/v1/contacts", s.authRequired(s.wrap(s.handleContacts)))
	mux.HandleFunc("GET /api/v1/rules", s.authRequired(s.wrap(s.handleRules)))
	mux.HandleFunc("POST /api/v1/rules", s.authRequired(s.wrap(s.handleCreateRule)))
	mux.HandleFunc("POST /api/v1/rules/reorder", s.authRequired(s.wrap(s.handleReorderRules)))
	mux.HandleFunc("PUT /api/v1/rules/{id}", s.authRequired(s.wrap(s.handleUpdateRule)))
	mux.HandleFunc("PATCH /api/v1/rules/{id}", s.authRequired(s.wrap(s.handleRuleEnabled)))
	mux.HandleFunc("DELETE /api/v1/rules/{id}", s.authRequired(s.wrap(s.handleDeleteRule)))
	mux.HandleFunc("GET /api/v1/rules/{id}/preview", s.authRequired(s.wrap(s.handlePreviewRule)))
	mux.HandleFunc("POST /api/v1/rules/{id}/apply", s.authRequired(s.wrap(s.handleApplyRule)))
	mux.HandleFunc("GET /api/v1/virtual", s.authRequired(s.wrap(s.handleVirtualFolders)))
	mux.HandleFunc("POST /api/v1/virtual", s.authRequired(s.wrap(s.handleCreateVirtualFolder)))
	mux.HandleFunc("PUT /api/v1/virtual/{id}", s.authRequired(s.wrap(s.handleUpdateVirtualFolder)))
	mux.HandleFunc("DELETE /api/v1/virtual/{id}", s.authRequired(s.wrap(s.handleDeleteVirtualFolder)))
	mux.HandleFunc("POST /api/v1/virtual/order", s.authRequired(s.wrap(s.handleReorderVirtualFolders)))
	mux.HandleFunc("GET /api/v1/virtual/{id}/messages", s.authRequired(s.wrap(s.handleVirtualMessages)))
	mux.HandleFunc("GET /api/v1/labels", s.authRequired(s.wrap(s.handleLabels)))
	mux.HandleFunc("POST /api/v1/labels", s.authRequired(s.wrap(s.handleCreateLabel)))
	mux.HandleFunc("PATCH /api/v1/labels/{id}", s.authRequired(s.wrap(s.handleUpdateLabelColor)))
	mux.HandleFunc("DELETE /api/v1/labels/{id}", s.authRequired(s.wrap(s.handleDeleteLabel)))
	mux.HandleFunc("GET /api/v1/labels/{id}/messages", s.authRequired(s.wrap(s.handleLabelMessages)))
	mux.HandleFunc("POST /api/v1/messages/{id}/flags", s.authRequired(s.wrap(s.handleMessageFlags)))
	mux.HandleFunc("POST /api/v1/messages/{id}/labels", s.authRequired(s.wrap(s.handleMessageLabels)))
	mux.HandleFunc("POST /api/v1/messages/{id}/move", s.authRequired(s.wrap(s.handleMoveMessage)))
	mux.HandleFunc("POST /api/v1/messages/{id}/draft", s.authRequired(s.wrap(s.handleMessageAsDraft)))
	mux.HandleFunc("DELETE /api/v1/messages/{id}", s.authRequired(s.wrap(s.handleDeleteMessage)))
	mux.HandleFunc("POST /api/v1/send", s.authRequired(s.wrap(s.handleSend)))
	mux.HandleFunc("GET /api/v1/drafts", s.authRequired(s.wrap(s.handleDrafts)))
	mux.HandleFunc("POST /api/v1/drafts/save", s.authRequired(s.wrap(s.handleSaveDraft)))
	mux.HandleFunc("GET /api/v1/drafts/{id}", s.authRequired(s.wrap(s.handleDraftContent)))
	mux.HandleFunc("GET /api/v1/drafts/{id}/attachments/{index}", s.authRequired(s.wrap(s.handleDraftAttachment)))
	mux.HandleFunc("POST /api/v1/drafts/{id}/send", s.authRequired(s.wrap(s.handleSendDraft)))
	mux.HandleFunc("POST /api/v1/drafts/{id}/cancel", s.authRequired(s.wrap(s.handleCancelDraft)))
	mux.HandleFunc("DELETE /api/v1/drafts/{id}", s.authRequired(s.wrap(s.handleDeleteDraft)))
}

// handleRoot временная заглушка, если в Go пришли напрямую.
func (s *Server) handleRoot(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><title>mail2one</title></head>
<body><h1>mail2one</h1><p>API работает. Интерфейс отдаётся отдельным сервером.</p></body></html>`)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status": "ok",
		"mode":   string(s.cfg.Mode),
	})
}

func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"name":    "mail2one",
		"version": version,
		"go":      runtime.Version(),
	})
}
