package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testAPIKey = "sk-test-secret-key-do-not-leak"

var pngBytes = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}

func mustProvider(t *testing.T, cfg Config) Provider {
	t.Helper()
	p, err := New(cfg)
	if err != nil {
		t.Fatalf("New(%s): %v", cfg.Protocol, err)
	}
	return p
}

func assertNoKeyInError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Fatalf("error message leaked the api key: %v", err)
	}
	if rej, ok := AsRejection(err); ok && strings.Contains(rej.Message, testAPIKey) {
		t.Fatalf("rejection message leaked the api key: %q", rej.Message)
	}
}

func TestNewValidation(t *testing.T) {
	if _, err := New(Config{Protocol: ProtocolOpenAIImages, BaseURL: ""}); err == nil {
		t.Fatal("expected error for missing base_url")
	}
	if _, err := New(Config{Protocol: "unknown", BaseURL: "http://example.com"}); err == nil {
		t.Fatal("expected error for unsupported protocol")
	}
	for _, proto := range []string{ProtocolOpenAIImages, ProtocolGoogleGemini, ProtocolHappywan, ProtocolMagi2} {
		if _, err := New(Config{Protocol: proto, BaseURL: "http://example.com/"}); err != nil {
			t.Fatalf("New(%s): %v", proto, err)
		}
	}
}

func TestOpenAIImagesB64Success(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(pngBytes)}},
		})
	}))
	defer srv.Close()

	p := mustProvider(t, Config{Protocol: ProtocolOpenAIImages, BaseURL: srv.URL + "/", APIKey: testAPIKey})
	res, err := p.Submit(context.Background(), SubmitRequest{
		TaskID:          "task-1",
		UpstreamModelID: "gpt-image-1",
		Prompt:          "a cat",
		Params:          map[string]any{"count": float64(2), "size": "1024x1024"},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if !res.Done || len(res.Outputs) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if string(res.Outputs[0].Data) != string(pngBytes) {
		t.Fatalf("output bytes mismatch")
	}
	if gotAuth != "Bearer "+testAPIKey {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotPath != "/images/generations" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotBody["model"] != "gpt-image-1" || gotBody["prompt"] != "a cat" || gotBody["size"] != "1024x1024" {
		t.Fatalf("body = %v", gotBody)
	}
	if n, ok := gotBody["n"].(float64); !ok || n != 2 {
		t.Fatalf("body n = %v, want 2", gotBody["n"])
	}
}

func TestOpenAIImagesURLDownload(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/images/generations":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"url": srv.URL + "/files/out.png"}},
			})
		case "/files/out.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := mustProvider(t, Config{Protocol: ProtocolOpenAIImages, BaseURL: srv.URL, APIKey: testAPIKey})
	res, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if !res.Done || len(res.Outputs) != 1 || string(res.Outputs[0].Data) != string(pngBytes) {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Outputs[0].ContentType != "image/png" {
		t.Fatalf("content type = %q", res.Outputs[0].ContentType)
	}
}

func TestOpenAIImagesRejection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"bad request for key `+testAPIKey+`"}}`)
	}))
	defer srv.Close()

	p := mustProvider(t, Config{Protocol: ProtocolOpenAIImages, BaseURL: srv.URL, APIKey: testAPIKey})
	_, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
	rej, ok := AsRejection(err)
	if !ok {
		t.Fatalf("expected *Rejection, got %T: %v", err, err)
	}
	if rej.Code != "UPSTREAM_REJECTED" || rej.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("unexpected rejection: %+v", rej)
	}
	if strings.Contains(rej.Message, testAPIKey) {
		t.Fatalf("rejection leaked api key: %q", rej.Message)
	}
	if !strings.Contains(rej.Message, "[redacted]") {
		t.Fatalf("expected redacted marker in %q", rej.Message)
	}
	assertNoKeyInError(t, err)
}

func TestOpenAIImagesUncertainErrors(t *testing.T) {
	t.Run("invalid json", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, "not-json")
		}))
		defer srv.Close()
		p := mustProvider(t, Config{Protocol: ProtocolOpenAIImages, BaseURL: srv.URL, APIKey: testAPIKey})
		_, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
		if err == nil {
			t.Fatal("expected error")
		}
		if _, ok := AsRejection(err); ok {
			t.Fatalf("invalid JSON must not be a rejection: %v", err)
		}
		assertNoKeyInError(t, err)
	})
	t.Run("empty data", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"data":[]}`)
		}))
		defer srv.Close()
		p := mustProvider(t, Config{Protocol: ProtocolOpenAIImages, BaseURL: srv.URL, APIKey: testAPIKey})
		_, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
		if err == nil {
			t.Fatal("expected error")
		}
		if _, ok := AsRejection(err); ok {
			t.Fatalf("empty data must not be a rejection: %v", err)
		}
	})
	t.Run("transport error", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		url := srv.URL
		srv.Close()
		p := mustProvider(t, Config{Protocol: ProtocolOpenAIImages, BaseURL: url, APIKey: testAPIKey})
		_, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
		if err == nil {
			t.Fatal("expected error")
		}
		if _, ok := AsRejection(err); ok {
			t.Fatalf("transport error must not be a rejection: %v", err)
		}
		assertNoKeyInError(t, err)
	})
	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(300 * time.Millisecond)
			_, _ = io.WriteString(w, `{"data":[]}`)
		}))
		defer srv.Close()
		p := mustProvider(t, Config{Protocol: ProtocolOpenAIImages, BaseURL: srv.URL, APIKey: testAPIKey})
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
		defer cancel()
		_, err := p.Submit(ctx, SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
		if err == nil {
			t.Fatal("expected timeout error")
		}
		if _, ok := AsRejection(err); ok {
			t.Fatalf("timeout must not be a rejection: %v", err)
		}
	})
}

