package config

import (
	"strings"
	"testing"
)

func TestHttpHeaderConfigCopiesInput(t *testing.T) {
	header := map[string]string{"X-Request": "original"}
	var cfg ClientConfig
	option := WithHeader(header)
	option(&cfg)
	header["X-Request"] = "caller mutation"
	if cfg.Header["X-Request"] != "original" {
		t.Fatalf("config shares input map: %v", cfg.Header)
	}
}

func TestClientConfigHeaderNames(t *testing.T) {
	for _, tt := range []struct {
		name    string
		header  map[string]string
		invalid bool
	}{
		{"nil", nil, false},
		{"empty", map[string]string{}, false},
		{"distinct", map[string]string{"X-Token": "secret-first", "x-other": "secret-second"}, false},
		{"case conflict", map[string]string{"X-Token": "secret-first", "x-token": "secret-second"}, true},
		{"same value conflict", map[string]string{"X-Token": "secret-first", "x-token": "secret-first"}, true},
		{"host conflict", map[string]string{"Host": "secret-first", "HOST": "secret-second"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := ClientConfig{Header: tt.header}
			err := cfg.IsValid()
			if (err != nil) != tt.invalid {
				t.Fatalf("invalid=%v error=%v", tt.invalid, err)
			}
			if err != nil && (strings.Contains(err.Error(), "secret-first") || strings.Contains(err.Error(), "secret-second")) {
				t.Fatal("validation error contains a header value")
			}
		})
	}
}
