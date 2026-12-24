package clientcore

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Benjamin142857/clientcore/config"
)

func TestNewClientCoreValidation(t *testing.T) {
	var typedNil *testHttpMiddleware
	for _, tt := range []struct {
		name string
		opts []ClientCoreOption
	}{
		{"nil option", []ClientCoreOption{nil}},
		{"nil middleware", []ClientCoreOption{WithHttpMiddlewares("nil", nil)}},
		{"typed nil", []ClientCoreOption{WithHttpMiddlewares("nil", typedNil)}},
		{"duplicate", []ClientCoreOption{WithHttpMiddlewares("same", testHttpMiddleware{}), WithHttpMiddlewares("same", testHttpMiddleware{})}},
		{"negative timeout", []ClientCoreOption{WithTimeout(-time.Second)}},
		{"negative limit", []ClientCoreOption{WithMaxResponseBodySize(-1)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewClientCore(tt.opts...)
			if client != nil || !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("client=%v error=%v", client, err)
			}
		})
	}
	client, err := NewClientCore(WithTimeout(0), WithMaxResponseBodySize(0))
	if err != nil || client.defaultConfig.Timeout != 0 || client.defaultConfig.MaxResponseBodySize != 0 {
		t.Fatalf("zero options rejected: client=%v error=%v", client, err)
	}
}

func TestRequestConfigValidation(t *testing.T) {
	called := false
	client, err := NewClientCore(WithHttpMiddlewares("inspect", testHttpMiddleware{
		before: func(_ *http.Request) error { called = true; return nil },
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, option := range []config.ClientConfigOption{nil, config.WithTimeout(-time.Second)} {
		err := client.HttpGet(context.Background(), "http://example.invalid", nil, nil, option)
		if !errors.Is(err, ErrInvalidConfig) || called {
			t.Fatalf("invalid config reached middleware: called=%v err=%v", called, err)
		}
	}
	var zero ClientCore
	if err := zero.HttpGet(context.Background(), "http://example.invalid", nil, nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("uninitialized client error = %v", err)
	}
}
