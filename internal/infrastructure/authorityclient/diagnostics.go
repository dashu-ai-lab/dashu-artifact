package authorityclient

import (
	"encoding/json"
	"io"
)

// Diagnostic 是结构化诊断日志的固定字段集合，不接受自由文本或任意键值。
// 不记录票据 URL、访问地址、正文、token、密钥、完整密文或供应商原始报文。
type Diagnostic struct {
	RequestID string `json:"request_id"`
	TraceID   string `json:"trace_id"`
	SpanID    string `json:"span_id"`
	Status    string `json:"status"`
	Code      int    `json:"code"`
	ElapsedMs int64  `json:"elapsed_ms"`
}

// LogStep 输出单行有界诊断记录；字段固定，追踪元数据不参与授权或幂等。
func LogStep(w io.Writer, record Diagnostic) error {
	return json.NewEncoder(w).Encode(record)
}
