package integration

import (
	"net/http"
	"strings"
	"testing"

	"mlrunai/user-api/internal/service"
)

func (e *testEnv) uploadWebAsset(token, filename string, content []byte, fields map[string]string) service.Asset {
	e.t.Helper()
	var a service.Asset
	e.upload("/api/web/assets", token, "file", filename, content, fields).expect(e.t, http.StatusCreated).decode(e.t, &a)
	return a
}

func (e *testEnv) createTask(token string, body map[string]any) apiResp {
	e.t.Helper()
	return e.do(http.MethodPost, "/api/web/tasks", token, body, nil)
}

func (e *testEnv) cancelTask(token, taskID string) apiResp {
	e.t.Helper()
	return e.do(http.MethodPost, "/api/web/tasks/"+taskID+"/cancel", token, nil, nil)
}

// TestTaskValidationAndIdempotency covers scenario 4: idempotency (same key +
// same request -> same task, different payload -> 409), insufficient balance
// 402, missing binding 422, param/prompt/asset/project validation, and cancel
// with refund vs 409 for non-cancelable tasks.
func TestTaskValidationAndIdempotency(t *testing.T) {
	e := newTestEnv(t)
	token, user := e.signup("planner@example.com")
	e.mustGrant(user.ID, 200000, "grant-validation-1")

	gptVersion := e.versionID("gpt-image-1")
	dalleVersion := e.versionID("dall-e-3")
	e.bind(gptVersion, "openai_images", "http://upstream.invalid", "some-key", nil, "gpt-upstream")

	// --- idempotent creation with param defaults -------------------------------
	baseBody := map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "a lighthouse at sunset",
		"params":           map[string]any{"size": "1024x1024", "quality": "standard", "count": "1"},
		"idempotency_key":  "idem-A",
	}
	var taskA service.Task
	e.createTask(token, baseBody).expect(t, http.StatusCreated).decode(t, &taskA)
	if taskA.PriceMicros != 40000 || taskA.Status != "queued" {
		t.Fatalf("unexpected task A: %+v", taskA)
	}
	if w := e.wallet(token); w.AvailableMicros != 160000 || w.FrozenMicros != 40000 {
		t.Fatalf("unexpected wallet after task A: %+v", w)
	}

	// Replay: same key, same payload => 200 with the same task, no new freeze.
	var replay service.Task
	e.createTask(token, baseBody).expect(t, http.StatusOK).decode(t, &replay)
	if replay.ID != taskA.ID {
		t.Fatalf("replay returned a different task: %s vs %s", replay.ID, taskA.ID)
	}
	if w := e.wallet(token); w.AvailableMicros != 160000 || w.FrozenMicros != 40000 {
		t.Fatalf("replay must not freeze again: %+v", w)
	}
	// Replay with explicit defaults equal to resolved defaults is the same request.
	explicitDefaults := map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "a lighthouse at sunset",
		"idempotency_key":  "idem-A",
	}
	e.createTask(token, explicitDefaults).expect(t, http.StatusOK)

	// Same key, different payload => 409 IDEMPOTENCY_CONFLICT.
	diffPrompt := map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "a different prompt",
		"params":           map[string]any{"size": "1024x1024", "quality": "standard", "count": "1"},
		"idempotency_key":  "idem-A",
	}
	e.createTask(token, diffPrompt).expectErr(t, http.StatusConflict, "IDEMPOTENCY_CONFLICT")
	diffParams := map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "a lighthouse at sunset",
		"params":           map[string]any{"size": "1024x1536", "quality": "standard", "count": "1"},
		"idempotency_key":  "idem-A",
	}
	e.createTask(token, diffParams).expectErr(t, http.StatusConflict, "IDEMPOTENCY_CONFLICT")
	if w := e.wallet(token); w.AvailableMicros != 160000 || w.FrozenMicros != 40000 {
		t.Fatalf("conflicting replay must not change wallet: %+v", w)
	}

	// Same payload, different key => new task.
	var taskB service.Task
	otherKey := map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "a lighthouse at sunset",
		"params":           map[string]any{"size": "1024x1024", "quality": "standard", "count": "1"},
		"idempotency_key":  "idem-B",
	}
	e.createTask(token, otherKey).expect(t, http.StatusCreated).decode(t, &taskB)
	if taskB.ID == taskA.ID {
		t.Fatalf("different idempotency key must create a new task")
	}
	// Omitted params resolve to schema defaults and yield the default price.
	var taskDefaults service.Task
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "defaults please",
		"idempotency_key":  "idem-defaults",
	}).expect(t, http.StatusCreated).decode(t, &taskDefaults)
	if taskDefaults.PriceMicros != 40000 || taskDefaults.Params["size"] != "1024x1024" ||
		taskDefaults.Params["quality"] != "standard" || taskDefaults.Params["count"] != "1" {
		t.Fatalf("unexpected defaults task: price=%d params=%+v", taskDefaults.PriceMicros, taskDefaults.Params)
	}
	// Cancel these two to free balance/concurrency for the next checks.
	e.cancelTask(token, taskB.ID).expect(t, http.StatusOK)
	e.cancelTask(token, taskDefaults.ID).expect(t, http.StatusOK)

	// Wallet now: 200000 - 40000 (A) = 160000 available, 40000 frozen.

	// --- pricing rules + insufficient balance ----------------------------------
	var costly service.Task
	costlyBody := map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "expensive picture",
		"params":           map[string]any{"size": "1024x1024", "quality": "high", "count": "2"},
		"idempotency_key":  "idem-costly",
	}
	e.createTask(token, costlyBody).expect(t, http.StatusCreated).decode(t, &costly)
	if costly.PriceMicros != 100000 {
		t.Fatalf("expected base 40000 + 20000 (high) + 40000 (count 2) = 100000, got %d", costly.PriceMicros)
	}
	if w := e.wallet(token); w.AvailableMicros != 60000 || w.FrozenMicros != 140000 {
		t.Fatalf("unexpected wallet after costly task: %+v", w)
	}
	// Replaying the costly key is still idempotent even with low balance.
	e.createTask(token, costlyBody).expect(t, http.StatusOK)

	// A second costly task (new key) exceeds available balance (60000 < 100000).
	insufficient := map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "another expensive picture",
		"params":           map[string]any{"size": "1024x1024", "quality": "high", "count": "2"},
		"idempotency_key":  "idem-costly-2",
	}
	e.createTask(token, insufficient).expectErr(t, http.StatusPaymentRequired, "INSUFFICIENT_BALANCE")
	// Even without an idempotency key, balance rejects; nothing is persisted.
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "no key costly",
		"params":           map[string]any{"size": "1024x1024", "quality": "high", "count": "2"},
	}).expectErr(t, http.StatusPaymentRequired, "INSUFFICIENT_BALANCE")
	var taskCount int
	if err := e.Pool.QueryRow(e.ctx(), `SELECT count(*) FROM tasks WHERE user_id = $1`, user.ID).Scan(&taskCount); err != nil {
		t.Fatalf("count tasks: %v", err)
	}
	if taskCount != 4 { // A, B(canceled), defaults(canceled), costly
		t.Fatalf("expected 4 task rows (A, B, defaults, costly), got %d", taskCount)
	}
	if w := e.wallet(token); w.AvailableMicros != 60000 || w.FrozenMicros != 140000 {
		t.Fatalf("failed creation must not change wallet: %+v", w)
	}

	// --- no binding / model unavailable ----------------------------------------
	e.createTask(token, map[string]any{
		"model_version_id": dalleVersion,
		"prompt":           "no upstream bound",
	}).expectErr(t, http.StatusUnprocessableEntity, "MODEL_UNAVAILABLE")
	// A bound version whose model is archived is also unavailable.
	if _, err := e.Pool.Exec(e.ctx(), `UPDATE models SET status = 'archived' WHERE slug = 'openai-dalle'`); err != nil {
		t.Fatalf("archive model: %v", err)
	}
	e.createTask(token, map[string]any{
		"model_version_id": dalleVersion,
		"prompt":           "archived model",
	}).expectErr(t, http.StatusUnprocessableEntity, "MODEL_UNAVAILABLE")
	if _, err := e.Pool.Exec(e.ctx(), `UPDATE models SET status = 'active' WHERE slug = 'openai-dalle'`); err != nil {
		t.Fatalf("unarchive model: %v", err)
	}
	// Archived version is unavailable too.
	if _, err := e.Pool.Exec(e.ctx(), `UPDATE model_versions SET status = 'archived' WHERE id = $1`, dalleVersion); err != nil {
		t.Fatalf("archive version: %v", err)
	}
	e.createTask(token, map[string]any{
		"model_version_id": dalleVersion,
		"prompt":           "archived version",
	}).expectErr(t, http.StatusUnprocessableEntity, "MODEL_UNAVAILABLE")
	if _, err := e.Pool.Exec(e.ctx(), `UPDATE model_versions SET status = 'active' WHERE id = $1`, dalleVersion); err != nil {
		t.Fatalf("unarchive version: %v", err)
	}

	// --- param / prompt / id validation ----------------------------------------
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "",
	}).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "   ",
	}).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "p",
		"params":           map[string]any{"unknown_param": "x"},
	}).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "p",
		"params":           map[string]any{"quality": "ultra"},
	}).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "p",
		"params":           map[string]any{"count": "3"},
	}).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.createTask(token, map[string]any{
		"model_version_id": "not-a-uuid",
		"prompt":           "p",
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.createTask(token, map[string]any{
		"model_version_id": "00000000-0000-0000-0000-000000000000",
		"prompt":           "p",
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "p",
		"idempotency_key":  strings.Repeat("k", 256),
	}).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.doRaw(http.MethodPost, "/api/web/tasks", token, "application/json", "{bad").expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")

	// --- project ownership -----------------------------------------------------
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "p",
		"project_id":       "not-a-uuid",
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "p",
		"project_id":       "00000000-0000-0000-0000-000000000000",
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// A second user's project and asset cannot be used.
	otherToken, _ := e.signup("intruder@example.com")
	var otherProject service.Project
	e.do(http.MethodPost, "/api/web/projects", otherToken, map[string]any{"name": "Intruder Project"}, nil).
		expect(t, http.StatusCreated).decode(t, &otherProject)
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "p",
		"project_id":       otherProject.ID,
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// --- input assets ----------------------------------------------------------
	foreignAsset := e.uploadWebAsset(otherToken, "foreign.png", testPNG, nil)
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "p",
		"input_asset_ids":  []string{foreignAsset.ID},
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "p",
		"input_asset_ids":  []string{"00000000-0000-0000-0000-000000000000"},
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")

	ownAsset := e.uploadWebAsset(token, "own.png", testPNG, nil)
	deletedAsset := e.uploadWebAsset(token, "gone.png", testPNG, nil)
	e.do(http.MethodDelete, "/api/web/assets/"+deletedAsset.ID, token, nil, nil).expect(t, http.StatusOK)
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "p",
		"input_asset_ids":  []string{deletedAsset.ID},
	}).expectErr(t, http.StatusNotFound, "NOT_FOUND")

	var taskWithAsset service.Task
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "with input asset",
		"input_asset_ids":  []string{ownAsset.ID},
		"idempotency_key":  "idem-asset",
	}).expect(t, http.StatusCreated).decode(t, &taskWithAsset)
	if len(taskWithAsset.InputAssetIDs) != 1 || taskWithAsset.InputAssetIDs[0] != ownAsset.ID {
		t.Fatalf("input_asset_ids not preserved: %+v", taskWithAsset.InputAssetIDs)
	}
	// Same key without the asset is a different payload.
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "with input asset",
		"idempotency_key":  "idem-asset",
	}).expectErr(t, http.StatusConflict, "IDEMPOTENCY_CONFLICT")
	// Replay with the same asset is idempotent.
	e.createTask(token, map[string]any{
		"model_version_id": gptVersion,
		"prompt":           "with input asset",
		"input_asset_ids":  []string{ownAsset.ID},
		"idempotency_key":  "idem-asset",
	}).expect(t, http.StatusOK)

	// Wallet: 60000 - 40000 = 20000 available; frozen 180000.
	if w := e.wallet(token); w.AvailableMicros != 20000 || w.FrozenMicros != 180000 {
		t.Fatalf("unexpected wallet after asset task: %+v", w)
	}

	// --- cancel ----------------------------------------------------------------
	// Task B and taskDefaults were already canceled above; verify their refunds.
	if st, _, _, settled, _, _ := e.queryTask(taskB.ID); st != "canceled" || settled != 0 {
		t.Fatalf("task B should be canceled: status=%s settled=%d", st, settled)
	}
	entries := e.ledger(token)
	var refunds, freezes int
	for _, en := range entries {
		switch en.Type {
		case "refund":
			refunds++
			if en.AvailableDeltaMicros != 40000 || en.FrozenDeltaMicros != -40000 || en.Note != "Task canceled" {
				t.Fatalf("unexpected cancel refund entry: %+v", en)
			}
			if en.ReferenceType != "task" || (en.ReferenceID != taskB.ID && en.ReferenceID != taskDefaults.ID) {
				t.Fatalf("unexpected refund reference: %+v", en)
			}
		case "freeze":
			freezes++
		}
	}
	if refunds != 2 {
		t.Fatalf("expected 2 refund entries, got %d", refunds)
	}
	// Freezes: A, B, defaults, costly, assetTask = 5.
	if freezes != 5 {
		t.Fatalf("expected 5 freeze entries, got %d", freezes)
	}

	// Cancel again => 409 TASK_NOT_CANCELABLE.
	e.cancelTask(token, taskB.ID).expectErr(t, http.StatusConflict, "TASK_NOT_CANCELABLE")
	// Cancel unknown / invalid ids => 404.
	e.cancelTask(token, "00000000-0000-0000-0000-000000000000").expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.cancelTask(token, "nope").expectErr(t, http.StatusNotFound, "NOT_FOUND")
	// Another user cannot cancel someone else's task.
	e.cancelTask(otherToken, taskA.ID).expectErr(t, http.StatusNotFound, "NOT_FOUND")

	// A running task cannot be canceled.
	if _, err := e.Pool.Exec(e.ctx(), `UPDATE tasks SET status = 'running', started_at = now() WHERE id = $1`, taskWithAsset.ID); err != nil {
		t.Fatalf("mark task running: %v", err)
	}
	e.cancelTask(token, taskWithAsset.ID).expectErr(t, http.StatusConflict, "TASK_NOT_CANCELABLE")
	if w := e.wallet(token); w.AvailableMicros != 20000 || w.FrozenMicros != 180000 {
		t.Fatalf("non-cancelable cancel must not change wallet: %+v", w)
	}

	// Canceling pending tasks works as well: cancel task A (still queued).
	var cancelled service.Task
	e.cancelTask(token, taskA.ID).expect(t, http.StatusOK).decode(t, &cancelled)
	if cancelled.Status != "canceled" || cancelled.FinishedAt == nil || cancelled.SettledMicros != 0 {
		t.Fatalf("unexpected canceled task: %+v", cancelled)
	}
	// Wallet: 20000 + 40000 = 60000 available, 140000 frozen.
	if w := e.wallet(token); w.AvailableMicros != 60000 || w.FrozenMicros != 140000 {
		t.Fatalf("unexpected wallet after canceling A: %+v", w)
	}
	events := e.taskEvents(taskA.ID)
	if len(events) != 2 || events[0] != "queued" || events[1] != "canceled" {
		t.Fatalf("unexpected events for canceled task A: %v", events)
	}
	// A canceled task cannot be canceled again.
	e.cancelTask(token, taskA.ID).expectErr(t, http.StatusConflict, "TASK_NOT_CANCELABLE")

	// Wallet invariants match ledger sums.
	var sumAvail, sumFrozen int64
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT COALESCE(SUM(available_delta_micros), 0), COALESCE(SUM(frozen_delta_micros), 0)
		FROM ledger_entries WHERE user_id = $1`, user.ID).Scan(&sumAvail, &sumFrozen); err != nil {
		t.Fatalf("sum ledger: %v", err)
	}
	w := e.wallet(token)
	if sumAvail != w.AvailableMicros || sumFrozen != w.FrozenMicros {
		t.Fatalf("ledger sums (%d/%d) differ from wallet (%d/%d)", sumAvail, sumFrozen, w.AvailableMicros, w.FrozenMicros)
	}
}
