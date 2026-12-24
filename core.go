package clientcore

import (
	"fmt"
	"time"

	"github.com/Benjamin142857/clientcore/config"
)

type ClientCore struct {
	defaultConfig   *config.ClientConfig
	httpMiddlewares []*httpMiddleware
}

func NewClientCore(options ...ClientCoreOption) (*ClientCore, error) {
	// init
	core := &ClientCore{
		defaultConfig: &config.ClientConfig{
			Timeout: 10 * time.Second,
		},
		httpMiddlewares: []*httpMiddleware{},
	}
	for _, _option := range options {
		_option(core)
	}

	// check
	_middlewareIdMap := make(map[string]bool)
	for _, _middleware := range core.httpMiddlewares {
		if _middlewareIdMap[_middleware.id] {
			return nil, fmt.Errorf("duplicate middleware id <%s>", _middleware.id)
		}
		_middlewareIdMap[_middleware.id] = true
	}

	return core, nil
}

type ClientCoreOption func(*ClientCore)

// WithTimeout 客户端调用超时时间
func WithTimeout(timeout time.Duration) ClientCoreOption {
	return func(core *ClientCore) {
		core.defaultConfig.Timeout = timeout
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