func TestGoogleGeminiSuccessCountRepeats(t *testing.T) {
	var calls int32
	var gotKey, gotPath string
	var gotBody geminiRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		gotKey = r.URL.Query().Get("key")
		gotPath = r.URL.Path
		if r.Header.Get("Authorization") != "" {
			t.Errorf("gemini must not send Authorization header")
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{
				"content": map[string]any{
					"parts": []map[string]any{{
						"inlineData": map[string]any{
							"mimeType": "image/png",
							"data":     base64.StdEncoding.EncodeToString(pngBytes),
						},
					}},
				},
			}},
		})
	}))
	defer srv.Close()

	p := mustProvider(t, Config{Protocol: ProtocolGoogleGemini, BaseURL: srv.URL, APIKey: testAPIKey})
	res, err := p.Submit(context.Background(), SubmitRequest{
		UpstreamModelID: "gemini-2.0-flash-image",
		Prompt:          "a dog",
		Params:          map[string]any{"count": float64(2)},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
	if gotKey != testAPIKey {
		t.Fatalf("key query = %q", gotKey)
	}
	if gotPath != "/v1beta/models/gemini-2.0-flash-image:generateContent" {
		t.Fatalf("path = %q", gotPath)
	}
	if len(gotBody.Contents) != 1 || len(gotBody.Contents[0].Parts) != 1 || gotBody.Contents[0].Parts[0].Text != "a dog" {
		t.Fatalf("body contents = %+v", gotBody.Contents)
	}
	if len(gotBody.GenerationConfig.ResponseModalities) != 2 ||
		gotBody.GenerationConfig.ResponseModalities[0] != "TEXT" ||
		gotBody.GenerationConfig.ResponseModalities[1] != "IMAGE" {
		t.Fatalf("responseModalities = %+v", gotBody.GenerationConfig.ResponseModalities)
	}
	if !res.Done || len(res.Outputs) != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
	for i, o := range res.Outputs {
		if string(o.Data) != string(pngBytes) || o.ContentType != "image/png" {
			t.Fatalf("output %d = %+v", i, o)
		}
	}
}

func TestGoogleGeminiRejectionAndUncertain(t *testing.T) {
	t.Run("rejection", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":{"message":"API key not valid: `+testAPIKey+`"}}`)
		}))
		defer srv.Close()
		p := mustProvider(t, Config{Protocol: ProtocolGoogleGemini, BaseURL: srv.URL, APIKey: testAPIKey})
		_, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
		rej, ok := AsRejection(err)
		if !ok {
			t.Fatalf("expected rejection, got %v", err)
		}
		if rej.Code != "UPSTREAM_REJECTED" || rej.HTTPStatus != http.StatusForbidden {
			t.Fatalf("unexpected rejection: %+v", rej)
		}
		if strings.Contains(rej.Message, testAPIKey) {
			t.Fatalf("rejection leaked key: %q", rej.Message)
		}
		assertNoKeyInError(t, err)
	})
	t.Run("no inline data", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"sorry"}]}}]}`)
		}))
		defer srv.Close()
		p := mustProvider(t, Config{Protocol: ProtocolGoogleGemini, BaseURL: srv.URL, APIKey: testAPIKey})
		_, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
		if err == nil {
			t.Fatal("expected error")
		}
		if _, ok := AsRejection(err); ok {
			t.Fatalf("missing inline data must not be a rejection: %v", err)
		}
	})
	t.Run("invalid base64", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"!!!notbase64"}}]}}]}`)
		}))
		defer srv.Close()
		p := mustProvider(t, Config{Protocol: ProtocolGoogleGemini, BaseURL: srv.URL, APIKey: testAPIKey})
		_, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
		if err == nil {
			t.Fatal("expected error")
		}
		if _, ok := AsRejection(err); ok {
			t.Fatalf("invalid base64 must not be a rejection: %v", err)
		}
	})
}

