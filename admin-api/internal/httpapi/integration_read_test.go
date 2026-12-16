package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

type usersPage struct {
	Items    []UserListItemDTO `json:"items"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
}

type tasksPage struct {
	Items    []TaskDTO `json:"items"`
	Total    int64     `json:"total"`
	Page     int       `json:"page"`
	PageSize int       `json:"page_size"`
}

type ledgerPage struct {
	Items    []LedgerEntryDTO `json:"items"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
}

type auditPage struct {
	Items    []AuditLogDTO `json:"items"`
	Total    int64         `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
}

// readFixture builds a deterministic dataset shared by the read-endpoint tests:
// 4 users (operator super_admin, alice, disabled admin bob, charlie), wallets,
// a supplier + channel, 5 tasks with events, 3 ledger entries and 2 API keys.
type readFixture struct {
	e                                    *testEnv
	token                                string
	operatorID                           string
	aliceID, bobID, charlieID            string
	sup                                  SupplierDTO
	ch                                   ChannelDTO
	modelID, versionID                   string
	videoModelID, videoVersionID         string
	t1, t2, t3, t4, t5                   string
	lGrant, lSettle, lAdjust             string
	ak1, ak2                             string
	now                                  time.Time
	tGrant, tSettle, tAdjust             time.Time
	tT1, tT2, tT3, tT4, tT5              time.Time
	t1Start, t1Finish, t2Start, t2Finish time.Time
}

func newReadFixture(t *testing.T) *readFixture {
	t.Helper()
	e := newTestEnv(t)
	f := &readFixture{e: e}
	f.operatorID, f.token = e.superAdmin()
	f.aliceID = e.createUser("alice@example.com", "Alice Anderson", "user", "active", true)
	f.bobID = e.createUser("bob@example.com", "Bob Brown", "admin", "disabled", false)
	f.charlieID = e.createUser("charlie@example.com", "Charlie Clark", "user", "active", true)
	e.setWallet(f.aliceID, 1500000, 200000)

	// Supplier with a secret key + channel.
	status := e.doData("POST", "/api/admin/suppliers", f.token, map[string]any{
		"name":     "Read Supplier",
		"code":     "read-sup",
		"protocol": "openai_images",
		"base_url": "https://read.example/v1",
		"api_key":  "sk-readonly-secret-1234",
	}, &f.sup)
	if status != http.StatusCreated {
		t.Fatalf("create supplier: %d", status)
	}
	f.ch = e.createChannelAPI(f.token, f.sup.ID, "read-chan")

	f.modelID, f.versionID = e.seededVersion("google-imagen")
	f.videoModelID, f.videoVersionID = e.seededVersion("happywan-video")

	f.now = time.Now().UTC()
	ago := func(d time.Duration) time.Time { return f.now.Add(-d) }
	f.tGrant, f.tSettle, f.tAdjust = ago(3*time.Hour), ago(2*time.Hour), ago(1*time.Hour)
	f.tT1, f.tT2, f.tT3, f.tT4, f.tT5 = ago(3*time.Hour), ago(2*time.Hour), ago(1*time.Hour), ago(30*time.Minute), ago(10*time.Minute)
	f.t1Start, f.t1Finish = f.tT1.Add(5*time.Second), f.tT1.Add(30*time.Second)
	f.t2Start, f.t2Finish = f.tT2.Add(time.Minute), f.tT2.Add(2*time.Minute)
	t3Start := f.tT3.Add(5 * time.Second)
	t5Finish := f.tT5.Add(3 * time.Second)

	upstreamModel := "imagen-4"
	upstreamTask := "up-1"
	errCode, errMsg := "UPSTREAM_ERROR", "upstream timed out"

	f.t1 = e.insertTask(taskFixture{
		UserID: f.aliceID, Modality: "image", Status: "succeeded",
		ModelID: f.modelID, VersionID: f.versionID,
		SupplierID: &f.sup.ID, ChannelID: &f.ch.ID, UpstreamModelID: &upstreamModel, UpstreamTaskID: &upstreamTask,
		Prompt: "a sunset over mountains", Params: `{"size":"1024x1024"}`,
		InputAssetIDs: `["asset-1","asset-2"]`, PricingSnapshot: `{"base_price_micros":40000}`,
		PriceMicros: 40000, SettledMicros: 40000, Attempts: 1,
		CreatedAt: f.tT1, StartedAt: &f.t1Start, FinishedAt: &f.t1Finish,
	})
	f.t2 = e.insertTask(taskFixture{
		UserID: f.aliceID, Modality: "video", Status: "failed",
		ModelID: f.videoModelID, VersionID: f.videoVersionID,
		Prompt: "a moving train", PriceMicros: 500000, SettledMicros: 0, Attempts: 3,
		ErrorCode: &errCode, ErrorMessage: &errMsg,
		CreatedAt: f.tT2, StartedAt: &f.t2Start, FinishedAt: &f.t2Finish,
	})
	f.t3 = e.insertTask(taskFixture{
		UserID: f.bobID, Modality: "image", Status: "running",
		ModelID: f.modelID, VersionID: f.versionID,
		Prompt: "a red fox", PriceMicros: 40000, Attempts: 1,
		CreatedAt: f.tT3, StartedAt: &t3Start,
	})
	f.t4 = e.insertTask(taskFixture{
		UserID: f.aliceID, Modality: "image", Status: "queued",
		ModelID: f.modelID, VersionID: f.versionID,
		Prompt: "a quiet lake", PriceMicros: 40000,
		CreatedAt: f.tT4,
	})
	f.t5 = e.insertTask(taskFixture{
		UserID: f.bobID, Modality: "image", Status: "canceled",
		ModelID: f.modelID, VersionID: f.versionID,
		Prompt: "a canceled job", PriceMicros: 40000,
		CreatedAt: f.tT5, FinishedAt: &t5Finish,
	})

	// Task events.
	e.insertTaskEvent(f.t1, "queued", "Task queued", f.tT1)
	e.insertTaskEvent(f.t1, "succeeded", "Generation completed", f.t1Finish)
	e.insertTaskEvent(f.t2, "queued", "Task queued", f.tT2)
	e.insertTaskEvent(f.t2, "running", "Attempt 1 started", f.t2Start)
	e.insertTaskEvent(f.t2, "failed", "upstream timed out", f.t2Finish)
	e.insertTaskEvent(f.t3, "running", "Attempt 1 started", t3Start)
	e.insertTaskEvent(f.t5, "canceled", "Canceled by user", t5Finish)

	// Ledger entries.
	idemGrant := "ledger-grant-1"
	f.lGrant = e.insertLedger(f.aliceID, "grant", 1000000, 0, 1000000, 0, "admin", "", &idemGrant, "initial grant", &f.operatorID, f.tGrant)
	f.lSettle = e.insertLedger(f.aliceID, "settle", -40000, 0, 960000, 0, "task", f.t1, nil, "task settle", nil, f.tSettle)
	f.lAdjust = e.insertLedger(f.bobID, "adjust", 250000, 0, 250000, 0, "admin", "", nil, "manual adjust", &f.operatorID, f.tAdjust)

	// API keys for alice.
	allowed := fmt.Sprintf(`[%q]`, f.modelID)
	spendLimit := int64(5000000)
	f.ak1 = e.insertAPIKey(f.aliceID, "prod-key", "mlr_aaaa1111", "hash-secret-1", "active", &allowed, &spendLimit, f.now.Add(-2*time.Hour))
	f.ak2 = e.insertAPIKey(f.aliceID, "old-key", "mlr_bbbb2222", "hash-secret-2", "revoked", nil, nil, f.now.Add(-5*time.Hour))
	return f
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func taskIDsOf(items []TaskDTO) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

func userEmailsOf(items []UserListItemDTO) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Email
	}
	return out
}

func taskIDPrefix(id string, n int) string {
	if len(id) < n {
		return id
	}
	return id[:n]
}

func TestIntegrationReadUsers(t *testing.T) {
	f := newReadFixture(t)
	e := f.e

	// ---- Default list ---------------------------------------------------------
	status, raw := e.do("GET", "/api/admin/users", f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("list users status = %d (body=%s)", status, raw)
	}
	if strings.Contains(string(raw), "password_hash") || strings.Contains(string(raw), "hash-secret") {
		t.Fatalf("users list leaked credentials: %s", raw)
	}
	var page usersPage
	if err := json.Unmarshal(envelopeData(t, raw), &page); err != nil {
		t.Fatalf("decode users page: %v", err)
	}
	if page.Total != 4 || page.Page != 1 || page.PageSize != 20 || len(page.Items) != 4 {
		t.Fatalf("users default page = total %d page %d size %d len %d, want 4/1/20/4", page.Total, page.Page, page.PageSize, len(page.Items))
	}
	byID := map[string]UserListItemDTO{}
	for _, it := range page.Items {
		byID[it.ID] = it
	}
	alice := byID[f.aliceID]
	if alice.Email != "alice@example.com" || alice.Name != "Alice Anderson" || alice.Role != "user" || alice.Status != "active" {
		t.Fatalf("alice list item = %+v", alice)
	}
	if alice.AvailableMicros != 1500000 || alice.FrozenMicros != 200000 || alice.TasksCount != 3 {
		t.Fatalf("alice wallet/tasks = avail %d frozen %d tasks %d", alice.AvailableMicros, alice.FrozenMicros, alice.TasksCount)
	}
	if alice.EmailVerifiedAt == nil || alice.CreatedAt.IsZero() {
		t.Fatalf("alice timestamps = %+v", alice)
	}
	bob := byID[f.bobID]
	if bob.Email != "bob@example.com" || bob.Role != "admin" || bob.Status != "disabled" || bob.TasksCount != 2 || bob.AvailableMicros != 0 || bob.FrozenMicros != 0 {
		t.Fatalf("bob list item = %+v", bob)
	}
	if bob.EmailVerifiedAt != nil {
		t.Fatalf("bob email_verified_at = %v, want null", bob.EmailVerifiedAt)
	}
	charlie := byID[f.charlieID]
	if charlie.Email != "charlie@example.com" || charlie.TasksCount != 0 || charlie.AvailableMicros != 0 || charlie.FrozenMicros != 0 {
		t.Fatalf("charlie list item = %+v", charlie)
	}
	operator := byID[f.operatorID]
	if operator.Role != "super_admin" || operator.TasksCount != 0 {
		t.Fatalf("operator list item = %+v", operator)
	}

	// ---- Filters ----------------------------------------------------------------
	cases := []struct {
		query      string
		wantTotal  int64
		wantEmails []string // nil = don't check
	}{
		{"?q=alice", 1, []string{"alice@example.com"}},
		{"?q=ALICE", 1, []string{"alice@example.com"}},
		{"?q=Anderson", 1, []string{"alice@example.com"}},
		{"?q=example.com", 3, []string{"alice@example.com", "bob@example.com", "charlie@example.com"}},
		{"?q=nomatch", 0, []string{}},
		{"?q=%25", 0, []string{}},
		{"?status=disabled", 1, []string{"bob@example.com"}},
		{"?status=active", 3, nil},
		{"?role=user", 2, []string{"alice@example.com", "charlie@example.com"}},
		{"?role=admin", 1, []string{"bob@example.com"}},
		{"?role=super_admin", 1, []string{"super@test.local"}},
		{"?q=example.com&status=active", 2, []string{"alice@example.com", "charlie@example.com"}},
		{"?q=example.com&status=disabled", 1, []string{"bob@example.com"}},
		{"?q=example.com&role=user", 2, []string{"alice@example.com", "charlie@example.com"}},
		{"?q=example.com&role=user&status=active", 2, nil},
		{"?q=example.com&role=admin", 1, []string{"bob@example.com"}},
	}
	for _, tc := range cases {
		t.Run("users"+tc.query, func(t *testing.T) {
			status, raw := e.do("GET", "/api/admin/users"+tc.query, f.token, nil)
			if status != http.StatusOK {
				t.Fatalf("status = %d (body=%s)", status, raw)
			}
			var p usersPage
			if err := json.Unmarshal(envelopeData(t, raw), &p); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if p.Total != tc.wantTotal || int64(len(p.Items)) != tc.wantTotal {
				t.Fatalf("total = %d items = %d, want %d", p.Total, len(p.Items), tc.wantTotal)
			}
			if p.Items == nil {
				t.Fatalf("items is null, want []")
			}
			if tc.wantEmails != nil {
				got := userEmailsOf(p.Items)
				// Sort-insensitive comparison for multi-row results.
				want := append([]string(nil), tc.wantEmails...)
				if len(got) != len(want) {
					t.Fatalf("emails = %v, want %v", got, want)
				}
				seen := map[string]bool{}
				for _, em := range got {
					seen[em] = true
				}
				for _, em := range want {
					if !seen[em] {
						t.Fatalf("emails = %v, missing %s", got, em)
					}
				}
			}
		})
	}

	// ---- Pagination ---------------------------------------------------------------
	pagCases := []struct {
		query        string
		wantPage     int
		wantPageSize int
		wantLen      int
	}{
		{"?page=1&page_size=2", 1, 2, 2},
		{"?page=2&page_size=2", 2, 2, 2},
		{"?page=3&page_size=2", 3, 2, 0},
		{"?page_size=999", 1, 100, 4},
		{"?page_size=0", 1, 20, 4},
		{"?page=-1&page_size=abc", 1, 20, 4},
		{"?page_size=1", 1, 1, 1},
	}
	for _, tc := range pagCases {
		t.Run("users"+tc.query, func(t *testing.T) {
			var p usersPage
			e.doOK("GET", "/api/admin/users"+tc.query, f.token, nil, http.StatusOK, &p)
			if p.Total != 4 || p.Page != tc.wantPage || p.PageSize != tc.wantPageSize || len(p.Items) != tc.wantLen {
				t.Fatalf("page = total %d page %d size %d len %d, want 4/%d/%d/%d", p.Total, p.Page, p.PageSize, len(p.Items), tc.wantPage, tc.wantPageSize, tc.wantLen)
			}
			if p.Items == nil {
				t.Fatalf("items is null")
			}
		})
	}

	// Invalid filters.
	e.expectError("GET", "/api/admin/users?status=banned", f.token, nil, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("GET", "/api/admin/users?role=root", f.token, nil, http.StatusBadRequest, "VALIDATION_ERROR")
}

func TestIntegrationReadUserDetail(t *testing.T) {
	f := newReadFixture(t)
	e := f.e

	type detailResponse struct {
		User        UserDTO          `json:"user"`
		Wallet      WalletDTO        `json:"wallet"`
		RecentTasks []TaskDTO        `json:"recent_tasks"`
		Ledger      []LedgerEntryDTO `json:"ledger"`
		APIKeys     []APIKeyDTO      `json:"api_keys"`
	}

	// ---- Alice: wallet, recent tasks, ledger, api keys --------------------------
	status, raw := e.do("GET", "/api/admin/users/"+f.aliceID, f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("user detail status = %d (body=%s)", status, raw)
	}
	for _, forbidden := range []string{"key_hash", "hash-secret-1", "hash-secret-2", "password_hash"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("user detail leaked %q: %s", forbidden, raw)
		}
	}
	// idempotency keys are intentionally exposed on ledger entries.
	var d detailResponse
	if err := json.Unmarshal(envelopeData(t, raw), &d); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if d.User.ID != f.aliceID || d.User.Email != "alice@example.com" || d.User.Name != "Alice Anderson" || d.User.Role != "user" || d.User.Status != "active" {
		t.Fatalf("detail user = %+v", d.User)
	}
	if d.Wallet.AvailableMicros != 1500000 || d.Wallet.FrozenMicros != 200000 || d.Wallet.Currency != "USD" {
		t.Fatalf("detail wallet = %+v", d.Wallet)
	}

	// Recent tasks: newest first, capped at 10 (alice has 3).
	if got, want := taskIDsOf(d.RecentTasks), []string{f.t4, f.t2, f.t1}; !equalStrings(got, want) {
		t.Fatalf("alice recent_tasks = %v, want %v", got, want)
	}
	for _, task := range d.RecentTasks {
		if task.UserEmail != "alice@example.com" {
			t.Fatalf("recent task %s user_email = %q", task.ID, task.UserEmail)
		}
	}
	// t4 (newest): queued image task with defaults.
	rt4 := d.RecentTasks[0]
	if rt4.Status != "queued" || rt4.Modality != "image" || rt4.ModelSlug != "google-imagen" || rt4.ModelVersion != "imagen-4" || rt4.ModelName != "Google Imagen" || rt4.ModelVersionLabel != "Imagen 4" {
		t.Fatalf("recent task t4 = %+v", rt4)
	}
	if rt4.PriceMicros != 40000 || rt4.SettledMicros != 0 || rt4.Currency != "USD" || rt4.Prompt != "a quiet lake" || rt4.Attempts != 0 || rt4.StartedAt != nil || rt4.FinishedAt != nil {
		t.Fatalf("recent task t4 fields = %+v", rt4)
	}
	// t2: failed video task with error fields.
	rt2 := d.RecentTasks[1]
	if rt2.ID != f.t2 || rt2.Status != "failed" || rt2.Modality != "video" || rt2.ModelSlug != "happywan-video" || rt2.ModelVersion != "happywan-v1" {
		t.Fatalf("recent task t2 = %+v", rt2)
	}
	if rt2.ErrorCode == nil || *rt2.ErrorCode != "UPSTREAM_ERROR" || rt2.ErrorMessage == nil || *rt2.ErrorMessage != "upstream timed out" || rt2.Attempts != 3 {
		t.Fatalf("recent task t2 error fields = %+v", rt2)
	}
	if rt2.SupplierID != nil || rt2.ChannelID != nil {
		t.Fatalf("recent task t2 should have no supplier/channel: %+v", rt2)
	}
	// t1: succeeded task with upstream + rich JSON fields.
	rt1 := d.RecentTasks[2]
	if rt1.ID != f.t1 || rt1.Status != "succeeded" || rt1.PriceMicros != 40000 || rt1.SettledMicros != 40000 || rt1.Attempts != 1 {
		t.Fatalf("recent task t1 = %+v", rt1)
	}
	if rt1.SupplierID == nil || *rt1.SupplierID != f.sup.ID || rt1.ChannelID == nil || *rt1.ChannelID != f.ch.ID {
		t.Fatalf("recent task t1 supplier/channel = %+v", rt1)
	}
	if rt1.UpstreamModelID == nil || *rt1.UpstreamModelID != "imagen-4" || rt1.UpstreamTaskID == nil || *rt1.UpstreamTaskID != "up-1" {
		t.Fatalf("recent task t1 upstream = %+v", rt1)
	}
	var params map[string]any
	if err := json.Unmarshal(rt1.Params, &params); err != nil || params["size"] != "1024x1024" {
		t.Fatalf("t1 params = %s", rt1.Params)
	}
	var inputAssets []string
	if err := json.Unmarshal(rt1.InputAssetIDs, &inputAssets); err != nil || !equalStrings(inputAssets, []string{"asset-1", "asset-2"}) {
		t.Fatalf("t1 input_asset_ids = %s", rt1.InputAssetIDs)
	}
	var pricing map[string]any
	if err := json.Unmarshal(rt1.PricingSnapshot, &pricing); err != nil || pricing["base_price_micros"] != float64(40000) {
		t.Fatalf("t1 pricing_snapshot = %s", rt1.PricingSnapshot)
	}
	if rt1.StartedAt == nil || rt1.FinishedAt == nil || rt1.StartedAt.IsZero() || rt1.FinishedAt.IsZero() {
		t.Fatalf("t1 started/finished = %v %v", rt1.StartedAt, rt1.FinishedAt)
	}
	if rt1.CreatedAt.Before(f.now.Add(-4 * time.Hour)) {
		t.Fatalf("t1 created_at = %v, not UTC now-based", rt1.CreatedAt)
	}

	// Ledger: newest first (settle then grant).
	if len(d.Ledger) != 2 || d.Ledger[0].ID != f.lSettle || d.Ledger[1].ID != f.lGrant {
		t.Fatalf("alice ledger = %+v", d.Ledger)
	}
	settle := d.Ledger[0]
	if settle.UserID != f.aliceID || settle.UserEmail != "alice@example.com" || settle.Type != "settle" || settle.AvailableDeltaMicros != -40000 || settle.FrozenDeltaMicros != 0 || settle.BalanceAfterAvailable != 960000 || settle.BalanceAfterFrozen != 0 {
		t.Fatalf("settle entry = %+v", settle)
	}
	if settle.ReferenceType != "task" || settle.ReferenceID != f.t1 || settle.IdempotencyKey != nil || settle.Note != "task settle" || settle.CreatedBy != nil {
		t.Fatalf("settle entry refs = %+v", settle)
	}
	grant := d.Ledger[1]
	if grant.Type != "grant" || grant.AvailableDeltaMicros != 1000000 || grant.BalanceAfterAvailable != 1000000 || grant.Note != "initial grant" {
		t.Fatalf("grant entry = %+v", grant)
	}
	if grant.IdempotencyKey == nil || *grant.IdempotencyKey != "ledger-grant-1" || grant.CreatedBy == nil || *grant.CreatedBy != f.operatorID {
		t.Fatalf("grant entry idem/created_by = %+v", grant)
	}

	// API keys: newest first, no secrets.
	if len(d.APIKeys) != 2 || d.APIKeys[0].ID != f.ak1 || d.APIKeys[1].ID != f.ak2 {
		t.Fatalf("alice api_keys = %+v", d.APIKeys)
	}
	k1 := d.APIKeys[0]
	if k1.Name != "prod-key" || k1.Prefix != "mlr_aaaa1111" || k1.Status != "active" {
		t.Fatalf("api key 1 = %+v", k1)
	}
	var allowed []string
	if err := json.Unmarshal(k1.AllowedModelIDs, &allowed); err != nil || !equalStrings(allowed, []string{f.modelID}) {
		t.Fatalf("api key 1 allowed_model_ids = %s", k1.AllowedModelIDs)
	}
	if k1.SpendLimitMicros == nil || *k1.SpendLimitMicros != 5000000 || k1.LastUsedAt != nil || k1.RevokedAt != nil {
		t.Fatalf("api key 1 limits = %+v", k1)
	}
	k2 := d.APIKeys[1]
	if k2.Name != "old-key" || k2.Status != "revoked" || string(k2.AllowedModelIDs) != "null" || k2.SpendLimitMicros != nil || k2.RevokedAt == nil {
		t.Fatalf("api key 2 = %+v (allowed raw=%s)", k2, k2.AllowedModelIDs)
	}

	// ---- Bob: no wallet row, 2 tasks, 1 ledger entry, no keys -------------------
	status, raw = e.do("GET", "/api/admin/users/"+f.bobID, f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("bob detail status = %d (body=%s)", status, raw)
	}
	d = detailResponse{}
	if err := json.Unmarshal(envelopeData(t, raw), &d); err != nil {
		t.Fatalf("decode bob detail: %v", err)
	}
	if d.Wallet.AvailableMicros != 0 || d.Wallet.FrozenMicros != 0 || d.Wallet.Currency != "USD" {
		t.Fatalf("bob wallet = %+v", d.Wallet)
	}
	if got, want := taskIDsOf(d.RecentTasks), []string{f.t5, f.t3}; !equalStrings(got, want) {
		t.Fatalf("bob recent_tasks = %v, want %v", got, want)
	}
	if len(d.Ledger) != 1 || d.Ledger[0].ID != f.lAdjust {
		t.Fatalf("bob ledger = %+v", d.Ledger)
	}
	if d.APIKeys == nil || len(d.APIKeys) != 0 {
		t.Fatalf("bob api_keys = %#v, want empty non-nil", d.APIKeys)
	}
	if !strings.Contains(string(raw), `"api_keys":[]`) {
		t.Fatalf("bob detail raw missing empty api_keys array: %s", raw)
	}

	// ---- Charlie: no wallet, no tasks, no ledger, no keys -------------------------
	status, raw = e.do("GET", "/api/admin/users/"+f.charlieID, f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("charlie detail status = %d (body=%s)", status, raw)
	}
	d = detailResponse{}
	if err := json.Unmarshal(envelopeData(t, raw), &d); err != nil {
		t.Fatalf("decode charlie detail: %v", err)
	}
	if d.Wallet.AvailableMicros != 0 || d.Wallet.FrozenMicros != 0 {
		t.Fatalf("charlie wallet = %+v", d.Wallet)
	}
	if d.RecentTasks == nil || len(d.RecentTasks) != 0 || d.Ledger == nil || len(d.Ledger) != 0 || d.APIKeys == nil || len(d.APIKeys) != 0 {
		t.Fatalf("charlie nested = tasks %#v ledger %#v keys %#v", d.RecentTasks, d.Ledger, d.APIKeys)
	}
	if !strings.Contains(string(raw), `"recent_tasks":[]`) || !strings.Contains(string(raw), `"ledger":[]`) || !strings.Contains(string(raw), `"api_keys":[]`) {
		t.Fatalf("charlie detail raw missing empty arrays: %s", raw)
	}

	// ---- 404 cases -------------------------------------------------------------------
	e.expectError("GET", "/api/admin/users/"+missingUUID, f.token, nil, http.StatusNotFound, "NOT_FOUND")
	e.expectError("GET", "/api/admin/users/not-a-uuid", f.token, nil, http.StatusNotFound, "NOT_FOUND")
}

func TestIntegrationReadUserDetailCaps(t *testing.T) {
	e := newTestEnv(t)
	_, token := e.adminUser()
	userID := e.createUser("heavy@example.com", "Heavy User", "user", "active", true)
	modelID, versionID := e.seededVersion("google-imagen")
	now := time.Now().UTC()

	// 12 recent tasks: only the newest 10 should be returned.
	var newest, oldest string
	for i := 0; i < 12; i++ {
		id := e.insertTask(taskFixture{
			UserID: userID, Modality: "image", Status: "succeeded",
			ModelID: modelID, VersionID: versionID,
			Prompt: fmt.Sprintf("task %d", i), PriceMicros: 40000, SettledMicros: 40000,
			CreatedAt: now.Add(-time.Duration(12-i) * time.Minute),
		})
		if i == 0 {
			oldest = id
		}
		if i == 11 {
			newest = id
		}
	}
	// 21 ledger entries: only the newest 20 should be returned.
	for i := 0; i < 21; i++ {
		e.insertLedger(userID, "grant", 1000, 0, int64(1000*(i+1)), 0, "admin", "", nil, fmt.Sprintf("grant %d", i), nil, now.Add(-time.Duration(21-i)*time.Minute))
	}

	var detail struct {
		RecentTasks []TaskDTO        `json:"recent_tasks"`
		Ledger      []LedgerEntryDTO `json:"ledger"`
	}
	e.doOK("GET", "/api/admin/users/"+userID, token, nil, http.StatusOK, &detail)
	if len(detail.RecentTasks) != 10 {
		t.Fatalf("recent_tasks len = %d, want 10", len(detail.RecentTasks))
	}
	if detail.RecentTasks[0].ID != newest {
		t.Fatalf("recent_tasks[0] = %s, want newest %s", detail.RecentTasks[0].ID, newest)
	}
	for _, task := range detail.RecentTasks {
		if task.ID == oldest {
			t.Fatalf("oldest task should be excluded from recent_tasks cap")
		}
	}
	if len(detail.Ledger) != 20 {
		t.Fatalf("ledger len = %d, want 20", len(detail.Ledger))
	}
	if detail.Ledger[0].Note != "grant 20" || detail.Ledger[19].Note != "grant 1" {
		t.Fatalf("ledger window = first %q last %q", detail.Ledger[0].Note, detail.Ledger[19].Note)
	}
}

func TestIntegrationDashboard(t *testing.T) {
	f := newReadFixture(t)
	e := f.e

	status, raw := e.do("GET", "/api/admin/dashboard", f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("dashboard status = %d (body=%s)", status, raw)
	}
	if strings.Contains(string(raw), `"tasks_by_status":null`) || strings.Contains(string(raw), `"recent_tasks":null`) {
		t.Fatalf("dashboard contains null arrays: %s", raw)
	}
	var d DashboardDTO
	if err := json.Unmarshal(envelopeData(t, raw), &d); err != nil {
		t.Fatalf("decode dashboard: %v", err)
	}
	if d.UsersTotal != 4 || d.ActiveUsers != 3 {
		t.Fatalf("dashboard users = total %d active %d, want 4/3", d.UsersTotal, d.ActiveUsers)
	}
	if d.TasksTotal != 5 || d.TasksInFlight != 2 || d.TasksSucceeded != 1 || d.TasksFailed != 1 || d.SettledMicros != 40000 {
		t.Fatalf("dashboard tasks = %+v", d)
	}
	if len(d.TasksByStatus) != 5 {
		t.Fatalf("tasks_by_status = %+v", d.TasksByStatus)
	}
	wantOrder := []string{"canceled", "failed", "queued", "running", "succeeded"}
	byStatus := map[string]int64{}
	for i, sc := range d.TasksByStatus {
		if sc.Status != wantOrder[i] || sc.Count != 1 {
			t.Fatalf("tasks_by_status[%d] = %+v, want {%s 1}", i, sc, wantOrder[i])
		}
		byStatus[sc.Status] = sc.Count
	}
	if len(byStatus) != 5 {
		t.Fatalf("tasks_by_status distinct = %v", byStatus)
	}
	if got, want := taskIDsOf(d.RecentTasks), []string{f.t5, f.t4, f.t3, f.t2, f.t1}; !equalStrings(got, want) {
		t.Fatalf("recent_tasks = %v, want %v", got, want)
	}
	if d.RecentTasks[0].UserEmail != "bob@example.com" || d.RecentTasks[4].UserEmail != "alice@example.com" {
		t.Fatalf("recent_tasks user emails = %q / %q", d.RecentTasks[0].UserEmail, d.RecentTasks[4].UserEmail)
	}
	if d.RecentTasks[4].ModelSlug != "google-imagen" || d.RecentTasks[3].ModelSlug != "happywan-video" {
		t.Fatalf("recent_tasks model joins = %q / %q", d.RecentTasks[4].ModelSlug, d.RecentTasks[3].ModelSlug)
	}
}

func TestIntegrationDashboardEmpty(t *testing.T) {
	e := newTestEnv(t)
	_, token := e.superAdmin()

	status, raw := e.do("GET", "/api/admin/dashboard", token, nil)
	if status != http.StatusOK {
		t.Fatalf("empty dashboard status = %d (body=%s)", status, raw)
	}
	if !strings.Contains(string(raw), `"tasks_by_status":[]`) || !strings.Contains(string(raw), `"recent_tasks":[]`) {
		t.Fatalf("empty dashboard should return empty arrays: %s", raw)
	}
	var d DashboardDTO
	if err := json.Unmarshal(envelopeData(t, raw), &d); err != nil {
		t.Fatalf("decode empty dashboard: %v", err)
	}
	if d.UsersTotal != 1 || d.ActiveUsers != 1 || d.TasksTotal != 0 || d.TasksInFlight != 0 || d.TasksSucceeded != 0 || d.TasksFailed != 0 || d.SettledMicros != 0 {
		t.Fatalf("empty dashboard aggregates = %+v", d)
	}
	if d.TasksByStatus == nil || len(d.TasksByStatus) != 0 || d.RecentTasks == nil || len(d.RecentTasks) != 0 {
		t.Fatalf("empty dashboard arrays = %#v / %#v", d.TasksByStatus, d.RecentTasks)
	}
}

func TestIntegrationReadTasks(t *testing.T) {
	f := newReadFixture(t)
	e := f.e

	// ---- List default ----------------------------------------------------------
	status, raw := e.do("GET", "/api/admin/tasks", f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("list tasks status = %d (body=%s)", status, raw)
	}
	if strings.Contains(string(raw), `"events"`) {
		t.Fatalf("tasks list must not embed events: %s", raw)
	}
	var page tasksPage
	if err := json.Unmarshal(envelopeData(t, raw), &page); err != nil {
		t.Fatalf("decode tasks page: %v", err)
	}
	if page.Total != 5 || page.Page != 1 || page.PageSize != 20 || len(page.Items) != 5 {
		t.Fatalf("tasks page = total %d page %d size %d len %d", page.Total, page.Page, page.PageSize, len(page.Items))
	}
	if got, want := taskIDsOf(page.Items), []string{f.t5, f.t4, f.t3, f.t2, f.t1}; !equalStrings(got, want) {
		t.Fatalf("tasks order = %v, want %v", got, want)
	}
	byID := map[string]TaskDTO{}
	for _, it := range page.Items {
		byID[it.ID] = it
		if it.UserEmail == "" {
			t.Fatalf("task %s missing user_email", it.ID)
		}
	}
	t1 := byID[f.t1]
	if t1.UserEmail != "alice@example.com" || t1.UserID != f.aliceID || t1.Status != "succeeded" || t1.Modality != "image" {
		t.Fatalf("t1 = %+v", t1)
	}
	if t1.ModelSlug != "google-imagen" || t1.ModelVersion != "imagen-4" || t1.ModelName != "Google Imagen" || t1.ModelVersionLabel != "Imagen 4" {
		t.Fatalf("t1 model join = %+v", t1)
	}
	if t1.PriceMicros != 40000 || t1.SettledMicros != 40000 || t1.Currency != "USD" || t1.Attempts != 1 || t1.Prompt != "a sunset over mountains" {
		t.Fatalf("t1 fields = %+v", t1)
	}
	if t1.SupplierID == nil || *t1.SupplierID != f.sup.ID || t1.ChannelID == nil || *t1.ChannelID != f.ch.ID || t1.UpstreamModelID == nil || *t1.UpstreamModelID != "imagen-4" || t1.UpstreamTaskID == nil || *t1.UpstreamTaskID != "up-1" {
		t.Fatalf("t1 upstream refs = %+v", t1)
	}
	var p map[string]any
	if err := json.Unmarshal(t1.Params, &p); err != nil || p["size"] != "1024x1024" {
		t.Fatalf("t1 params = %s", t1.Params)
	}
	var assets []string
	if err := json.Unmarshal(t1.InputAssetIDs, &assets); err != nil || !equalStrings(assets, []string{"asset-1", "asset-2"}) {
		t.Fatalf("t1 input assets = %s", t1.InputAssetIDs)
	}
	t2 := byID[f.t2]
	if t2.UserEmail != "alice@example.com" || t2.Status != "failed" || t2.Modality != "video" || t2.ErrorCode == nil || *t2.ErrorCode != "UPSTREAM_ERROR" || t2.ErrorMessage == nil || *t2.ErrorMessage != "upstream timed out" || t2.Attempts != 3 {
		t.Fatalf("t2 fields = %+v", t2)
	}
	t3 := byID[f.t3]
	if t3.UserEmail != "bob@example.com" || t3.Status != "running" || t3.StartedAt == nil || t3.FinishedAt != nil {
		t.Fatalf("t3 fields = %+v", t3)
	}

	// ---- Filters ----------------------------------------------------------------
	cases := []struct {
		query     string
		wantTotal int64
		wantIDs   []string
	}{
		{"?status=succeeded", 1, []string{f.t1}},
		{"?status=failed", 1, []string{f.t2}},
		{"?status=running", 1, []string{f.t3}},
		{"?status=queued", 1, []string{f.t4}},
		{"?status=canceled", 1, []string{f.t5}},
		{"?status=pending", 0, []string{}},
		{"?modality=image", 4, []string{f.t5, f.t4, f.t3, f.t1}},
		{"?modality=video", 1, []string{f.t2}},
		{"?status=queued&modality=image", 1, []string{f.t4}},
		{"?status=queued&modality=video", 0, []string{}},
		{"?q=alice@example.com", 3, []string{f.t4, f.t2, f.t1}},
		{"?q=ALICE", 3, []string{f.t4, f.t2, f.t1}},
		{"?q=bob@", 2, []string{f.t5, f.t3}},
		{"?q=example.com", 5, []string{f.t5, f.t4, f.t3, f.t2, f.t1}},
		{"?q=" + strings.ToUpper(taskIDPrefix(f.t2, 8)), 1, []string{f.t2}},
		{"?q=" + f.t1, 1, []string{f.t1}},
		{"?q=00000000", 0, []string{}},
		{"?q=nomatch", 0, []string{}},
	}
	for _, tc := range cases {
		t.Run("tasks"+tc.query, func(t *testing.T) {
			status, raw := e.do("GET", "/api/admin/tasks"+tc.query, f.token, nil)
			if status != http.StatusOK {
				t.Fatalf("status = %d (body=%s)", status, raw)
			}
			var p tasksPage
			if err := json.Unmarshal(envelopeData(t, raw), &p); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if p.Total != tc.wantTotal || int64(len(p.Items)) != tc.wantTotal {
				t.Fatalf("total = %d len = %d, want %d", p.Total, len(p.Items), tc.wantTotal)
			}
			if p.Items == nil {
				t.Fatalf("items is null, want []")
			}
			if got := taskIDsOf(p.Items); !equalStrings(got, tc.wantIDs) {
				t.Fatalf("ids = %v, want %v", got, tc.wantIDs)
			}
		})
	}

	// Pagination.
	var p2 tasksPage
	e.doOK("GET", "/api/admin/tasks?page=2&page_size=2", f.token, nil, http.StatusOK, &p2)
	if p2.Total != 5 || p2.Page != 2 || p2.PageSize != 2 || len(p2.Items) != 2 {
		t.Fatalf("tasks page 2 = total %d page %d size %d len %d", p2.Total, p2.Page, p2.PageSize, len(p2.Items))
	}
	if got, want := taskIDsOf(p2.Items), []string{f.t3, f.t2}; !equalStrings(got, want) {
		t.Fatalf("tasks page 2 ids = %v, want %v", got, want)
	}
	e.doOK("GET", "/api/admin/tasks?page=3&page_size=2", f.token, nil, http.StatusOK, &p2)
	if p2.Total != 5 || len(p2.Items) != 1 || p2.Items[0].ID != f.t1 {
		t.Fatalf("tasks page 3 = %+v", p2)
	}
	e.doOK("GET", "/api/admin/tasks?page=4&page_size=2", f.token, nil, http.StatusOK, &p2)
	if p2.Total != 5 || p2.Items == nil || len(p2.Items) != 0 {
		t.Fatalf("tasks page 4 = %+v", p2)
	}

	// Invalid filters.
	e.expectError("GET", "/api/admin/tasks?status=bogus", f.token, nil, http.StatusBadRequest, "VALIDATION_ERROR")
	e.expectError("GET", "/api/admin/tasks?modality=audio", f.token, nil, http.StatusBadRequest, "VALIDATION_ERROR")

	// ---- Detail: t2 (events, error, no supplier/channel) -------------------------
	status, raw = e.do("GET", "/api/admin/tasks/"+f.t2, f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("task detail status = %d (body=%s)", status, raw)
	}
	var detail TaskDetailDTO
	if err := json.Unmarshal(envelopeData(t, raw), &detail); err != nil {
		t.Fatalf("decode task detail: %v", err)
	}
	if detail.ID != f.t2 || detail.UserEmail != "alice@example.com" || detail.UserID != f.aliceID {
		t.Fatalf("t2 detail identity = %+v", detail.TaskDTO)
	}
	if detail.Status != "failed" || detail.Modality != "video" || detail.Prompt != "a moving train" || detail.PriceMicros != 500000 || detail.SettledMicros != 0 || detail.Currency != "USD" {
		t.Fatalf("t2 detail fields = %+v", detail.TaskDTO)
	}
	if detail.ErrorCode == nil || *detail.ErrorCode != "UPSTREAM_ERROR" || detail.ErrorMessage == nil || *detail.ErrorMessage != "upstream timed out" || detail.Attempts != 3 {
		t.Fatalf("t2 detail error = %+v", detail.TaskDTO)
	}
	if detail.ModelSlug != "happywan-video" || detail.ModelVersion != "happywan-v1" || detail.ModelName != "Happywan Video" || detail.ModelVersionLabel != "Happywan V1" {
		t.Fatalf("t2 detail model = %+v", detail.TaskDTO)
	}
	if detail.SupplierName != nil || detail.ChannelName != nil {
		t.Fatalf("t2 detail supplier/channel names = %v / %v, want null", detail.SupplierName, detail.ChannelName)
	}
	if detail.StartedAt == nil || detail.FinishedAt == nil {
		t.Fatalf("t2 detail started/finished missing")
	}
	if len(detail.Events) != 3 {
		t.Fatalf("t2 events len = %d, want 3", len(detail.Events))
	}
	wantEvents := []struct{ status, message string }{
		{"queued", "Task queued"},
		{"running", "Attempt 1 started"},
		{"failed", "upstream timed out"},
	}
	for i, want := range wantEvents {
		ev := detail.Events[i]
		if ev.Status != want.status || ev.Message != want.message || ev.CreatedAt.IsZero() {
			t.Fatalf("t2 event[%d] = %+v, want %+v", i, ev, want)
		}
	}

	// ---- Detail: t1 (supplier/channel names, params, single event) ----------------
	status, raw = e.do("GET", "/api/admin/tasks/"+f.t1, f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("t1 detail status = %d (body=%s)", status, raw)
	}
	detail = TaskDetailDTO{}
	if err := json.Unmarshal(envelopeData(t, raw), &detail); err != nil {
		t.Fatalf("decode t1 detail: %v", err)
	}
	if detail.SupplierName == nil || *detail.SupplierName != "Read Supplier" || detail.ChannelName == nil || *detail.ChannelName != "read-chan" {
		t.Fatalf("t1 supplier/channel names = %v / %v", detail.SupplierName, detail.ChannelName)
	}
	if len(detail.Events) != 2 || detail.Events[0].Status != "queued" || detail.Events[1].Status != "succeeded" || detail.Events[1].Message != "Generation completed" {
		t.Fatalf("t1 events = %+v", detail.Events)
	}
	var params map[string]any
	if err := json.Unmarshal(detail.Params, &params); err != nil || params["size"] != "1024x1024" {
		t.Fatalf("t1 detail params = %s", detail.Params)
	}
	var detailAssets []string
	if err := json.Unmarshal(detail.InputAssetIDs, &detailAssets); err != nil || !equalStrings(detailAssets, []string{"asset-1", "asset-2"}) {
		t.Fatalf("t1 detail input assets = %s", detail.InputAssetIDs)
	}
	var pricing map[string]any
	if err := json.Unmarshal(detail.PricingSnapshot, &pricing); err != nil || pricing["base_price_micros"] != float64(40000) {
		t.Fatalf("t1 detail pricing = %s", detail.PricingSnapshot)
	}
	if detail.SupplierID == nil || *detail.SupplierID != f.sup.ID || detail.ChannelID == nil || *detail.ChannelID != f.ch.ID {
		t.Fatalf("t1 detail supplier/channel ids = %+v", detail.TaskDTO)
	}

	// ---- Detail: t4 (no events → empty array, no supplier/channel) ----------------
	status, raw = e.do("GET", "/api/admin/tasks/"+f.t4, f.token, nil)
	if status != http.StatusOK {
		t.Fatalf("t4 detail status = %d (body=%s)", status, raw)
	}
	if !strings.Contains(string(raw), `"events":[]`) {
		t.Fatalf("t4 detail should contain empty events array: %s", raw)
	}
	detail = TaskDetailDTO{}
	if err := json.Unmarshal(envelopeData(t, raw), &detail); err != nil {
		t.Fatalf("decode t4 detail: %v", err)
	}
	if detail.Events == nil || len(detail.Events) != 0 {
		t.Fatalf("t4 events = %#v, want empty non-nil", detail.Events)
	}
	if detail.SupplierName != nil || detail.ChannelName != nil || detail.StartedAt != nil || detail.FinishedAt != nil {
		t.Fatalf("t4 detail optional fields = %+v", detail)
	}

	// ---- Detail 404s ----------------------------------------------------------------
	e.expectError("GET", "/api/admin/tasks/"+missingUUID, f.token, nil, http.StatusNotFound, "NOT_FOUND")
	e.expectError("GET", "/api/admin/tasks/not-a-uuid", f.token, nil, http.StatusNotFound, "NOT_FOUND")
}
