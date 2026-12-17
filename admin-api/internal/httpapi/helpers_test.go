package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"mlrunai/admin-api/internal/config"
	"mlrunai/admin-api/internal/internalclient"
)

var (
	testPool    *pgxpool.Pool
	testDBURL   string
	testSeedSQL []byte
)

func TestMain(m *testing.M) {
	testDBURL = os.Getenv("TEST_DATABASE_URL")
	if testDBURL == "" {
		os.Exit(m.Run()) // integration tests skip themselves when unset
	}
	if err := setupTestDatabase(); err != nil {
		fmt.Fprintf(os.Stderr, "test database setup failed: %v\n", err)
		os.Exit(1)
	}
	rc := m.Run()
	if testPool != nil {
		testPool.Close()
	}
	os.Exit(rc)
}

// setupTestDatabase resets the public schema and applies the shared migrations.
func setupTestDatabase() error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	initSQL, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "001_init.sql"))
	if err != nil {
		return fmt.Errorf("read 001_init.sql: %w", err)
	}
	seedSQL, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "002_seed.sql"))
	if err != nil {
		return fmt.Errorf("read 002_seed.sql: %w", err)
	}
	testSeedSQL = seedSQL
	weightSQL, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "003_binding_weight.sql"))
	if err != nil {
		return err
	}

	cfg, err := pgx.ParseConfig(testDBURL)
	if err != nil {
		return fmt.Errorf("parse TEST_DATABASE_URL: %w", err)
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close(ctx)

	if _, err := conn.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		return fmt.Errorf("reset schema: %w", err)
	}
	if _, err := conn.Exec(ctx, string(initSQL)); err != nil {
		return fmt.Errorf("apply 001_init.sql: %w", err)
	}
	if _, err := conn.Exec(ctx, string(seedSQL)); err != nil {
		return fmt.Errorf("apply 002_seed.sql: %w", err)
	}

	if _, err := conn.Exec(ctx, string(weightSQL)); err != nil {
		return fmt.Errorf("apply 003_binding_weight.sql: %w", err)
	}
	pool, err := pgxpool.New(ctx, testDBURL)
	if err != nil {
		return fmt.Errorf("create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return fmt.Errorf("ping: %w", err)
	}
	testPool = pool
	return nil
}

