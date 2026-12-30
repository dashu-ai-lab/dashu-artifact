// Package specconst 集中声明六位错误码、安全描述与公共协议常量。
// 业务语义常量只允许在此定义，避免同一阈值散落在多个层次。
package specconst

import (
	"errors"
	"strconv"
)

// 已登记六位码；同步错误满足 floor(code/1000) 等于实际 HTTP 状态码。
const (
	InvalidFormat   = 400001
	Missing         = 400002
	Invalid         = 400003
	Unauthorized    = 401001
	Expired         = 401002
	Forbidden       = 403001
	NotFound        = 404001
	ConflictState   = 409001
	KeyMismatch     = 409002
	RateLimited     = 429001
	QuotaExhausted  = 429002
	Internal        = 500001
	BadUpstream     = 502001
	DatabaseDown    = 503001
	PolicyDown      = 503002
	DependencyDown  = 503003
	CapacityExhaust = 503004
	UpstreamTimeout = 504001
)

// 成功信封与状态等式常量；成功码不是错误码，不参与 405 例外。
const (
	SuccessCode    = 0
	SuccessMessage = "success"
	StatusDivisor  = 1000
)

// 公共请求与响应头名称，以及固定取值。
const (
	HeaderRequestID   = "X-Request-ID"
	HeaderCache       = "Cache-Control"
	HeaderChallenge   = "WWW-Authenticate"
	HeaderTrace       = "traceparent"
	HeaderAllow       = "Allow"
	HeaderLocation    = "Location"
	HeaderContentType = "Content-Type"
	CacheNoStore      = "no-store"
	JSONMediaType     = "application/json"
	BearerChallenge   = "Bearer"
)

// messages 是面向调用方的安全文案，不含栈信息、上游原文或凭据。
var messages = map[int]string{
	InvalidFormat: "请求格式或结构错误", Missing: "缺必填参数或请求头",
	Invalid: "参数值不合法", Unauthorized: "未提供有效凭据", Expired: "凭据已过期",
	Forbidden: "当前主体无操作权限", NotFound: "对象不存在或不可见",
	ConflictState: "对象状态不允许操作", KeyMismatch: "同一幂等键对应不同请求",
	RateLimited: "并发数达到限制", QuotaExhausted: "请求频率超限",
	Internal: "服务内部异常", BadUpstream: "上游响应不符合契约",
	DatabaseDown: "数据库不可用", PolicyDown: "身份或授权依赖不可用",
	DependencyDown: "必需依赖不可用", CapacityExhaust: "服务容量耗尽",
	UpstreamTimeout: "等待上游超时",
}

// Fault 是层间异常：已登记错误码、可安全展示描述与可诊断原因链。
type Fault struct {
	code    int
	message string
	cause   error
}

// New 返回已登记码对应的层间异常；未知码一律收敛为内部异常，不自造编号。
func New(code int) *Fault {
	text, ok := messages[code]
	if !ok {
		code = Internal
		text = messages[Internal]
	}
	return &Fault{code: code, message: text}
}

// Wrap 把上游原因收敛到已登记码并保留原因链；已有 Fault 复用其码与描述。
func Wrap(code int, cause error) *Fault {
	var existing *Fault
	if errors.As(cause, &existing) {
		return &Fault{code: existing.code, message: existing.message, cause: cause}
	}
	fault := New(code)
	fault.cause = cause
	return fault
}

// Error 同时给出错误码与错误描述，不把上游原文当作错误码。
func (f *Fault) Error() string {
	return strconv.Itoa(f.code) + " " + f.message
}

// Unwrap 暴露原因链，供结构化日志与排障定位，不用于对外响应。
func (f *Fault) Unwrap() error { return f.cause }

// Code 返回已登记六位码，客户端按此判断而不是解析文案。
func (f *Fault) Code() int { return f.code }

// Message 返回可安全展示的描述。
func (f *Fault) Message() string { return f.message }

// Status 由错误码推导同步 HTTP 状态，不另行改写状态。
func (f *Fault) Status() int { return f.code / StatusDivisor }
