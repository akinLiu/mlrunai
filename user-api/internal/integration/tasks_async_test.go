package integration

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"mlrunai/user-api/internal/service"
)

type fakeAsyncUpstream struct {
	mu             sync.Mutex
	serverURL      string
	submitMode     string
	pollMode       string
	submitCalls    int
	pollCalls      int
	downloadCalls  int
	lastSubmitBody map[string]any
	lastSubmitAuth string
	lastPollAuth   string
	lastPollPath   string
}

func (f *fakeAsyncUpstream) setSubmit(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submitMode = mode
}

func (f *fakeAsyncUpstream) setPoll(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pollMode = mode
}

func (f *fakeAsyncUpstream) counts() (submit, poll, download int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.submitCalls, f.pollCalls, f.downloadCalls
}

func newFakeAsyncUpstream() (*fakeAsyncUpstream, *httptest.Server) {
	f := &fakeAsyncUpstream{submitMode: "ok", pollMode: "processing"}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/videos/generations", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		f.submitCalls++
		f.lastSubmitBody = body
		f.lastSubmitAuth = r.Header.Get("Authorization")
		mode := f.submitMode
		f.mu.Unlock()
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch mode {
		case "reject":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"bad prompt rejected"}}`)
		case "badjson":
			_, _ = io.WriteString(w, `this is not json`)
		case "noid":
			_, _ = io.WriteString(w, `{"status":"queued"}`)
		default:
			_, _ = io.WriteString(w, `{"id":"up-123"}`)
		}
	})
	mux.HandleFunc("/v1/videos/", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.pollCalls++
		f.lastPollAuth = r.Header.Get("Authorization")
		f.lastPollPath = r.URL.Path
		mode := f.pollMode
		url := f.serverURL
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch mode {
		case "succeeded":
			_, _ = io.WriteString(w, `{"status":"succeeded","video_url":"`+url+`/files/out.mp4"}`)
		case "failed":
			_, _ = io.WriteString(w, `{"status":"failed","error":{"message":"content policy violation"}}`)
		case "http500":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"message":"temporary upstream error"}}`)
		default:
			_, _ = io.WriteString(w, `{"status":"processing"}`)
		}
	})
	mux.HandleFunc("/files/out.mp4", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.downloadCalls++
		f.mu.Unlock()
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(testMP4)
	})
	srv := httptest.NewServer(mux)
	f.serverURL = srv.URL
	return f, srv
}

func (e *testEnv) resolveTask(taskID string, body map[string]any) apiResp {
	e.t.Helper()
	return e.do(http.MethodPost, "/internal/tasks/"+taskID+"/resolve", "", body,
		map[string]string{"X-Internal-Token": e.Cfg.InternalAPIToken})
}

