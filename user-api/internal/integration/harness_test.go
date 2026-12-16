// Package integration contains end-to-end tests that run against a real
// PostgreSQL database. They only execute when TEST_DATABASE_URL is set and are
// destructive: the public schema is dropped and recreated from
// migrations/001_init.sql and migrations/002_seed.sql before each test.
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"mlrunai/user-api/internal/config"
	"mlrunai/user-api/internal/database"
	"mlrunai/user-api/internal/httpapi"
	"mlrunai/user-api/internal/mailer"
	"mlrunai/user-api/internal/secure"
	"mlrunai/user-api/internal/service"
	"mlrunai/user-api/internal/storage"
	"mlrunai/user-api/internal/worker"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	os.Exit(m.Run())
}

// testPNG starts with the PNG magic bytes so content sniffing detects
// image/png.
var testPNG = append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a},
	bytes.Repeat([]byte{0x42}, 64)...)

// testMP4 carries an ISO BMFF ftyp box so content sniffing detects video/mp4.
var testMP4 = []byte{
	0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm',
	0x00, 0x00, 0x02, 0x00, 'i', 's', 'o', 'm', 'i', 's', 'o', '2',
	0x61, 0x76, 'c', '1', 'm', 'p', '4', '1',
}

func jsonUnmarshal(data []byte, dst any) error { return json.Unmarshal(data, dst) }

type testEnv struct {
	t          *testing.T
	Pool       *pgxpool.Pool
	Cfg        *config.Config
	Svc        *service.Service
	Worker     *worker.Worker
	API        *httpapi.Server
	Server     *httptest.Server
	HTTPClient *http.Client
	Storage    storage.Storage
	storageDir string
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "migrations", "001_init.sql")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("could not locate repository root containing migrations/001_init.sql")
	return ""
}

// execSimple runs a multi-statement SQL script using the simple query protocol.
func execSimple(ctx context.Context, pool *pgxpool.Pool, sql string) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	results, err := conn.Conn().PgConn().Exec(ctx, sql).ReadAll()
	if err != nil {
		return err
	}
	for _, r := range results {
		if r.Err != nil {
			return r.Err
		}
	}
	return nil
}

func resetSchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	if err := execSimple(ctx, pool, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	root := findRepoRoot(t)
	for _, name := range []string{"001_init.sql", "002_seed.sql"} {
		raw, err := os.ReadFile(filepath.Join(root, "migrations", name))
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		if err := execSimple(ctx, pool, string(raw)); err != nil {
			t.Fatalf("apply migration %s: %v", name, err)
		}
	}
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	testURL := os.Getenv("TEST_DATABASE_URL")
	if strings.TrimSpace(testURL) == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	pool, err := database.Connect(ctx, testURL)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	resetSchema(t, ctx, pool)

	logger := log.New(io.Discard, "", 0)
	cfg := &config.Config{
		AppEnv:                   "development",
		DatabaseURL:              testURL,
		Port:                     "0",
		UserJWTSecret:            "integration-user-jwt-secret",
		PublicBaseURL:            "http://localhost:8080",
		FrontendBaseURL:          "http://frontend.test",
		AssetSigningSecret:       "integration-asset-signing-secret",
		ConfigEncryptionKey:      "integration-config-encryption-key",
		InternalAPIToken:         "integration-internal-token",
		ResendAPIKey:             "",
		MailFrom:                 "MLRun AI <no-reply@mlrunai.local>",
		EmailVerificationTTL:     15 * time.Minute,
		PasswordResetTTL:         30 * time.Minute,
		APIKeyRateLimitPerMinute: 100000,
		AuthRateLimitPerMinute:   100000,
		WorkerEnabled:            false,
		WorkerPoll:               20 * time.Millisecond,
		TaskPollInterval:         1 * time.Second,
		TaskMaxPollAttempts:      5,
		AdminEmail:               "",
		AdminPassword:            "",
		StorageDriver:            "local",
		LocalStorageDir:          t.TempDir(),
	}
	st, err := storage.NewLocal(cfg.LocalStorageDir)
	if err != nil {
		t.Fatalf("storage: %v", err)
	}
	ml := mailer.New("", cfg.MailFrom, logger)
	svc := service.New(pool, cfg, st, ml, logger)
	wk := worker.New(pool, st, cfg, logger)
	api := httpapi.New(svc)
	handler := api.Router()
	srv := httptest.NewServer(handler)
	// Signed asset URLs must point at the ephemeral test server.
	cfg.PublicBaseURL = srv.URL

	e := &testEnv{
		t:          t,
		Pool:       pool,
		Cfg:        cfg,
		Svc:        svc,
		Worker:     wk,
		API:        api,
		Server:     srv,
		HTTPClient: &http.Client{Timeout: 30 * time.Second},
		Storage:    st,
		storageDir: cfg.LocalStorageDir,
	}
	t.Cleanup(func() {
		srv.Close()
		pool.Close()
	})
	return e
}

