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

// StatusCode accepts all 2xx responses. It is stateless and safe to share.
// Register it with WithHttpMiddlewares; it is not installed automatically.
type StatusCode struct{}

var _ clientcore.HttpMiddleware = StatusCode{}

func (StatusCode) BeforeRequest(context.Context, *http.Request) error {
	return nil
}

func (StatusCode) AfterDecode(_ context.Context, _ *http.Request, rsp *http.Response, err error) error {
	if rsp == nil || (rsp.StatusCode >= 200 && rsp.StatusCode < 300) {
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
