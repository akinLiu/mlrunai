package integration

import (
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mlrunai/user-api/internal/service"
)

// TestConcurrentTaskCreationRace covers scenario 5: 8 goroutines race to create
// tasks with balance for only 5. Exactly 5 must succeed; available balance must
// never go negative.
func TestConcurrentTaskCreationRace(t *testing.T) {
	e := newTestEnv(t)
	token, user := e.signup("racer@example.com")
	e.mustGrant(user.ID, 200000, "grant-race-1") // exactly 5 * 40000
	e.setSetting("max_concurrent_tasks_per_user", "20")

	versionID := e.versionID("gpt-image-1")
	e.bind(versionID, "openai_images", "http://upstream.invalid", "race-key", nil, "gpt-race")

	const workers = 8
	start := make(chan struct{})
	type result struct {
		status int
		code   string
		taskID string
	}
	results := make(chan result, workers)

	// Sample the wallet balance while requests are in flight and record the
	// minimum observed available balance plus any negative observation.
	stopSample := make(chan struct{})
	var minAvailable atomic.Int64
	minAvailable.Store(1 << 62)
	var negativeSeen atomic.Bool
	var sampleWg sync.WaitGroup
	sampleWg.Add(1)
	go func() {
		defer sampleWg.Done()
		for {
			select {
			case <-stopSample:
				return
			default:
			}
			var avail, frozen int64
			err := e.Pool.QueryRow(e.ctx(), `SELECT available_micros, frozen_micros FROM wallets WHERE user_id = $1`, user.ID).Scan(&avail, &frozen)
			if err != nil {
				continue
			}
			if avail < 0 || frozen < 0 {
				negativeSeen.Store(true)
			}
			for {
				cur := minAvailable.Load()
				if avail >= cur || minAvailable.CompareAndSwap(cur, avail) {
					break
				}
			}
			time.Sleep(500 * time.Microsecond)
		}
	}()

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			resp := e.do(http.MethodPost, "/api/web/tasks", token, map[string]any{
				"model_version_id": versionID,
				"prompt":           fmt.Sprintf("race prompt %d", idx),
				"params":           map[string]any{"size": "1024x1024", "quality": "standard", "count": "1"},
			}, nil)
			r := result{status: resp.Status, code: resp.ErrCode}
			if resp.Status == http.StatusCreated {
				var task service.Task
				if err := jsonUnmarshal(resp.Data, &task); err != nil {
					t.Errorf("decode created task: %v", err)
				}
				r.taskID = task.ID
			}
			results <- r
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	close(stopSample)
	sampleWg.Wait()

	var created, insufficient, other int
	var createdIDs []string
	for r := range results {
		switch {
		case r.status == http.StatusCreated:
			created++
			if r.taskID == "" {
				t.Errorf("created task missing id")
			}
			createdIDs = append(createdIDs, r.taskID)
		case r.status == http.StatusPaymentRequired && r.code == "INSUFFICIENT_BALANCE":
			insufficient++
		default:
			other++
			t.Errorf("unexpected response: status=%d code=%s", r.status, r.code)
		}
	}
	if created != 5 || insufficient != 3 || other != 0 {
		t.Fatalf("expected 5 created + 3 insufficient, got created=%d insufficient=%d other=%d", created, insufficient, other)
	}
	if negativeSeen.Load() {
		t.Fatalf("observed negative wallet balance during race")
	}
	if min := minAvailable.Load(); min < 0 {
		t.Fatalf("minimum observed available balance was %d", min)
	}

	// Final wallet: available 0, frozen 200000.
	w := e.wallet(token)
	if w.AvailableMicros != 0 || w.FrozenMicros != 200000 {
		t.Fatalf("unexpected final wallet: %+v", w)
	}

	// DB state: exactly 5 tasks, each priced 40000 and frozen; 5 freeze entries.
	var taskCount int
	var priceSum, frozenSum int64
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT count(*), COALESCE(SUM(price_micros), 0) FROM tasks WHERE user_id = $1`, user.ID).
		Scan(&taskCount, &priceSum); err != nil {
		t.Fatalf("task aggregates: %v", err)
	}
	if taskCount != 5 || priceSum != 200000 {
		t.Fatalf("expected 5 tasks totaling 200000, got count=%d sum=%d", taskCount, priceSum)
	}
	var freezeCount int
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT count(*), COALESCE(SUM(frozen_delta_micros), 0)
		FROM ledger_entries WHERE user_id = $1 AND type = 'freeze'`, user.ID).
		Scan(&freezeCount, &frozenSum); err != nil {
		t.Fatalf("freeze aggregates: %v", err)
	}
	if freezeCount != 5 || frozenSum != 200000 {
		t.Fatalf("expected 5 freeze entries totaling 200000, got count=%d sum=%d", freezeCount, frozenSum)
	}
	// Every balance_after_* recorded in the ledger is non-negative.
	var negativeEntries int
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT count(*) FROM ledger_entries
		WHERE user_id = $1 AND (balance_after_available < 0 OR balance_after_frozen < 0)`, user.ID).
		Scan(&negativeEntries); err != nil {
		t.Fatalf("negative ledger check: %v", err)
	}
	if negativeEntries != 0 {
		t.Fatalf("ledger contains %d entries with negative balances", negativeEntries)
	}
	// All created tasks are queued and listed.
	var list struct {
		Items []service.Task `json:"items"`
		Total int            `json:"total"`
	}
	e.do(http.MethodGet, "/api/web/tasks?status=queued", token, nil, nil).expect(t, http.StatusOK).decode(t, &list)
	if list.Total != 5 || len(list.Items) != 5 {
		t.Fatalf("expected 5 queued tasks in list, got total=%d items=%d", list.Total, len(list.Items))
	}
	seen := map[string]bool{}
	for _, item := range list.Items {
		seen[item.ID] = true
	}
	for _, id := range createdIDs {
		if !seen[id] {
			t.Fatalf("created task %s missing from list", id)
		}
	}
}

// TestUserConcurrencyLimit verifies the per-user in-flight limit returns 429
// CONCURRENCY_LIMIT and that canceling a task frees a slot.
func TestUserConcurrencyLimit(t *testing.T) {
	e := newTestEnv(t)
	token, user := e.signup("limited@example.com")
	e.mustGrant(user.ID, 500000, "grant-limit-1")
	versionID := e.versionID("gpt-image-1")
	e.bind(versionID, "openai_images", "http://upstream.invalid", "limit-key", nil, "gpt-limit")

	// Lower the per-user limit to 2.
	e.setSetting("max_concurrent_tasks_per_user", "2")
	var first, second service.Task
	e.createTask(token, map[string]any{"model_version_id": versionID, "prompt": "one"}).
		expect(t, http.StatusCreated).decode(t, &first)
	e.createTask(token, map[string]any{"model_version_id": versionID, "prompt": "two"}).
		expect(t, http.StatusCreated).decode(t, &second)
	e.createTask(token, map[string]any{"model_version_id": versionID, "prompt": "three"}).
		expectErr(t, http.StatusTooManyRequests, "CONCURRENCY_LIMIT")
	// Wallet untouched by the rejected request: 500000 - 80000 = 420000.
	if w := e.wallet(token); w.AvailableMicros != 420000 || w.FrozenMicros != 80000 {
		t.Fatalf("unexpected wallet: %+v", w)
	}
	// A verifying task still counts as in flight.
	if _, err := e.Pool.Exec(e.ctx(), `UPDATE tasks SET status = 'verifying' WHERE id = $1`, second.ID); err != nil {
		t.Fatalf("mark verifying: %v", err)
	}
	e.createTask(token, map[string]any{"model_version_id": versionID, "prompt": "still limited"}).
		expectErr(t, http.StatusTooManyRequests, "CONCURRENCY_LIMIT")
	// Cancel the first (queued) task to free a slot; verifying still holds one.
	e.cancelTask(token, first.ID).expect(t, http.StatusOK)
	var third service.Task
	e.createTask(token, map[string]any{"model_version_id": versionID, "prompt": "three"}).
		expect(t, http.StatusCreated).decode(t, &third)
	// Now the limit is hit again (verifying + third).
	e.createTask(token, map[string]any{"model_version_id": versionID, "prompt": "four"}).
		expectErr(t, http.StatusTooManyRequests, "CONCURRENCY_LIMIT")
}
