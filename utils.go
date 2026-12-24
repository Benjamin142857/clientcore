package clientcore

import (
	"io"
)

// GetHttpRspBody 可重复读取 HttpRspBody
func GetHttpRspBody(body io.ReadCloser) (httpRspBody []byte, err error) {
	return
}
