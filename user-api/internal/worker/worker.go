// Package worker executes queued generation tasks and polls asynchronous
// upstream tasks.
package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mlrunai/user-api/internal/config"
	"mlrunai/user-api/internal/database"
	"mlrunai/user-api/internal/provider"
	"mlrunai/user-api/internal/secure"
	"mlrunai/user-api/internal/service"
	"mlrunai/user-api/internal/storage"
)

// Worker processes tasks. It is safe to run a single Worker per process and
// multiple processes concurrently (claims use FOR UPDATE SKIP LOCKED).
type Worker struct {
	Pool            *pgxpool.Pool
	Storage         storage.Storage
	EncryptionKey   string
	PollInterval    time.Duration
	MaxPollAttempts int
	Now             func() time.Time
	Logger          *log.Logger
	HTTPClient      *provider.HTTPClient

	semMu sync.Mutex
	sems  map[string]chan struct{}
}

// New constructs a Worker from configuration.
func New(pool *pgxpool.Pool, st storage.Storage, cfg *config.Config, logger *log.Logger) *Worker {
	if logger == nil {
		logger = log.Default()
	}
	interval := cfg.TaskPollInterval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	maxAttempts := cfg.TaskMaxPollAttempts
	if maxAttempts <= 0 {
		maxAttempts = 60
	}
	return &Worker{
		Pool:            pool,
		Storage:         st,
		EncryptionKey:   cfg.ConfigEncryptionKey,
		PollInterval:    interval,
		MaxPollAttempts: maxAttempts,
		Now:             time.Now,
		Logger:          logger,
		sems:            make(map[string]chan struct{}),
	}
}

func (w *Worker) now() time.Time {
	fn := w.Now
	if fn == nil {
		fn = time.Now
	}
	return fn().UTC()
}

func (w *Worker) pollInterval() time.Duration {
	if w.PollInterval <= 0 {
		return 5 * time.Second
	}
	return w.PollInterval
}

func (w *Worker) maxPollAttempts() int {
	if w.MaxPollAttempts <= 0 {
		return 60
	}
	return w.MaxPollAttempts
}

// Run loops until ctx is canceled, processing queued tasks and due polls every
// pollEvery interval.
func (w *Worker) Run(ctx context.Context, pollEvery time.Duration) {
	if pollEvery <= 0 {
		pollEvery = 500 * time.Millisecond
	}
	ticker := time.NewTicker(pollEvery)
	defer ticker.Stop()
	w.Logger.Printf("worker: started (poll every %s, task poll interval %s, max poll attempts %d)",
		pollEvery, w.pollInterval(), w.maxPollAttempts())
	for {
		select {
		case <-ctx.Done():
			w.Logger.Printf("worker: stopping")
			return
		case <-ticker.C:
			w.tick(ctx)
		}
	}
}

func (w *Worker) tick(ctx context.Context) {
	for i := 0; i < 50; i++ {
		if ctx.Err() != nil {
			return
		}
		processed, err := w.ProcessQueuedOnce(ctx)
		if err != nil {
			if ctx.Err() == nil {
				w.Logger.Printf("worker: process queued: %v", err)
			}
			break
		}
		if !processed {
			break
		}
	}
	for i := 0; i < 50; i++ {
		if ctx.Err() != nil {
			return
		}
		processed, err := w.ProcessPollsOnce(ctx)
		if err != nil {
			if ctx.Err() == nil {
				w.Logger.Printf("worker: process polls: %v", err)
			}
			break
		}
		if !processed {
			break
		}
	}
}

// taskExec is the task snapshot needed to execute or poll a task.
type taskExec struct {
	ID              string
	UserID          string
	ProjectID       *string
	Modality        string
	PriceMicros     int64
	Prompt          string
	Params          map[string]any
	UpstreamModelID *string
	UpstreamTaskID  *string
	Attempts        int
	SupplierID      *string
	ChannelID       *string
	Status          string
}

