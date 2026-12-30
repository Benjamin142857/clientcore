package clientcore

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
)

// GetHttpRspBody caches the response body and resets it for subsequent reads.
// Call it before consuming the original body; previously consumed bytes cannot be recovered.
// Returned bytes are independent of the cache, and read failures are cached as well.
// The original body is closed after the first read, even if reading fails.
// Closing the cached body is a no-op. Calls on the same response must be sequential.
// A positive limit bounds both the first stream read and each returned copy.
// Zero returns all cached bytes (or reads without a limit initially); negatives
// are invalid. A smaller later limit returns a prefix and a size error, preserving
// the original read error without modifying the cache or its original error.
func GetHttpRspBody(rsp *http.Response, limit int64) ([]byte, error) {
	if rsp == nil {
		return nil, ErrHttpResponseIsNil
	}
	if limit < 0 {
		return nil, fmt.Errorf("[%w]: response body limit must not be negative", ErrInvalidConfig)
	}
	if rsp.Body == nil {
		return nil, nil
	}
	body, ok := rsp.Body.(*cachedHttpBody)
	if !ok {
		data, err := readBoundedBody(rsp.Body, limit, "response", ErrHttpResponseBodyTooLarge)
		if limit > 0 && int64(len(data)) > limit {
			data = data[:limit]
		}
		_ = rsp.Body.Close()
		body = &cachedHttpBody{data: data, err: err}
		rsp.Body = body
	}
	body.reader = bytes.NewReader(body.data)
	data, err := body.data, body.err
	if limit > 0 && int64(len(data)) > limit {
		data = data[:limit]
		sizeErr := fmt.Errorf("[%w]: response body exceeds %d bytes", ErrHttpResponseBodyTooLarge, limit)
		if err == nil {
			err = sizeErr
		} else {
			err = errors.Join(err, sizeErr)
		}
	}
	return bytes.Clone(data), err
}

// GetHttpReqBody reads a bounded request body string for inspection without
// consuming or truncating the outgoing body. When GetBody is available it reads
// and closes an independent copy; otherwise it buffers a bounded prefix and
// splices it back so the full original stream and its Close remain intact.
// Overflow returns a prefix and an error matching ErrHttpRequestBodyTooLarge
// (alongside any underlying read error); zero limit reads without a limit and
// negative limits return ErrInvalidConfig before touching req.Body. Unlike
// GetHttpRspBody, results are not cached on req.Body. Call it sequentially.
func GetHttpReqBody(req *http.Request, limit int64) ([]byte, error) {
	if req == nil {
		return nil, fmt.Errorf("[%w]: nil HTTP request", ErrInvalidConfig)
	}
	if limit < 0 {
		return nil, fmt.Errorf("[%w]: request body limit must not be negative", ErrInvalidConfig)
	}
	if req.Body == nil || req.Body == http.NoBody {
		return nil, nil
	}
	if req.GetBody != nil {
		copyBody, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		if IsNil(copyBody) {
			return nil, nil
		}
		defer func() { _ = copyBody.Close() }()
		data, readErr := readBoundedBody(copyBody, limit, "request", ErrHttpRequestBodyTooLarge)
		if limit > 0 && int64(len(data)) > limit {
			data = data[:limit]
		}
		return data, readErr
	}
	// Every byte consumed from original is in raw (up to limit+1), so splicing
	// all of raw back loses nothing and keeps the returned slice independent.
	original := req.Body
	raw, readErr := readBoundedBody(original, limit, "request", ErrHttpRequestBodyTooLarge)
	req.Body = &replayHttpBody{
		Reader: io.MultiReader(bytes.NewReader(bytes.Clone(raw)), original),
		closer: original,
	}
	data := raw
	if limit > 0 && int64(len(data)) > limit {
		data = data[:limit]
	}
	return data, readErr
}

// readBoundedBody reads up to limit+1 bytes (unbounded when limit is zero) so
// overflow can be detected and all consumed bytes remain available to callers
// that replay the source stream. Overflow adds tooLargeErr to err.
func readBoundedBody(r io.Reader, limit int64, label string, tooLargeErr error) ([]byte, error) {
	if limit == 0 {
		data, err := io.ReadAll(r)
		return data, withHttpTimeout(err)
	}
	readLimit := limit + 1
	if limit == 1<<63-1 {
		readLimit = limit
	}
	data, err := io.ReadAll(io.LimitReader(r, readLimit))
	if int64(len(data)) > limit {
		sizeErr := fmt.Errorf("[%w]: %s body exceeds %d bytes", tooLargeErr, label, limit)
		if err == nil {
			err = sizeErr
		} else {
			err = errors.Join(err, sizeErr)
		}
	}
	return data, withHttpTimeout(err)
}

type replayHttpBody struct {
	io.Reader
	closer io.Closer
}

func (b *replayHttpBody) Close() error { return b.closer.Close() }

type cachedHttpBody struct {
	data   []byte
	err    error
	reader *bytes.Reader
}

func (b *cachedHttpBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	if err == io.EOF && b.err != nil {
		err = b.err
	}
	return n, err
}

func (b *cachedHttpBody) Close() error {
	return nil
}

// IsNil reports whether v is nil or contains a typed nil channel, function,
// interface, map, pointer or slice. It does not dereference pointers or treat
// other zero values and non-nil empty collections as nil.
func IsNil(v any) bool {
	if v == nil {
		return true
	}
	value := reflect.ValueOf(v)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
