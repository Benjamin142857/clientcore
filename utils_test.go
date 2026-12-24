package clientcore

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type trackedResponseBody struct {
	io.Reader
	reads  int
	closes int
}

func (b *trackedResponseBody) Read(p []byte) (int, error) {
	b.reads++
	return b.Reader.Read(p)
}

func (b *trackedResponseBody) Close() error {
	b.closes++
	return nil
}

func TestGetHttpRspBodyRepeatedReads(t *testing.T) {
	const payload = `{"ok":true}`
	source := &trackedResponseBody{Reader: strings.NewReader(payload)}
	rsp := &http.Response{Body: source}
	first, err := GetHttpRspBody(rsp, 0)
	if err != nil || string(first) != payload {
		t.Fatalf("first read = %q, %v", first, err)
	}
	if source.closes != 1 {
		t.Fatalf("first read closed original body %d times", source.closes)
	}
	reads := source.reads
	first[0] = 'x'
	for range 3 {
		if err := rsp.Body.Close(); err != nil {
			t.Fatalf("cached close = %v", err)
		}
		data, err := io.ReadAll(rsp.Body)
		if err != nil || string(data) != payload {
			t.Fatalf("direct read = %q, %v", data, err)
		}
		data, err = GetHttpRspBody(rsp, 0)
		if err != nil || string(data) != payload {
			t.Fatalf("cached read = %q, %v", data, err)
		}
	}
	if source.reads != reads || source.closes != 1 {
		t.Fatalf("cached operations touched original body: reads=%d, closes=%d", source.reads, source.closes)
	}
}

type failingResponseReader struct {
	err error
}

func (r failingResponseReader) Read(p []byte) (int, error) {
	return copy(p, `{"ok":true}`), r.err
}

func TestGetHttpRspBodyPreservesReadFailure(t *testing.T) {
	want := errors.New("incomplete response")
	source := &trackedResponseBody{Reader: failingResponseReader{err: want}}
	rsp := &http.Response{Body: source}
	for range 2 {
		data, err := GetHttpRspBody(rsp, 0)
		if string(data) != `{"ok":true}` || !errors.Is(err, want) {
			t.Fatalf("read = %q, %v", data, err)
		}
		if source.closes != 1 {
			t.Fatalf("read failure closed original body %d times", source.closes)
		}
		if err := rsp.Body.Close(); err != nil {
			t.Fatalf("cached close = %v", err)
		}
		_, err = io.ReadAll(rsp.Body)
		if !errors.Is(err, want) {
			t.Fatalf("direct read lost cached failure: %v", err)
		}
	}
	if source.reads != 1 || source.closes != 1 {
		t.Fatalf("original body reads=%d, closes=%d", source.reads, source.closes)
	}
}

func TestGetHttpRspBodyEmptyResponse(t *testing.T) {
	if _, err := GetHttpRspBody(nil, 0); !errors.Is(err, ErrHttpResponseIsNil) {
		t.Fatalf("nil response error = %v", err)
	}
	for _, rsp := range []*http.Response{{}, {Body: http.NoBody}} {
		for range 2 {
			data, err := GetHttpRspBody(rsp, 0)
			if len(data) != 0 || err != nil {
				t.Fatalf("empty body = %q, %v", data, err)
			}
		}
	}
}

func TestResponseBodyLimit(t *testing.T) {
	for _, tt := range []struct {
		name     string
		body     string
		limit    int64
		want     string
		tooLarge bool
	}{
		{"below", "abc", 4, "abc", false},
		{"exact", "abcd", 4, "abcd", false},
		{"above", "abcde", 4, "abcd", true},
		{"unlimited", "abcde", 0, "abcde", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			source := &trackedResponseBody{Reader: strings.NewReader(tt.body)}
			rsp := &http.Response{Body: source}
			data, err := GetHttpRspBody(rsp, tt.limit)
			if string(data) != tt.want || source.closes != 1 {
				t.Fatalf("body=%q closes=%d error=%v", data, source.closes, err)
			}
			if tt.tooLarge {
				if !errors.Is(err, ErrHttpResponseBodyTooLarge) || !strings.Contains(err.Error(), fmt.Sprintf("%d bytes", tt.limit)) {
					t.Fatalf("size error = %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			cached, cachedErr := GetHttpRspBody(rsp, 0)
			if string(cached) != tt.want || cachedErr != err || source.closes != 1 {
				t.Fatalf("cache changed body/error: %q, %v", cached, cachedErr)
			}
		})
	}
}

func TestGetHttpRspBodyNegativeLimit(t *testing.T) {
	source := &trackedResponseBody{Reader: strings.NewReader("payload")}
	rsp := &http.Response{Body: source}
	if _, err := GetHttpRspBody(rsp, -1); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("invalid limit error = %v", err)
	}
	if source.reads != 0 || source.closes != 0 || rsp.Body != source {
		t.Fatal("invalid limit consumed or replaced the response body")
	}
	data, err := GetHttpRspBody(rsp, 0)
	if err != nil || string(data) != "payload" || source.closes != 1 {
		t.Fatalf("subsequent read = %q, %v; closes=%d", data, err, source.closes)
	}
}