func (w *Worker) loadTaskExec(ctx context.Context, q database.DBTX, taskID string) (taskExec, error) {
	var (
		t         taskExec
		paramsRaw []byte
	)
	err := q.QueryRow(ctx, `
		SELECT id::text, user_id::text, project_id::text, modality, price_micros, prompt,
		       COALESCE(params, '{}'::jsonb), upstream_model_id, upstream_task_id, attempts,
		       supplier_id::text, channel_id::text, status
		FROM tasks WHERE id = $1`, taskID).Scan(
		&t.ID, &t.UserID, &t.ProjectID, &t.Modality, &t.PriceMicros, &t.Prompt,
		&paramsRaw, &t.UpstreamModelID, &t.UpstreamTaskID, &t.Attempts,
		&t.SupplierID, &t.ChannelID, &t.Status)
	if err != nil {
		return taskExec{}, err
	}
	t.Params = map[string]any{}
	if len(paramsRaw) > 0 {
		_ = json.Unmarshal(paramsRaw, &t.Params)
	}
	if t.Params == nil {
		t.Params = map[string]any{}
	}
	return t, nil
}

var errConfigMissing = errors.New("provider configuration is missing")

func (w *Worker) buildProvider(ctx context.Context, t taskExec) (provider.Provider, time.Duration, int, string, error) {
	if t.SupplierID == nil || t.ChannelID == nil || *t.SupplierID == "" || *t.ChannelID == "" {
		return nil, 0, 0, "", errConfigMissing
	}
	var (
		protocol       string
		baseURL        string
		apiKeyEnc      string
		extraRaw       []byte
		timeoutSeconds int
		maxConcurrency int
	)
	err := w.Pool.QueryRow(ctx, `
		SELECT protocol, base_url, api_key_encrypted, COALESCE(extra_config, '{}'::jsonb)
		FROM suppliers WHERE id = $1`, *t.SupplierID).Scan(&protocol, &baseURL, &apiKeyEnc, &extraRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, 0, "", errConfigMissing
	}
	if err != nil {
		return nil, 0, 0, "", err
	}
	err = w.Pool.QueryRow(ctx, `
		SELECT timeout_seconds, max_concurrency FROM channels WHERE id = $1`, *t.ChannelID).
		Scan(&timeoutSeconds, &maxConcurrency)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, 0, "", errConfigMissing
	}
	if err != nil {
		return nil, 0, 0, "", err
	}
	apiKey := ""
	if strings.TrimSpace(apiKeyEnc) != "" {
		decrypted, err := secure.Decrypt(w.EncryptionKey, apiKeyEnc)
		if err != nil {
			return nil, 0, 0, "", fmt.Errorf("decrypt supplier api key: %w", errConfigMissing)
		}
		apiKey = decrypted
	}
	extra := map[string]any{}
	if len(extraRaw) > 0 {
		_ = json.Unmarshal(extraRaw, &extra)
	}
	prov, err := provider.New(provider.Config{
		Protocol:    protocol,
		BaseURL:     baseURL,
		APIKey:      apiKey,
		ExtraConfig: extra,
		Client:      w.HTTPClient,
	})
	if err != nil {
		return nil, 0, 0, "", fmt.Errorf("%w: %v", errConfigMissing, err)
	}
	timeout := time.Duration(timeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	return prov, timeout, maxConcurrency, *t.ChannelID, nil
}

// tryAcquire acquires a slot in the in-process per-channel semaphore. The
// second return value is false when the channel is at capacity.
func (w *Worker) tryAcquire(channelID string, maxConcurrency int) (func(), bool) {
	if maxConcurrency <= 0 {
		return func() {}, true
	}
	w.semMu.Lock()
	sem, ok := w.sems[channelID]
	if !ok {
		sem = make(chan struct{}, maxConcurrency)
		w.sems[channelID] = sem
	}
	w.semMu.Unlock()
	select {
	case sem <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-sem }) }, true
	default:
		return nil, false
	}
}

