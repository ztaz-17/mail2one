// Package runner это sync-процесс: IMAP/SMTP-работа и action_queue без
// доступа к SQLite. Всё состояние читает и пишет через внутренний API core.
package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"mail2one/internal/contracts"
)

// ErrDeferred core просит отложить проход: в action_queue есть локальные
// изменения, которые ещё не применены на сервере.
var ErrDeferred = errors.New("sync: проход отложен до применения действий")

// Client HTTP-клиент внутреннего API core.
type Client struct {
	base *url.URL
	http *http.Client
	log  *slog.Logger
}

func NewClient(coreURL string, log *slog.Logger) (*Client, error) {
	base, err := url.Parse(strings.TrimRight(coreURL, "/"))
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("sync: неверный адрес core %q", coreURL)
	}
	return &Client{base: base, http: &http.Client{Timeout: 5 * time.Minute}, log: log}, nil
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base.String()+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusConflict {
		return ErrDeferred
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var apiErr struct {
			Error  string `json:"error"`
			Detail string `json:"detail"`
		}
		if json.Unmarshal(data, &apiErr) == nil && (apiErr.Error != "" || apiErr.Detail != "") {
			if apiErr.Detail != "" {
				return fmt.Errorf("core %s: %s", apiErr.Error, apiErr.Detail)
			}
			return fmt.Errorf("core: %s", apiErr.Error)
		}
		return fmt.Errorf("core: HTTP %d", resp.StatusCode)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 256<<20)).Decode(out)
}

func (c *Client) Plan(ctx context.Context) (contracts.SyncPlan, error) {
	var plan contracts.SyncPlan
	err := c.do(ctx, http.MethodGet, "/internal/sync/plan", nil, &plan)
	return plan, err
}

func (c *Client) ApplyFolder(ctx context.Context, req contracts.SyncFolderRequest) (contracts.SyncFolderResponse, error) {
	var resp contracts.SyncFolderResponse
	err := c.do(ctx, http.MethodPost, "/internal/sync/folder", req, &resp)
	return resp, err
}

func (c *Client) ApplyBodies(ctx context.Context, req contracts.SyncBodiesRequest) (contracts.SyncBodiesResponse, error) {
	var resp contracts.SyncBodiesResponse
	err := c.do(ctx, http.MethodPost, "/internal/sync/bodies", req, &resp)
	return resp, err
}

func (c *Client) Finish(ctx context.Context, req contracts.SyncFinishRequest) error {
	return c.do(ctx, http.MethodPost, "/internal/sync/finish", req, nil)
}

func (c *Client) SetState(ctx context.Context, state contracts.SyncState) error {
	return c.do(ctx, http.MethodPost, "/internal/sync/state", state, nil)
}

func (c *Client) AccountConfig(ctx context.Context, id int64) (contracts.AccountConfig, error) {
	var cfg contracts.AccountConfig
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/internal/accounts/%d/config", id), nil, &cfg)
	return cfg, err
}

func (c *Client) NextActions(ctx context.Context, limit int) ([]contracts.ActionJob, error) {
	var jobs []contracts.ActionJob
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/internal/actions/next?limit=%d", limit), nil, &jobs)
	return jobs, err
}

func (c *Client) CompleteAction(ctx context.Context, job contracts.ActionJob) error {
	return c.do(ctx, http.MethodPost, "/internal/actions/complete", job, nil)
}

func (c *Client) FailAction(ctx context.Context, job contracts.ActionJob, cause error, permanent bool) error {
	text := ""
	if cause != nil {
		text = cause.Error()
	}
	return c.do(ctx, http.MethodPost, "/internal/actions/fail", contracts.ActionFailRequest{
		Job: job, Error: text, Permanent: permanent,
	}, nil)
}

func (c *Client) MarkLabelsLocalOnly(ctx context.Context, accountID int64) error {
	return c.do(ctx, http.MethodPost, "/internal/actions/labels-local-only", map[string]int64{"account_id": accountID}, nil)
}
