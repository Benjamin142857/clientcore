package clientcore

import (
	"context"
	"errors"
	"fmt"
	"net"
)

var (
	ErrClientCoreError          = errors.New("")
	ErrMiddleWareError          = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("MiddleWareError"))
	ErrHttpDoRequestError       = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpDoRequestError"))
	ErrHttpEncodeRequestError   = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpEncodeRequestError"))
	ErrHttpEncodeQueryError     = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("ErrHttpEncodeQueryError"))
	ErrHttpDecodeResponseError  = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpDecodeResponseError"))
	ErrHttpNewRequestError      = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpNewRequestError"))
	ErrHttpReadResponseError    = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpReadResponseError"))
	ErrHttpResponseIsNil        = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpResponseIsNil"))
	ErrInvalidConfig            = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("InvalidConfig"))
	ErrHttpTimeout              = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpTimeout"))
	ErrHttpResponseBodyTooLarge = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpResponseBodyTooLarge"))
	ErrHttpRequestBodyTooLarge  = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpRequestBodyTooLarge"))
)

func withHttpTimeout(err error) error {
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return fmt.Errorf("[%w]: %w", ErrHttpTimeout, err)
	}
	return err
}