// ProcessQueuedOnce claims at most one queued task, executes the provider
// submission and finalizes it. It returns true if a task was claimed.
func (w *Worker) ProcessQueuedOnce(ctx context.Context) (bool, error) {
	var taskID string
	err := database.WithTx(ctx, w.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT id::text FROM tasks
			WHERE status = 'queued'
			ORDER BY created_at ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1`).Scan(&taskID)
		if errors.Is(err, pgx.ErrNoRows) {
			taskID = ""
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE tasks
			SET status = 'running', started_at = now(), attempts = attempts + 1, updated_at = now()
			WHERE id = $1`, taskID); err != nil {
			return err
		}
		return service.InsertTaskEvent(ctx, tx, taskID, service.TaskStatusRunning, "Task started")
	})
	if err != nil {
		return false, err
	}
	if taskID == "" {
		return false, nil
	}
	if err := w.executeQueued(ctx, taskID); err != nil {
		if ctx.Err() != nil {
			// Shutdown or cancellation: leave the task for recovery/retry.
			return true, nil
		}
		return true, err
	}
	return true, nil
}

func (w *Worker) executeQueued(ctx context.Context, taskID string) error {
	task, err := w.loadTaskExec(ctx, w.Pool, taskID)
	if err != nil {
		return err
	}
	prov, timeout, maxConc, channelID, err := w.buildProvider(ctx, task)
	if err != nil {
		if errors.Is(err, errConfigMissing) {
			w.Logger.Printf("worker: task %s: %v", task.ID, err)
			return w.failTask(ctx, task.ID, "PROVIDER_CONFIG_MISSING", "Provider configuration is missing or invalid")
		}
		return err
	}
	release, ok := w.tryAcquire(channelID, maxConc)
	if !ok {
		// Channel is at capacity in this process: put the task back in the
		// queue (without consuming an attempt) and try again on a later tick.
		return database.WithTx(ctx, w.Pool, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `
				UPDATE tasks
				SET status = 'queued', attempts = GREATEST(attempts - 1, 0), started_at = NULL, updated_at = now()
				WHERE id = $1 AND status = 'running'`, task.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return nil
			}
			return service.InsertTaskEvent(ctx, tx, task.ID, service.TaskStatusQueued, "Waiting for provider channel capacity")
		})
	}
	defer release()

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	upstreamModel := ""
	if task.UpstreamModelID != nil {
		upstreamModel = *task.UpstreamModelID
	}
	res, err := prov.Submit(reqCtx, provider.SubmitRequest{
		TaskID:          task.ID,
		UpstreamModelID: upstreamModel,
		Prompt:          task.Prompt,
		Params:          task.Params,
	})
	if err != nil {
		if rej, ok := provider.AsRejection(err); ok {
			code := rej.Code
			if code == "" {
				code = "UPSTREAM_REJECTED"
			}
			return w.failTask(ctx, task.ID, code, safeMessage(rej.Message))
		}
		// Transport error, timeout, invalid JSON, download failure: the
		// upstream outcome is uncertain — no automatic refund.
		return w.markVerifying(ctx, task.ID, "UPSTREAM_RESULT_UNKNOWN", safeMessage(err.Error()))
	}
	if res == nil {
		return w.markVerifying(ctx, task.ID, "UPSTREAM_RESULT_UNKNOWN", "Upstream returned an empty response")
	}
	if !res.Done {
		if strings.TrimSpace(res.UpstreamTaskID) == "" {
			return w.markVerifying(ctx, task.ID, "UPSTREAM_RESULT_UNKNOWN", "Upstream did not return a task id")
		}
		nextPoll := w.now().Add(w.pollInterval())
		err := database.WithTx(ctx, w.Pool, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `
				UPDATE tasks
				SET upstream_task_id = $2, next_poll_at = $3, updated_at = now()
				WHERE id = $1 AND status = 'running'`, task.ID, res.UpstreamTaskID, nextPoll)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return nil
			}
			return service.InsertTaskEvent(ctx, tx, task.ID, service.TaskStatusRunning, "Submitted to upstream provider")
		})
		return err
	}

	// Synchronous provider returned outputs immediately.
	if len(res.Outputs) == 0 {
		return w.markVerifying(ctx, task.ID, "UPSTREAM_RESULT_UNKNOWN", "Upstream returned success without outputs")
	}
	dlCtx, dlCancel := context.WithTimeout(ctx, timeout)
	defer dlCancel()
	mats, code, msg, err := w.prepareOutputs(dlCtx, task, res.Outputs)
	if err != nil {
		return w.handleOutputError(ctx, task, code, msg)
	}
	finErr := w.finalizeSuccess(ctx, task, mats)
	if finErr != nil {
		// Outputs were not referenced by the task; remove the orphaned objects.
		w.cleanupStored(ctx, mats)
		if errors.Is(finErr, errAlreadyFinalized) {
			return nil
		}
		w.Logger.Printf("worker: task %s: finalize failed: %v", task.ID, finErr)
		return w.markVerifying(ctx, task.ID, "OUTPUT_PERSIST_FAILED", "Failed to persist task outputs")
	}
	return nil
}