func (e *testEnv) ctx() context.Context { return context.Background() }

// ---- HTTP helpers -----------------------------------------------------------

type apiResp struct {
	Status  int
	Raw     []byte
	Data    json.RawMessage
	ErrCode string
	ErrMsg  string
}

func (r apiResp) String() string {
	return fmt.Sprintf("HTTP %d: %s", r.Status, string(r.Raw))
}

func (r apiResp) expect(t *testing.T, status int) apiResp {
	t.Helper()
	if r.Status != status {
		t.Fatalf("expected HTTP %d, got %s", status, r.String())
	}
	return r
}

func (r apiResp) expectErr(t *testing.T, status int, code string) apiResp {
	t.Helper()
	if r.Status != status {
		t.Fatalf("expected HTTP %d with code %s, got %s", status, code, r.String())
	}
	if r.ErrCode != code {
		t.Fatalf("expected error code %s, got %q (response: %s)", code, r.ErrCode, r.String())
	}
	return r
}

func (r apiResp) decode(t *testing.T, dst any) {
	t.Helper()
	if len(r.Data) == 0 {
		t.Fatalf("response has no data field: %s", r.String())
	}
	if err := json.Unmarshal(r.Data, dst); err != nil {
		t.Fatalf("decode data: %v (data: %s)", err, string(r.Data))
	}
}

