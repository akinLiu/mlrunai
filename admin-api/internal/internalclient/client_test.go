package internalclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPostJSONSendsHeadersAndBody(t *testing.T) {
	var gotPath, gotToken, gotContentType string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotToken = r.Header.Get("X-Internal-Token")
		gotContentType = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"data":{"ok":true}}`))
	}))
	defer srv.Close()

	c := New(srv.URL+"/", "internal-token-123")
	resp, err := c.PostJSON(context.Background(), "/internal/users/abc/credits", map[string]any{
		"amount_micros": 1000,
		"kind":          "grant",
	})
	if err != nil {
		t.Fatalf("PostJSON: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("status = %d, want 201", resp.StatusCode)
	}
	if string(resp.Body) != `{"data":{"ok":true}}` {
		t.Errorf("body = %s", resp.Body)
	}
	if gotPath != "/internal/users/abc/credits" {
		t.Errorf("path = %q", gotPath)
	}
	if gotToken != "internal-token-123" {
		t.Errorf("X-Internal-Token = %q", gotToken)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q", gotContentType)
	}
	if gotBody["kind"] != "grant" || gotBody["amount_micros"] != float64(1000) {
		t.Errorf("unexpected body: %v", gotBody)
	}
}

func TestPostJSONPropagatesErrorResponses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":{"code":"INSUFFICIENT_FUNDS_FOR_ADJUST","message":"nope"}}`))
	}))
	defer srv.Close()

	resp, err := New(srv.URL, "tok").PostJSON(context.Background(), "/internal/tasks/x/resolve", map[string]string{"action": "refund"})
	if err != nil {
		t.Fatalf("PostJSON: %v", err)
	}
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want 422", resp.StatusCode)
	}
	if string(resp.Body) != `{"error":{"code":"INSUFFICIENT_FUNDS_FOR_ADJUST","message":"nope"}}` {
		t.Errorf("body = %s", resp.Body)
	}
}

func TestPostJSONTransportError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // connection refused from now on

	c := New(url, "tok")
	c.HTTP.Timeout = 2 * time.Second
	resp, err := c.PostJSON(context.Background(), "/internal/users/x/status", map[string]string{"status": "disabled"})
	if err == nil {
		t.Fatal("expected transport error for unreachable user-api")
	}
	if resp != nil {
		t.Errorf("expected nil response, got %+v", resp)
	}
	if !IsTransportError(err) {
		t.Errorf("expected TransportError, got %T: %v", err, err)
	}
}
