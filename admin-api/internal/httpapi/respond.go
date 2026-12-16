package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	maxRequestBodyBytes = 1 << 20 // 1 MiB
	defaultPageSize     = 20
	maxPageSize         = 100
)

// errorBody is the "error" object of the API error envelope.
type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// errorEnvelope is the API error envelope: {"error":{"code","message"}}.
type errorEnvelope struct {
	Error errorBody `json:"error"`
}

// pageDTO is the standard paginated response payload.
type pageDTO[T any] struct {
	Items    []T   `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
}

// writeData writes {"data": data} with the given HTTP status.
func writeData(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"data": data})
}

// writeError writes {"error":{"code","message"}} and aborts the request chain.
func writeError(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, errorEnvelope{Error: errorBody{Code: code, Message: message}})
}

func writeValidation(c *gin.Context, message string) {
	writeError(c, http.StatusBadRequest, "VALIDATION_ERROR", message)
}

func writeNotFound(c *gin.Context, message string) {
	writeError(c, http.StatusNotFound, "NOT_FOUND", message)
}

func writeConflict(c *gin.Context, message string) {
	writeError(c, http.StatusConflict, "CONFLICT", message)
}

// writeInternal logs the underlying error and responds with a generic 500.
func writeInternal(c *gin.Context, err error) {
	log.Printf("internal error on %s %s: %v", c.Request.Method, c.Request.URL.Path, err)
	writeError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
}

// dataEnvelope wraps already-encoded JSON data in the {"data": ...} envelope.
func dataEnvelope(raw json.RawMessage) []byte {
	var buf bytes.Buffer
	buf.WriteString(`{"data":`)
	buf.Write(raw)
	buf.WriteByte('}')
	return buf.Bytes()
}

// writeRawData writes {"data": <raw>} with the given HTTP status.
func writeRawData(c *gin.Context, status int, raw json.RawMessage) {
	c.Data(status, "application/json; charset=utf-8", dataEnvelope(raw))
}

// decodeJSONBody decodes a single JSON value from the request body into dst.
// Unknown fields are ignored; trailing data and oversized bodies are rejected.
func decodeJSONBody(c *gin.Context, dst any) error {
	if c.Request.Body == nil {
		return errors.New("request body is required")
	}
	r := http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(r)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		switch {
		case errors.As(err, &maxErr):
			return errors.New("request body is too large")
		case errors.Is(err, io.EOF):
			return errors.New("request body is required")
		default:
			return errors.New("request body is not valid JSON or has wrong field types")
		}
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain a single JSON value")
	}
	return nil
}

// bindJSON decodes the request body into dst, writing a 400 VALIDATION_ERROR
// response on failure.
func bindJSON(c *gin.Context, dst any) bool {
	if err := decodeJSONBody(c, dst); err != nil {
		writeValidation(c, err.Error())
		return false
	}
	return true
}

// readJSONWithNumbers reads a single JSON value from the request body decoding
// numbers as json.Number so integer validation is exact.
func readJSONWithNumbers(c *gin.Context) (any, error) {
	if c.Request.Body == nil {
		return nil, errors.New("request body is required")
	}
	r := http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBodyBytes)
	body, err := io.ReadAll(r)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, errors.New("request body is too large")
		}
		return nil, errors.New("failed to read request body")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, errors.New("request body is required")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, errors.New("request body is not valid JSON")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, errors.New("request body must contain a single JSON value")
	}
	return v, nil
}

// pagination holds parsed page/page_size query parameters.
type pagination struct {
	Page     int
	PageSize int
}

func (p pagination) Offset() int {
	return (p.Page - 1) * p.PageSize
}

// parsePagination reads page and page_size query params. Invalid values fall
// back to defaults; page_size is clamped to [1, 100].
func parsePagination(c *gin.Context) pagination {
	p := pagination{Page: 1, PageSize: defaultPageSize}
	if raw := c.Query("page"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 {
			p.Page = n
		}
	}
	if raw := c.Query("page_size"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 {
			if n > maxPageSize {
				n = maxPageSize
			}
			p.PageSize = n
		}
	}
	return p
}

// escapeLike escapes LIKE/ILIKE wildcard characters using a backslash escape.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// newPage builds a pageDTO with a non-nil items slice.
func newPage[T any](items []T, total int64, p pagination) pageDTO[T] {
	if items == nil {
		items = make([]T, 0)
	}
	return pageDTO[T]{Items: items, Total: total, Page: p.Page, PageSize: p.PageSize}
}

func requiredTrimmed(field, value string, maxRunes int) (string, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return "", fmt.Errorf("%s is required", field)
	}
	if maxRunes > 0 && runeLen(v) > maxRunes {
		return "", fmt.Errorf("%s must be at most %d characters", field, maxRunes)
	}
	return v, nil
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefBool(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// itoa formats a non-negative integer (used to build SQL placeholder indexes).
func itoa(n int) string {
	return strconv.Itoa(n)
}
