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
	body, ok := rsp.Body.(*cachedHttpRspBody)
	if !ok {
		var data []byte
		var err error
		if limit == 0 {
			data, err = io.ReadAll(rsp.Body)
		} else {
			data, err = io.ReadAll(io.LimitReader(rsp.Body, limit))
			if err == nil && int64(len(data)) == limit {
				// Probe one extra byte to distinguish an exact fit from overflow.
				var extra [1]byte
				n, probeErr := io.ReadFull(rsp.Body, extra[:])
				if n > 0 {
					err = fmt.Errorf("[%w]: response body exceeds %d bytes", ErrHttpResponseBodyTooLarge, limit)
				} else if probeErr != io.EOF {
					err = probeErr
				}
			}
		}
		err = withHttpTimeout(err)
		_ = rsp.Body.Close()
		body = &cachedHttpRspBody{data: data, err: err}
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

type cachedHttpRspBody struct {
	data   []byte
	err    error
	reader *bytes.Reader
}

func (b *cachedHttpRspBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	if err == io.EOF && b.err != nil {
		err = b.err
	}
	return n, err
}

func (b *cachedHttpRspBody) Close() error {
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
