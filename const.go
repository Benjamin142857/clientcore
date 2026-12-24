package clientcore

import "time"

const (
	// DefaultTimeout 默认超时 (10s)
	DefaultTimeout time.Duration = 10 * time.Second

	// DefaultMaxResponseBodySize 默认响应体大小上限 (10MB)
	DefaultMaxResponseBodySize int64 = 10 * 1024 * 1024
)
