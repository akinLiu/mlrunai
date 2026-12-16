package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
)

// GoogleGemini implements the synchronous "google_gemini" protocol:
//
//	POST {base_url}/v1beta/models/{upstream_model_id}:generateContent?key=<key>
//	{"contents":[{"parts":[{"text":prompt}]}],
//	 "generationConfig":{"responseModalities":["TEXT","IMAGE"]}}
//
// Inline images are returned in candidates[].content.parts[].inlineData.
// When count > 1 the request is repeated count times.
type GoogleGemini struct {
	baseURL string
	apiKey  string
	client  *HTTPClient
}

type geminiRequest struct {
	Contents         []geminiContent  `json:"contents"`
	GenerationConfig geminiGeneration `json:"generationConfig"`
}

type geminiContent struct {
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text string `json:"text,omitempty"`
}

type geminiGeneration struct {
	ResponseModalities []string `json:"responseModalities"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				InlineData *struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"inlineData"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

// Submit calls generateContent count times and collects inline image bytes.
func (p *GoogleGemini) Submit(ctx context.Context, req SubmitRequest) (*SubmitResult, error) {
	count := paramCount(req.Params)
	if count < 1 {
		count = 1
	}
	endpoint := p.baseURL + "/v1beta/models/" + url.PathEscape(req.UpstreamModelID) +
		":generateContent?key=" + url.QueryEscape(p.apiKey)
	payload := geminiRequest{
		Contents:         []geminiContent{{Parts: []geminiPart{{Text: req.Prompt}}}},
		GenerationConfig: geminiGeneration{ResponseModalities: []string{"TEXT", "IMAGE"}},
	}
	outputs := make([]Output, 0, count)
	for i := 0; i < count; i++ {
		res, err := p.client.doRequest(ctx, "POST", endpoint, "", payload)
		if err != nil {
			return nil, sanitizeErr(fmt.Errorf("gemini request: %w", err), p.apiKey)
		}
		if res.Status < 200 || res.Status >= 300 {
			msg := extractErrorMessage(res.Body, fmt.Sprintf("upstream returned HTTP %d", res.Status))
			return nil, &Rejection{
				Code:       "UPSTREAM_REJECTED",
				Message:    sanitizeMessage(msg, p.apiKey),
				HTTPStatus: res.Status,
			}
		}
		var parsed geminiResponse
		if err := json.Unmarshal(res.Body, &parsed); err != nil {
			return nil, sanitizeErr(fmt.Errorf("gemini: invalid response JSON: %w", err), p.apiKey)
		}
		got := 0
		for _, cand := range parsed.Candidates {
			for _, part := range cand.Content.Parts {
				if part.InlineData == nil || part.InlineData.Data == "" {
					continue
				}
				data, err := base64.StdEncoding.DecodeString(part.InlineData.Data)
				if err != nil {
					return nil, sanitizeErr(fmt.Errorf("gemini: invalid base64 inlineData: %w", err), p.apiKey)
				}
				ct := part.InlineData.MimeType
				outputs = append(outputs, Output{Data: data, ContentType: ct})
				got++
			}
		}
		if got == 0 {
			return nil, fmt.Errorf("gemini: upstream response contained no inline image data")
		}
	}
	return &SubmitResult{Done: true, Outputs: outputs}, nil
}

// Poll is not used by the synchronous protocol.
func (p *GoogleGemini) Poll(ctx context.Context, req PollRequest) (*PollResult, error) {
	return nil, fmt.Errorf("google_gemini is a synchronous protocol and does not support polling")
}
