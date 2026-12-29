package clientcore

import (
	"fmt"
	"time"

	"github.com/Benjamin142857/clientcore/config"
)

// ClientCore must be initialized with NewClientCore. Apply options only during
// construction. Middleware shared by concurrent calls must be concurrency-safe.
type ClientCore struct {
	defaultConfig   *config.ClientConfig
	httpMiddlewares []*httpMiddleware
}

func NewClientCore(options ...ClientCoreOption) (*ClientCore, error) {
	// init
	core := &ClientCore{
		defaultConfig: &config.ClientConfig{
			Timeout:             DefaultTimeout,
			MaxResponseBodySize: DefaultMaxResponseBodySize,
		},
		httpMiddlewares: []*httpMiddleware{},
	}
	for _, _option := range options {
		if _option == nil {
			return nil, fmt.Errorf("[%w]: nil client option", ErrInvalidConfig)
		}
		_option(core)
	}

	// check
	if err := core.defaultConfig.IsValid(); err != nil {
		return nil, fmt.Errorf("[%w]: %w", ErrInvalidConfig, err)
	}
	_middlewareIdMap := make(map[string]bool)
	for _, _middleware := range core.httpMiddlewares {
		if _middleware == nil || isNilMiddleware(_middleware.middleware) {
			return nil, fmt.Errorf("[%w]: nil HTTP middleware", ErrInvalidConfig)
		}
		if _middlewareIdMap[_middleware.id] {
			return nil, fmt.Errorf("[%w]: duplicate middleware id <%s>", ErrInvalidConfig, _middleware.id)
		}
		_middlewareIdMap[_middleware.id] = true
	}

	return core, nil
}

type ClientCoreOption func(*ClientCore)

// WithHeader sets default request headers, copied when the option is applied.
// Request headers override the JSON Content-Type default before middleware runs.
// Names must be unique ignoring case. Host sets http.Request.Host before
// middleware runs; it does not change the connection address or TLS server name.
func WithHeader(header map[string]string) ClientCoreOption {
	return func(core *ClientCore) {
		config.WithHeader(header)(core.defaultConfig)
	}
}

// WithTimeout 客户端调用超时时间
// It covers HTTP execution and body reads, not encoding, decoding or middleware.
// Zero disables the client timeout; a negative duration is invalid.
func WithTimeout(timeout time.Duration) ClientCoreOption {
	return func(core *ClientCore) {
		core.defaultConfig.Timeout = timeout
	}
}

// WithMaxResponseBodySize sets the response byte limit, after automatic
// decompression. Zero disables the limit. Negative values are invalid.
func WithMaxResponseBodySize(size int64) ClientCoreOption {
	return func(core *ClientCore) {
		core.defaultConfig.MaxResponseBodySize = size
	}
}

// WithHttpMiddlewares 追加中间件 (追加时切片头插, 使用时顺序遍历, 越晚加入的在越外层)
func WithHttpMiddlewares(id string, middleware HttpMiddleware) ClientCoreOption {
	return func(core *ClientCore) {
		core.httpMiddlewares = append([]*httpMiddleware{
			{
				id:         id,
				middleware: middleware,
			},
		}, core.httpMiddlewares...)
	}
}
