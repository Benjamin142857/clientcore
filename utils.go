package clientcore

import (
	"bytes"
	"io"
	"net/http"
)

// GetHttpRspBody caches the response body and resets it for subsequent reads.
// Call it before consuming the original body; previously consumed bytes cannot be recovered.
// Returned bytes are independent of the cache, and read failures are cached as well.
// The original body is closed after the first read, even if reading fails.
// Closing the cached body is a no-op. Calls on the same response must be sequential.
func GetHttpRspBody(rsp *http.Response) ([]byte, error) {
	if rsp == nil {
		return nil, ErrHttpResponseIsNil
	}
	if rsp.Body == nil {
		return nil, nil
	}
	body, ok := rsp.Body.(*cachedHttpRspBody)
	if !ok {
		data, err := io.ReadAll(rsp.Body)
		_ = rsp.Body.Close()
		body = &cachedHttpRspBody{data: data, err: err}
		rsp.Body = body
	}
	body.reader = bytes.NewReader(body.data)
	return bytes.Clone(body.data), body.err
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