// resetAndSeed truncates every table and re-applies 002_seed.sql so each
// integration test starts from a clean, seeded database.
func resetAndSeed(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := pool.Exec(ctx, `TRUNCATE TABLE
		audit_logs, task_events, task_outputs, tasks, model_bindings, price_rules, model_versions,
		models, channels, suppliers, api_keys, ledger_entries, wallets, email_tokens, users,
		settings, assets, asset_tags, folders, tags, projects
		RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("truncate tables: %v", err)
	}
	if _, err := pool.Exec(ctx, string(testSeedSQL)); err != nil {
		t.Fatalf("seed database: %v", err)
	}
}

// ---- Fake user-api internal API -------------------------------------------

type recordedRequest struct {
	Method  string
	Path    string
	Token   string
	Body    map[string]any
	RawBody []byte
}

type fakeUserAPI struct {
	mu        sync.Mutex
	requests  []recordedRequest
	responder func(rec recordedRequest, w http.ResponseWriter)
	server    *httptest.Server
}

func newFakeUserAPI(t *testing.T) *fakeUserAPI {
	t.Helper()
	f := &fakeUserAPI{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var parsed map[string]any
		_ = json.Unmarshal(raw, &parsed)
		rec := recordedRequest{
			Method:  r.Method,
			Path:    r.URL.Path,
			Token:   r.Header.Get("X-Internal-Token"),
			Body:    parsed,
			RawBody: raw,
		}
		f.mu.Lock()
		f.requests = append(f.requests, rec)
		responder := f.responder
		f.mu.Unlock()
		if responder != nil {
			responder(rec, w)
			return
		}
		writeFakeJSON(w, 200, cannedInternalResponse(rec))
	}))
	t.Cleanup(f.server.Close)
	return f
}

func writeFakeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func cannedInternalResponse(rec recordedRequest) map[string]any {
	segments := strings.Split(strings.Trim(rec.Path, "/"), "/")
	// /internal/users/:id/status|role|credits or /internal/tasks/:id/resolve
	id := ""
	if len(segments) >= 3 {
		id = segments[2]
	}
	switch {
	case strings.HasPrefix(rec.Path, "/internal/users/") && strings.HasSuffix(rec.Path, "/status"):
		return map[string]any{"data": map[string]any{"user": map[string]any{"id": id, "status": rec.Body["status"]}}}
	case strings.HasPrefix(rec.Path, "/internal/users/") && strings.HasSuffix(rec.Path, "/role"):
		return map[string]any{"data": map[string]any{"user": map[string]any{"id": id, "role": rec.Body["role"]}}}
	case strings.HasPrefix(rec.Path, "/internal/users/") && strings.HasSuffix(rec.Path, "/credits"):
		return map[string]any{"data": map[string]any{
			"wallet": map[string]any{"available_micros": 1000000, "frozen_micros": 0, "currency": "USD"},
			"entry":  map[string]any{"id": "entry-1", "user_id": id, "type": rec.Body["kind"]},
		}}
	case strings.HasPrefix(rec.Path, "/internal/tasks/") && strings.HasSuffix(rec.Path, "/resolve"):
		return map[string]any{"data": map[string]any{"id": id, "status": "failed", "action": rec.Body["action"]}}
	default:
		return map[string]any{"error": map[string]any{"code": "NOT_FOUND", "message": "unknown internal path"}}
	}
}

func (f *fakeUserAPI) setResponder(fn func(rec recordedRequest, w http.ResponseWriter)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responder = fn
}

func (f *fakeUserAPI) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = nil
	f.responder = nil
}

func (f *fakeUserAPI) all() []recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedRequest, len(f.requests))
	copy(out, f.requests)
	return out
}

func (f *fakeUserAPI) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func (f *fakeUserAPI) last() recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return recordedRequest{}
	}
	return f.requests[len(f.requests)-1]
}

// ---- Test environment ------------------------------------------------------

type testEnv struct {
	t        *testing.T
	cfg      *config.Config
	pool     *pgxpool.Pool
	internal *fakeUserAPI
	server   *httptest.Server
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	if testPool == nil {
		t.Skip("TEST_DATABASE_URL is not set; skipping integration test")
	}
	resetAndSeed(t, testPool)
	fake := newFakeUserAPI(t)
	cfg := &config.Config{
		AppEnv:              "test",
		DatabaseURL:         testDBURL,
		Port:                "8081",
		AdminJWTSecret:      "test-admin-jwt-secret",
		ConfigEncryptionKey: "test-config-encryption-key",
		InternalAPIToken:    "test-internal-token",
		UserAPIInternalURL:  fake.server.URL,
		FrontendBaseURL:     "http://localhost:5174",
	}
	srv := NewServer(cfg, testPool, internalclient.New(fake.server.URL, cfg.InternalAPIToken))
	adminServer := httptest.NewServer(srv.Router())
	t.Cleanup(adminServer.Close)
	return &testEnv{t: t, cfg: cfg, pool: testPool, internal: fake, server: adminServer}
}

func (e *testEnv) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	e.t.Cleanup(cancel)
	return ctx
}

func doHTTP(t *testing.T, baseURL, method, path, token string, body any, headers map[string]string) (int, []byte, http.Header) {
	t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	case []byte:
		reader = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, baseURL+path, reader)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response %s %s: %v", method, path, err)
	}
	return resp.StatusCode, raw, resp.Header
}

func (e *testEnv) do(method, path, token string, body any) (int, []byte) {
	e.t.Helper()
	status, raw, _ := doHTTP(e.t, e.server.URL, method, path, token, body, nil)
	return status, raw
}

// doData performs a request and decodes the "data" envelope into out (if non-nil).
func (e *testEnv) doData(method, path, token string, body, out any) int {
	e.t.Helper()
	status, raw := e.do(method, path, token, body)
	if out != nil {
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil || len(env.Data) == 0 {
			e.t.Fatalf("%s %s: response is not a data envelope (status %d): %s", method, path, status, raw)
		}
		if err := json.Unmarshal(env.Data, out); err != nil {
			e.t.Fatalf("%s %s: decode data: %v (body=%s)", method, path, err, raw)
		}
	}
	return status
}

// doOK performs a request, requires wantStatus and decodes data into out.
func (e *testEnv) doOK(method, path, token string, body any, wantStatus int, out any) {
	e.t.Helper()
	status := e.doData(method, path, token, body, out)
	if status != wantStatus {
		e.t.Fatalf("%s %s: status = %d, want %d", method, path, status, wantStatus)
	}
}

// expectError performs a request and asserts the status and (optionally) error code.
func (e *testEnv) expectError(method, path, token string, body any, wantStatus int, wantCode string) errorBody {
	e.t.Helper()
	status, raw := e.do(method, path, token, body)
	if status != wantStatus {
		e.t.Fatalf("%s %s: status = %d, want %d (body=%s)", method, path, status, wantStatus, raw)
	}
	var env errorEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		e.t.Fatalf("%s %s: response is not an error envelope: %s", method, path, raw)
	}
	if wantCode != "" && env.Error.Code != wantCode {
		e.t.Fatalf("%s %s: error code = %q, want %q (body=%s)", method, path, env.Error.Code, wantCode, raw)
	}
	return env.Error
}

// ---- Fixtures --------------------------------------------------------------

const textPassword = "Passw0rd123!"

func hashPassword(t *testing.T, password string) string {
	t.Helper()
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}
	return string(h)
}

func (e *testEnv) createUser(email, name, role, status string, verified bool) string {
	e.t.Helper()
	var verifiedAt *time.Time
	if verified {
		now := time.Now().UTC()
		verifiedAt = &now
	}
	var id string
	err := e.pool.QueryRow(e.ctx(), `
		INSERT INTO users (email, password_hash, name, role, status, email_verified_at)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		email, hashPassword(e.t, textPassword), name, role, status, verifiedAt,
	).Scan(&id)
	if err != nil {
		e.t.Fatalf("create user %s: %v", email, err)
	}
	return id
}

