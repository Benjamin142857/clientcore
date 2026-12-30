package middleware

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Benjamin142857/clientcore"
)

// HttpDebugStdoutMiddleware is a ready-to-share instance writing to os.Stdout with
// the default 4 KiB body preview. It is safe for concurrent calls and its
// constructor options cannot fail, so initialization error is omitted. Output is
// unredacted; register it with WithHttpMiddlewares only for local debugging.
var (
	HttpDebugStdoutMiddleware, _ = NewStandardHttpDebugMiddleware()
)

// StandardHttpDebugMiddleware prints request and response details to standard output
// (or a configured writer) for local debugging. Initialize it with
// NewStandardHttpDebugMiddleware. It never alters the operation error in AfterDecode.
// Output is not redacted: URLs, headers (including credentials) and bodies are
// printed verbatim within the configured body preview size. Use it only in
// controlled debugging scenarios.
type StandardHttpDebugMiddleware struct {
	maxBodyPreviewSize int64
	writer             io.Writer
	writerSet          bool
	mu                 sync.Mutex
}

var _ clientcore.HttpMiddleware = (*StandardHttpDebugMiddleware)(nil)

type StandardHttpDebugOption func(*StandardHttpDebugMiddleware)

// WithDebugBodyPreviewSize bounds each printed request and response body.
// Zero uses DefaultHttpDebugBodyPreviewSize (4 KiB); negative values are
// rejected by the constructor. Later options override earlier ones.
func WithDebugBodyPreviewSize(size int64) StandardHttpDebugOption {
	return func(m *StandardHttpDebugMiddleware) { m.maxBodyPreviewSize = size }
}

// WithDebugWriter overrides the output destination. By default output goes
// to the current os.Stdout at write time. Nil and typed nil writers are
// rejected by the constructor.
func WithDebugWriter(writer io.Writer) StandardHttpDebugOption {
	return func(m *StandardHttpDebugMiddleware) { m.writer = writer; m.writerSet = true }
}

// NewStandardHttpDebugMiddleware creates a debug middleware writing to os.Stdout by
// default, with a 4 KiB body preview per request/response. Options are
// construction-only and later options override earlier ones.
func NewStandardHttpDebugMiddleware(options ...StandardHttpDebugOption) (*StandardHttpDebugMiddleware, error) {
	m := &StandardHttpDebugMiddleware{}
	for _, option := range options {
		if option == nil {
			return nil, fmt.Errorf("[%w]: nil debug middleware option", clientcore.ErrInvalidConfig)
		}
		option(m)
	}
	if m.maxBodyPreviewSize < 0 {
		return nil, fmt.Errorf("[%w]: invalid debug body preview size", clientcore.ErrInvalidConfig)
	}
	if m.maxBodyPreviewSize == 0 {
		m.maxBodyPreviewSize = clientcore.DefaultHttpDebugBodyPreviewSize
	}
	if m.writerSet && clientcore.IsNil(m.writer) {
		return nil, fmt.Errorf("[%w]: nil debug writer", clientcore.ErrInvalidConfig)
	}
	return m, nil
}

type httpDebugStartKey struct {
	middleware *StandardHttpDebugMiddleware
}

