package config

import "testing"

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
