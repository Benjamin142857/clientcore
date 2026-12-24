package clientcore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/Benjamin142857/clientcore/config"
)

type HttpMiddleware interface {
	BeforeRequest(ctx context.Context, req *http.Request) error
	AfterResponse(ctx context.Context, req *http.Request, rsp *http.Response, err error) error
}

type httpMiddleware struct {
	id         string
	middleware HttpMiddleware
}

func (c *ClientCore) HttpSend(ctx context.Context, method, url string, query interface{}, req interface{}, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	var httpReq *http.Request
	var httpRsp *http.Response
	var httpReqBody []byte
	var httpRspBody []byte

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

	// close rsp in the end
	defer func() {
		if httpRsp != nil && httpRsp.Body != nil {
			_ = httpRsp.Body.Close()
		}
	}()

	// middleware
	for _, _m := range c.httpMiddlewares {
		err = _m.middleware.BeforeRequest(ctx, httpReq)
		if err != nil {
			err = fmt.Errorf("[%w<%s>]: %w", ErrMiddleWareError, _m.id, err)
			return
		}
		defer func() {
			err = _m.middleware.AfterResponse(ctx, httpReq, httpRsp, err)
			if err != nil {
				if !errors.Is(err, ErrClientCoreError) {
					err = fmt.Errorf("[%w<%s>]: %w", ErrMiddleWareError, _m.id, err)
				}
			}
		}()
	}

	// config
	cfg := &config.ClientConfig{}
	*cfg = *c.defaultConfig
	for _, _option := range options {
		_option(cfg)
	}
	_client := &http.Client{Timeout: cfg.Timeout}

	// do request
	httpRsp, err = _client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("[%w]: %w", ErrHttpDoRequestError, err)
	}

	// decode
	if httpRsp == nil {
		err = ErrHttpResponseIsNil
		return
	}
	httpRspBody, err = GetHttpRspBody(httpRsp.Body)
	if err != nil {
		err = fmt.Errorf("[%w]: %w", ErrHttpReadResponseError, err)
	}
	err = json.Unmarshal(httpRspBody, rsp)
	if err != nil {
		err = fmt.Errorf("[%w]: %w", ErrHttpDecodeResponseError, err)
	}

	return
}

func (c *ClientCore) HttpGet(ctx context.Context, url string, query, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	return c.HttpSend(ctx, http.MethodGet, url, query, nil, rsp, options...)
}

func (c *ClientCore) HttpPost(ctx context.Context, url string, req, rsp interface{}, options ...config.ClientConfigOption) (err error) {
	return c.HttpSend(ctx, http.MethodPost, url, nil, req, rsp, options...)
}
