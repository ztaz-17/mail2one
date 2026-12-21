package runner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"mail2one/internal/contracts"
)

// handleRequest выполняет полный проход по всем ящикам или один ящик/папку.
func (r *Runner) handleRequest(ctx context.Context, req syncRequest) {
	r.reportState(ctx, true, "подготовка", "", time.Time{})
	plan, err := r.client.Plan(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		r.log.Warn("sync: план недоступен", "error", err)
		r.reportState(ctx, false, "", err.Error(), time.Now())
		// Core мог ещё не подняться или быть заблокирован до входа. Повторим
		// сами, не дожидаясь десятиминутного крона.
		go func() {
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
				r.enqueue(ctx, req)
			}
		}()
		return
	}
	if plan.PendingActions > 0 {
		r.log.Info("sync: проход отложен, есть очередь действий", "pending", plan.PendingActions)
		r.reportState(ctx, false, "отложено", "", time.Now())
		return
	}
	accounts := plan.Accounts
	if req.AccountID != 0 {
		filtered := accounts[:0]
		for _, account := range accounts {
			if account.ID == req.AccountID {
				filtered = append(filtered, account)
			}
		}
		accounts = filtered
		if len(accounts) == 0 {
			r.log.Warn("sync: ящик не найден или выключен", "account_id", req.AccountID)
			r.reportState(ctx, false, "", "ящик не найден или выключен", time.Now())
			return
		}
	}

	results := make([]contracts.SyncAccountResult, 0, len(accounts))
	deferred := false
	lastErr := ""
	for _, account := range accounts {
		if ctx.Err() != nil {
			return
		}
		r.reportState(ctx, true, account.Email+": подготовка", "", time.Time{})
		err := r.syncAccount(ctx, account, req.Folder)
		if errors.Is(err, ErrDeferred) {
			deferred = true
			r.log.Info("sync: проход отложен до применения действий", "account", account.Email)
			break
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			r.log.Warn("sync: ящик не синхронизирован", "account", account.Email, "error", err)
			lastErr = account.Email + ": " + err.Error()
			results = append(results, contracts.SyncAccountResult{ID: account.ID, Email: account.Email, Error: err.Error()})
			continue
		}
		results = append(results, contracts.SyncAccountResult{ID: account.ID, Email: account.Email})
	}
	if len(results) > 0 {
		if err := r.client.Finish(ctx, contracts.SyncFinishRequest{Accounts: results}); err != nil && ctx.Err() == nil {
			r.log.Warn("sync: завершение прохода", "error", err)
		}
	}
	if deferred {
		r.reportState(ctx, false, "отложено", "", time.Now())
		return
	}
	r.reportState(ctx, false, "", lastErr, time.Now())
}