// ProcessPollsOnce claims at most one running async task that is due for a
// poll, polls the upstream provider and applies the result. It returns true if
// a task was claimed.
func (w *Worker) ProcessPollsOnce(ctx context.Context) (bool, error) {
	var taskID string
	leaseUntil := w.now().Add(w.pollInterval())
	err := database.WithTx(ctx, w.Pool, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT id::text FROM tasks
			WHERE status = 'running'
			  AND upstream_task_id IS NOT NULL
			  AND next_poll_at IS NOT NULL
			  AND next_poll_at <= now()
			ORDER BY next_poll_at ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1`).Scan(&taskID)
		if errors.Is(err, pgx.ErrNoRows) {
			taskID = ""
			return nil
		}
		if err != nil {
			return err
		}
		// Lease the task so a concurrent worker does not poll it twice.
		_, err = tx.Exec(ctx, `
			UPDATE tasks SET next_poll_at = $2, updated_at = now()
			WHERE id = $1`, taskID, leaseUntil)
		return err
	})
	if err != nil {
		return false, err
	}
	if taskID == "" {
		return false, nil
	}
	if err := w.executePoll(ctx, taskID); err != nil {
		if ctx.Err() != nil {
			return true, nil
		}
		return true, err
	}
	return true, nil
}

func (w *Worker) executePoll(ctx context.Context, taskID string) error {
	task, err := w.loadTaskExec(ctx, w.Pool, taskID)
	if err != nil {
		return err
	}
	if task.UpstreamTaskID == nil || strings.TrimSpace(*task.UpstreamTaskID) == "" {
		return nil
	}
	prov, timeout, maxConc, channelID, err := w.buildProvider(ctx, task)
	if err != nil {
		if errors.Is(err, errConfigMissing) {
			// Upstream may still be running: do not refund automatically.
			return w.markVerifying(ctx, task.ID, "PROVIDER_CONFIG_MISSING", "Provider configuration is missing or invalid")
		}
		return err
	}
	release, ok := w.tryAcquire(channelID, maxConc)
	if !ok {
		// Channel busy: defer this poll without consuming an attempt.
		_, err := w.Pool.Exec(ctx, `
			UPDATE tasks SET next_poll_at = $2, updated_at = now()
			WHERE id = $1 AND status = 'running'`, task.ID, w.now().Add(w.pollInterval()))
		return err
	}
	defer release()

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	upstreamModel := ""
	if task.UpstreamModelID != nil {
		upstreamModel = *task.UpstreamModelID
	}
	res, err := prov.Poll(reqCtx, provider.PollRequest{
		UpstreamTaskID:  *task.UpstreamTaskID,
		UpstreamModelID: upstreamModel,
	})
	newAttempts := task.Attempts + 1

	if err != nil {
		if rej, ok := provider.AsRejection(err); ok {
			code := rej.Code
			if code == "" {
				code = "UPSTREAM_FAILED"
			}
			return w.failTask(ctx, task.ID, code, safeMessage(rej.Message))
		}
		// Retryable poll error: backoff and eventually mark verifying.
		if newAttempts > w.maxPollAttempts() {
			return w.markVerifying(ctx, task.ID, "UPSTREAM_POLL_FAILED", safeMessage(err.Error()))
		}
		backoff := w.backoff(newAttempts)
		_, uerr := w.Pool.Exec(ctx, `
			UPDATE tasks SET attempts = $2, next_poll_at = $3, updated_at = now()
			WHERE id = $1 AND status = 'running'`, task.ID, newAttempts, w.now().Add(backoff))
		return uerr
	}
	if res == nil {
		res = &provider.PollResult{Status: "running"}
	}

	switch res.Status {
	case "succeeded":
		if len(res.Outputs) == 0 {
			return w.markVerifying(ctx, task.ID, "UPSTREAM_RESULT_UNKNOWN", "Upstream reported success without outputs")
		}
		dlCtx, dlCancel := context.WithTimeout(ctx, timeout)
		defer dlCancel()
		mats, code, msg, err := w.prepareOutputs(dlCtx, task, res.Outputs)
		if err != nil {
			return w.handleOutputError(ctx, task, code, msg)
		}
		finErr := w.finalizeSuccess(ctx, task, mats)
		if finErr != nil {
			// Outputs were not referenced by the task; remove the orphaned objects.
			w.cleanupStored(ctx, mats)
			if errors.Is(finErr, errAlreadyFinalized) {
				return nil
			}
			w.Logger.Printf("worker: task %s: finalize failed: %v", task.ID, finErr)
			return w.markVerifying(ctx, task.ID, "OUTPUT_PERSIST_FAILED", "Failed to persist task outputs")
		}
		return nil
	case "failed":
		// Adapters normally surface this as a *Rejection; handle defensively.
		return w.failTask(ctx, task.ID, "UPSTREAM_FAILED", "Upstream task failed")
	default:
		// Still running (or an unrecognized non-terminal status).
		if newAttempts > w.maxPollAttempts() {
			return w.markVerifying(ctx, task.ID, "UPSTREAM_POLL_TIMEOUT", "Upstream task did not complete within the polling limit")
		}
		_, uerr := w.Pool.Exec(ctx, `
			UPDATE tasks SET attempts = $2, next_poll_at = $3, updated_at = now()
			WHERE id = $1 AND status = 'running'`, task.ID, newAttempts, w.now().Add(w.pollInterval()))
		return uerr
	}
}

func (w *Worker) backoff(attempts int) time.Duration {
	exp := attempts
	if exp < 0 {
		exp = 0
	}
	if exp > 5 {
		exp = 5
	}
	return w.pollInterval() * time.Duration(1<<uint(exp))
}

// storedOutput is an output object that has been written to storage but not
// yet registered in the database.
type storedOutput struct {
	AssetID     string
	Filename    string
	ContentType string
	Kind        string
	SizeBytes   int64
	StorageKey  string
}

func (w *Worker) prepareOutputs(ctx context.Context, task taskExec, outputs []provider.Output) ([]storedOutput, string, string, error) {
	mats := make([]storedOutput, 0, len(outputs))
	for i, o := range outputs {
		data := o.Data
		if len(data) == 0 && strings.TrimSpace(o.URL) != "" {
			b, ct, err := w.download(ctx, o.URL)
			if err != nil {
				w.cleanupStored(ctx, mats)
				return nil, "OUTPUT_DOWNLOAD_FAILED", "Failed to download generated output from upstream", err
			}
			data = b
			if o.ContentType == "" {
				o.ContentType = ct
			}
		}
		if len(data) == 0 {
			w.cleanupStored(ctx, mats)
			return nil, "UPSTREAM_RESULT_UNKNOWN", "Upstream returned an empty output", errors.New("empty output")
		}
		ct := normalizeContentType(o.ContentType, data)
		if ct == "" {
			ct = "application/octet-stream"
		}
		kind := task.Modality
		if kind != "image" && kind != "video" {
			kind = service.KindForContentType(ct)
		}
		ext := service.ExtensionForContentType(ct)
		assetID := uuid.NewString()
		filename := fmt.Sprintf("output-%d%s", i+1, ext)
		key := fmt.Sprintf("assets/%s/%s%s", task.UserID, assetID, ext)
		if err := w.Storage.Put(ctx, key, bytes.NewReader(data), int64(len(data)), ct); err != nil {
			w.cleanupStored(ctx, mats)
			return nil, "OUTPUT_STORAGE_FAILED", "Failed to store generated output", err
		}
		mats = append(mats, storedOutput{
			AssetID:     assetID,
			Filename:    filename,
			ContentType: ct,
			Kind:        kind,
			SizeBytes:   int64(len(data)),
			StorageKey:  key,
		})
	}
	return mats, "", "", nil
}

func (w *Worker) handleOutputError(ctx context.Context, task taskExec, code, msg string) error {
	if code == "" {
		code = "UPSTREAM_RESULT_UNKNOWN"
	}
	if msg == "" {
		msg = "Failed to materialize task outputs"
	}
	return w.markVerifying(ctx, task.ID, code, msg)
}

func (w *Worker) cleanupStored(ctx context.Context, mats []storedOutput) {
	if len(mats) == 0 {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, m := range mats {
		if err := w.Storage.Delete(cleanupCtx, m.StorageKey); err != nil {
			w.Logger.Printf("worker: cleanup %s: %v", m.StorageKey, err)
		}
	}
}

func (w *Worker) download(ctx context.Context, url string) ([]byte, string, error) {
	var client *http.Client
	if w.HTTPClient != nil && w.HTTPClient.Client != nil {
		client = w.HTTPClient.Client
	} else {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("download failed with status %d", resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, provider.MaxDownloadBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > provider.MaxDownloadBytes {
		return nil, "", fmt.Errorf("download exceeds %d bytes", provider.MaxDownloadBytes)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

var errAlreadyFinalized = errors.New("task already finalized")

// finalizeSuccess settles a succeeded task in a single transaction: wallet
// frozen -> consumed (settle ledger entry), generated assets + task_outputs,
// task status update and task event.
func (w *Worker) finalizeSuccess(ctx context.Context, task taskExec, mats []storedOutput) error {
	// Finalization is short but must not be aborted by a canceled caller
	// context (e.g. graceful shutdown) once outputs have been persisted.
	opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	return database.WithTx(opCtx, w.Pool, func(tx pgx.Tx) error {
		var (
			status    string
			userID    string
			projectID *string
			modality  string
			price     int64
		)
		err := tx.QueryRow(ctx, `
			SELECT status, user_id::text, project_id::text, modality, price_micros
			FROM tasks WHERE id = $1 FOR UPDATE`, task.ID).Scan(&status, &userID, &projectID, &modality, &price)
		if errors.Is(err, pgx.ErrNoRows) {
			return errAlreadyFinalized
		}
		if err != nil {
			return err
		}
		if status != service.TaskStatusRunning && status != service.TaskStatusStoring {
			return errAlreadyFinalized
		}

		settleKey := "settle:" + task.ID
		if _, _, err := service.ApplyWalletEntry(opCtx, tx, service.WalletEntryInput{
			UserID:         userID,
			Type:           "settle",
			AvailableDelta: 0,
			FrozenDelta:    -price,
			ReferenceType:  "task",
			ReferenceID:    task.ID,
			IdempotencyKey: &settleKey,
			Note:           "Task succeeded",
		}); err != nil {
			return err
		}

		for i, m := range mats {
			if _, err := tx.Exec(opCtx, `
				INSERT INTO assets (id, user_id, project_id, folder_id, kind, filename, content_type, size_bytes, storage_key, source)
				VALUES ($1, $2, $3, NULL, $4, $5, $6, $7, $8, 'generated')`,
				m.AssetID, userID, projectID, modality, m.Filename, m.ContentType, m.SizeBytes, m.StorageKey); err != nil {
				return err
			}
			if _, err := tx.Exec(opCtx, `
				INSERT INTO task_outputs (task_id, asset_id, sort_order) VALUES ($1, $2, $3)`,
				task.ID, m.AssetID, i); err != nil {
				return err
			}
		}

		tag, err := tx.Exec(opCtx, `
			UPDATE tasks
			SET status = 'succeeded', settled_micros = price_micros, error_code = NULL, error_message = NULL,
			    finished_at = now(), next_poll_at = NULL, updated_at = now()
			WHERE id = $1 AND status IN ('running', 'storing')`, task.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errAlreadyFinalized
		}
		return service.InsertTaskEvent(opCtx, tx, task.ID, service.TaskStatusSucceeded, "Task succeeded")
	})
}

// failTask marks a task failed and refunds the frozen price (explicit upstream
// rejection or missing provider configuration).
func (w *Worker) failTask(ctx context.Context, taskID, code, msg string) error {
	if code == "" {
		code = "UPSTREAM_REJECTED"
	}
	if msg == "" {
		msg = "Task failed"
	}
	opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	return database.WithTx(opCtx, w.Pool, func(tx pgx.Tx) error {
		var (
			status string
			price  int64
			userID string
		)
		err := tx.QueryRow(ctx, `
			SELECT status, price_micros, user_id::text FROM tasks
			WHERE id = $1 FOR UPDATE`, taskID).Scan(&status, &price, &userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if status != service.TaskStatusRunning && status != service.TaskStatusStoring {
			return nil
		}
		refundKey := "refund:" + taskID
		if _, _, err := service.ApplyWalletEntry(opCtx, tx, service.WalletEntryInput{
			UserID:         userID,
			Type:           "refund",
			AvailableDelta: price,
			FrozenDelta:    -price,
			ReferenceType:  "task",
			ReferenceID:    taskID,
			IdempotencyKey: &refundKey,
			Note:           "Task failed: " + code,
		}); err != nil {
			return err
		}
		tag, err := tx.Exec(opCtx, `
			UPDATE tasks
			SET status = 'failed', error_code = $2, error_message = $3,
			    finished_at = now(), next_poll_at = NULL, updated_at = now()
			WHERE id = $1 AND status IN ('running', 'storing')`, taskID, code, msg)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		return service.InsertTaskEvent(opCtx, tx, taskID, service.TaskStatusFailed, msg)
	})
}

// markVerifying moves a task to verifying when the upstream outcome is unknown.
// The frozen amount stays frozen; an administrator resolves it later.
func (w *Worker) markVerifying(ctx context.Context, taskID, code, msg string) error {
	if code == "" {
		code = "UPSTREAM_RESULT_UNKNOWN"
	}
	if msg == "" {
		msg = "Upstream result is unknown"
	}
	opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	return database.WithTx(opCtx, w.Pool, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM tasks WHERE id = $1 FOR UPDATE`, taskID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if status != service.TaskStatusRunning && status != service.TaskStatusStoring {
			return nil
		}
		tag, err := tx.Exec(opCtx, `
			UPDATE tasks
			SET status = 'verifying', error_code = $2, error_message = $3,
			    next_poll_at = NULL, updated_at = now()
			WHERE id = $1 AND status IN ('running', 'storing')`, taskID, code, msg)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		return service.InsertTaskEvent(opCtx, tx, taskID, service.TaskStatusVerifying, msg)
	})
}

func normalizeContentType(ct string, data []byte) string {
	ct = strings.TrimSpace(ct)
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	ct = strings.ToLower(ct)
	if ct == "" || ct == "application/octet-stream" || ct == "binary/octet-stream" {
		if len(data) > 0 {
			ct = service.SniffContentType(data)
		}
	}
	return ct
}

func safeMessage(msg string) string {
	msg = strings.Join(strings.Fields(strings.TrimSpace(msg)), " ")
	if len(msg) > 500 {
		msg = msg[:500]
	}
	if msg == "" {
		msg = "Unknown error"
	}
	return msg
}
