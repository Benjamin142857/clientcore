package clientcore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	neturl "net/url"
	"strings"

	"github.com/Benjamin142857/clientcore/config"
	querystring "github.com/google/go-querystring/query"
)

// HttpMiddleware uses req.Context() as its only context source. The core passes
// a non-nil request to both hooks. Derive contexts from req.Context() and assign
// *req = *req.WithContext(ctx) to propagate changes to subsequent hooks and HTTP.
type HttpMiddleware interface {
	BeforeRequest(req *http.Request) error
	// AfterDecode runs on exit, even if an earlier failure prevented decoding.
	// It runs even when req.Context() is canceled; rsp may be nil.
	// It may replace err; return err unchanged when it is not handled.
	AfterDecode(req *http.Request, rsp *http.Response, err error) error
}

type httpMiddleware struct {
	id         string
	middleware HttpMiddleware
}

// HttpSend encodes query from a struct or struct pointer using url tags.
// Encoded keys replace matching URL query parameters; other parameters are preserved.
func (c *ClientCore) HttpSend(ctx context.Context, method, url string, query interface{}, req interface{}, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	var httpReq *http.Request
	var httpRsp *http.Response
	var httpReqBody []byte
	var httpRspBody []byte
	if c == nil || c.defaultConfig == nil {
		return fmt.Errorf("[%w]: use NewClientCore to initialize the client", ErrInvalidConfig)
	}
	cfg := *c.defaultConfig
	cfg.Header = maps.Clone(cfg.Header)
	for _, option := range options {
		if option == nil {
			return fmt.Errorf("[%w]: nil request option", ErrInvalidConfig)
		}
		option(&cfg)
	}
	if err = cfg.IsValid(); err != nil {
		return fmt.Errorf("[%w]: %w", ErrInvalidConfig, err)
	}

	// encode
	if req != nil {
		httpReqBody, err = json.Marshal(req)
		if err != nil {
			err = fmt.Errorf("[%w]: %w", ErrHttpEncodeRequestError, err)
			return
		}
	}
	httpReq, err = http.NewRequestWithContext(ctx, method, url, bytes.NewReader(httpReqBody))
	if err != nil {
		err = fmt.Errorf("[%w]: %w", ErrHttpNewRequestError, err)
		return err
	}
	if req != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if query != nil {
		values, encodeErr := querystring.Values(query)
		if encodeErr != nil {
			return fmt.Errorf("[%w]: %w", ErrHttpEncodeQueryError, encodeErr)
		}
		if len(values) > 0 {
			urlQuery, parseErr := neturl.ParseQuery(httpReq.URL.RawQuery)
			if parseErr != nil {
				return fmt.Errorf("[%w]: %w", ErrHttpEncodeQueryError, parseErr)
			}
			for key, value := range values {
				urlQuery[key] = value
			}
			httpReq.URL.RawQuery = urlQuery.Encode()
		}
	}

	// close rsp in the end
	defer func() {
		if httpRsp != nil && httpRsp.Body != nil {
			_ = httpRsp.Body.Close()
		}
	}()

	// config
	_client := &http.Client{Timeout: cfg.Timeout}
	for key, value := range cfg.Header {
		if strings.EqualFold(key, "Host") {
			httpReq.Host = value
			continue
		}
		httpReq.Header.Set(key, value)
	}

	// middleware
	for _, _m := range c.httpMiddlewares {
		err = _m.middleware.BeforeRequest(httpReq)
		if err != nil {
			err = fmt.Errorf("[%w<%s>]: %w", ErrMiddleWareError, _m.id, err)
			return
		}
		defer func() {
			err = _m.middleware.AfterDecode(httpReq, httpRsp, err)
			if err != nil {
				if !errors.Is(err, ErrClientCoreError) {
					err = fmt.Errorf("[%w<%s>]: %w", ErrMiddleWareError, _m.id, err)
				}
			}
		}()
	}

	// do request
	httpRsp, err = _client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("[%w]: %w", ErrHttpDoRequestError, withHttpTimeout(err))
	}

	// decode
	if httpRsp == nil {
		err = ErrHttpResponseIsNil
		return
	}
	httpRspBody, err = GetHttpRspBody(httpRsp, cfg.MaxResponseBodySize)
	if err != nil {
		err = fmt.Errorf("[%w]: %w", ErrHttpReadResponseError, err)
		return
	}
	if rsp == nil || httpReq.Method == http.MethodHead || httpRsp.StatusCode == http.StatusNoContent || httpRsp.StatusCode == http.StatusResetContent {
		return nil
	}
	err = json.Unmarshal(httpRspBody, rsp)
	if err != nil {
		err = fmt.Errorf("[%w]: %w", ErrHttpDecodeResponseError, err)
		return
	}

	return
}

func (c *ClientCore) HttpGet(ctx context.Context, url string, query, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	return c.HttpSend(ctx, http.MethodGet, url, query, nil, rsp, options...)
}

func (c *ClientCore) HttpHead(ctx context.Context, url string, query, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	return c.HttpSend(ctx, http.MethodHead, url, query, nil, rsp, options...)
}

func (c *ClientCore) HttpPost(ctx context.Context, url string, req, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	return c.HttpSend(ctx, http.MethodPost, url, nil, req, rsp, options...)
}

func (c *ClientCore) HttpPut(ctx context.Context, url string, req, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	return c.HttpSend(ctx, http.MethodPut, url, nil, req, rsp, options...)
}

func (c *ClientCore) HttpPatch(ctx context.Context, url string, req, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	return c.HttpSend(ctx, http.MethodPatch, url, nil, req, rsp, options...)
}

func (c *ClientCore) HttpDelete(ctx context.Context, url string, query, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	return c.HttpSend(ctx, http.MethodDelete, url, query, nil, rsp, options...)
}

func (c *ClientCore) HttpOptions(ctx context.Context, url string, query, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	return c.HttpSend(ctx, http.MethodOptions, url, query, nil, rsp, options...)
}

func (c *ClientCore) HttpTrace(ctx context.Context, url string, query, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	return c.HttpSend(ctx, http.MethodTrace, url, query, nil, rsp, options...)
}