func (e *testEnv) setWallet(userID string, available, frozen int64) {
	e.t.Helper()
	_, err := e.pool.Exec(e.ctx(), `
		INSERT INTO wallets (user_id, available_micros, frozen_micros) VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO UPDATE SET available_micros = EXCLUDED.available_micros, frozen_micros = EXCLUDED.frozen_micros`,
		userID, available, frozen)
	if err != nil {
		e.t.Fatalf("set wallet: %v", err)
	}
}

func (e *testEnv) login(email, password string) (string, UserDTO) {
	e.t.Helper()
	var out struct {
		Token string  `json:"token"`
		User  UserDTO `json:"user"`
	}
	status := e.doData("POST", "/api/admin/auth/login", "", map[string]string{"email": email, "password": password}, &out)
	if status != http.StatusOK {
		e.t.Fatalf("login %s: status = %d, want 200", email, status)
	}
	if out.Token == "" {
		e.t.Fatalf("login %s: empty token", email)
	}
	return out.Token, out.User
}

// superAdmin creates an active super_admin and returns (id, token).
func (e *testEnv) superAdmin() (string, string) {
	e.t.Helper()
	id := e.createUser("super@test.local", "Super Admin", "super_admin", "active", true)
	token, _ := e.login("super@test.local", textPassword)
	return id, token
}

// adminUser creates an active admin and returns (id, token).
func (e *testEnv) adminUser() (string, string) {
	e.t.Helper()
	id := e.createUser("admin@test.local", "Admin User", "admin", "active", true)
	token, _ := e.login("admin@test.local", textPassword)
	return id, token
}

