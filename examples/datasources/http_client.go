package datasources

import (
	"errors"
	"io"
	"net/http"
	"time"
)

// HTTPRequest 是行情数据源发出的最小请求描述。
type HTTPRequest struct {
	URL     string
	Headers map[string]string
}

// HTTPResponse 保存状态码与完整文本响应体。
type HTTPResponse struct {
	StatusCode int
	Body       string
}

// HTTPClientWrapper 便于测试时注入模拟 HTTP 客户端。
type HTTPClientWrapper interface {
	Send(request HTTPRequest) (HTTPResponse, error)
}

// DefaultHTTPClientWrapper 使用 Go net/http 实现真实请求。
type DefaultHTTPClientWrapper struct{ Client *http.Client }

// NewDefaultHTTPClientWrapper 创建连接超时十秒的默认客户端。
func NewDefaultHTTPClientWrapper(client *http.Client) (*DefaultHTTPClientWrapper, error) {
	if client == nil {
		return nil, errors.New("HTTP 客户端不能为空")
	}
	return &DefaultHTTPClientWrapper{Client: client}, nil
}

// NewHTTPClient 创建带 30 秒超时的 HTTP 客户端。
func NewHTTPClient() *DefaultHTTPClientWrapper {
	return &DefaultHTTPClientWrapper{Client: &http.Client{Timeout: 30 * time.Second}}
}

// Send 发送 GET 请求并读取完整文本响应。
func (w *DefaultHTTPClientWrapper) Send(request HTTPRequest) (HTTPResponse, error) {
	if w == nil || w.Client == nil {
		return HTTPResponse{}, errors.New("HTTP 客户端未初始化")
	}
	httpRequest, err := http.NewRequest(http.MethodGet, request.URL, nil)
	if err != nil {
		return HTTPResponse{}, err
	}
	for key, value := range request.Headers {
		httpRequest.Header.Set(key, value)
	}
	response, err := w.Client.Do(httpRequest)
	if err != nil {
		return HTTPResponse{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return HTTPResponse{}, err
	}
	return HTTPResponse{StatusCode: response.StatusCode, Body: string(body)}, nil
}
