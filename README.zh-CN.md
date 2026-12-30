<p align="center">
  <img src="assets/logo.svg" width="112" height="112" alt="ClientCore 标识">
</p>

<h1 align="center">ClientCore</h1>

<p align="center">
  面向 Go SDK 客户端的 JSON HTTP 基座，<br>
  提供可组合的中间件、鉴权和 OpenTelemetry 追踪能力。
</p>

<p align="center">
  <a href="https://github.com/Benjamin142857/clientcore/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/Benjamin142857/clientcore/ci.yml?label=CI&amp;logo=githubactions&amp;logoColor=white" alt="CI 状态"></a>
  <a href="https://pkg.go.dev/github.com/Benjamin142857/clientcore"><img src="https://pkg.go.dev/badge/github.com/Benjamin142857/clientcore.svg" alt="Go Reference"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.26.9%2B-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.26.9 或更新版本"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-087F8C" alt="MIT 许可证"></a>
</p>

<p align="center">
  <a href="README.md">English</a> | <strong>简体中文</strong>
</p>

<p align="center">
  <a href="https://pkg.go.dev/github.com/Benjamin142857/clientcore">API 文档</a> ·
  <a href="example/">运行示例</a> · <a href="CHANGELOG.md">版本变化</a> ·
  <a href="CONTRIBUTING.md">参与贡献</a> · <a href="SECURITY.md">安全说明</a> · <a href="LICENSE">MIT 许可证</a>
</p>

## 项目状态