func (e *testEnv) createSupplierAPI(token, code, protocol string) SupplierDTO {
	e.t.Helper()
	var s SupplierDTO
	status := e.doData("POST", "/api/admin/suppliers", token, map[string]any{
		"name":     "Supplier " + code,
		"code":     code,
		"protocol": protocol,
		"base_url": "https://" + code + ".example.com/v1",
	}, &s)
	if status != http.StatusCreated {
		e.t.Fatalf("create supplier %s: status = %d, want 201", code, status)
	}
	return s
}

func (e *testEnv) createChannelAPI(token, supplierID, name string) ChannelDTO {
	e.t.Helper()
	var ch ChannelDTO
	status := e.doData("POST", "/api/admin/channels", token, map[string]any{
		"supplier_id": supplierID,
		"name":        name,
	}, &ch)
	if status != http.StatusCreated {
		e.t.Fatalf("create channel %s: status = %d, want 201", name, status)
	}
	return ch
}

// seededVersion returns the model id and version id for a seeded model slug.
func (e *testEnv) seededVersion(slug string) (modelID, versionID string) {
	e.t.Helper()
	err := e.pool.QueryRow(e.ctx(), `
		SELECT m.id, mv.id FROM models m JOIN model_versions mv ON mv.model_id = m.id
		WHERE m.slug = $1 ORDER BY mv.created_at ASC LIMIT 1`, slug).Scan(&modelID, &versionID)
	if err != nil {
		e.t.Fatalf("seededVersion(%s): %v", slug, err)
	}
	return modelID, versionID
}

func (e *testEnv) countRows(table, where string, args ...any) int {
	e.t.Helper()
	q := `SELECT COUNT(*) FROM ` + table
	if where != "" {
		q += ` WHERE ` + where
	}
	var n int
	if err := e.pool.QueryRow(e.ctx(), q, args...).Scan(&n); err != nil {
		e.t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func (e *testEnv) auditCount(action, targetID string) int {
	e.t.Helper()
	if targetID == "" {
		return e.countRows("audit_logs", "action = $1", action)
	}
	return e.countRows("audit_logs", "action = $1 AND target_id = $2", action, targetID)
}

func (e *testEnv) latestAudit(action string) AuditLogDTO {
	e.t.Helper()
	var (
		a        AuditLogDTO
		metadata []byte
	)
	err := e.pool.QueryRow(e.ctx(), `
		SELECT id, actor_user_id, actor_email, action, target_type, target_id, metadata, created_at
		FROM audit_logs WHERE action = $1 ORDER BY id DESC LIMIT 1`, action).
		Scan(&a.ID, &a.ActorUserID, &a.ActorEmail, &a.Action, &a.TargetType, &a.TargetID, &metadata, &a.CreatedAt)
	if err != nil {
		e.t.Fatalf("latestAudit(%s): %v", action, err)
	}
	a.Metadata = rawOr(metadata, "{}")
	a.CreatedAt = utc(a.CreatedAt)
	return a
}

func mustDecodeMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("decode metadata %s: %v", raw, err)
	}
	return m
}

// decodeNumbers decodes JSON using json.Number so numeric comparisons are exact.
func decodeAny(t *testing.T, raw []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode JSON %s: %v", raw, err)
	}
	return v
}

func jsonInt(t *testing.T, v any) int64 {
	t.Helper()
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			t.Fatalf("not an integer: %v", n)
		}
		return i
	case float64:
		return int64(n)
	default:
		t.Fatalf("not a number: %T %v", v, v)
		return 0
	}
}

// ---- Business fixtures (tasks, ledger, api keys, task events) ---------------

type taskFixture struct {
	UserID          string
	Modality        string
	Status          string
	ModelID         string
	VersionID       string
	SupplierID      *string
	ChannelID       *string
	UpstreamModelID *string
	UpstreamTaskID  *string
	Prompt          string
	Params          string
	InputAssetIDs   string
	PricingSnapshot string
	PriceMicros     int64
	SettledMicros   int64
	Attempts        int
	ErrorCode       *string
	ErrorMessage    *string
	CreatedAt       time.Time
	StartedAt       *time.Time
	FinishedAt      *time.Time
}

