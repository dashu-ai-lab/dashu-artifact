// 13／14 受管内容入口的 HTTP 编解码；逐次验权后流式发送，不代理或落库正文。
package transport

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var errContentChunk = errors.New("受管内容侧返回片段长度不符")

// contentHeaders 是逐次验权后可证的内容头，不含 Location、对象定位或票据 URL。
const (
	headerContentLength = "Content-Length"
	headerContentRange  = "Content-Range"
	headerETag          = "ETag"
	headerDisposition   = "Content-Disposition"
	conditionalIfRange  = "If-Range"
	conditionalIfMatch  = "If-Match"
	conditionalIfNone   = "If-None-Match"
)

// handleContent 处理 GET／HEAD／单 Range；验权前错误用三字段信封，流式错误按传输契约中断。
func (h *Handler) handleContent(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Content == nil || h.catalog.ContentBytes == nil {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	ticketID := partialID(r.URL.Path, pathAccess, suffixContent)
	if ticketID == "" {
		platform.WriteFault(w, specconst.New(specconst.NotFound))
		return
	}
	binding := h.catalog.ContentBinding
	req := application.ContentAccessRequest{Scope: h.scope, TicketID: ticketID,
		SessionRef: binding.SessionRef, DeviceRef: h.catalog.DeviceRef,
		VersionID: binding.VersionID, Digest: binding.Digest, Method: r.Method,
		RangeHeader: r.Header.Get("Range"), Conditional: hasConditionalHeader(r)}
	plan, err := h.catalog.Content.Open(r.Context(), req)
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	writeContentHeaders(w, plan)
	w.WriteHeader(plan.Status)
	if plan.Head {
		return
	}
	record, err := h.catalog.Content.Stream(r.Context(), req, plan,
		func(start, length int64) error {
			return h.sendContentChunk(w, r, ticketID, binding.VersionID, start, length)
		})
	if err != nil {
		logContentFault(r, err, record)
	}
}

// sendContentChunk 只按确切版本与所需范围取字节，不做路径推断或重定向。
func (h *Handler) sendContentChunk(w http.ResponseWriter, r *http.Request,
	ticketID, versionID string, start, length int64) error {
	data, err := h.catalog.ContentBytes.Read(r.Context(), ticketID, versionID, start, length)
	if err != nil {
		return err
	}
	if int64(len(data)) != length {
		return errContentChunk
	}
	_, err = w.Write(data)
	return err
}

// writeContentHeaders 固定强 ETag、实际长度、安全媒体类型、受控附件名与 no-store。
func writeContentHeaders(w http.ResponseWriter, plan application.ContentPlan) {
	w.Header().Set(specconst.HeaderContentType, plan.MediaType)
	w.Header().Set(headerContentLength, strconv.FormatInt(plan.ContentLength, 10))
	w.Header().Set(headerETag, plan.ETag)
	w.Header().Set(headerDisposition, `attachment; filename="`+plan.AttachmentName+`"`)
	w.Header().Set(specconst.HeaderCache, specconst.CacheNoStore)
	if plan.ContentRange != "" {
		w.Header().Set(headerContentRange, plan.ContentRange)
	}
}

// hasConditionalHeader 登记条件请求的待联签例外，不擅自改写 HTTP 状态或编号。
func hasConditionalHeader(r *http.Request) bool {
	return r.Header.Get(conditionalIfRange) != "" || r.Header.Get(conditionalIfMatch) != "" ||
		r.Header.Get(conditionalIfNone) != ""
}

// logContentFault 只记录请求号、追踪号、登记错误码与已交付量，不含 URL／票据／正文／凭据。
func logContentFault(r *http.Request, err error, record application.StreamRecord) {
	requestID, traceID, spanID := platform.TraceOf(r.Context())
	log.Printf("content_stream_stopped request_id=%s trace_id=%s span_id=%s code=%d delivered=%d",
		requestID, traceID, spanID, platform.FaultOf(err).Code(), record.DeliveredBytes)
}
