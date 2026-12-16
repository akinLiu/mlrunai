package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

// OpenAIImages implements the synchronous "openai_images" protocol:
//
//	POST {base_url}/images/generations
//	Authorization: Bearer <api key>
//	{"model": upstream_model_id, "prompt": ..., "size": ..., "n": count}
//
// Response: {"data":[{"b64_json":"..."} | {"url":"..."}]}.
type OpenAIImages struct {
	baseURL string
	apiKey  string
	client  *HTTPClient
}

// Submit calls the upstream image generation endpoint and returns decoded image
// bytes for every item in the response.
func (p *OpenAIImages) Submit(ctx context.Context, req SubmitRequest) (*SubmitResult, error) {
	body := map[string]any{
		"model":  req.UpstreamModelID,
		"prompt": req.Prompt,
		"n":      paramCount(req.Params),
	}
	if size := paramString(req.Params, "size"); size != "" {
		body["size"] = size
	}
	res, err := p.client.doRequest(ctx, "POST", p.baseURL+"/images/generations", p.apiKey, body)
	if err != nil {
		return nil, sanitizeErr(fmt.Errorf("openai images request: %w", err), p.apiKey)
	}
	if res.Status < 200 || res.Status >= 300 {
		msg := extractErrorMessage(res.Body, fmt.Sprintf("upstream returned HTTP %d", res.Status))
		return nil, &Rejection{
			Code:       "UPSTREAM_REJECTED",
			Message:    sanitizeMessage(msg, p.apiKey),
			HTTPStatus: res.Status,
		}
	}
	var parsed struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body, &parsed); err != nil {
		return nil, sanitizeErr(fmt.Errorf("openai images: invalid response JSON: %w", err), p.apiKey)
	}
	outputs := make([]Output, 0, len(parsed.Data))
	for i, item := range parsed.Data {
		switch {
		case item.B64JSON != "":
			data, err := base64.StdEncoding.DecodeString(item.B64JSON)
			if err != nil {
				return nil, sanitizeErr(fmt.Errorf("openai images: invalid base64 in item %d: %w", i, err), p.apiKey)
			}
			outputs = append(outputs, Output{Data: data})
		case item.URL != "":
			data, ct, err := p.client.download(ctx, item.URL)
			if err != nil {
				return nil, sanitizeErr(fmt.Errorf("openai images: download result %d: %w", i, err), p.apiKey)
			}
			outputs = append(outputs, Output{Data: data, URL: item.URL, ContentType: ct})
		}
	}
	if len(outputs) == 0 {
		return nil, fmt.Errorf("openai images: upstream returned no image data")
	}
	return &SubmitResult{Done: true, Outputs: outputs}, nil
}

// Poll is not used by the synchronous protocol.
func (p *OpenAIImages) Poll(ctx context.Context, req PollRequest) (*PollResult, error) {
	return nil, fmt.Errorf("openai_images is a synchronous protocol and does not support polling")
}
