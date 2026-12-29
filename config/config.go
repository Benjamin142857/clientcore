package config

import (
	"fmt"
	"maps"
	"time"
)

type ClientConfig struct {
	Header              map[string]string
	Timeout             time.Duration
	MaxResponseBodySize int64
}

type ClientConfigOption func(*ClientConfig)

// WithHeader replaces the configured headers with a copy of header.
func WithHeader(header map[string]string) ClientConfigOption {
	return func(cfg *ClientConfig) {
		cfg.Header = maps.Clone(header)
	}
}

func WithTimeout(timeout time.Duration) ClientConfigOption {
	return func(cfg *ClientConfig) {
		cfg.Timeout = timeout
	}
}

func WithMaxResponseBodySize(size int64) ClientConfigOption {
	return func(cfg *ClientConfig) {
		cfg.MaxResponseBodySize = size
	}
}

func (c *ClientConfig) IsValid() error {
	if c.Timeout < 0 {
		return fmt.Errorf("timeout must not be negative")
	}
	if c.MaxResponseBodySize < 0 {
		return fmt.Errorf("response body limit must not be negative")
	}
	return nil
}