func TestAsyncHappywanSubmitAndPoll(t *testing.T) {
	var srv *httptest.Server
	var submitBody map[string]any
	var submitAuth string
	pollCount := 0
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos/generations":
			submitAuth = r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&submitBody)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "up-abc"})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/videos/up-abc":
			if r.Header.Get("Authorization") != "Bearer "+testAPIKey {
				t.Errorf("poll Authorization = %q", r.Header.Get("Authorization"))
			}
			pollCount++
			switch pollCount {
			case 1:
				_, _ = io.WriteString(w, `{"status":"queued"}`)
			case 2:
				_, _ = io.WriteString(w, `{"status":"processing"}`)
			case 3:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status":    "succeeded",
					"video_url": srv.URL + "/files/video.mp4",
				})
			}
		case r.URL.Path == "/files/video.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("fake-mp4-bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := mustProvider(t, Config{Protocol: ProtocolHappywan, BaseURL: srv.URL, APIKey: testAPIKey})
	res, err := p.Submit(context.Background(), SubmitRequest{
		UpstreamModelID: "wan-2.1",
		Prompt:          "ocean waves",
		Params:          map[string]any{"duration": float64(5), "resolution": "720p"},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if res.Done || res.UpstreamTaskID != "up-abc" {
		t.Fatalf("unexpected submit result: %+v", res)
	}
	if submitAuth != "Bearer "+testAPIKey {
		t.Fatalf("submit Authorization = %q", submitAuth)
	}
	if submitBody["model"] != "wan-2.1" || submitBody["prompt"] != "ocean waves" ||
		submitBody["resolution"] != "720p" || submitBody["duration"] != float64(5) {
		t.Fatalf("submit body = %v", submitBody)
	}

	r1, err := p.Poll(context.Background(), PollRequest{UpstreamTaskID: "up-abc"})
	if err != nil || r1.Status != "running" {
		t.Fatalf("poll1 = %+v, %v", r1, err)
	}
	r2, err := p.Poll(context.Background(), PollRequest{UpstreamTaskID: "up-abc"})
	if err != nil || r2.Status != "running" {
		t.Fatalf("poll2 = %+v, %v", r2, err)
	}
	r3, err := p.Poll(context.Background(), PollRequest{UpstreamTaskID: "up-abc"})
	if err != nil || r3.Status != "succeeded" {
		t.Fatalf("poll3 = %+v, %v", r3, err)
	}
	if len(r3.Outputs) != 1 || string(r3.Outputs[0].Data) != "fake-mp4-bytes" || r3.Outputs[0].ContentType != "video/mp4" {
		t.Fatalf("poll3 outputs = %+v", r3.Outputs)
	}
}

func TestAsyncMagi2CustomPathsAndIDVariants(t *testing.T) {
	var submitHits, pollHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/custom/submit":
			submitHits++
			// Alternate id shapes.
			if submitHits == 1 {
				_, _ = io.WriteString(w, `{"task_id":"t-1"}`)
			} else {
				_, _ = io.WriteString(w, `{"data":{"id":"d-2"}}`)
			}
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/custom/status/"):
			pollHits++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "succeeded",
				"output": map[string]any{"url": "http://" + r.Host + "/files/out.mp4"},
			})
		case r.URL.Path == "/files/out.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("video"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	extra := map[string]any{"submit_path": "/custom/submit", "poll_path": "/custom/status/{id}"}
	p := mustProvider(t, Config{Protocol: ProtocolMagi2, BaseURL: srv.URL, APIKey: testAPIKey, ExtraConfig: extra})

	res1, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
	if err != nil || res1.UpstreamTaskID != "t-1" || res1.Done {
		t.Fatalf("submit1 = %+v, %v", res1, err)
	}
	res2, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
	if err != nil || res2.UpstreamTaskID != "d-2" {
		t.Fatalf("submit2 = %+v, %v", res2, err)
	}
	pr, err := p.Poll(context.Background(), PollRequest{UpstreamTaskID: "t-1"})
	if err != nil || pr.Status != "succeeded" || len(pr.Outputs) != 1 || string(pr.Outputs[0].Data) != "video" {
		t.Fatalf("poll = %+v, %v", pr, err)
	}
	if submitHits != 2 || pollHits != 1 {
		t.Fatalf("hits submit=%d poll=%d", submitHits, pollHits)
	}
}

