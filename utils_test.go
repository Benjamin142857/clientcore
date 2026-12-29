package clientcore

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestIsNil(t *testing.T) {
	var pointer *int
	var channel chan int
	var function func()
	var mapping map[string]int
	var slice []int
	var err error
	var typedError *http.ProtocolError
	var wrappedError error = typedError
	var nested any = pointer
	for _, tt := range []struct {
		name  string
		value any
		want  bool
	}{
		{"nil", nil, true},
		{"pointer", pointer, true},
		{"channel", channel, true},
		{"receive channel", (<-chan int)(nil), true},
		{"function", function, true},
		{"map", mapping, true},
		{"slice", slice, true},
		{"nil error", err, true},
		{"typed nil error", wrappedError, true},
		{"nested interface", nested, true},
		{"pointer to nil pointer", &pointer, false},
		{"pointer to nil interface", &err, false},
		{"allocated pointer", new(int), false},
		{"allocated channel", make(chan int), false},
		{"function value", func() {}, false},
		{"empty map", map[string]int{}, false},
		{"empty slice", []int{}, false},
		{"zero integer", 0, false},
		{"false", false, false},
		{"empty string", "", false},
		{"empty struct", struct{}{}, false},
		{"zero array", [0]int{}, false},
		{"error value", errors.New("error"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsNil(tt.value); got != tt.want {
				t.Fatalf("IsNil(%T)=%v, want=%v", tt.value, got, tt.want)
			}
		})
	}
}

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

func TestGetHttpRspBodyCachedLimits(t *testing.T) {
	for _, firstLimit := range []int64{0, 6, 4} {
		t.Run(fmt.Sprintf("firstLimit=%d", firstLimit), func(t *testing.T) {
			source := &trackedResponseBody{Reader: strings.NewReader("abcdef")}
			rsp := &http.Response{Body: source}
			cached, originalErr := GetHttpRspBody(rsp, firstLimit)
			wantCache := "abcdef"
			if firstLimit == 4 {
				wantCache = "abcd"
			}
			if string(cached) != wantCache {
				t.Fatalf("initial body=%q error=%v", cached, originalErr)
			}
			reads := source.reads
			for _, limit := range []int64{2, 1, int64(len(wantCache)), 20, 0, 3, 0} {
				data, err := GetHttpRspBody(rsp, limit)
				want := wantCache
				viewOverflow := limit > 0 && int64(len(want)) > limit
				if viewOverflow {
					want = want[:limit]
				}
				if string(data) != want || errors.Is(err, ErrHttpResponseBodyTooLarge) != (viewOverflow || originalErr != nil) {
					t.Fatalf("limit=%d body=%q error=%v", limit, data, err)
				}
				if viewOverflow && !strings.Contains(err.Error(), fmt.Sprintf("%d bytes", limit)) {
					t.Fatalf("current limit missing: %v", err)
				}
				if !viewOverflow && err != originalErr {
					t.Fatal("original cached error was changed")
				}
				data[0] = 'X'
				direct, directErr := io.ReadAll(rsp.Body)
				if string(direct) != wantCache || directErr != originalErr {
					t.Fatalf("cache modified by view: body=%q error=%v", direct, directErr)
				}
			}
			if source.reads != reads || source.closes != 1 {
				t.Fatalf("cache reread source: reads=%d closes=%d", source.reads, source.closes)
			}
		})
	}
}

func TestGetHttpRspBodyCachedLimitPreservesReadError(t *testing.T) {
	want := errors.New("original read failure")
	source := &trackedResponseBody{Reader: failingResponseReader{err: want}}
	rsp := &http.Response{Body: source}
	full, originalErr := GetHttpRspBody(rsp, 0)
	data, err := GetHttpRspBody(rsp, 2)
	if string(data) != string(full[:2]) || !errors.Is(err, want) || !errors.Is(err, ErrHttpResponseBodyTooLarge) {
		t.Fatalf("bounded cached read lost an error: body=%q error=%v", data, err)
	}
	data, err = GetHttpRspBody(rsp, 0)
	if string(data) != string(full) || err != originalErr || errors.Is(err, ErrHttpResponseBodyTooLarge) {
		t.Fatalf("view overflow persisted in cache: body=%q error=%v", data, err)
	}
}

func TestGetHttpRspBodyCachedNegativeLimit(t *testing.T) {
	rsp := &http.Response{Body: io.NopCloser(strings.NewReader("abcdef"))}
	if _, err := GetHttpRspBody(rsp, 0); err != nil {
		t.Fatal(err)
	}
	prefix := make([]byte, 2)
	if _, err := io.ReadFull(rsp.Body, prefix); err != nil {
		t.Fatal(err)
	}
	body := rsp.Body
	if _, err := GetHttpRspBody(rsp, -1); !errors.Is(err, ErrInvalidConfig) || rsp.Body != body {
		t.Fatalf("negative limit changed cached Body: %v", err)
	}
	rest, err := io.ReadAll(rsp.Body)
	if string(rest) != "cdef" || err != nil {
		t.Fatalf("negative limit reset reader: body=%q error=%v", rest, err)
	}
}

func BenchmarkGetHttpRspBodyCachedPreview(b *testing.B) {
	rsp := &http.Response{Body: io.NopCloser(strings.NewReader(strings.Repeat("x", 10<<20)))}
	if _, err := GetHttpRspBody(rsp, 0); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		data, err := GetHttpRspBody(rsp, 4<<10)
		if len(data) != 4<<10 || !errors.Is(err, ErrHttpResponseBodyTooLarge) {
			b.Fatalf("preview length=%d error=%v", len(data), err)
		}
	}
}
