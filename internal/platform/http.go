// Package platform 提供宿主的公共传输底座：三字段信封、带码异常映射与请求号。
// 业务规则不在此包实现；外部协议语义只转换成应用层可判定的已登记错误码。
package platform

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// Envelope 是接口规范 §2.1 固定的三字段响应；失败时 data 必须显式为 null。
type Envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

// Fault 是层间异常的别名，各层不重复声明错误类型。
type Fault = specconst.Fault

// FaultOf 从 error 提取已登记错误码；未知原因收敛为内部异常并保留原因链。
func FaultOf(err error) *Fault {
	var fault *Fault
	if errors.As(err, &fault) && fault != nil {
		return fault
	}
	return specconst.Wrap(specconst.Internal, err)
}

// WriteOK 输出 200 成功信封与公共响应头。
func WriteOK(w http.ResponseWriter, data any) {
	write(w, http.StatusOK, specconst.SuccessCode, specconst.SuccessMessage, data)
}

// WriteCreated 输出 201 受理信封；Location 指向原批次，不代表提交成功。
func WriteCreated(w http.ResponseWriter, location string, data any) {
	w.Header().Set(specconst.HeaderLocation, location)
	write(w, http.StatusCreated, specconst.SuccessCode, specconst.SuccessMessage, data)
}

// WriteAccepted 输出 202 受理信封；只证明受理，不生成证明或读取许可。
func WriteAccepted(w http.ResponseWriter, location string, data any) {
	w.Header().Set(specconst.HeaderLocation, location)
	write(w, http.StatusAccepted, specconst.SuccessCode, specconst.SuccessMessage, data)
}

// WriteFault 输出失败信封：状态由错误码推导，同时带错误码与可安全展示描述。
func WriteFault(w http.ResponseWriter, err error) {
	fault := FaultOf(err)
	if fault.Status() == http.StatusUnauthorized {
		w.Header().Set(specconst.HeaderChallenge, specconst.BearerChallenge)
	}
	write(w, fault.Status(), fault.Code(), fault.Message(), nil)
}

// write 统一写入 JSON 信封，失败响应不得只给文案或把状态改写为 200。
func write(w http.ResponseWriter, status, code int, text string, data any) {
	if status >= http.StatusBadRequest && (code == specconst.SuccessCode || text == "") {
		fault := specconst.New(specconst.Internal)
		status, code, text = fault.Status(), fault.Code(), fault.Message()
	}
	w.Header().Set(specconst.HeaderContentType, specconst.JSONMediaType)
	w.Header().Set(specconst.HeaderCache, specconst.CacheNoStore)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Envelope{Code: code, Message: text, Data: data})
}

// WriteMethodNotAllowed 返回无正文 405，带 Allow、请求号与 no-store；不加错误码。
func WriteMethodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set(specconst.HeaderAllow, allow)
	w.Header().Set(specconst.HeaderCache, specconst.CacheNoStore)
	w.WriteHeader(http.StatusMethodNotAllowed)
}
