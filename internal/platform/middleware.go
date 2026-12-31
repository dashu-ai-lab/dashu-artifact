package platform

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"regexp"
	"strings"

	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// 请求号与 W3C Trace Context 的入站校验边界；只用于关联与重建，不参与授权或幂等。
const (
	requestIDMinLength = 8
	requestIDMaxLength = 128
	traceIDBytes       = 16
	spanIDBytes        = 8
	traceVersion       = "00"
	traceFlags         = "00"
)

var (
	requestIDPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	traceParentPattern = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-([0-9a-f]{2})$`)
)

// traceFacts 是一次入口请求的有界关联信息，供结构化日志使用。
type traceFacts struct {
	requestID  string
	traceID    string
	spanID     string
	traceFlags string
}

type traceKey struct{}

// TraceOf 从上下文取关联信息；未经过入口中间件时返回零值。
func TraceOf(ctx context.Context) (string, string, string) {
	facts, ok := ctx.Value(traceKey{}).(traceFacts)
	if !ok {
		return "", "", ""
	}
	return facts.requestID, facts.traceID, facts.spanID
}

// WithTrace 是不可信边界的入口中间件：请求号与追踪上下文一律重建。
func WithTrace(next http.Handler) http.Handler { return withTrace(next, false) }

// WithTrustedTrace 只供已完成 mTLS 与受众核验的可信内部跳点接续上下文。
func WithTrustedTrace(next http.Handler) http.Handler { return withTrace(next, true) }

// withTrace 补齐 X-Request-ID、no-store 与 traceparent，并把关联信息放入上下文。
func withTrace(next http.Handler, trusted bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		facts := resolveTrace(r, trusted)
		w.Header().Set(specconst.HeaderRequestID, facts.requestID)
		w.Header().Set(specconst.HeaderCache, specconst.CacheNoStore)
		w.Header().Set(specconst.HeaderTrace, joinTraceParent(facts))
		ctx := context.WithValue(r.Context(), traceKey{}, facts)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// resolveTrace 按可信边界决定透传或重建；重复、非法请求号一律新生成。
func resolveTrace(r *http.Request, trusted bool) traceFacts {
	values := r.Header.Values(specconst.HeaderRequestID)
	requestID := ""
	if trusted && len(values) == 1 && validRequestID(values[0]) {
		requestID = values[0]
	}
	if requestID == "" {
		requestID = "req_" + randomHex(traceIDBytes)
	}
	traceID, flags := randomHex(traceIDBytes), traceFlags
	if trusted {
		if match := traceParentPattern.FindStringSubmatch(r.Header.Get(specconst.HeaderTrace)); match != nil {
			traceID, flags = match[1], match[3]
		}
	}
	return traceFacts{
		requestID: requestID, traceID: traceID,
		spanID: randomHex(spanIDBytes), traceFlags: flags,
	}
}

// validRequestID 校验入站关联号长度与字符集，避免把可推断业务信息的串外传。
func validRequestID(value string) bool {
	return len(value) >= requestIDMinLength && len(value) <= requestIDMaxLength &&
		requestIDPattern.MatchString(value)
}

// randomHex 用密码学随机源生成不透明关联号，不承载任何业务坐标。
func randomHex(size int) string {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return strings.Repeat("0", size*2)
	}
	return hex.EncodeToString(buf)
}

// joinTraceParent 组装 W3C traceparent；每个受控跳点建立独立 Span。
func joinTraceParent(facts traceFacts) string {
	return strings.Join([]string{traceVersion, facts.traceID, facts.spanID, facts.traceFlags}, "-")
}
