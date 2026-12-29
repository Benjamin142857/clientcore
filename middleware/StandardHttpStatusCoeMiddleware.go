// Package middleware provides optional middleware for ClientCore.
package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Benjamin142857/clientcore"
)

const maxStatusBodyPreview = 4 << 10

var ErrHttpStatus = fmt.Errorf("%w: unexpected HTTP status", clientcore.ErrClientCoreError)

// HttpStatusError preserves response metadata and the operation's original error.
// Body contains at most 4 KiB and may be partial when reading failed.
type HttpStatusError struct {
	StatusCode    int
	Header        http.Header
	Body          []byte
	BodyTruncated bool
	Cause         error
}

func (e *HttpStatusError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("HTTP status %d: %v", e.StatusCode, e.Cause)
	}
	return fmt.Sprintf("HTTP status %d", e.StatusCode)
}

func (e *HttpStatusError) Unwrap() []error {
	if e.Cause == nil {
		return []error{ErrHttpStatus}
	}
	return []error{ErrHttpStatus, e.Cause}
}

// StandardHttpStatusCoeMiddleware checks response codes against its success set.
// Initialize it with NewStandardHttpStatusCoeMiddleware and register it with
// WithHttpMiddlewares. An initialized instance is safe to share across calls.
type StandardHttpStatusCoeMiddleware struct {
	successStatusCodes map[int]bool
}

var _ clientcore.HttpMiddleware = (*StandardHttpStatusCoeMiddleware)(nil)

// NewStandardHttpStatusCoeMiddleware accepts exactly the supplied status codes.
// With no codes, it accepts all 2xx responses (200 through 299).
func NewStandardHttpStatusCoeMiddleware(codes ...int) *StandardHttpStatusCoeMiddleware {
	if len(codes) == 0 {
		codes = make([]int, 100)
		for i := range codes {
			codes[i] = http.StatusOK + i
		}
	}
	m := &StandardHttpStatusCoeMiddleware{successStatusCodes: make(map[int]bool, len(codes))}
	for _, code := range codes {
		m.successStatusCodes[code] = true
	}
	return m
}

func (*StandardHttpStatusCoeMiddleware) BeforeRequest(context.Context, *http.Request) error {
	return nil
}

func (m *StandardHttpStatusCoeMiddleware) AfterDecode(_ context.Context, _ *http.Request, rsp *http.Response, err error) error {
	if rsp == nil || m.successStatusCodes[rsp.StatusCode] {
		return err
	}
	body, readErr := clientcore.GetHttpRspBody(rsp, 0)
	if readErr != nil && !errors.Is(err, readErr) {
		err = errors.Join(err, readErr)
	}
	truncated := readErr != nil || len(body) > maxStatusBodyPreview
	if len(body) > maxStatusBodyPreview {
		body = body[:maxStatusBodyPreview]
	}
	return &HttpStatusError{
		StatusCode:    rsp.StatusCode,
		Header:        rsp.Header.Clone(),
		Body:          append([]byte(nil), body...),
		BodyTruncated: truncated,
		Cause:         err,
	}
}