// syncAccount проходит все папки ящика или только одну (IDLE).
func (r *Runner) syncAccount(ctx context.Context, account contracts.SyncPlanAccount, onlyFolder string) error {
	session, err := r.open(ctx, account.Config)
	if err != nil {
		return err
	}
	defer session.Close()
	folders, err := session.ListFolders(ctx)
	if err != nil {
		return err
	}
	local := make(map[string]contracts.SyncPlanFolder, len(account.Folders))
	for _, folder := range account.Folders {
		local[folder.Name] = folder
	}
	var firstErr error
	for _, fi := range folders {
		if onlyFolder != "" && fi.Name != onlyFolder {
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var state *contracts.SyncPlanFolder
		if s, ok := local[fi.Name]; ok {
			state = &s
		}
		allowIncremental := onlyFolder != ""
		if serr := r.syncFolder(ctx, account, session, fi, state, allowIncremental); serr != nil {
			if errors.Is(serr, ErrDeferred) {
				return serr
			}
			r.log.Warn("sync: папка не синхронизирована", "account", account.Email, "folder", fi.Name, "error", serr)
			if firstErr == nil {
				firstErr = serr
			}
		}
	}
	if onlyFolder != "" && firstErr == nil {
		found := false
		for _, fi := range folders {
			if fi.Name == onlyFolder {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("папка %q не найдена", onlyFolder)
		}
	}
	return firstErr
}

func (r *Runner) syncFolder(ctx context.Context, account contracts.SyncPlanAccount, session syncSession, fi contracts.FolderInfo, local *contracts.SyncPlanFolder, allowIncremental bool) error {
	r.reportState(ctx, true, account.Email+": "+fi.Name, "", time.Time{})
	if allowIncremental && local != nil && local.LastUID > 0 {
		info, envelopes, err := session.FetchNewEnvelopes(ctx, fi.Name, local.LastUID)
		if err == nil && info.UIDValidity == local.UIDValidity && int(info.NumMessages) == local.Total+len(envelopes) {
			if len(envelopes) == 0 {
				return nil
			}
			return r.applyFolder(ctx, account, session, fi, info, envelopes, false, true)
		}
		if err != nil {
			r.log.Warn("sync: инкрементальный проход, нужен полный", "folder", fi.Name, "error", err)
		}
	}
	info, envelopes, err := session.FetchEnvelopes(ctx, fi.Name)
	if err != nil {
		return err
	}
	return r.applyFolder(ctx, account, session, fi, info, envelopes, true, false)
}

func (r *Runner) applyFolder(ctx context.Context, account contracts.SyncPlanAccount, session syncSession, fi contracts.FolderInfo, info contracts.FolderInfo, envelopes []contracts.Envelope, full, incremental bool) error {
	delimiter := fi.Delimiter
	if delimiter == 0 {
		delimiter = info.Delimiter
	}
	resp, err := r.client.ApplyFolder(ctx, contracts.SyncFolderRequest{
		AccountID:   account.ID,
		Folder:      contracts.FolderInfo{Name: fi.Name, Delimiter: delimiter, Role: fi.Role},
		UIDValidity: info.UIDValidity,
		Envelopes:   envelopes,
		Full:        full,
		Incremental: incremental,
	})
	if err != nil {
		return err
	}
	return r.fetchBodies(ctx, account.ID, session, fi.Name, resp.FolderID, resp.MissingBodies)
}

// Тела писем синхронизация забирает пачками: один большой FETCH всех
// пропущенных писем (например, при первом проходе по Яндекс.Почте) давал
// JSON в core больше лимита, core обрезал его и получал "unexpected EOF".
// Теперь за один раз скачиваем не больше bodyFetchCount писем, а отправляем
// в core кусками по bodyPayloadBytes сырых байт (base64 и JSON-обвязка
// укладываются в лимит внутреннего API с запасом).
const (
	bodyFetchCount    = 20
	bodyPayloadBytes  = 32 << 20
	bodyFetchAttempts = 10000
)

// splitRawMessages режет письма на запросы к core по числу и объёму сырых
// байт. Одно очень большое письмо остаётся отдельным запросом.
func splitRawMessages(raws []contracts.RawMessage, maxCount, maxRawBytes int) [][]contracts.RawMessage {
	if len(raws) == 0 {
		return nil
	}
	if maxCount <= 0 {
		maxCount = 1
	}
	out := make([][]contracts.RawMessage, 0, (len(raws)+maxCount-1)/maxCount)
	current := make([]contracts.RawMessage, 0, maxCount)
	total := 0
	for _, raw := range raws {
		size := len(raw.Raw)
		if len(current) > 0 && (len(current) >= maxCount || total+size > maxRawBytes) {
			out = append(out, current)
			current = make([]contracts.RawMessage, 0, maxCount)
			total = 0
		}
		current = append(current, raw)
		total += size
	}
	if len(current) > 0 {
		out = append(out, current)
	}
	return out
}

// fetchBodies догружает тела пачками, пока core не скажет, что всё на месте.
func (r *Runner) fetchBodies(ctx context.Context, accountID int64, session syncSession, folderName string, folderID int64, missing []uint32) error {
	for attempt := 0; attempt < bodyFetchAttempts && len(missing) > 0; attempt++ {
		count := bodyFetchCount
		if len(missing) < count {
			count = len(missing)
		}
		batch := missing[:count]
		raws, err := session.FetchRaw(ctx, folderName, batch)
		if err != nil {
			return err
		}
		if len(raws) == 0 {
			return fmt.Errorf("sync: сервер не отдал тела писем (%d осталось)", len(missing))
		}
		var resp contracts.SyncBodiesResponse
		for _, chunk := range splitRawMessages(raws, bodyFetchCount, bodyPayloadBytes) {
			resp, err = r.client.ApplyBodies(ctx, contracts.SyncBodiesRequest{AccountID: accountID, FolderID: folderID, Raws: chunk})
			if err != nil {
				return err
			}
		}
		if len(resp.MissingBodies) >= len(missing) {
			return fmt.Errorf("sync: тела не применились, осталось %d", len(resp.MissingBodies))
		}
		missing = resp.MissingBodies
	}
	if len(missing) > 0 {
		return fmt.Errorf("sync: слишком много пачек тел, осталось %d", len(missing))
	}
	return nil
}
