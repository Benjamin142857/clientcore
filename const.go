package clientcore

import "time"

const (
	// DefaultTimeout 默认超时 (10s)
	DefaultTimeout time.Duration = 10 * time.Second

	// DefaultMaxResponseBodySize 默认响应体大小上限 (10MB)
	DefaultMaxResponseBodySize int64 = 10 * 1024 * 1024

	// DefaultHttpStatusBodyPreviewSize 默认状态码中间件响应体预览大小 (4KB)
	DefaultHttpStatusBodyPreviewSize int64 = 4 * 1024

	// DefaultOtelBodyCaptureSize 默认调用链中间件请求体/响应体预览大小 (32KB)
	DefaultOtelBodyCaptureSize int64 = 32 * 1024

	// DefaultHttpDebugBodyPreviewSize 默认调试中间件请求/响应体打印上限 (16KB)
	DefaultHttpDebugBodyPreviewSize int64 = 16 * 1024
)
