package integration

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"mlrunai/user-api/internal/service"
)

type capturedUpstream struct {
	mu     sync.Mutex
	path   string
	auth   string
	method string
	body   map[string]any
	calls  int
}

func (c *capturedUpstream) record(r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.path = r.URL.Path
	c.method = r.Method
	c.auth = r.Header.Get("Authorization")
	raw, _ := io.ReadAll(r.Body)
	c.body = map[string]any{}
	_ = json.Unmarshal(raw, &c.body)
}

func (c *capturedUpstream) snapshot() (calls int, path, auth, method string, body map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls, c.path, c.auth, c.method, c.body
}

func catalogVersion(t *testing.T, e *testEnv, version string) service.CatalogVersion {
	t.Helper()
	var out struct {
		Items []service.CatalogModel `json:"items"`
	}
	e.do(http.MethodGet, "/api/public/models", "", nil, nil).expect(t, http.StatusOK).decode(t, &out)
	for _, m := range out.Items {
		for _, v := range m.Versions {
			if v.Version == version {
				return v
			}
		}
	}
	t.Fatalf("model version %q not found in catalog", version)
	return service.CatalogVersion{}
}

// TestSyncImageTask covers scenario 3: fixture supplier/channel/binding with an
// encrypted key, fake OpenAI-compatible sync upstream returning base64 PNGs, a
// web task (freeze), ProcessQueuedOnce, and verification of the succeeded task,
// generated assets, downloadable content_url, wallet, ledger and events.
func TestSyncImageTask(t *testing.T) {
	e := newTestEnv(t)
	token, user := e.signup("painter@example.com")
	e.mustGrant(user.ID, 150000, "grant-sync-1")

	// Before any binding: catalog reports every version unavailable.
	if v := catalogVersion(t, e, "gpt-image-1"); v.Available {
		t.Fatalf("gpt-image-1 should be unavailable without bindings")
	}

	png2 := append(append([]byte{}, testPNG...), 0x01)
	png2[10] = 0x99
	b64a := base64.StdEncoding.EncodeToString(testPNG)
	b64b := base64.StdEncoding.EncodeToString(png2)

	cap := &capturedUpstream{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cap.record(r)
		if r.Method != http.MethodPost || r.URL.Path != "/images/generations" {
			http.Error(w, "unexpected route", http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer upstream-openai-key" {
			http.Error(w, `{"error":{"message":"bad auth"}}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"b64_json":"`+b64a+`"},{"b64_json":"`+b64b+`"}]}`)
	}))
	defer upstream.Close()

	fix := e.bind(e.versionID("gpt-image-1"), "openai_images", upstream.URL, "upstream-openai-key", nil, "gpt-image-1-upstream")
	if v := catalogVersion(t, e, "gpt-image-1"); !v.Available {
		t.Fatalf("gpt-image-1 should be available after binding")
	}
	if v := catalogVersion(t, e, "dall-e-3"); v.Available {
		t.Fatalf("dall-e-3 should remain unavailable")
	}
	if v := catalogVersion(t, e, "gpt-image-1"); len(v.PriceRules) != 2 || v.BasePriceMicros != 40000 {
		t.Fatalf("unexpected catalog pricing: base=%d rules=%+v", v.BasePriceMicros, v.PriceRules)
	}

	// --- create task (freeze) --------------------------------------------------
	versionID := e.versionID("gpt-image-1")
	createResp := e.do(http.MethodPost, "/api/web/tasks", token, map[string]any{
		"model_version_id": versionID,
		"prompt":           "a cat riding a bicycle",
		"params":           map[string]any{"size": "1024x1024", "quality": "high", "count": "2"},
	}, nil).expect(t, http.StatusCreated)
	var task service.Task
	createResp.decode(t, &task)
	if task.Status != "queued" || task.Source != "web" || task.Modality != "image" {
		t.Fatalf("unexpected created task: %+v", task)
	}
	if task.PriceMicros != 100000 || task.SettledMicros != 0 || task.Currency != "USD" {
		t.Fatalf("unexpected pricing: price=%d settled=%d currency=%s", task.PriceMicros, task.SettledMicros, task.Currency)
	}
	if task.ModelSlug != "openai-gpt-image" || task.ModelVersion != "gpt-image-1" ||
		task.ModelVersionLabel != "GPT Image 1" || task.ModelName != "OpenAI GPT Image" {
		t.Fatalf("unexpected model snapshot: %+v", task)
	}
	if task.Prompt != "a cat riding a bicycle" {
		t.Fatalf("prompt mismatch: %q", task.Prompt)
	}
	if task.Params["size"] != "1024x1024" || task.Params["quality"] != "high" || task.Params["count"] != "2" {
		t.Fatalf("unexpected resolved params: %+v", task.Params)
	}
	if task.InputAssetIDs == nil || len(task.InputAssetIDs) != 0 {
		t.Fatalf("input_asset_ids should be an empty array: %+v", task.InputAssetIDs)
	}
	if task.Outputs == nil || len(task.Outputs) != 0 {
		t.Fatalf("outputs should be an empty array: %+v", task.Outputs)
	}
	if task.ProjectID == nil || *task.ProjectID == "" {
		t.Fatalf("task should default to the user's default project")
	}
	if task.StartedAt != nil || task.FinishedAt != nil || task.ErrorCode != nil || task.ErrorMessage != nil {
		t.Fatalf("queued task should have nil timestamps/errors: %+v", task)
	}

	// Wallet: frozen 100000, available 50000.
	if w := e.wallet(token); w.AvailableMicros != 50000 || w.FrozenMicros != 100000 {
		t.Fatalf("unexpected wallet after freeze: %+v", w)
	}
	entries := e.ledger(token)
	if len(entries) != 2 {
		t.Fatalf("expected 2 ledger entries (grant + freeze), got %d", len(entries))
	}
	freeze := entries[0]
	if freeze.Type != "freeze" || freeze.AvailableDeltaMicros != -100000 || freeze.FrozenDeltaMicros != 100000 ||
		freeze.BalanceAfterAvailable != 50000 || freeze.BalanceAfterFrozen != 100000 ||
		freeze.ReferenceType != "task" || freeze.ReferenceID != task.ID {
		t.Fatalf("unexpected freeze ledger entry: %+v", freeze)
	}
	if events := e.taskEvents(task.ID); len(events) != 1 || events[0] != "queued" {
		t.Fatalf("expected [queued] events, got %v", events)
	}
	// Task list filter works while queued.
	var queuedList struct {
		Items []service.Task `json:"items"`
		Total int            `json:"total"`
	}
	e.do(http.MethodGet, "/api/web/tasks?status=queued&modality=image&project_id="+*task.ProjectID, token, nil, nil).
		expect(t, http.StatusOK).decode(t, &queuedList)
	if queuedList.Total != 1 || len(queuedList.Items) != 1 || queuedList.Items[0].ID != task.ID {
		t.Fatalf("unexpected queued task list: %+v", queuedList)
	}

	// --- run worker: sync submit + finalize ------------------------------------
	e.processQueued()
	if ok, err := e.Worker.ProcessQueuedOnce(e.ctx()); err != nil || ok {
		t.Fatalf("second ProcessQueuedOnce should be a no-op, got ok=%v err=%v", ok, err)
	}
	if ok, err := e.Worker.ProcessPollsOnce(e.ctx()); err != nil || ok {
		t.Fatalf("ProcessPollsOnce should be a no-op, got ok=%v err=%v", ok, err)
	}

	calls, path, authz, method, body := cap.snapshot()
	if calls != 1 || method != http.MethodPost || path != "/images/generations" {
		t.Fatalf("unexpected upstream call: calls=%d method=%s path=%s", calls, method, path)
	}
	if authz != "Bearer upstream-openai-key" {
		t.Fatalf("upstream api key not decrypted/passed: %q", authz)
	}
	if body["model"] != "gpt-image-1-upstream" || body["prompt"] != "a cat riding a bicycle" {
		t.Fatalf("unexpected upstream body: %+v", body)
	}
	if n, ok := body["n"].(float64); !ok || n != 2 {
		t.Fatalf("expected n=2, got %v", body["n"])
	}
	if body["size"] != "1024x1024" {
		t.Fatalf("expected size param forwarded, got %v", body["size"])
	}

	status, errCode, errMsg, settled, projectID, attempts := e.queryTask(task.ID)
	if status != "succeeded" || errCode != "" || errMsg != "" || settled != 100000 || attempts != 1 {
		t.Fatalf("unexpected task row: status=%s errCode=%s errMsg=%s settled=%d attempts=%d", status, errCode, errMsg, settled, attempts)
	}
	if projectID == nil || *projectID != *task.ProjectID {
		t.Fatalf("task project changed: %v", projectID)
	}

	finished := e.getTask(token, task.ID)
	if finished.Status != "succeeded" || finished.SettledMicros != 100000 || finished.PriceMicros != 100000 {
		t.Fatalf("unexpected finished task: %+v", finished)
	}
	if finished.StartedAt == nil || finished.FinishedAt == nil || finished.ErrorCode != nil {
		t.Fatalf("finished task should have timestamps and no error: %+v", finished)
	}
	if len(finished.Outputs) != 2 {
		t.Fatalf("expected 2 outputs, got %d: %+v", len(finished.Outputs), finished.Outputs)
	}
	for i, o := range finished.Outputs {
		wantName := "output-1.png"
		if i == 1 {
			wantName = "output-2.png"
		}
		if o.Kind != "image" || o.ContentType != "image/png" || o.Filename != wantName || o.AssetID == "" {
			t.Fatalf("unexpected output %d: %+v", i, o)
		}
		if !strings.HasPrefix(o.URL, e.Server.URL+"/api/files/"+o.AssetID+"?exp=") || !strings.Contains(o.URL, "&sig=") {
			t.Fatalf("unexpected output url %q", o.URL)
		}
	}

	// Generated assets are listed under the task's project with source=generated.
	var assets struct {
		Items []service.Asset `json:"items"`
		Total int             `json:"total"`
	}
	e.do(http.MethodGet, "/api/web/assets?source=generated&project_id="+*task.ProjectID, token, nil, nil).
		expect(t, http.StatusOK).decode(t, &assets)
	if assets.Total != 2 || len(assets.Items) != 2 {
		t.Fatalf("expected 2 generated assets, got %+v", assets)
	}
	byFilename := map[string]service.Asset{}
	for _, a := range assets.Items {
		byFilename[a.Filename] = a
		if a.Kind != "image" || a.ContentType != "image/png" || a.Source != "generated" || a.FolderID != nil {
			t.Fatalf("unexpected generated asset: %+v", a)
		}
		if a.ProjectID == nil || *a.ProjectID != *task.ProjectID {
			t.Fatalf("generated asset project mismatch: %+v", a)
		}
	}
	if byFilename["output-1.png"].SizeBytes != int64(len(testPNG)) {
		t.Fatalf("output-1 size mismatch: %d vs %d", byFilename["output-1.png"].SizeBytes, len(testPNG))
	}
	if byFilename["output-2.png"].SizeBytes != int64(len(png2)) {
		t.Fatalf("output-2 size mismatch: %d vs %d", byFilename["output-2.png"].SizeBytes, len(png2))
	}

	// Fresh signed URL on every task read; content matches upstream bytes.
	for i, want := range [][]byte{testPNG, png2} {
		url := finished.Outputs[i].URL
		code, body, hdr := e.rawGet(url)
		if code != http.StatusOK {
			t.Fatalf("download output %d: expected 200, got %d (%s)", i, code, body)
		}
		if string(body) != string(want) {
			t.Fatalf("output %d bytes mismatch: got %d bytes, want %d", i, len(body), len(want))
		}
		if ct := hdr.Get("Content-Type"); !strings.HasPrefix(ct, "image/png") {
			t.Fatalf("unexpected content-type %q", ct)
		}
		if cd := hdr.Get("Content-Disposition"); !strings.Contains(cd, "inline") || !strings.Contains(cd, "output-1.png") && i == 0 {
			t.Fatalf("unexpected content-disposition %q", cd)
		}
		if hdr.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("expected nosniff header, got %q", hdr.Get("X-Content-Type-Options"))
		}
	}
	// Asset content_url is also signed and downloadable.
	dlCode, dlBody, _ := e.rawGet(byFilename["output-1.png"].ContentURL)
	if dlCode != http.StatusOK || string(dlBody) != string(testPNG) {
		t.Fatalf("asset content_url download failed: code=%d len=%d", dlCode, len(dlBody))
	}

	// Tampered / missing signatures are rejected.
	firstURL := finished.Outputs[0].URL
	idx := strings.Index(firstURL, "&sig=")
	tampered := firstURL[:idx+5] + flipHex(firstURL[idx+5:])
	if code, body, _ := e.rawGet(tampered); code != http.StatusForbidden {
		t.Fatalf("tampered signature: expected 403, got %d (%s)", code, body)
	}
	noSig := firstURL[:idx]
	if code, _, _ := e.rawGet(noSig); code != http.StatusForbidden {
		t.Fatalf("missing signature: expected 403, got %d", code)
	}
	// Unknown asset id => 404 from the file endpoint (lookup before signature).
	if code, _, _ := e.rawGet("/api/files/00000000-0000-0000-0000-000000000000?exp=9999999999&sig=" + strings.Repeat("a", 64)); code != http.StatusNotFound {
		t.Fatalf("unknown file: expected 404, got %d", code)
	}

	// Wallet fully settled: frozen 0, available unchanged (50000).
	if w := e.wallet(token); w.AvailableMicros != 50000 || w.FrozenMicros != 0 {
		t.Fatalf("unexpected wallet after settle: %+v", w)
	}
	entries = e.ledger(token)
	if len(entries) != 3 {
		t.Fatalf("expected 3 ledger entries (grant, freeze, settle), got %d: %+v", len(entries), entries)
	}
	settle := entries[0]
	if settle.Type != "settle" || settle.AvailableDeltaMicros != 0 || settle.FrozenDeltaMicros != -100000 ||
		settle.BalanceAfterAvailable != 50000 || settle.BalanceAfterFrozen != 0 ||
		settle.ReferenceType != "task" || settle.ReferenceID != task.ID || settle.Note != "Task succeeded" {
		t.Fatalf("unexpected settle ledger entry: %+v", settle)
	}
	if entries[1].Type != "freeze" || entries[2].Type != "grant" {
		t.Fatalf("unexpected ledger order: %+v", entries)
	}
	events := e.taskEvents(task.ID)
	if len(events) != 3 || events[0] != "queued" || events[1] != "running" || events[2] != "succeeded" {
		t.Fatalf("unexpected task events: %v", events)
	}
	// Source fixture rows exist and reference the task.
	var supplierID, channelID, bindingID string
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT supplier_id::text, channel_id::text, provider_binding_id::text FROM tasks WHERE id = $1`, task.ID).
		Scan(&supplierID, &channelID, &bindingID); err != nil {
		t.Fatalf("query task provider refs: %v", err)
	}
	if supplierID != fix.SupplierID || channelID != fix.ChannelID || bindingID != fix.BindingID {
		t.Fatalf("task provider refs mismatch: %s/%s/%s", supplierID, channelID, bindingID)
	}
	// Task outputs table links both generated assets in order.
	rows, err := e.Pool.Query(e.ctx(), `SELECT asset_id::text FROM task_outputs WHERE task_id = $1 ORDER BY sort_order`, task.ID)
	if err != nil {
		t.Fatalf("query task_outputs: %v", err)
	}
	var outputAssetIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan task_output: %v", err)
		}
		outputAssetIDs = append(outputAssetIDs, id)
	}
	rows.Close()
	if len(outputAssetIDs) != 2 || outputAssetIDs[0] != finished.Outputs[0].AssetID || outputAssetIDs[1] != finished.Outputs[1].AssetID {
		t.Fatalf("task_outputs order mismatch: %v vs %+v", outputAssetIDs, finished.Outputs)
	}

	// Dashboard now counts 1 succeeded task, 0 in flight, wallet 50000.
	var dash service.Dashboard
	e.do(http.MethodGet, "/api/web/dashboard", token, nil, nil).expect(t, http.StatusOK).decode(t, &dash)
	if dash.TasksCount != 1 || dash.SuccessfulTasks != 1 || dash.TasksInFlight != 0 || dash.Wallet.AvailableMicros != 50000 {
		t.Fatalf("unexpected dashboard: %+v", dash)
	}

	// Soft-deleting an output hides it from the asset API and 404s its URL, but
	// the task record and its output list remain.
	e.do(http.MethodDelete, "/api/web/assets/"+finished.Outputs[0].AssetID, token, nil, nil).
		expect(t, http.StatusOK)
	e.do(http.MethodGet, "/api/web/assets/"+finished.Outputs[0].AssetID, token, nil, nil).
		expectErr(t, http.StatusNotFound, "NOT_FOUND")
	if code, _, _ := e.rawGet(finished.Outputs[0].URL); code != http.StatusNotFound {
		t.Fatalf("deleted asset file: expected 404, got %d", code)
	}
	e.do(http.MethodGet, "/api/web/assets?source=generated", token, nil, nil).
		expect(t, http.StatusOK).decode(t, &assets)
	if assets.Total != 1 {
		t.Fatalf("expected 1 generated asset after delete, got %d", assets.Total)
	}
	afterDelete := e.getTask(token, task.ID)
	if afterDelete.Status != "succeeded" || len(afterDelete.Outputs) != 2 {
		t.Fatalf("task should survive asset soft delete: %+v", afterDelete)
	}
}

func flipHex(s string) string {
	if s == "" {
		return s
	}
	first := byte('0')
	if s[0] == '0' {
		first = '1'
	}
	return string(first) + s[1:]
}