// BeforeRequest prints the outgoing request metadata and a bounded body string.
// Request bodies are read via clientcore.GetHttpReqBody without consuming
// the outgoing stream.
func (m *StandardHttpDebugMiddleware) BeforeRequest(req *http.Request) error {
	if m == nil || m.maxBodyPreviewSize <= 0 {
		return fmt.Errorf("[%w]: use NewStandardHttpDebugMiddleware to initialize the middleware", clientcore.ErrInvalidConfig)
	}
	if req == nil || req.URL == nil {
		return fmt.Errorf("[%w]: debug requires a request URL", clientcore.ErrInvalidConfig)
	}
	start := time.Now()
	*req = *req.WithContext(context.WithValue(req.Context(), httpDebugStartKey{m}, start))

	body, readErr := clientcore.GetHttpReqBody(req, m.maxBodyPreviewSize)
	var b strings.Builder
	b.WriteString("================ [ClientCore Debug] REQUEST ================\n")
	writeDebugField(&b, "Method", req.Method)
	writeDebugField(&b, "URL", req.URL.String())
	writeDebugField(&b, "Proto", req.Proto)
	if req.Host != "" {
		writeDebugField(&b, "Host", req.Host)
	}
	writeDebugHeaders(&b, req.Header)
	writeDebugBody(&b, body, errors.Is(readErr, clientcore.ErrHttpRequestBodyTooLarge), bodyPreviewReadError(readErr))
	b.WriteString("------------------------------------------------------------\n")
	m.writeBlock(b.String())
	return nil
}

// AfterDecode prints the response metadata, bounded cached body string and the
// incoming error (when non-nil). It always returns err unchanged; preview
// overflow or debug read failures never modify the operation result.
func (m *StandardHttpDebugMiddleware) AfterDecode(req *http.Request, rsp *http.Response, err error) error {
	if m == nil || m.maxBodyPreviewSize <= 0 {
		return err
	}
	var b strings.Builder
	b.WriteString("================ [ClientCore Debug] RESPONSE ===============\n")
	if rsp == nil {
		writeDebugField(&b, "Status", "<nil response>")
	} else {
		status := rsp.Status
		if status == "" {
			status = fmt.Sprint(rsp.StatusCode)
		}
		writeDebugField(&b, "Status", status)
	}
	if req != nil {
		if start, ok := req.Context().Value(httpDebugStartKey{m}).(time.Time); ok {
			writeDebugField(&b, "Elapsed", time.Since(start).String())
		}
	}
	if rsp != nil {
		writeDebugHeaders(&b, rsp.Header)
		body, readErr := clientcore.GetHttpRspBody(rsp, m.maxBodyPreviewSize)
		writeDebugBody(&b, body, errors.Is(readErr, clientcore.ErrHttpResponseBodyTooLarge), bodyPreviewReadError(readErr))
	}
	if err != nil {
		writeDebugField(&b, "Error", err.Error())
	}
	b.WriteString("------------------------------------------------------------\n")
	m.writeBlock(b.String())
	return err
}

func (m *StandardHttpDebugMiddleware) writeBlock(s string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w := m.writer
	if !m.writerSet {
		w = os.Stdout
	}
	_, _ = io.WriteString(w, s)
}

func writeDebugField(b *strings.Builder, name, value string) {
	fmt.Fprintf(b, "  %-7s : %s\n", name, value)
}

func writeDebugHeaders(b *strings.Builder, header http.Header) {
	if len(header) == 0 {
		writeDebugField(b, "Headers", "<none>")
		return
	}
	keys := make([]string, 0, len(header))
	for name := range header {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	b.WriteString("  Headers :\n")
	for _, name := range keys {
		for _, value := range header[name] {
			fmt.Fprintf(b, "    %s: %s\n", name, value)
		}
	}
}

func writeDebugBody(b *strings.Builder, body []byte, overflow bool, readErr error) {
	var notes []string
	if overflow {
		notes = append(notes, fmt.Sprintf("first %d bytes, truncated", len(body)))
	}
	if readErr != nil {
		notes = append(notes, fmt.Sprintf("read error: %v", readErr))
	}
	if len(body) == 0 && len(notes) == 0 {
		writeDebugField(b, "Body", "<empty>")
		return
	}
	b.WriteString("  Body    :")
	if len(notes) > 0 {
		b.WriteString(" (" + strings.Join(notes, ", ") + ")")
	}
	b.WriteByte('\n')
	b.Write(body)
	if len(body) > 0 && body[len(body)-1] != '\n' {
		b.WriteByte('\n')
	}
}