`v1.0.0` 已于 2026-12-29（09:34 UTC）正式发布：[GitHub Release 与 tag](https://github.com/Benjamin142857/clientcore/releases/tag/v1.0.0)
指向提交 [`ffc282b`](https://github.com/Benjamin142857/clientcore/commit/ffc282b06c8dcbf4d4c99d7e4d206fc195482513)。
`v1.1.0` 版本说明已整理在 [CHANGELOG](CHANGELOG.md)（`1.1.0 - 2026-12-30`），`v1.1.0` tag 与 GitHub Release 在发布提交后单独创建。
`v1.1.0` 对 `v1.0.0` 保持源码向后兼容（旧状态码中间件拼写作为 `Deprecated` 别名保留）；之后的改动见 [Unreleased](CHANGELOG.md#unreleased)，下游接入请在 `go.mod` 中固定具体标签或提交。

## 适用场景

下游 SDK 可以嵌入或组合 `ClientCore`，复用请求构造、JSON 编解码、query 编码、
响应限制、错误分类、鉴权和调用链追踪；服务专用的端点、模型、业务错误及凭证获取流程
由下游 SDK 或宿主应用负责。

- 提供 GET、HEAD、POST、PUT、PATCH、DELETE、OPTIONS、TRACE 便捷方法。
- 使用 `go-querystring` 的 `url` 标签编码结构体查询参数。
- 支持客户端默认配置与单次调用配置，在进入中间件前校验。
- JSON 请求体、有限响应读取和可重复访问的响应缓存。
- context 取消、网络超时和兼容 `errors.Is` 的错误分类。
- 可选状态码校验、Basic/Bearer/API Key 鉴权及 OTel 客户端 Span。
- 无需真实账号即可本地运行的鉴权与追踪示例。

## 环境要求与安装

当前模块声明要求 **Go 1.26.9 或更新版本**，这只是模块最低要求，并不建议停留在旧补丁版本，
实际使用应选择已包含最新安全修复的 Go 工具链，项目未声明兼容更早的 Go 版本。

```sh
go get github.com/Benjamin142857/clientcore
```

示例位于独立模块 `example/`：开发阶段可在仓库根目录执行 `go -C example run ./auth`，或在 `example/` 目录执行 `go run ./auth`。下游项目应在 `go.mod` 中固定可获取、已审查的版本或提交。

## 快速开始

以下完整程序会自行启动本地接口服务，在应用模块中安装 ClientCore 后，可用 `go run .` 运行。

```go
package main

import (
    "context"
    "fmt"
    "io"
    "log"
    "net/http"
    "net/http/httptest"
    "time"

    "github.com/Benjamin142857/clientcore"
    "github.com/Benjamin142857/clientcore/middleware"
)

func main() {
    server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "application/json")
        _, _ = io.WriteString(w, `{"message":"hello"}`)
    }))
    defer server.Close()

    status, err := middleware.NewStandardHttpStatusCodeMiddleware()
    if err != nil {
        log.Fatal(err)
    }
    client, err := clientcore.NewClientCore(
        clientcore.WithTimeout(5*time.Second),
        clientcore.WithHttpMiddlewares("status", status),
    )
    if err != nil {
        log.Fatal(err)
    }

    query := struct {
        Page int `url:"page,omitempty"`
    }{Page: 1}
    var result struct {
        Message string `json:"message"`
    }
    ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
    defer cancel()
    if err := client.HttpGet(ctx, server.URL, query, &result); err != nil {
        log.Fatal(err)
    }
    fmt.Println(result.Message)
}
```

必须通过 `NewClientCore` 初始化，nil 或零值客户端调用返回 `ErrInvalidConfig`。
构造后的客户端可并发共享，前提是中间件和鉴权处理器也并发安全，客户端选项只在构造阶段应用。

## 请求与配置

### HTTP 方法

所有便捷方法最终调用：

```go
func (c *ClientCore) HttpSend(
    ctx context.Context, method, url string,
    query, req, rsp interface{}, options ...config.ClientConfigOption,
) error
```

| 方法 | 响应目标之前的参数 |
| --- | --- |
| `HttpGet`、`HttpHead`、`HttpDelete`、`HttpOptions`、`HttpTrace` | query 结构体或结构体指针 |
| `HttpPost`、`HttpPut`、`HttpPatch` | 待 JSON 编码的请求值 |
| `HttpSend` | 分开的 query 与请求体参数 |

查询字段使用 `url` 标签，底层编码器支持 `omitempty`、切片和 `url:"-"` 等约定。
编码后的键覆盖 URL 中同名参数，其余参数保留，此接口不接受任意 query map。
非 nil 请求值统一按 `encoding/json` 编码，字符串和字节切片也遵循 JSON 规则，不作为原始 Body 发送。

### 默认配置与单次覆盖

单次调用选项从 `github.com/Benjamin142857/clientcore/config` 导入，下文代码片段用于应用函数内部。

```go
err := client.HttpGet(ctx, endpoint, query, &result,
    config.WithTimeout(2*time.Second),
    config.WithMaxResponseBodySize(2<<20),
    config.WithHeader(map[string]string{"X-Request-ID": "request-123"}),
)
```

| 配置 | 客户端选项 | 单次调用选项 | 默认值 / 零值 |
| --- | --- | --- | --- |
| 超时 | `clientcore.WithTimeout` | `config.WithTimeout` | 10 秒 / 禁用 |
| 响应体上限 | `clientcore.WithMaxResponseBodySize` | `config.WithMaxResponseBodySize` | 10 MiB / 不限制 |
| 请求头 | `clientcore.WithHeader` | `config.WithHeader` | 无 / nil 清空整组配置 |

拒绝负数超时和上限、nil 选项、nil 或 typed nil 中间件、重复中间件 ID，以及忽略大小写后重复的 Header 名。
即使 `X-Key` 和 `x-key` 对应值相同，也属于配置冲突。

客户端超时覆盖 HTTP 执行（包含默认重定向）和网络响应体读取，不包含编码、内存解码、
中间件、凭证获取、Body 脱敏及同步追踪回调，context 中更早的截止时间仍约束网络 IO。

### Header 与 Host

Header map 在选项应用时复制，客户端默认 Header 在每次调用时另行复制。
单次 `WithHeader` **替换整个默认集合，不做合并**，因此仅用它设置请求 ID 时，也会去掉默认配置中的鉴权头，
需要自行包含这些字段或使用鉴权中间件。

带请求体时先设置 `Content-Type: application/json`，随后配置可以覆盖，中间件也可以再次覆盖，
不自动设置 `Accept`。配置中的 `Host` 忽略大小写映射到 `Request.Host`，空值回退至 URL 主机名，
它控制 HTTP Host/HTTP2 authority，不改变连接地址或 TLS SNI。

`Content-Length`、`Transfer-Encoding`、`Trailer` 沿用 Go 专用字段语义，普通 Header 不会自动映射过去。
修改 Content-Type/Content-Encoding 不会切换 JSON 编码器或自动压缩请求体，修改 Accept 不会选择其他响应解码器。
显式设置 `Accept-Encoding: gzip` 后，Go 不再为该请求自动解压 gzip，基座也不会额外解压，
可通过 `identity` 请求不压缩的响应。

### 响应与缓存

传入指针以接收 JSON；响应目标为 nil 时跳过解码，但仍读取、限制并关闭 Body。
HEAD、204、205 同样跳过解码，其他意外空响应在要求 JSON 解码时返回错误。

`GetHttpRspBody(rsp, limit)` 用于检查响应：

- 首次读取后关闭原始 Body 一次，缓存读取内容及错误。
- 上限按实际读取字节计算，包括默认 Transport 自动解压后的内容。
- 超限返回允许范围内的前缀及匹配 `ErrHttpResponseBodyTooLarge` 的错误，刚好达到上限不算超限，额外探读一字节确认。
- 正数 limit 同时限制缓存命中时的返回副本，不缩小缓存，也不丢失原读取错误。
- 0 表示返回全部保留的缓存，或在首次读取时不限量，不能补回首次受限读取时丢弃的剩余数据。
- 返回值与缓存独立，重复调用会重置缓存读取位置，缓存 Body 的 Close 直接返回 nil，同一响应必须顺序访问。
- 负数 limit 在消费、关闭、替换或重置 Body 前返回配置错误。
- 替换 Body 会丢弃原缓存，此后首个读取者建立新的缓存和上限，已经被其他代码消费的原始流不可恢复。

请求侧对应的检查函数是 `GetHttpReqBody(req, limit)`，同样返回 `([]byte, error)`：
超限时返回允许范围内的前缀并包装独立的 `ErrHttpRequestBodyTooLarge`（与响应超限区分，同属 `ErrClientCoreError`），负数 `limit` 在触碰 `req.Body` 前返回 `ErrInvalidConfig`，`0` 表示不限量。
与 `GetHttpRspBody` 不同，它不会截断或在 `req.Body` 上建立缓存：有 `GetBody` 时读取并关闭独立副本，否则把已读字节接回非重放流，保证完整发送流与 `Close` 行为不变。

## 中间件

```go
type HttpMiddleware interface {
    BeforeRequest(req *http.Request) error
    AfterDecode(req *http.Request, rsp *http.Response, err error) error
}
```

通过 `WithHttpMiddlewares` 和唯一 ID 注册，**越晚注册，BeforeRequest 越早执行**，
执行成功的前置钩子注册逆序运行的后置钩子：

```text
注册：status -> auth -> trace
前置：trace -> auth -> status -> HTTP -> 读取 -> 解码
后置：status -> auth -> trace
```

钩子收到非 nil 请求，上下文只从 `req.Context()` 获取，基于它派生后通过
`*req = *req.WithContext(ctx)` 向后传递。即使后续阶段失败或 context 已取消，也会运行对应的
AfterDecode，此时 rsp 可能为 nil。自身 BeforeRequest 失败的中间件必须自行清理资源，
它的 AfterDecode 不会注册。后置钩子可以替换或清除错误，不处理时应原样返回传入错误。

### 状态码校验

```go
status, err := middleware.NewStandardHttpStatusCodeMiddleware(
    middleware.WithStatusSuccessCodes(200, 201, 204),
    middleware.WithStatusBodyPreviewSize(8<<10),
)
```

注册前处理 err。自 `v1.1.0` 起主名使用完整 `Code` 拼写（类型、构造函数与 Option 类型），`v1.0.0` 的 `Coe` 旧拼写作为 `Deprecated` 别名保留，`v1.0.0` 代码无需修改即可编译。默认接受 200–299，响应预览默认 4 KiB，
该中间件不会自动安装。`WithStatusSuccessCodes()` 恢复全部 2xx，预览大小 0 恢复默认值，
构造时拒绝 nil 选项及负数大小，多个同类选项以后者为准。

非成功状态返回 `middleware.HttpStatusError`，包含 StatusCode、克隆后的 Header、有限 Body、
BodyTruncated 与 Cause。核心原有读取、解码、大小错误仍可分类，预览自身超限只标截断，
不会新增调用超限失败，其他读取错误仍保留，成功状态不会清除原调用错误。

### 鉴权

创建处理器、包装为中间件、检查构造错误后，再注册 auth：

```go
auth, err := middleware.NewStandardHttpAuthMiddleware(
    &middleware.BearerAuthenticator{Token: token},
)
```

| 处理器 | 配置 |
| --- | --- |
| `BasicAuthenticator` | Username、Password，用户名不能包含 `:` |
| `BearerAuthenticator` | 不带 `Bearer ` 前缀的 Token，使用 RFC 6750 token 语法 |
| `APIKeyAuthenticator` | Name、Key、Location（`APIKeyInHeader` 或 `APIKeyInQuery`） |
| `DynamicBearerAuthenticator` | `TokenProvider func(context.Context) (string, error)` |
| `AuthenticatorFunc` | 将 `func(*http.Request) error` 适配为处理器 |
| `CompositeAuthenticator` | 通过 `NewCompositeAuthenticator(handlers...)` 创建 |

结构体处理器使用指针接收 Authorize。中间件/组合构造器拒绝 nil 和 typed nil 处理器，
处理器自身配置在 Authorize 时校验，内置校验错误不包含凭证值。
API Key Header 模式不支持 Host 和传输专用字段，同名鉴权字段覆盖而不是追加，内置处理器不消费请求体。

```go
handler, err := middleware.NewCompositeAuthenticator(
    &middleware.DynamicBearerAuthenticator{
        TokenProvider: func(ctx context.Context) (string, error) {
            return credentials.AccessToken(ctx) // 接入自己的凭证来源
        },
    },
    &middleware.APIKeyAuthenticator{
        Name: "X-API-Key", Key: apiKey, Location: middleware.APIKeyInHeader,
    },
)
```

provider 负责 token 获取、缓存、过期及刷新，必须支持并发并响应 context 取消，可在这里适配成熟 OAuth 库，
基座不实现 OAuth 流程或缓存，来源错误原样保留。
组合处理器按传入顺序执行，首错停止，后者覆盖同名字段，失败不回滚已经完成的修改，
共享期间不得并发修改处理器字段。

自定义处理器实现 `Authorize(req *http.Request) error`，需要检查请求体时使用可用的 GetBody，
关闭副本且不消费实际发送流；如需在其他修改请求的中间件之后鉴权，应先注册 auth。

### OpenTelemetry 追踪

```go
tracing, err := middleware.NewStandardHttpOtelTraceMiddleware(
    middleware.WithOtelTracerProvider(provider),
    middleware.WithOtelTracerName("example.com/my-sdk"),
)
```

宿主应用传入或全局配置 OTel TracerProvider、采样器、SpanProcessor 和 Exporter，并负责 flush/shutdown。
库中间件只使用 OTel API，模块中 SDK/Exporter 依赖用于测试与示例，不由中间件初始化，
没有 SDK 时，默认 API 不记录或导出 Span。

每次 SDK 操作创建一个 CLIENT 子 Span，有有效父级时继承 Trace ID 并创建新 Span ID，
没有父级时由 SDK 创建根 Trace。默认注入 W3C TraceContext，入站服务须自行提取上下文，
`WithOtelPropagator` 支持自定义或组合传播器，Baggage 需显式启用。
Tracer 名称标识埋点来源 scope，不是 service.name 或操作 Span 名，空值使用中间件包路径。

最后注册 trace，让它最先开始、最后结束，覆盖后续钩子、HTTP、响应读取及解码，不覆盖更早的配置和编码。
清理时恢复父 Span，同时保留后续派生的 context 值和取消状态。
默认属性不包含 URL 路径/query、请求头、Body 或原始错误文本，错误事件只使用分类信息。
平台 SDK 同步实现的操作可能阻塞，除非有意创建多层 Span，否则应避免重复自动埋点。

受控 debug 可选配置：

```go
capture := middleware.OtelBodyCapture{
    Request: true, Response: true, MaxBytes: 32<<10,
    Redact: redactBody, // func(context.Context, []byte) ([]byte, error)
}
// 将 middleware.WithOtelBodyCapture(capture) 传入追踪构造函数。
```

两个开关默认关闭，MaxBytes=0 表示**请求和响应各 32 KiB**。
脱敏前后均限长，输入可能不是完整 JSON，脱敏失败省略内容，不回退到原文，回调必须并发安全且不 panic。
采集使用请求 GetBody 副本和核心响应缓存，不改变调用结果；读取失败标记 truncated 与 capture_error，
纯预览超限只标截断。自定义属性前缀为 `clientcore.http.request.body.*` 和
`clientcore.http.response.body.*`，包含 content、truncated、capture_error，Exporter 还可能施加额外限制。
没有默认自动脱敏，开启采集后追踪数据可能包含敏感信息。

### 调试输出

`middleware.StandardHttpDebugMiddleware` 是面向本地调试的可选中间件，按阶段向标准输出打印格式化的独立日志块：

```go
debug, err := middleware.NewStandardHttpDebugMiddleware(
    middleware.WithDebugBodyPreviewSize(8<<10), // 可选；0 使用默认 4 KiB
)
// 检查 err 后通过 clientcore.WithHttpMiddlewares("debug", debug) 注册。
```

- `BeforeRequest` 打印 Method、URL、Proto、非空的 `req.Host`、排序后的 Header 及通过 `GetHttpReqBody` 读取的限长 Body 字符串，不消费或截断实际发送的请求体。
- `AfterDecode` 打印 Status、耗时、排序后的 Header、通过 `GetHttpRspBody` 取得的限长副本，以及非 nil 时的 `Error` 行。
  它**始终原样返回 `err`**：预览超限或调试读取失败只标注在输出里，不影响调用结果，也不破坏供后续使用的响应缓存。
- 默认值：写入 `os.Stdout`（打印时解析，支持重定向），每个 Body 最多预览 **4 KiB**（`DefaultHttpDebugBodyPreviewSize`）。
  `WithDebugWriter` 可重定向输出（拒绝 nil/typed nil）；`WithDebugBodyPreviewSize(0)` 恢复默认，负数构造失败。
  nil 选项及未初始化（nil/零值）实例调用 `BeforeRequest` 返回 `ErrInvalidConfig`（其 `AfterDecode` 仍原样返回 `err`）。
- 内部用互斥锁保证并发请求的单块日志不交叉。**输出不做自动脱敏**：Authorization/API Key、query 凭证和 Body 原文都会打印，仅限受控本地调试开启。

顺序建议：把 `debug` **最先注册**（在其他 `WithHttpMiddlewares` 之前），它的 `BeforeRequest` 最后执行，看到的是最接近实际发送的请求（包含其他前置钩子添加的头），`AfterDecode` 最先执行，拿到未被其他后置钩子包装的错误；最后注册则会像 trace 一样包裹其他中间件。

## 错误处理

使用 `errors.Is` 分类、`errors.As` 获取状态详情，例如在调用后：

```go
if errors.Is(err, clientcore.ErrHttpTimeout) {
    // 网络超时，底层 deadline/net 错误仍在错误链中。
}
if errors.Is(err, clientcore.ErrHttpResponseBodyTooLarge) {
    // 核心只保留了允许范围内的响应前缀。
}
var statusErr *middleware.HttpStatusError
if errors.As(err, &statusErr) {
    fmt.Println(statusErr.StatusCode, statusErr.BodyTruncated)
}
```

| 分类 | 含义 |
| --- | --- |
| `ErrClientCoreError` | 框架错误公共根 |
| `ErrInvalidConfig` | 初始化或调用配置无效 |
| `ErrHttpEncodeRequestError`、`ErrHttpEncodeQueryError` | 编码失败 |
| `ErrHttpNewRequestError`、`ErrHttpDoRequestError` | 请求创建/执行失败 |
| `ErrHttpReadResponseError`、`ErrHttpDecodeResponseError` | 响应读取/JSON 解码失败 |
| `ErrHttpTimeout` | 附加的网络超时标识 |
| `ErrHttpResponseBodyTooLarge` | 响应或返回视图超出字节上限 |
| `ErrHttpRequestBodyTooLarge` | `GetHttpReqBody` 读取请求体超出字节上限 |
| `ErrHttpResponseIsNil` | 缺少响应 |
| `ErrMiddleWareError` | 中间件失败，保留当前公开拼写 |
| `middleware.ErrHttpStatus` | HTTP 状态码不在成功集合 |

同一个错误可能匹配多个分类，主动 `context.Canceled` 不属于超时，原始网络/provider 错误和状态预览
可能含敏感信息，记录日志前应选择性处理。

## 可运行示例

```sh
go -C example run ./auth
go -C example run ./auth -mode composite
go -C example run ./trace
go -C example run ./trace -body
go -C example run ./trace -exporter otlp
```

示例位于独立 Go module `example/`（通过 `replace` 指向本地源码），其 Exporter 依赖不会进入库使用者的依赖图；
上面命令在仓库根目录执行即可（也可进入 `example/` 后执行 `go run ./auth` / `go run ./trace`）。

[鉴权示例](example/auth/README.md) 覆盖八种模式；
[追踪示例](example/trace/README.md) 演示父/客户端/服务端 Span、脱敏及 stdout、OTLP/HTTP 上报。
只有 OTLP 模式需要外部 Collector 和相应环境配置，其余使用本地演示服务。

## 功能边界与安全

- 本项目是 JSON SDK 基座，不是原始流式 HTTP 客户端，不提供 SDK 自动重试、multipart/表单编码、下载 API、BeforeDecode 或 CONNECT 便捷入口。
- 每次调用创建 http.Client，共享 Go 默认 Transport，因此仍有连接池复用，不暴露 Client/Transport 注入。
- 保留默认自动重定向，中间件/鉴权按一次 SDK 操作执行，不按每次跳转执行，不重新生成签名；
  跨主机跳转时 Go 可能过滤 Authorization，但仍可能转发自定义 API Key Header，带凭证时应使用可信端点及重定向目标。
- 真实凭证使用 HTTPS，query 密钥可能进入 URL、日志和网络错误。
- `StandardHttpDebugMiddleware` 会向 stdout 原样打印 URL、Header 和 Body（不脱敏），涉及凭证或用户数据的生产环境不要开启。
- 用户中间件属于受信任代码，负责自己的同步与资源清理。

## 开发与版本管理

```sh
go build ./...
go test -count=1 ./...
go vet ./...
go test -race -count=1 ./...
```

测试覆盖 context 逆序收尾、响应上限/缓存/错误、共享鉴权、OTel 导出、校验证书的本地 TLS＋HTTP/2、
307/308 重放以及自定义传播器/Baggage。CI 配置覆盖 Linux 和 Windows，本地结果不保证所有代理或厂商组合，
格式及测试文件归属见 [CONTRIBUTING.md](CONTRIBUTING.md)。

版本变化使用 [CHANGELOG.md](CHANGELOG.md) 按 Keep a Changelog 分类维护，标签遵循 Semantic Versioning，
1.0 之后破坏公开 API 的调整需要新主版本，补充文档本身不会创建 release 或标签。

## 许可证与标识

代码、文档和原创 [SVG Logo](assets/logo.svg) 使用 [MIT 许可证](LICENSE)。
青色 C 与深色核心表达可复用的客户端基座，相反方向的珊瑚色路径表示请求与响应流，
SVG 不依赖外部字体、脚本或追踪资源。