type errEnvelope struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func parseResp(t *testing.T, res *http.Response, body []byte) apiResp {
	t.Helper()
	out := apiResp{Status: res.StatusCode, Raw: body}
	var env struct {
		Data  json.RawMessage `json:"data"`
		Error *errEnvelope    `json:"error"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &env)
	}
	if env.Error != nil {
		out.ErrCode = env.Error.Code
		out.ErrMsg = env.Error.Message
	}
	if len(env.Data) > 0 {
		out.Data = env.Data
	}
	return out
}

// doRawResponse sends a request with an optional raw body and returns the
// response (headers available) and raw body bytes.
func (e *testEnv) doRawResponse(method, path string, headers map[string]string, body []byte) (*http.Response, []byte) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, e.Server.URL+path, reader)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := e.HTTPClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		e.t.Fatalf("read response: %v", err)
	}
	return res, raw
}

// doRaw sends a request with a raw string body (used for malformed JSON).
func (e *testEnv) doRaw(method, path, bearer, contentType, body string) apiResp {
	e.t.Helper()
	headers := map[string]string{}
	if contentType != "" {
		headers["Content-Type"] = contentType
	}
	if bearer != "" {
		headers["Authorization"] = "Bearer " + bearer
	}
	res, raw := e.doRawResponse(method, path, headers, []byte(body))
	return parseResp(e.t, res, raw)
}

// do sends a JSON request (body may be nil) to the test server.
func (e *testEnv) do(method, path, bearer string, body any, headers map[string]string) apiResp {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.Server.URL+path, reader)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := e.HTTPClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		e.t.Fatalf("read response: %v", err)
	}
	return parseResp(e.t, res, raw)
}

// upload sends a multipart/form-data request with a single file field.
func (e *testEnv) upload(path, bearer, fieldName, filename string, content []byte, fields map[string]string) apiResp {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			e.t.Fatalf("write field: %v", err)
		}
	}
	fw, err := mw.CreateFormFile(fieldName, filename)
	if err != nil {
		e.t.Fatalf("create form file: %v", err)
	}
	if _, err := fw.Write(content); err != nil {
		e.t.Fatalf("write file: %v", err)
	}
	if err := mw.Close(); err != nil {
		e.t.Fatalf("close multipart: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, e.Server.URL+path, &buf)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := e.HTTPClient.Do(req)
	if err != nil {
		e.t.Fatalf("POST %s: %v", path, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		e.t.Fatalf("read response: %v", err)
	}
	return parseResp(e.t, res, raw)
}

// rawGet fetches a URL without auth (used for signed file downloads).
func (e *testEnv) rawGet(url string) (int, []byte, http.Header) {
	e.t.Helper()
	if strings.HasPrefix(url, "/") {
		url = e.Server.URL + url
	}
	res, err := e.HTTPClient.Get(url)
	if err != nil {
		e.t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, body, res.Header
}

// ---- Account helpers --------------------------------------------------------

const defaultPassword = "Password123"

type registerData struct {
	User                 service.User `json:"user"`
	VerificationRequired bool         `json:"verification_required"`
	DevVerificationCode  string       `json:"dev_verification_code"`
}

func (e *testEnv) register(email, password, name string) registerData {
	e.t.Helper()
	resp := e.do(http.MethodPost, "/api/auth/register", "", map[string]any{
		"email": email, "password": password, "name": name,
	}, nil).expect(e.t, http.StatusCreated)
	var out registerData
	resp.decode(e.t, &out)
	if !out.VerificationRequired {
		e.t.Fatalf("verification_required should be true")
	}
	if out.DevVerificationCode == "" {
		e.t.Fatalf("expected dev_verification_code in dev mode: %s", resp.String())
	}
	return out
}

func (e *testEnv) verifyEmail(email, code string) {
	e.t.Helper()
	var out struct {
		Verified bool `json:"verified"`
	}
	e.do(http.MethodPost, "/api/auth/verify-email", "", map[string]any{
		"email": email, "code": code,
	}, nil).expect(e.t, http.StatusOK).decode(e.t, &out)
	if !out.Verified {
		e.t.Fatalf("verified should be true")
	}
}

func (e *testEnv) login(email, password string) (string, service.User) {
	e.t.Helper()
	resp := e.do(http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": email, "password": password,
	}, nil).expect(e.t, http.StatusOK)
	var out struct {
		Token string       `json:"token"`
		User  service.User `json:"user"`
	}
	resp.decode(e.t, &out)
	if out.Token == "" {
		e.t.Fatalf("login returned empty token")
	}
	return out.Token, out.User
}

// signup runs register -> verify -> login and returns the JWT and user.
func (e *testEnv) signup(email string) (string, service.User) {
	e.t.Helper()
	reg := e.register(email, defaultPassword, "Test User")
	e.verifyEmail(email, reg.DevVerificationCode)
	token, user := e.login(email, defaultPassword)
	return token, user
}

// ---- Wallet / credits helpers ----------------------------------------------

func (e *testEnv) credit(userID string, amount int64, kind, note, idemKey, actorID string) apiResp {
	e.t.Helper()
	return e.do(http.MethodPost, "/internal/users/"+userID+"/credits", "", map[string]any{
		"amount_micros":   amount,
		"kind":            kind,
		"note":            note,
		"idempotency_key": idemKey,
		"actor_id":        actorID,
	}, map[string]string{"X-Internal-Token": e.Cfg.InternalAPIToken})
}

func (e *testEnv) mustGrant(userID string, amount int64, idemKey string) {
	e.t.Helper()
	e.credit(userID, amount, "grant", "test grant", idemKey, "").expect(e.t, http.StatusCreated)
}

func (e *testEnv) wallet(token string) service.Wallet {
	e.t.Helper()
	var w service.Wallet
	e.do(http.MethodGet, "/api/web/wallet", token, nil, nil).expect(e.t, http.StatusOK).decode(e.t, &w)
	return w
}

func (e *testEnv) ledger(token string) []service.LedgerEntry {
	e.t.Helper()
	var page struct {
		Items []service.LedgerEntry `json:"items"`
		Total int                   `json:"total"`
	}
	e.do(http.MethodGet, "/api/web/wallet/ledger?page_size=100", token, nil, nil).expect(e.t, http.StatusOK).decode(e.t, &page)
	return page.Items
}

// ---- Catalog / fixture helpers ---------------------------------------------

func (e *testEnv) versionID(version string) string {
	e.t.Helper()
	var id string
	if err := e.Pool.QueryRow(e.ctx(), `SELECT id::text FROM model_versions WHERE version = $1`, version).Scan(&id); err != nil {
		e.t.Fatalf("lookup model version %q: %v", version, err)
	}
	return id
}

func (e *testEnv) modelID(slug string) string {
	e.t.Helper()
	var id string
	if err := e.Pool.QueryRow(e.ctx(), `SELECT id::text FROM models WHERE slug = $1`, slug).Scan(&id); err != nil {
		e.t.Fatalf("lookup model %q: %v", slug, err)
	}
	return id
}

func (e *testEnv) setSetting(key, valueJSON string) {
	e.t.Helper()
	if _, err := e.Pool.Exec(e.ctx(), `
		INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, key, valueJSON); err != nil {
		e.t.Fatalf("set setting %s: %v", key, err)
	}
}

var fixtureSeq atomic.Int64

type bindingFixture struct {
	SupplierID string
	ChannelID  string
	BindingID  string
}

