package config

import (
	"fmt"
	"time"
)

type ClientConfig struct {
	Timeout             time.Duration
	MaxResponseBodySize int64
}

type ClientConfigOption func(*ClientConfig)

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
