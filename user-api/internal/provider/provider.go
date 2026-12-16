// Package provider implements upstream generation provider adapters.
//
// Protocols:
//   - openai_images: synchronous POST {base_url}/images/generations
//   - google_gemini: synchronous POST {base_url}/v1beta/models/{model}:generateContent?key=...
//   - happywan / magi2: asynchronous submit + poll
//
// Error classification:
//   - *Rejection: upstream gave an explicit non-2xx response (or reported a
//     failed status while polling). The task should fail and be refunded.
//   - any other error (transport failure, timeout, invalid JSON, download
//     failure): the upstream outcome is uncertain. The task moves to
//     verifying and is not refunded automatically.
package provider

import (
	"context"
	"errors"
	"fmt"
)

// Output is one generated artifact, either inline bytes or a URL to download.
type Output struct {
	Data        []byte
	URL         string
	ContentType string
}

// SubmitRequest describes a generation request to a provider adapter.
type SubmitRequest struct {
	TaskID          string
	UpstreamModelID string
	Prompt          string
	Params          map[string]any
}

// SubmitResult is the result of submitting a task to an upstream provider.
// Done is true for synchronous protocols that returned outputs immediately.
// For asynchronous protocols Done is false and UpstreamTaskID is set.
type SubmitResult struct {
	Done           bool
	Outputs        []Output
	UpstreamTaskID string
}

// PollRequest asks for the status of an asynchronous upstream task.
type PollRequest struct {
	UpstreamTaskID  string
	UpstreamModelID string
}

// PollResult is the result of polling an asynchronous task.
// Status is "running" or "succeeded" (with Outputs). A failed upstream task is
// reported as a *Rejection error by the adapter.
type PollResult struct {
	Status  string
	Outputs []Output
}

// Provider is implemented by every protocol adapter.
type Provider interface {
	Submit(ctx context.Context, req SubmitRequest) (*SubmitResult, error)
	Poll(ctx context.Context, req PollRequest) (*PollResult, error)
}

// Rejection is an explicit upstream refusal/failure. It is safe to fail the
// task and refund the user's frozen amount.
type Rejection struct {
	Code       string // internal error code, e.g. UPSTREAM_REJECTED
	Message    string // sanitized, safe-to-store message (never contains API keys)
	HTTPStatus int
}

func (e *Rejection) Error() string {
	if e.Message != "" {
		return e.Code + ": " + e.Message
	}
	return e.Code
}

// AsRejection extracts a *Rejection from err.
func AsRejection(err error) (*Rejection, bool) {
	var r *Rejection
	if errors.As(err, &r) {
		return r, true
	}
	return nil, false
}

// Config configures a provider adapter.
type Config struct {
	Protocol    string
	BaseURL     string
	APIKey      string
	ExtraConfig map[string]any
	Client      *HTTPClient
}

// New constructs a provider adapter for the given protocol.
func New(cfg Config) (Provider, error) {
	baseURL := trimTrailingSlash(cfg.BaseURL)
	if baseURL == "" {
		return nil, fmt.Errorf("provider %q: base_url is required", cfg.Protocol)
	}
	hc := cfg.Client
	if hc == nil {
		hc = defaultHTTPClient()
	}
	switch cfg.Protocol {
	case ProtocolOpenAIImages:
		return &OpenAIImages{baseURL: baseURL, apiKey: cfg.APIKey, client: hc}, nil
	case ProtocolGoogleGemini:
		return &GoogleGemini{baseURL: baseURL, apiKey: cfg.APIKey, client: hc}, nil
	case ProtocolHappywan, ProtocolMagi2:
		return &Async{protocol: cfg.Protocol, baseURL: baseURL, apiKey: cfg.APIKey, extra: cfg.ExtraConfig, client: hc}, nil
	default:
		return nil, fmt.Errorf("unsupported provider protocol %q", cfg.Protocol)
	}
}

// Supported protocols.
const (
	ProtocolOpenAIImages = "openai_images"
	ProtocolGoogleGemini = "google_gemini"
	ProtocolHappywan     = "happywan"
	ProtocolMagi2        = "magi2"
)
