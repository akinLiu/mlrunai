package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// MaxDownloadBytes caps the size of any output downloaded from an upstream URL
// or returned inline (512 MB).
const MaxDownloadBytes = 512 << 20

// maxJSONResponseBytes caps upstream JSON responses (base64 payloads included).
const maxJSONResponseBytes = 512 << 20

// maxMessageLen bounds error messages persisted on tasks.
const maxMessageLen = 500

// HTTPClient is the HTTP client used by adapters.
type HTTPClient struct {
	Client *http.Client
}

func defaultHTTPClient() *HTTPClient {
	return &HTTPClient{Client: &http.Client{
		// No global timeout: the worker applies each channel's timeout via context.
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConns:          64,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			ResponseHeaderTimeout: 0,
		},
	}}
}

// NewHTTPClient wraps an existing *http.Client (mainly for tests).
func NewHTTPClient(c *http.Client) *HTTPClient {
	if c == nil {
		return defaultHTTPClient()
	}
	return &HTTPClient{Client: c}
}

func trimTrailingSlash(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), "/")
}

// sanitizeMessage removes the API key (and anything key-like) from a message
// and bounds its length.
func sanitizeMessage(msg, apiKey string) string {
	msg = strings.TrimSpace(msg)
	if apiKey != "" {
		msg = strings.ReplaceAll(msg, apiKey, "[redacted]")
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if len(msg) > maxMessageLen {
		msg = msg[:maxMessageLen]
	}
	return msg
}

// sanitizeErr converts a transport/parse error to a safe message.
func sanitizeErr(err error, apiKey string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if apiKey != "" {
		msg = strings.ReplaceAll(msg, apiKey, "[redacted]")
	}
	if len(msg) > maxMessageLen {
		msg = msg[:maxMessageLen]
	}
	return errors.New(msg)
}

// extractErrorMessage parses common upstream error body shapes into a safe
// human-readable message.
func extractErrorMessage(body []byte, fallback string) string {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 {
		var obj map[string]any
		if err := json.Unmarshal(trimmed, &obj); err == nil {
			if msg := firstErrorMessage(obj); msg != "" {
				return msg
			}
		}
		// Fall back to raw text if it is not JSON.
		if trimmed[0] != '{' && trimmed[0] != '[' {
			if s := strings.TrimSpace(string(trimmed)); s != "" {
				return s
			}
		}
	}
	return fallback
}

func firstErrorMessage(obj map[string]any) string {
	if v, ok := obj["error"]; ok {
		switch e := v.(type) {
		case string:
			if strings.TrimSpace(e) != "" {
				return e
			}
		case map[string]any:
			for _, k := range []string{"message", "msg", "detail", "error"} {
				if s, ok := e[k].(string); ok && strings.TrimSpace(s) != "" {
					return s
				}
			}
		}
	}
	for _, k := range []string{"message", "msg", "detail", "error_message"} {
		if s, ok := obj[k].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

type httpResult struct {
	Status int
	Body   []byte
}

// doRequest performs an HTTP request and reads the response body up to
// maxJSONResponseBytes. Transport errors are returned as-is; HTTP error
// statuses are returned to the caller for classification.
func (c *HTTPClient) doRequest(ctx context.Context, method, url, apiKey string, payload any) (*httpResult, error) {
	var bodyReader io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := readLimited(resp.Body, maxJSONResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	return &httpResult{Status: resp.StatusCode, Body: data}, nil
}

// download fetches a result URL, limiting the payload to MaxDownloadBytes.
func (c *HTTPClient) download(ctx context.Context, url string) ([]byte, string, error) {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return nil, "", fmt.Errorf("unsupported result url scheme")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, "", fmt.Errorf("download failed with status %d", resp.StatusCode)
	}
	data, err := readLimited(resp.Body, MaxDownloadBytes)
	if err != nil {
		return nil, "", fmt.Errorf("download: %w", err)
	}
	ct := resp.Header.Get("Content-Type")
	if idx := strings.Index(ct, ";"); idx >= 0 {
		ct = ct[:idx]
	}
	return data, strings.TrimSpace(ct), nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("upstream response exceeds %d bytes", limit)
	}
	return data, nil
}

// paramCount extracts the generation count parameter (default 1).
func paramCount(params map[string]any) int {
	v, ok := params["count"]
	if !ok || v == nil {
		return 1
	}
	switch t := v.(type) {
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil && n > 0 {
			return n
		}
	case float64:
		if t >= 1 {
			return int(t)
		}
	case int:
		if t > 0 {
			return t
		}
	case int64:
		if t > 0 {
			return int(t)
		}
	case json.Number:
		if n, err := t.Int64(); err == nil && n > 0 {
			return int(n)
		}
	}
	return 1
}

func paramString(params map[string]any, key string) string {
	v, ok := params[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case bool:
		return strconv.FormatBool(t)
	default:
		return ""
	}
}
