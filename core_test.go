package clientcore

import (
	"errors"
	"testing"
	"time"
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
		{"conflicting headers", []ClientCoreOption{WithHeader(map[string]string{"X-Token": "first", "x-token": "second"})}},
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
