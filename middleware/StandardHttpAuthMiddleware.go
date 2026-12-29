package middleware

import (
	"fmt"
	"net/http"

	"github.com/Benjamin142857/clientcore"
)

// StandardHttpAuthMiddleware authorizes each SDK operation before sending it.
// Initialize it with NewStandardHttpAuthMiddleware. Redirects do not reauthorize.
type StandardHttpAuthMiddleware struct {
	handler Authenticator
}

var _ clientcore.HttpMiddleware = (*StandardHttpAuthMiddleware)(nil)

func NewStandardHttpAuthMiddleware(handler Authenticator) (*StandardHttpAuthMiddleware, error) {
	if clientcore.IsNil(handler) {
		return nil, fmt.Errorf("[%w]: nil authenticator", clientcore.ErrInvalidConfig)
	}
	return &StandardHttpAuthMiddleware{handler: handler}, nil
}

func (m *StandardHttpAuthMiddleware) BeforeRequest(req *http.Request) error {
	if m == nil || clientcore.IsNil(m.handler) {
		return fmt.Errorf("[%w]: use NewStandardHttpAuthMiddleware to initialize the middleware", clientcore.ErrInvalidConfig)
	}
	if req == nil {
		return fmt.Errorf("[%w]: nil authentication request", clientcore.ErrInvalidConfig)
	}
	return m.handler.Authorize(req)
}

func (*StandardHttpAuthMiddleware) AfterDecode(_ *http.Request, _ *http.Response, err error) error {
	return err
}
