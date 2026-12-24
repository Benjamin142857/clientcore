package config

import "time"

type ClientConfig struct {
	Timeout time.Duration
}

type ClientConfigOption func(*ClientConfig)

func WithTimeout(timeout time.Duration) ClientConfigOption {
	return func(cfg *ClientConfig) {
		cfg.Timeout = timeout
	}
}