func (e *testEnv) insertTask(f taskFixture) string {
	e.t.Helper()
	orDefault := func(v, def string) string {
		if v == "" {
			return def
		}
		return v
	}
	var id string
	err := e.pool.QueryRow(e.ctx(), `
		INSERT INTO tasks (user_id, modality, model_id, model_version_id, prompt, params, input_asset_ids,
			status, price_micros, settled_micros, pricing_snapshot, supplier_id, channel_id, upstream_model_id,
			upstream_task_id, attempts, error_code, error_message, created_at, updated_at, started_at, finished_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9, $10, $11::jsonb, $12, $13, $14,
			$15, $16, $17, $18, $19, $19, $20, $21)
		RETURNING id`,
		f.UserID, f.Modality, f.ModelID, f.VersionID, f.Prompt,
		orDefault(f.Params, "{}"), orDefault(f.InputAssetIDs, "[]"),
		f.Status, f.PriceMicros, f.SettledMicros, orDefault(f.PricingSnapshot, "{}"),
		f.SupplierID, f.ChannelID, f.UpstreamModelID, f.UpstreamTaskID,
		f.Attempts, f.ErrorCode, f.ErrorMessage, f.CreatedAt, f.StartedAt, f.FinishedAt,
	).Scan(&id)
	if err != nil {
		e.t.Fatalf("insert task: %v", err)
	}
	return id
}

func (e *testEnv) insertTaskEvent(taskID, status, message string, at time.Time) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx(), `
		INSERT INTO task_events (task_id, status, message, created_at) VALUES ($1, $2, $3, $4)`,
		taskID, status, message, at); err != nil {
		e.t.Fatalf("insert task event: %v", err)
	}
}

func (e *testEnv) insertLedger(userID, typ string, availDelta, frozenDelta, balAvail, balFrozen int64,
	refType, refID string, idem *string, note string, createdBy *string, createdAt time.Time,
) string {
	e.t.Helper()
	var id string
	err := e.pool.QueryRow(e.ctx(), `
		INSERT INTO ledger_entries (user_id, type, available_delta_micros, frozen_delta_micros,
			balance_after_available, balance_after_frozen, reference_type, reference_id,
			idempotency_key, note, created_by, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) RETURNING id`,
		userID, typ, availDelta, frozenDelta, balAvail, balFrozen, refType, refID,
		idem, note, createdBy, createdAt,
	).Scan(&id)
	if err != nil {
		e.t.Fatalf("insert ledger entry: %v", err)
	}
	return id
}

func (e *testEnv) insertAPIKey(userID, name, prefix, keyHash, status string, allowedJSON *string, spendLimit *int64, createdAt time.Time) string {
	e.t.Helper()
	var id string
	err := e.pool.QueryRow(e.ctx(), `
		INSERT INTO api_keys (user_id, name, prefix, key_hash, status, allowed_model_ids, spend_limit_micros, created_at, revoked_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8::timestamptz, CASE WHEN $5 = 'revoked' THEN $8::timestamptz ELSE NULL END) RETURNING id`,
		userID, name, prefix, keyHash, status, allowedJSON, spendLimit, createdAt,
	).Scan(&id)
	if err != nil {
		e.t.Fatalf("insert api key: %v", err)
	}
	return id
}

func (e *testEnv) supplierKeyCiphertext(supplierID string) (encrypted, masked string) {
	e.t.Helper()
	err := e.pool.QueryRow(e.ctx(), `SELECT api_key_encrypted, api_key_masked FROM suppliers WHERE id = $1`, supplierID).
		Scan(&encrypted, &masked)
	if err != nil {
		e.t.Fatalf("read supplier key: %v", err)
	}
	return encrypted, masked
}

// errorResponder returns a fake user-api responder writing a raw status/body.
func errorResponder(status int, body string) func(recordedRequest, http.ResponseWriter) {
	return func(_ recordedRequest, w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}
