// Package middleware provides optional middleware for ClientCore.
package middleware

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/Benjamin142857/clientcore"
)

var (
	HttpStatusCode200Middleware, _ = NewStandardHttpStatusCodeMiddleware(WithStatusSuccessCodes(200))
	HttpStatusCode2xxMiddleware, _ = NewStandardHttpStatusCodeMiddleware()
	ErrHttpStatus                  = fmt.Errorf("%w: unexpected HTTP status", clientcore.ErrClientCoreError)
)

// HttpStatusError preserves response metadata and the operation's original error.
// Body is bounded by the configured preview size (4 KiB by default).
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

// StandardHttpStatusCodeMiddleware checks response codes against its success set.
// Initialize it with NewStandardHttpStatusCodeMiddleware and register it with
// WithHttpMiddlewares. An initialized instance is safe to share across calls.
type StandardHttpStatusCodeMiddleware struct {
	maxBodyPreviewSize int64
	successStatusCodes map[int]bool
}

var _ clientcore.HttpMiddleware = (*StandardHttpStatusCodeMiddleware)(nil)

type StandardHttpStatusCodeOption func(*StandardHttpStatusCodeMiddleware)

// WithStatusSuccessCodes replaces the success set. No codes restores all 2xx.
// The supplied slice is copied when the option is applied.
func WithStatusSuccessCodes(codes ...int) StandardHttpStatusCodeOption {
	return func(m *StandardHttpStatusCodeMiddleware) {
		m.successStatusCodes = make(map[int]bool)
		if len(codes) == 0 {
			for code := 200; code < 300; code++ {
				m.successStatusCodes[code] = true
			}
			return
		}
		for _, code := range codes {
			m.successStatusCodes[code] = true
		}
	}
}

// WithStatusBodyPreviewSize bounds response previews. Zero uses 4 KiB;
// negative sizes are rejected by the constructor.
func WithStatusBodyPreviewSize(size int64) StandardHttpStatusCodeOption {
	return func(m *StandardHttpStatusCodeMiddleware) { m.maxBodyPreviewSize = size }
}

// NewStandardHttpStatusCodeMiddleware defaults to all 2xx and a 4 KiB preview.
// Options are construction-only and later options override earlier ones.
func NewStandardHttpStatusCodeMiddleware(options ...StandardHttpStatusCodeOption) (*StandardHttpStatusCodeMiddleware, error) {
	m := &StandardHttpStatusCodeMiddleware{}
	WithStatusSuccessCodes()(m)
	for _, option := range options {
		if option == nil {
			return nil, fmt.Errorf("[%w]: nil status middleware option", clientcore.ErrInvalidConfig)
		}
		option(m)
	}
	if m.maxBodyPreviewSize < 0 {
		return nil, fmt.Errorf("[%w]: status body preview size must not be negative", clientcore.ErrInvalidConfig)
	}
	if m.maxBodyPreviewSize == 0 {
		m.maxBodyPreviewSize = clientcore.DefaultHttpStatusBodyPreviewSize
	}
	return m, nil
}

func (m *StandardHttpStatusCodeMiddleware) BeforeRequest(*http.Request) error {
	if m == nil || m.successStatusCodes == nil || m.maxBodyPreviewSize <= 0 {
		return fmt.Errorf("[%w]: use NewStandardHttpStatusCodeMiddleware to initialize the middleware", clientcore.ErrInvalidConfig)
	}
	return nil
}

func (m *StandardHttpStatusCodeMiddleware) AfterDecode(_ *http.Request, rsp *http.Response, err error) error {
	if rsp == nil {
		return err
	}
	if configErr := m.BeforeRequest(nil); configErr != nil {
		return errors.Join(err, configErr)
	}
	if m.successStatusCodes[rsp.StatusCode] {
		return err
	}
	body, readErr := clientcore.GetHttpRspBody(rsp, m.maxBodyPreviewSize)
	if cause := bodyPreviewReadError(readErr); cause != nil && !errors.Is(err, cause) {
		err = errors.Join(err, cause)
	}
	truncated := readErr != nil
	return &HttpStatusError{
		StatusCode:    rsp.StatusCode,
		Header:        rsp.Header.Clone(),
		Body:          body,
		BodyTruncated: truncated,
		Cause:         err,
	}
}

// Preview overflow is diagnostic; other errors joined to it remain significant.
func bodyPreviewReadError(err error) error {
	if err == clientcore.ErrHttpResponseBodyTooLarge || err == clientcore.ErrHttpRequestBodyTooLarge {
		return nil
	}
	if !errors.Is(err, clientcore.ErrHttpResponseBodyTooLarge) && !errors.Is(err, clientcore.ErrHttpRequestBodyTooLarge) {
		return err
	}
	switch wrapped := err.(type) {
	case interface{ Unwrap() []error }:
		var causes []error
		for _, cause := range wrapped.Unwrap() {
			if cause = bodyPreviewReadError(cause); cause != nil {
				causes = append(causes, cause)
			}
		}
		return errors.Join(causes...)
	case interface{ Unwrap() error }:
		return bodyPreviewReadError(wrapped.Unwrap())
	default:
		return nil
	}
}

// StandardHttpStatusCoeMiddleware is the v1.0.0 spelling of
// StandardHttpStatusCodeMiddleware, kept as an alias for source compatibility.
// Deprecated: use StandardHttpStatusCodeMiddleware.
type StandardHttpStatusCoeMiddleware = StandardHttpStatusCodeMiddleware

// StandardHttpStatusCoeOption is the v1.0.0 spelling of StandardHttpStatusCodeOption,
// kept as an alias for source compatibility.
// Deprecated: use StandardHttpStatusCodeOption.
type StandardHttpStatusCoeOption = StandardHttpStatusCodeOption

// NewStandardHttpStatusCoeMiddleware is the v1.0.0 constructor spelling, kept for
// source compatibility with v1.0.0 callers. Options and behavior are identical
// to NewStandardHttpStatusCodeMiddleware.
// Deprecated: use NewStandardHttpStatusCodeMiddleware.
func NewStandardHttpStatusCoeMiddleware(options ...StandardHttpStatusCodeOption) (*StandardHttpStatusCodeMiddleware, error) {
	return NewStandardHttpStatusCodeMiddleware(options...)
}
