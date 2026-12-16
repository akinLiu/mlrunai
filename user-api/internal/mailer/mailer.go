// Package mailer sends transactional emails. When a Resend API key is
// configured it posts to the Resend REST API; otherwise it logs the message
// (development mode).
package mailer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// Message is a simple transactional email.
type Message struct {
	To      string
	Subject string
	HTML    string
	Text    string
}

// Mailer sends messages.
type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

// Resend implements Mailer using https://api.resend.com/emails.
type Resend struct {
	APIKey  string
	From    string
	Client  *http.Client
	BaseURL string
}

// NewResend creates a Resend mailer.
func NewResend(apiKey, from string) *Resend {
	return &Resend{
		APIKey:  apiKey,
		From:    from,
		BaseURL: "https://api.resend.com",
		Client:  &http.Client{Timeout: 15 * time.Second},
	}
}

// Send posts the message to Resend.
func (r *Resend) Send(ctx context.Context, msg Message) error {
	payload := map[string]any{
		"from":    r.From,
		"to":      []string{msg.To},
		"subject": msg.Subject,
		"html":    msg.HTML,
		"text":    msg.Text,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(r.BaseURL, "/")+"/emails", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.Client.Do(req)
	if err != nil {
		return fmt.Errorf("resend request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("resend returned %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// Log is a development mailer that logs emails instead of sending them.
type Log struct {
	Logger *log.Logger
}

// Send logs the message metadata (not the full body, to keep codes out of
// logs unless explicitly desired).
func (l *Log) Send(_ context.Context, msg Message) error {
	logger := l.Logger
	if logger == nil {
		logger = log.Default()
	}
	logger.Printf("mail (log driver) to=%s subject=%q", msg.To, msg.Subject)
	return nil
}

// New creates a Mailer based on configuration: Resend when apiKey is non-empty,
// otherwise the logging mailer.
func New(apiKey, from string, logger *log.Logger) Mailer {
	if strings.TrimSpace(apiKey) != "" {
		return NewResend(apiKey, from)
	}
	return &Log{Logger: logger}
}