// bind creates an active supplier + enabled channel + enabled binding for a
// model version, encrypting apiKey with the service's config encryption key.
func (e *testEnv) bind(versionID, protocol, baseURL, apiKey string, extra map[string]any, upstreamModelID string) bindingFixture {
	e.t.Helper()
	ctx := e.ctx()
	enc := ""
	masked := ""
	if apiKey != "" {
		var err error
		enc, err = secure.Encrypt(e.Cfg.ConfigEncryptionKey, apiKey)
		if err != nil {
			e.t.Fatalf("encrypt api key: %v", err)
		}
		if len(apiKey) > 4 {
			masked = "****" + apiKey[len(apiKey)-4:]
		} else {
			masked = "****"
		}
	}
	extraJSON := []byte("{}")
	if extra != nil {
		var err error
		extraJSON, err = json.Marshal(extra)
		if err != nil {
			e.t.Fatalf("marshal extra_config: %v", err)
		}
	}
	seq := fixtureSeq.Add(1)
	code := fmt.Sprintf("test-%s-%d-%d", protocol, time.Now().UnixNano(), seq)
	var supplierID string
	if err := e.Pool.QueryRow(ctx, `
		INSERT INTO suppliers (name, code, protocol, base_url, api_key_encrypted, api_key_masked, extra_config, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, 'active')
		RETURNING id::text`,
		"Test "+protocol, code, protocol, baseURL, enc, masked, string(extraJSON)).Scan(&supplierID); err != nil {
		e.t.Fatalf("insert supplier: %v", err)
	}
	var channelID string
	if err := e.Pool.QueryRow(ctx, `
		INSERT INTO channels (supplier_id, name, priority, timeout_seconds, max_concurrency, enabled)
		VALUES ($1, 'default', 10, 5, 8, true)
		RETURNING id::text`, supplierID).Scan(&channelID); err != nil {
		e.t.Fatalf("insert channel: %v", err)
	}
	var bindingID string
	if err := e.Pool.QueryRow(ctx, `
		INSERT INTO model_bindings (model_version_id, channel_id, upstream_model_id, priority, enabled)
		VALUES ($1, $2, $3, 10, true)
		RETURNING id::text`, versionID, channelID, upstreamModelID).Scan(&bindingID); err != nil {
		e.t.Fatalf("insert binding: %v", err)
	}
	return bindingFixture{SupplierID: supplierID, ChannelID: channelID, BindingID: bindingID}
}

// makePollDue backdates next_poll_at so the next ProcessPollsOnce claims the
// task immediately.
func (e *testEnv) makePollDue(taskID string) {
	e.t.Helper()
	if _, err := e.Pool.Exec(e.ctx(),
		`UPDATE tasks SET next_poll_at = now() - interval '1 second' WHERE id = $1`, taskID); err != nil {
		e.t.Fatalf("make poll due: %v", err)
	}
}

// ---- Task helpers -----------------------------------------------------------

func (e *testEnv) getTask(token, taskID string) service.Task {
	e.t.Helper()
	var task service.Task
	e.do(http.MethodGet, "/api/web/tasks/"+taskID, token, nil, nil).expect(e.t, http.StatusOK).decode(e.t, &task)
	return task
}

func (e *testEnv) queryTask(id string) (status, errorCode, errorMessage string, settled int64, projectID *string, attempts int) {
	e.t.Helper()
	if err := e.Pool.QueryRow(e.ctx(), `
		SELECT status, COALESCE(error_code, ''), COALESCE(error_message, ''), settled_micros, project_id::text, attempts
		FROM tasks WHERE id = $1`, id).Scan(&status, &errorCode, &errorMessage, &settled, &projectID, &attempts); err != nil {
		e.t.Fatalf("query task: %v", err)
	}
	return
}

// processQueued invokes the worker once and requires that a task was claimed.
func (e *testEnv) processQueued() {
	e.t.Helper()
	ok, err := e.Worker.ProcessQueuedOnce(e.ctx())
	if err != nil {
		e.t.Fatalf("ProcessQueuedOnce: %v", err)
	}
	if !ok {
		e.t.Fatalf("ProcessQueuedOnce: expected a queued task to be claimed")
	}
}

// processPolls invokes the worker once and requires that a poll was claimed.
func (e *testEnv) processPolls() {
	e.t.Helper()
	ok, err := e.Worker.ProcessPollsOnce(e.ctx())
	if err != nil {
		e.t.Fatalf("ProcessPollsOnce: %v", err)
	}
	if !ok {
		e.t.Fatalf("ProcessPollsOnce: expected a due task to be polled")
	}
}

func (e *testEnv) taskEvents(taskID string) []string {
	e.t.Helper()
	rows, err := e.Pool.Query(e.ctx(), `SELECT status FROM task_events WHERE task_id = $1 ORDER BY id`, taskID)
	if err != nil {
		e.t.Fatalf("query task events: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			e.t.Fatalf("scan event: %v", err)
		}
		out = append(out, s)
	}
	return out
}
