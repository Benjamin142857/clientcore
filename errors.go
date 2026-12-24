package clientcore

import (
	"errors"
	"fmt"
)

var (
	ErrClientCoreError         = errors.New("")
	ErrMiddleWareError         = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("MiddleWareError"))
	ErrHttpDoRequestError      = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpDoRequestError"))
	ErrHttpEncodeRequestError  = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpEncodeRequestError"))
	ErrHttpEncodeQueryError    = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("ErrHttpEncodeQueryError"))
	ErrHttpDecodeResponseError = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpDecodeResponseError"))
	ErrHttpNewRequestError     = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpNewRequestError"))
	ErrHttpReadResponseError   = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpReadResponseError"))
	ErrHttpResponseIsNil       = fmt.Errorf("%w%w", ErrClientCoreError, errors.New("HttpResponseIsNil"))
)
