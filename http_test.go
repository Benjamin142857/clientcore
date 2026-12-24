package clientcore

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
)

type testQuery struct {
	Page   int      `url:"page,omitempty"`
	Search string   `url:"q,omitempty"`
	Tags   []string `url:"tag,omitempty"`
	Skip   string   `url:"-"`
}

func TestHttpGetQuery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	var typedNil *testQuery
	for _, tt := range []struct {
		name  string
		query any
		want  url.Values
	}{
		{"struct", testQuery{Page: 2, Search: "a & b", Tags: []string{"one", "two"}, Skip: "hidden"}, url.Values{
			"page": {"2"}, "q": {"a & b"}, "tag": {"one", "two"}, "keep": {"yes"},
		}},
		{"pointer", &testQuery{Page: 3}, url.Values{"page": {"3"}, "keep": {"yes"}}},
		{"nil", nil, url.Values{"page": {"1"}, "keep": {"yes"}}},
		{"typed nil", typedNil, url.Values{"page": {"1"}, "keep": {"yes"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var observed url.Values
			var bodyReads int
			middleware := testHttpMiddleware{
				before: func(req *http.Request) error {
					observed = req.URL.Query()
					return nil
				},
				after: func(rsp *http.Response, err error) error {
					if err != nil {
						return err
					}
					for range 2 {
						data, readErr := GetHttpRspBody(rsp, 0)
						if readErr != nil || string(data) != `{"ok":true}` {
							t.Errorf("middleware body = %q, %v", data, readErr)
						}
						bodyReads++
					}
					return nil
				},
			}
			client, err := NewClientCore(WithHttpMiddlewares("inspect", middleware))
			if err != nil {
				t.Fatal(err)
			}
			var result struct{ OK bool }
			err = client.HttpGet(context.Background(), server.URL+"?keep=yes&page=1", tt.query, &result)
			if err != nil || !result.OK || bodyReads != 2 {
				t.Fatalf("request result=%+v, body reads=%d, error=%v", result, bodyReads, err)
			}
			if !reflect.DeepEqual(observed, tt.want) {
				t.Fatalf("query=%v, want=%v", observed, tt.want)
			}
		})
	}
}

type testHttpMiddleware struct {
	before func(*http.Request) error
	after  func(*http.Response, error) error
}

func (m testHttpMiddleware) BeforeRequest(_ context.Context, req *http.Request) error {
	if m.before != nil {
		return m.before(req)
	}
	return nil
}

func (m testHttpMiddleware) AfterDecode(_ context.Context, _ *http.Request, rsp *http.Response, err error) error {
	if m.after != nil {
		return m.after(rsp, err)
	}
	return err
}

type failingQueryValue struct{ err error }

func (v failingQueryValue) EncodeValues(string, *url.Values) error { return v.err }

func TestHttpGetQueryErrors(t *testing.T) {
	want := errors.New("query encoder failed")
	for _, tt := range []struct {
		name  string
		url   string
		query any
		cause error
	}{
		{"invalid type", "http://example.invalid", map[string]string{"page": "1"}, nil},
		{"invalid existing query", "http://example.invalid?bad=%zz", testQuery{Page: 2}, url.EscapeError("%zz")},
		{"encoder failure", "http://example.invalid", struct{ Value failingQueryValue }{failingQueryValue{want}}, want},
	} {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			client, err := NewClientCore(WithHttpMiddlewares("inspect", testHttpMiddleware{
				before: func(*http.Request) error { called = true; return nil },
			}))
			if err != nil {
				t.Fatal(err)
			}
			var result any
			err = client.HttpGet(context.Background(), tt.url, tt.query, &result)
			if !errors.Is(err, ErrHttpEncodeQueryError) || !errors.Is(err, ErrClientCoreError) {
				t.Fatalf("query error category lost: %v", err)
			}
			if tt.cause != nil && !errors.Is(err, tt.cause) {
				t.Fatalf("query error cause lost: %v", err)
			}
			if called {
				t.Fatal("request reached middleware despite query encoding failure")
			}
		})
	}
}

func TestHttpGetPreservesResponseReadFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()
	client, err := NewClientCore()
	if err != nil {
		t.Fatal(err)
	}
	var result any
	err = client.HttpGet(context.Background(), server.URL, nil, &result)
	if !errors.Is(err, ErrHttpReadResponseError) || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("response read error lost: %v", err)
	}
	if result != nil {
		t.Fatal("truncated response was decoded")
	}
}
