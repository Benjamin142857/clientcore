package clientcore

import (
	"errors"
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
	first, err := GetHttpRspBody(rsp)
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
		data, err = GetHttpRspBody(rsp)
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
		data, err := GetHttpRspBody(rsp)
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
	if _, err := GetHttpRspBody(nil); !errors.Is(err, ErrHttpResponseIsNil) {
		t.Fatalf("nil response error = %v", err)
	}
	for _, rsp := range []*http.Response{{}, {Body: http.NoBody}} {
		for range 2 {
			data, err := GetHttpRspBody(rsp)
			if len(data) != 0 || err != nil {
				t.Fatalf("empty body = %q, %v", data, err)
			}
		}
	}
}