// TestAsyncVideoTasks covers scenario 6: async submit -> running with upstream
// id -> poll processing -> poll succeeded -> outputs/settle; rejection at submit
// and poll -> failed + refund; uncertain outcomes -> verifying without refund;
// poll retry/backoff/max attempts; resolve refund vs write_off; missing provider
// configuration.
func TestAsyncVideoTasks(t *testing.T) {
	e := newTestEnv(t)
	e.Worker.MaxPollAttempts = 3

	token, user := e.signup("director@example.com")
	e.mustGrant(user.ID, 5000000, "grant-async-1")

	fake, upstream := newFakeAsyncUpstream()
	defer upstream.Close()

	versionID := e.versionID("happywan-v1")
	fix := e.bind(versionID, "happywan", upstream.URL, "happy-upstream-key", nil, "happywan-upstream")

	const price = int64(500000)
	createVideoTask := func(prompt string) service.Task {
		var task service.Task
		e.createTask(token, map[string]any{
			"model_version_id": versionID,
			"prompt":           prompt,
		}).expect(t, http.StatusCreated).decode(t, &task)
		if task.PriceMicros != price {
			t.Fatalf("expected video price %d, got %d", price, task.PriceMicros)
		}
		if task.Modality != "video" {
			t.Fatalf("expected video modality, got %s", task.Modality)
		}
		return task
	}
	expectWallet := func(avail, frozen int64, label string) {
		t.Helper()
		w := e.wallet(token)
		if w.AvailableMicros != avail || w.FrozenMicros != frozen {
			t.Fatalf("%s: expected wallet %d/%d, got %d/%d", label, avail, frozen, w.AvailableMicros, w.FrozenMicros)
		}
	}
	newestEntry := func() service.LedgerEntry {
		t.Helper()
		es := e.ledger(token)
		if len(es) == 0 {
			t.Fatalf("ledger is empty")
		}
		return es[0]
	}

	// ===== A. happy path: submit -> processing -> succeeded ====================
	fake.setSubmit("ok")
	fake.setPoll("processing")
	taskA := createVideoTask("a whale jumping over a boat")
	expectWallet(4500000, 500000, "after creating A")

	e.processQueued()
	submitCalls, pollCalls, downloadCalls := fake.counts()
	if submitCalls != 1 || pollCalls != 0 || downloadCalls != 0 {
		t.Fatalf("after submit: expected 1 submit / 0 poll / 0 download, got %d/%d/%d", submitCalls, pollCalls, downloadCalls)
	}
	fake.mu.Lock()
	submitBody := fake.lastSubmitBody
	submitAuth := fake.lastSubmitAuth
	fake.mu.Unlock()
	if submitAuth != "Bearer happy-upstream-key" {
		t.Fatalf("submit auth header mismatch: %q", submitAuth)
	}
	if submitBody["model"] != "happywan-upstream" || submitBody["prompt"] != "a whale jumping over a boat" {
		t.Fatalf("unexpected submit body: %+v", submitBody)
	}
	if submitBody["duration"] != "5" || submitBody["resolution"] != "720p" || submitBody["aspect_ratio"] != "16:9" {
		t.Fatalf("resolved params not forwarded to async provider: %+v", submitBody)
	}

	status, errCode, errMsg, settled, _, attempts := e.queryTask(taskA.ID)
	if status != "running" || errCode != "" || settled != 0 || attempts != 1 {
		t.Fatalf("unexpected task after submit: status=%s errCode=%s settled=%d attempts=%d", status, errCode, settled, attempts)
	}
	var upID *string
	var nextPollSet bool
	if err := e.Pool.QueryRow(e.ctx(),
		`SELECT upstream_task_id, next_poll_at IS NOT NULL FROM tasks WHERE id = $1`, taskA.ID).Scan(&upID, &nextPollSet); err != nil {
		t.Fatalf("query upstream id: %v", err)
	}
	if upID == nil || *upID != "up-123" || !nextPollSet {
		t.Fatalf("expected upstream_task_id up-123 and next_poll_at set, got %v / %v", upID, nextPollSet)
	}
	if events := e.taskEvents(taskA.ID); len(events) != 3 || events[0] != "queued" || events[1] != "running" || events[2] != "running" {
		t.Fatalf("unexpected events after submit: %v", events)
	}
	expectWallet(4500000, 500000, "after A submit")

	// A running task is not cancelable.
	e.cancelTask(token, taskA.ID).expectErr(t, http.StatusConflict, "TASK_NOT_CANCELABLE")

	// Not due yet: move next_poll_at into the future and confirm nothing is polled.
	if _, err := e.Pool.Exec(e.ctx(),
		`UPDATE tasks SET next_poll_at = now() + interval '1 hour' WHERE id = $1`, taskA.ID); err != nil {
		t.Fatalf("defer poll: %v", err)
	}
	if ok, err := e.Worker.ProcessPollsOnce(e.ctx()); err != nil || ok {
		t.Fatalf("poll before due time should be a no-op, got ok=%v err=%v", ok, err)
	}

	// First poll: upstream still processing.
	e.makePollDue(taskA.ID)
	e.processPolls()
	_, pollCalls, _ = fake.counts()
	if pollCalls != 1 {
		t.Fatalf("expected 1 poll call, got %d", pollCalls)
	}
	fake.mu.Lock()
	pollAuth, pollPath := fake.lastPollAuth, fake.lastPollPath
	fake.mu.Unlock()
	if pollAuth != "Bearer happy-upstream-key" || pollPath != "/v1/videos/up-123" {
		t.Fatalf("unexpected poll request: auth=%q path=%q", pollAuth, pollPath)
	}
	status, errCode, _, settled, _, attempts = e.queryTask(taskA.ID)
	if status != "running" || errCode != "" || settled != 0 || attempts != 2 {
		t.Fatalf("unexpected task after processing poll: status=%s errCode=%s settled=%d attempts=%d", status, errCode, settled, attempts)
	}
	var nextFuture bool
	if err := e.Pool.QueryRow(e.ctx(),
		`SELECT next_poll_at > now() + interval '500 milliseconds' FROM tasks WHERE id = $1`, taskA.ID).Scan(&nextFuture); err != nil {
		t.Fatalf("query next_poll_at: %v", err)
	}
	if !nextFuture {
		t.Fatalf("expected next_poll_at to be rescheduled into the future")
	}
	if events := e.taskEvents(taskA.ID); len(events) != 3 {
		t.Fatalf("processing poll should not add events: %v", events)
	}
	expectWallet(4500000, 500000, "after A processing poll")

	// Second poll: upstream succeeded with a downloadable video URL.
	e.makePollDue(taskA.ID)
	fake.setPoll("succeeded")
	e.processPolls()
	_, pollCalls, downloadCalls = fake.counts()
	if pollCalls != 2 || downloadCalls != 1 {
		t.Fatalf("expected 2 polls / 1 download, got %d / %d", pollCalls, downloadCalls)
	}

	status, errCode, _, settled, _, _ = e.queryTask(taskA.ID)
	if status != "succeeded" || errCode != "" || settled != price {
		t.Fatalf("unexpected finalized task A: status=%s errCode=%s settled=%d", status, errCode, settled)
	}
	finishedA := e.getTask(token, taskA.ID)
	if finishedA.Status != "succeeded" || finishedA.SettledMicros != price || finishedA.FinishedAt == nil || finishedA.ErrorCode != nil {
		t.Fatalf("unexpected task A JSON: %+v", finishedA)
	}
	if len(finishedA.Outputs) != 1 {
		t.Fatalf("expected 1 output, got %+v", finishedA.Outputs)
	}
	out := finishedA.Outputs[0]
	if out.Kind != "video" || out.ContentType != "video/mp4" || out.Filename != "output-1.mp4" || out.AssetID == "" {
		t.Fatalf("unexpected video output: %+v", out)
	}
	code, body, hdr := e.rawGet(out.URL)
	if code != http.StatusOK || string(body) != string(testMP4) {
		t.Fatalf("video output download failed: code=%d len=%d", code, len(body))
	}
	if ct := hdr.Get("Content-Type"); !strings.HasPrefix(ct, "video/mp4") {
		t.Fatalf("unexpected video content-type %q", ct)
	}
	var genAssets struct {
		Items []service.Asset `json:"items"`
		Total int             `json:"total"`
	}
	e.do(http.MethodGet, "/api/web/assets?source=generated", token, nil, nil).
		expect(t, http.StatusOK).decode(t, &genAssets)
	if genAssets.Total != 1 || genAssets.Items[0].Kind != "video" || genAssets.Items[0].ContentType != "video/mp4" ||
		genAssets.Items[0].Filename != "output-1.mp4" || genAssets.Items[0].SizeBytes != int64(len(testMP4)) {
		t.Fatalf("unexpected generated video asset: %+v", genAssets)
	}
	expectWallet(4500000, 0, "after A settle")
	entry := newestEntry()
	if entry.Type != "settle" || entry.AvailableDeltaMicros != 0 || entry.FrozenDeltaMicros != -price ||
		entry.BalanceAfterAvailable != 4500000 || entry.BalanceAfterFrozen != 0 ||
		entry.ReferenceID != taskA.ID || entry.Note != "Task succeeded" {
		t.Fatalf("unexpected settle entry: %+v", entry)
	}
	if events := e.taskEvents(taskA.ID); len(events) != 4 || events[0] != "queued" || events[1] != "running" ||
		events[2] != "running" || events[3] != "succeeded" {
		t.Fatalf("unexpected task A events: %v", events)
	}
	if ok, err := e.Worker.ProcessPollsOnce(e.ctx()); err != nil || ok {
		t.Fatalf("no tasks should be pollable after success, got ok=%v err=%v", ok, err)
	}

	// ===== B1. submit rejection -> failed + refund ============================
	fake.setSubmit("reject")
	taskB1 := createVideoTask("rejected at submit")
	expectWallet(4000000, 500000, "after creating B1")
	e.processQueued()
	status, errCode, errMsg, settled, _, _ = e.queryTask(taskB1.ID)
	if status != "failed" || errCode != "UPSTREAM_REJECTED" || !strings.Contains(errMsg, "bad prompt rejected") || settled != 0 {
		t.Fatalf("unexpected B1: status=%s errCode=%s errMsg=%q settled=%d", status, errCode, errMsg, settled)
	}
	expectWallet(4500000, 0, "after B1 refund")
	entry = newestEntry()
	if entry.Type != "refund" || entry.AvailableDeltaMicros != price || entry.FrozenDeltaMicros != -price ||
		entry.ReferenceID != taskB1.ID || entry.Note != "Task failed: UPSTREAM_REJECTED" {
		t.Fatalf("unexpected B1 refund entry: %+v", entry)
	}
	if events := e.taskEvents(taskB1.ID); len(events) != 3 || events[2] != "failed" {
		t.Fatalf("unexpected B1 events: %v", events)
	}
	failedB1 := e.getTask(token, taskB1.ID)
	if failedB1.ErrorCode == nil || *failedB1.ErrorCode != "UPSTREAM_REJECTED" || failedB1.FinishedAt == nil ||
		failedB1.Outputs == nil || len(failedB1.Outputs) != 0 {
		t.Fatalf("unexpected B1 JSON: %+v", failedB1)
	}
	if ok, err := e.Worker.ProcessPollsOnce(e.ctx()); err != nil || ok {
		t.Fatalf("failed task must not be polled, got ok=%v err=%v", ok, err)
	}

	// ===== B2. poll rejection -> failed + refund ===============================
	fake.setSubmit("ok")
	fake.setPoll("failed")
	taskB2 := createVideoTask("rejected at poll")
	expectWallet(4000000, 500000, "after creating B2")
	e.processQueued()
	expectWallet(4000000, 500000, "while B2 running")
	e.makePollDue(taskB2.ID)
	e.processPolls()
	status, errCode, errMsg, settled, _, _ = e.queryTask(taskB2.ID)
	if status != "failed" || errCode != "UPSTREAM_FAILED" || !strings.Contains(errMsg, "content policy violation") || settled != 0 {
		t.Fatalf("unexpected B2: status=%s errCode=%s errMsg=%q settled=%d", status, errCode, errMsg, settled)
	}
	expectWallet(4500000, 0, "after B2 refund")
	entry = newestEntry()
	if entry.Type != "refund" || entry.AvailableDeltaMicros != price || entry.FrozenDeltaMicros != -price ||
		entry.ReferenceID != taskB2.ID || entry.Note != "Task failed: UPSTREAM_FAILED" {
		t.Fatalf("unexpected B2 refund entry: %+v", entry)
	}
	if events := e.taskEvents(taskB2.ID); len(events) != 4 || events[3] != "failed" {
		t.Fatalf("unexpected B2 events: %v", events)
	}

	// ===== C1. uncertain submit -> verifying, no refund =======================
	fake.setSubmit("badjson")
	taskD := createVideoTask("uncertain submit")
	expectWallet(4000000, 500000, "after creating D")
	e.processQueued()
	status, errCode, _, settled, _, _ = e.queryTask(taskD.ID)
	if status != "verifying" || errCode != "UPSTREAM_RESULT_UNKNOWN" || settled != 0 {
		t.Fatalf("unexpected D: status=%s errCode=%s settled=%d", status, errCode, settled)
	}
	var hasFinished, hasNextPoll bool
	if err := e.Pool.QueryRow(e.ctx(),
		`SELECT finished_at IS NOT NULL, next_poll_at IS NOT NULL FROM tasks WHERE id = $1`, taskD.ID).
		Scan(&hasFinished, &hasNextPoll); err != nil {
		t.Fatalf("query D flags: %v", err)
	}
	if hasFinished || hasNextPoll {
		t.Fatalf("verifying task should have no finished_at/next_poll_at: finished=%v next=%v", hasFinished, hasNextPoll)
	}
	expectWallet(4000000, 500000, "D verifying keeps funds frozen")
	if events := e.taskEvents(taskD.ID); len(events) != 3 || events[2] != "verifying" {
		t.Fatalf("unexpected D events: %v", events)
	}
	if ok, err := e.Worker.ProcessPollsOnce(e.ctx()); err != nil || ok {
		t.Fatalf("verifying task must not be polled, got ok=%v err=%v", ok, err)
	}
	e.cancelTask(token, taskD.ID).expectErr(t, http.StatusConflict, "TASK_NOT_CANCELABLE")

	// Resolve validations.
	e.resolveTask(taskD.ID, map[string]any{"action": "approve"}).expectErr(t, http.StatusBadRequest, "VALIDATION_ERROR")
	e.resolveTask("00000000-0000-0000-0000-000000000000", map[string]any{"action": "refund"}).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.resolveTask("not-a-uuid", map[string]any{"action": "refund"}).expectErr(t, http.StatusNotFound, "NOT_FOUND")
	e.do(http.MethodPost, "/internal/tasks/"+taskD.ID+"/resolve", "", map[string]any{"action": "refund"}, nil).
		expectErr(t, http.StatusUnauthorized, "UNAUTHORIZED")

	// Resolve refund.
	var resolved service.Task
	e.resolveTask(taskD.ID, map[string]any{"action": "refund", "note": "test refund"}).
		expect(t, http.StatusOK).decode(t, &resolved)
	if resolved.Status != "failed" || resolved.SettledMicros != 0 || resolved.FinishedAt == nil {
		t.Fatalf("unexpected resolved D: %+v", resolved)
	}
	expectWallet(4500000, 0, "after resolving D refund")
	entry = newestEntry()
	if entry.Type != "refund" || entry.AvailableDeltaMicros != price || entry.FrozenDeltaMicros != -price ||
		entry.ReferenceID != taskD.ID || !strings.Contains(entry.Note, "Admin resolve: refund") {
		t.Fatalf("unexpected resolve refund entry: %+v", entry)
	}
	if events := e.taskEvents(taskD.ID); len(events) != 4 || events[3] != "failed" {
		t.Fatalf("unexpected D events after resolve: %v", events)
	}
	e.resolveTask(taskD.ID, map[string]any{"action": "refund"}).expectErr(t, http.StatusConflict, "INVALID_TASK_STATE")
	e.resolveTask(taskD.ID, map[string]any{"action": "write_off"}).expectErr(t, http.StatusConflict, "INVALID_TASK_STATE")

	// Submit response without a task id is also uncertain.
	fake.setSubmit("noid")
	taskD2 := createVideoTask("no upstream id")
	expectWallet(4000000, 500000, "after creating D2")
	e.processQueued()
	status, errCode, _, _, _, _ = e.queryTask(taskD2.ID)
	if status != "verifying" || errCode != "UPSTREAM_RESULT_UNKNOWN" {
		t.Fatalf("unexpected D2: status=%s errCode=%s", status, errCode)
	}
	expectWallet(4000000, 500000, "D2 verifying keeps funds frozen")
	e.resolveTask(taskD2.ID, map[string]any{"action": "refund"}).expect(t, http.StatusOK)
	expectWallet(4500000, 0, "after resolving D2 refund")

	// ===== C2. poll errors: backoff, max attempts -> verifying, write_off ======
	fake.setSubmit("ok")
	fake.setPoll("http500")
	taskE := createVideoTask("poll errors")
	expectWallet(4000000, 500000, "after creating E")
	e.processQueued()
	status, _, _, _, _, attempts = e.queryTask(taskE.ID)
	if status != "running" || attempts != 1 {
		t.Fatalf("unexpected E after submit: status=%s attempts=%d", status, attempts)
	}

	// First retryable poll error: attempts 2, backoff 2^2 = 4s.
	e.makePollDue(taskE.ID)
	e.processPolls()
	status, errCode, _, _, _, attempts = e.queryTask(taskE.ID)
	if status != "running" || errCode != "" || attempts != 2 {
		t.Fatalf("unexpected E after poll error 1: status=%s errCode=%s attempts=%d", status, errCode, attempts)
	}
	var backoffOK bool
	if err := e.Pool.QueryRow(e.ctx(),
		`SELECT next_poll_at > now() + interval '2 seconds' AND next_poll_at < now() + interval '60 seconds' FROM tasks WHERE id = $1`, taskE.ID).
		Scan(&backoffOK); err != nil {
		t.Fatalf("query E backoff 1: %v", err)
	}
	if !backoffOK {
		t.Fatalf("expected exponential backoff (~4s) after first poll error")
	}
	expectWallet(4000000, 500000, "E poll error keeps funds frozen")

	// Second retryable poll error: attempts 3, backoff 2^3 = 8s.
	e.makePollDue(taskE.ID)
	e.processPolls()
	status, _, _, _, _, attempts = e.queryTask(taskE.ID)
	if status != "running" || attempts != 3 {
		t.Fatalf("unexpected E after poll error 2: status=%s attempts=%d", status, attempts)
	}
	if err := e.Pool.QueryRow(e.ctx(),
		`SELECT next_poll_at > now() + interval '5 seconds' FROM tasks WHERE id = $1`, taskE.ID).
		Scan(&backoffOK); err != nil {
		t.Fatalf("query E backoff 2: %v", err)
	}
	if !backoffOK {
		t.Fatalf("expected larger exponential backoff (~8s) after second poll error")
	}

	// Third retryable poll error: attempts would be 4 > max 3 => verifying.
	e.makePollDue(taskE.ID)
	e.processPolls()
	status, errCode, _, settled, _, _ = e.queryTask(taskE.ID)
	if status != "verifying" || errCode != "UPSTREAM_POLL_FAILED" || settled != 0 {
		t.Fatalf("unexpected E after exceeding max attempts: status=%s errCode=%s settled=%d", status, errCode, settled)
	}
	expectWallet(4000000, 500000, "E verifying keeps funds frozen")
	if events := e.taskEvents(taskE.ID); len(events) != 4 || events[3] != "verifying" {
		t.Fatalf("unexpected E events: %v", events)
	}
	if ok, err := e.Worker.ProcessPollsOnce(e.ctx()); err != nil || ok {
		t.Fatalf("E verifying must not be polled again, got ok=%v err=%v", ok, err)
	}

	// Resolve write_off: frozen consumed, task failed, settled_micros = price.
	var writtenOff service.Task
	e.resolveTask(taskE.ID, map[string]any{"action": "write_off", "note": "upstream charged"}).
		expect(t, http.StatusOK).decode(t, &writtenOff)
	if writtenOff.Status != "failed" || writtenOff.SettledMicros != price || writtenOff.PriceMicros != price ||
		writtenOff.ErrorCode == nil || *writtenOff.ErrorCode != "UPSTREAM_POLL_FAILED" || writtenOff.FinishedAt == nil {
		t.Fatalf("unexpected written-off task: %+v", writtenOff)
	}
	expectWallet(4000000, 0, "after E write_off")
	entry = newestEntry()
	if entry.Type != "settle" || entry.AvailableDeltaMicros != 0 || entry.FrozenDeltaMicros != -price ||
		entry.BalanceAfterAvailable != 4000000 || entry.BalanceAfterFrozen != 0 ||
		entry.ReferenceID != taskE.ID || entry.Note != "write-off: upstream charged" {
		t.Fatalf("unexpected write-off ledger entry: %+v", entry)
	}
	if events := e.taskEvents(taskE.ID); len(events) != 5 || events[4] != "failed" {
		t.Fatalf("unexpected E events after write-off: %v", events)
	}
	e.resolveTask(taskE.ID, map[string]any{"action": "write_off"}).expectErr(t, http.StatusConflict, "INVALID_TASK_STATE")

	// ===== C3. poll timeout while still running -> verifying ====================
	fake.setPoll("processing")
	taskF := createVideoTask("forever running")
	expectWallet(3500000, 500000, "after creating F")
	e.processQueued()
	for i := 0; i < 2; i++ {
		e.makePollDue(taskF.ID)
		e.processPolls()
		status, _, _, _, _, attempts = e.queryTask(taskF.ID)
		if status != "running" || attempts != i+2 {
			t.Fatalf("unexpected F state after poll %d: status=%s attempts=%d", i+1, status, attempts)
		}
	}
	e.makePollDue(taskF.ID)
	e.processPolls()
	status, errCode, _, _, _, _ = e.queryTask(taskF.ID)
	if status != "verifying" || errCode != "UPSTREAM_POLL_TIMEOUT" {
		t.Fatalf("unexpected F after poll timeout: status=%s errCode=%s", status, errCode)
	}
	expectWallet(3500000, 500000, "F verifying keeps funds frozen")
	if events := e.taskEvents(taskF.ID); len(events) != 4 || events[3] != "verifying" {
		t.Fatalf("unexpected F events: %v", events)
	}
	// Dashboard counts the verifying task as in flight; list filter finds it.
	var dash service.Dashboard
	e.do(http.MethodGet, "/api/web/dashboard", token, nil, nil).expect(t, http.StatusOK).decode(t, &dash)
	if dash.TasksInFlight != 1 || dash.SuccessfulTasks != 1 || dash.Wallet.FrozenMicros != 500000 {
		t.Fatalf("unexpected dashboard with verifying task: %+v", dash)
	}
	var verifyingList struct {
		Items []service.Task `json:"items"`
		Total int            `json:"total"`
	}
	e.do(http.MethodGet, "/api/web/tasks?status=verifying&modality=video", token, nil, nil).
		expect(t, http.StatusOK).decode(t, &verifyingList)
	if verifyingList.Total != 1 || len(verifyingList.Items) != 1 || verifyingList.Items[0].ID != taskF.ID {
		t.Fatalf("unexpected verifying task list: %+v", verifyingList)
	}
	e.resolveTask(taskF.ID, map[string]any{"action": "refund"}).expect(t, http.StatusOK)
	expectWallet(4000000, 0, "after resolving F refund")

	// ===== C4. missing provider configuration ==================================
	fake.setSubmit("ok")
	fake.setPoll("processing")
	taskH := createVideoTask("config missing at poll")
	expectWallet(3500000, 500000, "after creating H")
	e.processQueued()
	status, _, _, _, _, _ = e.queryTask(taskH.ID)
	if status != "running" {
		t.Fatalf("expected H running after submit, got %s", status)
	}
	taskG := createVideoTask("config missing at submit")
	expectWallet(3000000, 1000000, "after creating G")

	// Remove the supplier: channel, binding and encrypted key disappear.
	if _, err := e.Pool.Exec(e.ctx(), `DELETE FROM suppliers WHERE id = $1`, fix.SupplierID); err != nil {
		t.Fatalf("delete supplier: %v", err)
	}
	if v := catalogVersion(t, e, "happywan-v1"); v.Available {
		t.Fatalf("happywan-v1 should be unavailable after supplier removal")
	}
	// New tasks cannot be created without a binding.
	e.createTask(token, map[string]any{"model_version_id": versionID, "prompt": "no binding"}).
		expectErr(t, http.StatusUnprocessableEntity, "MODEL_UNAVAILABLE")

	// Queued task G fails and refunds because provider config is missing.
	e.processQueued()
	status, errCode, errMsg, settled, _, _ = e.queryTask(taskG.ID)
	if status != "failed" || errCode != "PROVIDER_CONFIG_MISSING" || settled != 0 {
		t.Fatalf("unexpected G: status=%s errCode=%s errMsg=%q settled=%d", status, errCode, errMsg, settled)
	}
	expectWallet(3500000, 500000, "after G config-missing refund")
	entry = newestEntry()
	if entry.Type != "refund" || entry.AvailableDeltaMicros != price || entry.FrozenDeltaMicros != -price ||
		entry.ReferenceID != taskG.ID || entry.Note != "Task failed: PROVIDER_CONFIG_MISSING" {
		t.Fatalf("unexpected G refund entry: %+v", entry)
	}

	// Running task H moves to verifying (no automatic refund) when config is gone.
	e.makePollDue(taskH.ID)
	e.processPolls()
	status, errCode, _, settled, _, _ = e.queryTask(taskH.ID)
	if status != "verifying" || errCode != "PROVIDER_CONFIG_MISSING" || settled != 0 {
		t.Fatalf("unexpected H: status=%s errCode=%s settled=%d", status, errCode, settled)
	}
	expectWallet(3500000, 500000, "H verifying keeps funds frozen")
	if events := e.taskEvents(taskH.ID); len(events) != 4 || events[3] != "verifying" {
		t.Fatalf("unexpected H events: %v", events)
	}
	e.resolveTask(taskH.ID, map[string]any{"action": "refund"}).expect(t, http.StatusOK)
	expectWallet(4000000, 0, "after resolving H refund")

	// Ledger sums match the wallet and the expected money flow:
	// 5,000,000 grant - 9 freezes * 500,000 + 7 refunds * 500,000 = 4,000,000,
	// with 2 settles (A succeeded + E write-off) consuming the frozen amounts.
	var sumAvail, sumFrozen int64
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT COALESCE(SUM(available_delta_micros), 0), COALESCE(SUM(frozen_delta_micros), 0)
		FROM ledger_entries WHERE user_id = $1`, user.ID).Scan(&sumAvail, &sumFrozen); err != nil {
		t.Fatalf("sum ledger: %v", err)
	}
	w := e.wallet(token)
	if w.AvailableMicros != 4000000 || w.FrozenMicros != 0 {
		t.Fatalf("unexpected final wallet: %+v", w)
	}
	if sumAvail != w.AvailableMicros || sumFrozen != w.FrozenMicros {
		t.Fatalf("ledger sums (%d/%d) differ from wallet (%d/%d)", sumAvail, sumFrozen, w.AvailableMicros, w.FrozenMicros)
	}
	var freezeCount, settleCount, refundCount int
	rows, err := e.Pool.Query(e.ctx(),
		`SELECT type, count(*) FROM ledger_entries WHERE user_id = $1 GROUP BY type`, user.ID)
	if err != nil {
		t.Fatalf("group ledger: %v", err)
	}
	for rows.Next() {
		var typ string
		var cnt int
		if err := rows.Scan(&typ, &cnt); err != nil {
			t.Fatalf("scan ledger group: %v", err)
		}
		switch typ {
		case "freeze":
			freezeCount = cnt
		case "settle":
			settleCount = cnt
		case "refund":
			refundCount = cnt
		}
	}
	rows.Close()
	if freezeCount != 9 || settleCount != 2 || refundCount != 7 {
		t.Fatalf("expected 9 freeze / 2 settle / 7 refund entries, got %d / %d / %d", freezeCount, settleCount, refundCount)
	}
}
