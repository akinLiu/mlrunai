package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Async implements the asynchronous video protocols "happywan" and "magi2":
//
//	Submit: POST {base_url}{extra_config.submit_path or "/v1/videos/generations"}
//	        Bearer auth, JSON {model, prompt, ...params} -> {"id": "..."}
//	Poll:   GET  {base_url}{extra_config.poll_path or "/v1/videos/{id}"}
//	        Bearer auth -> {"status": "...", "url"/"video_url": "..."}
type Async struct {
	protocol string
	baseURL  string
	apiKey   string
	extra    map[string]any
	client   *HTTPClient
}

func (p *Async) paths() (submitPath, pollPath string) {
	submitPath = "/v1/videos/generations"
	pollPath = "/v1/videos/{id}"
	if p.extra != nil {
		if v, ok := p.extra["submit_path"].(string); ok && strings.TrimSpace(v) != "" {
			submitPath = strings.TrimSpace(v)
		}
		if v, ok := p.extra["poll_path"].(string); ok && strings.TrimSpace(v) != "" {
			pollPath = strings.TrimSpace(v)
		}
	}
	if !strings.HasPrefix(submitPath, "/") {
		submitPath = "/" + submitPath
	}
	if !strings.HasPrefix(pollPath, "/") {
		pollPath = "/" + pollPath
	}
	return submitPath, pollPath
}

// Submit creates an asynchronous upstream task and returns its id.
func (p *Async) Submit(ctx context.Context, req SubmitRequest) (*SubmitResult, error) {
	submitPath, _ := p.paths()
	body := make(map[string]any, len(req.Params)+2)
	for k, v := range req.Params {
		body[k] = v
	}
	body["model"] = req.UpstreamModelID
	body["prompt"] = req.Prompt

	res, err := p.client.doRequest(ctx, "POST", p.baseURL+submitPath, p.apiKey, body)
	if err != nil {
		return nil, sanitizeErr(fmt.Errorf("%s submit request: %w", p.protocol, err), p.apiKey)
	}
	if res.Status < 200 || res.Status >= 300 {
		msg := extractErrorMessage(res.Body, fmt.Sprintf("upstream returned HTTP %d", res.Status))
		return nil, &Rejection{
			Code:       "UPSTREAM_REJECTED",
			Message:    sanitizeMessage(msg, p.apiKey),
			HTTPStatus: res.Status,
		}
	}
	var root map[string]any
	if err := json.Unmarshal(res.Body, &root); err != nil {
		return nil, sanitizeErr(fmt.Errorf("%s submit: invalid response JSON: %w", p.protocol, err), p.apiKey)
	}
	id := firstString(root, "id", "task_id", "taskId")
	if id == "" {
		if data, ok := root["data"].(map[string]any); ok {
			id = firstString(data, "id", "task_id", "taskId")
		}
	}
	if id == "" {
		return nil, fmt.Errorf("%s submit: upstream response did not include a task id", p.protocol)
	}
	return &SubmitResult{Done: false, UpstreamTaskID: id}, nil
}

// Poll queries the asynchronous upstream task status.
//
// A failed upstream status is returned as a *Rejection (task should fail and
// refund). Any transport error, non-2xx response or unparseable body is
// returned as a plain error (retryable, eventually verifying).
func (p *Async) Poll(ctx context.Context, req PollRequest) (*PollResult, error) {
	_, pollPath := p.paths()
	escapedID := url.PathEscape(req.UpstreamTaskID)
	if strings.Contains(pollPath, "{id}") {
		pollPath = strings.ReplaceAll(pollPath, "{id}", escapedID)
	} else {
		pollPath = strings.TrimRight(pollPath, "/") + "/" + escapedID
	}
	res, err := p.client.doRequest(ctx, "GET", p.baseURL+pollPath, p.apiKey, nil)
	if err != nil {
		return nil, sanitizeErr(fmt.Errorf("%s poll request: %w", p.protocol, err), p.apiKey)
	}
	if res.Status < 200 || res.Status >= 300 {
		msg := extractErrorMessage(res.Body, fmt.Sprintf("upstream returned HTTP %d", res.Status))
		// Poll failures are ambiguous (the generation may still be running):
		// return a retryable error rather than a rejection.
		return nil, fmt.Errorf("%s poll: HTTP %d: %s", p.protocol, res.Status, sanitizeMessage(msg, p.apiKey))
	}
	var root map[string]any
	if err := json.Unmarshal(res.Body, &root); err != nil {
		return nil, sanitizeErr(fmt.Errorf("%s poll: invalid response JSON: %w", p.protocol, err), p.apiKey)
	}

	data, _ := root["data"].(map[string]any)
	var outputMap map[string]any
	var outputStr string
	switch out := root["output"].(type) {
	case map[string]any:
		outputMap = out
	case string:
		outputStr = out
	}

	status := ""
	for _, m := range []map[string]any{root, data, outputMap} {
		if m == nil {
			continue
		}
		if s, ok := m["status"].(string); ok && strings.TrimSpace(s) != "" {
			status = strings.ToLower(strings.TrimSpace(s))
			break
		}
	}
	switch status {
	case "queued", "pending", "processing", "running", "in_progress", "in-progress", "starting":
		return &PollResult{Status: "running"}, nil
	case "succeeded", "completed", "success", "done":
		resultURL := ""
		for _, m := range []map[string]any{root, data, outputMap} {
			if m == nil {
				continue
			}
			if u := firstString(m, "video_url", "url", "result_url"); u != "" {
				resultURL = u
				break
			}
		}
		if resultURL == "" && strings.HasPrefix(outputStr, "http") {
			resultURL = outputStr
		}
		if resultURL == "" {
			return nil, fmt.Errorf("%s poll: upstream reported success without a result url", p.protocol)
		}
		bytesOut, contentType, err := p.client.download(ctx, resultURL)
		if err != nil {
			return nil, sanitizeErr(fmt.Errorf("%s poll: download result: %w", p.protocol, err), p.apiKey)
		}
		return &PollResult{
			Status:  "succeeded",
			Outputs: []Output{{Data: bytesOut, URL: resultURL, ContentType: contentType}},
		}, nil
	case "failed", "error", "canceled", "cancelled":
		msg := ""
		for _, m := range []map[string]any{root, data, outputMap} {
			if m == nil {
				continue
			}
			if s := firstErrorMessage(m); s != "" {
				msg = s
				break
			}
			if s := firstString(m, "message", "error_message", "error"); s != "" {
				msg = s
				break
			}
		}
		if msg == "" {
			msg = "upstream generation failed"
		}
		return nil, &Rejection{
			Code:       "UPSTREAM_FAILED",
			Message:    sanitizeMessage(msg, p.apiKey),
			HTTPStatus: res.Status,
		}
	case "":
		return nil, fmt.Errorf("%s poll: response did not include a status", p.protocol)
	default:
		// Treat unrecognized statuses as still in progress; the worker's
		// attempt limit eventually moves the task to verifying.
		return &PollResult{Status: "running"}, nil
	}
}

// firstString returns the first non-empty string value among the given keys.
func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch t := v.(type) {
		case string:
			if s := strings.TrimSpace(t); s != "" {
				return s
			}
		case json.Number:
			if s := strings.TrimSpace(t.String()); s != "" {
				return s
			}
		case float64:
			return fmt.Sprintf("%v", t)
		}
	}
	return ""
}