func TestAsyncPollFailureAndErrors(t *testing.T) {
	mode := "failed"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/videos/generations":
			if mode == "submit-reject" {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = io.WriteString(w, `{"error":"content policy violation `+testAPIKey+`"}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"up-1"}`)
		case "/v1/videos/up-1":
			switch mode {
			case "failed":
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, `{"status":"failed","error":{"message":"generation failed `+testAPIKey+`"}}`)
			case "poll-500":
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, `{"error":"temporary outage"}`)
			case "bad-json":
				_, _ = io.WriteString(w, `not json`)
			case "no-status":
				_, _ = io.WriteString(w, `{"foo":"bar"}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := mustProvider(t, Config{Protocol: ProtocolHappywan, BaseURL: srv.URL, APIKey: testAPIKey})

	t.Run("poll failed is rejection", func(t *testing.T) {
		mode = "failed"
		_, err := p.Poll(context.Background(), PollRequest{UpstreamTaskID: "up-1"})
		rej, ok := AsRejection(err)
		if !ok {
			t.Fatalf("expected rejection, got %v", err)
		}
		if rej.Code != "UPSTREAM_FAILED" {
			t.Fatalf("code = %q", rej.Code)
		}
		if strings.Contains(rej.Message, testAPIKey) {
			t.Fatalf("rejection leaked key: %q", rej.Message)
		}
		assertNoKeyInError(t, err)
	})
	for _, m := range []string{"poll-500", "bad-json", "no-status"} {
		t.Run("poll retryable "+m, func(t *testing.T) {
			mode = m
			_, err := p.Poll(context.Background(), PollRequest{UpstreamTaskID: "up-1"})
			if err == nil {
				t.Fatal("expected error")
			}
			if _, ok := AsRejection(err); ok {
				t.Fatalf("mode %s must not be a rejection: %v", m, err)
			}
			assertNoKeyInError(t, err)
		})
	}
	t.Run("submit rejection", func(t *testing.T) {
		mode = "submit-reject"
		_, err := p.Submit(context.Background(), SubmitRequest{UpstreamModelID: "m", Prompt: "p"})
		rej, ok := AsRejection(err)
		if !ok || rej.Code != "UPSTREAM_REJECTED" {
			t.Fatalf("expected UPSTREAM_REJECTED, got %v", err)
		}
		assertNoKeyInError(t, err)
	})
	t.Run("succeeded without url is uncertain", func(t *testing.T) {
		mode = "no-url"
		srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"status":"succeeded"}`)
		}))
		defer srv2.Close()
		p2 := mustProvider(t, Config{Protocol: ProtocolHappywan, BaseURL: srv2.URL, APIKey: testAPIKey})
		_, err := p2.Poll(context.Background(), PollRequest{UpstreamTaskID: "up-1"})
		if err == nil {
			t.Fatal("expected error")
		}
		if _, ok := AsRejection(err); ok {
			t.Fatalf("missing url must not be a rejection: %v", err)
		}
	})
}

func TestSyncPollUnsupported(t *testing.T) {
	p := mustProvider(t, Config{Protocol: ProtocolOpenAIImages, BaseURL: "http://example.com"})
	if _, err := p.Poll(context.Background(), PollRequest{UpstreamTaskID: "x"}); err == nil {
		t.Fatal("expected error for synchronous poll")
	}
}
