// 03–07 目录的 HTTP 编解码与分发；不读写数据库、不缓存证据、不判断业务权限。
package transport

import (
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

const (
	contentDigestHeader = "Content-Digest"
	partLimitBytes      = 8 << 20
	placeholderPhase    = "placeholder-phase"
)

// partData 只有 VERIFIED 才带已确认实际长度与摘要，其他段态不回显这两个字段。
type partData struct {
	UploadID  string  `json:"upload_id"`
	PartNo    int     `json:"part_no"`
	State     string  `json:"state"`
	SizeBytes *int64  `json:"size_bytes,omitempty"`
	Digest    *string `json:"digest,omitempty"`
}

// operationData 只回权威操作状态；proof 与 failure_code 互斥。
type operationData struct {
	OperationID  string  `json:"operation_id"`
	SubmissionID string  `json:"submission_id"`
	Status       string  `json:"status"`
	Proof        *string `json:"proof,omitempty"`
	FailureCode  *string `json:"failure_code,omitempty"`
}

// evidenceData 是 FACT 原事实或 ACCEPTANCE 限时完整性证据，均不授正文或恢复许可。
type evidenceData struct {
	EvidenceUse       string   `json:"evidence_use"`
	ProofRef          string   `json:"proof_ref,omitempty"`
	EvidenceRef       string   `json:"evidence_ref,omitempty"`
	VersionIDs        []string `json:"version_ids,omitempty"`
	RetentionRevision int64    `json:"retention_revision,omitempty"`
	CheckedAt         string   `json:"checked_at,omitempty"`
	ExpiresAt         string   `json:"expires_at,omitempty"`
}

// handleParts 处理 03 PUT 与 04 GET，共用原 upload_id + part_no 路径。
func (h *Handler) handleParts(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Parts == nil || !h.scope.Valid() {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	uploadID, partNo, ok := parsePartPath(r.URL.Path)
	if !ok {
		platform.WriteFault(w, specconst.New(specconst.NotFound))
		return
	}
	q := application.PartQuery{Scope: h.scope, UploadID: uploadID, PartNo: partNo}
	if r.Method == http.MethodGet {
		state, err := h.catalog.Parts.Read(r.Context(), q)
		writePartResult(w, state, err)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, partLimitBytes+1))
	if err != nil || len(body) > partLimitBytes {
		platform.WriteFault(w, specconst.New(specconst.InvalidFormat))
		return
	}
	state, err := h.catalog.Parts.Upload(r.Context(), q, r.Header.Get(specconst.HeaderContentType),
		r.ContentLength, r.Header.Get(contentDigestHeader), body)
	writePartResult(w, state, err)
}

func writePartResult(w http.ResponseWriter, state application.PartState, err error) {
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteOK(w, partData{UploadID: state.UploadID, PartNo: state.PartNo,
		State: state.State, SizeBytes: state.SizeBytes, Digest: state.Digest})
}

// parsePartPath 从 03／04 路径取原 upload_id 与固定段号，不按参数推断段键。
func parsePartPath(path string) (string, int, bool) {
	rest := strings.TrimPrefix(path, pathUploads)
	index := strings.Index(rest, suffixParts)
	if index <= 0 {
		return "", 0, false
	}
	number := strings.TrimPrefix(rest[index:], suffixParts)
	if number == "" || strings.Contains(number, "/") {
		return "", 0, false
	}
	partNo, err := strconv.Atoi(number)
	if err != nil || partNo < domain.ManifestFirstSlot {
		return "", 0, false
	}
	return rest[:index], partNo, true
}

// handleCommitAccept 处理 05 封存受理；202 只表示已受理，不生成证明。
func (h *Handler) handleCommitAccept(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Operations == nil || !h.scope.Valid() {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	id := partialID(r.URL.Path, submissionsPrefix, suffixCommitments)
	if id == "" || strings.Contains(strings.TrimPrefix(r.URL.Path, submissionsPrefix), "//") {
		platform.WriteFault(w, specconst.New(specconst.NotFound))
		return
	}
	// 05 可证入站锚点只有 Idempotency-Key=commit_key 与原批次路径，不解析自报业务事实。
	req := application.CommitRequest{Scope: h.scope, SubmissionID: id,
		CommitKey: r.Header.Get(idempotencyHeader)}
	receipt, err := h.catalog.Operations.Accept(r.Context(), req)
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteAccepted(w, pathOperations+receipt.OperationID,
		operationData{OperationID: receipt.OperationID, SubmissionID: receipt.SubmissionID,
			Status: receipt.Status})
}

// handleOperationRead 处理 06 原操作状态；未知不伪造 FAILED 或空证明。
func (h *Handler) handleOperationRead(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Operations == nil || !h.scope.Valid() {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	id := partialID(r.URL.Path, pathOperations, "")
	if id == "" {
		platform.WriteFault(w, specconst.New(specconst.NotFound))
		return
	}
	receipt, err := h.catalog.Operations.Read(r.Context(), h.scope, id)
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	data := operationData{OperationID: receipt.OperationID,
		SubmissionID: receipt.SubmissionID, Status: receipt.Status}
	if receipt.ProofRef != "" {
		data.Proof = &receipt.ProofRef
	}
	if receipt.FailureCode != "" {
		data.FailureCode = &receipt.FailureCode
	}
	platform.WriteOK(w, data)
}

// handleFact 处理 07 FACT／ACCEPTANCE 分层；越界不披露存在性。
func (h *Handler) handleFact(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Evidence == nil || !h.scope.Valid() {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	query := r.URL.Query()
	epoch, err := strconv.ParseInt(query.Get("epoch"), 10, 64)
	if err != nil {
		platform.WriteFault(w, specconst.New(specconst.InvalidFormat))
		return
	}
	c := application.FactCoordinates{Scope: h.scope, TaskID: query.Get("task_id"),
		AttemptID: query.Get("attempt_id"), SourceKind: query.Get("source_kind"),
		ExecutionID: query.Get("execution_id"), Epoch: epoch, Purpose: query.Get("purpose"),
		EvidenceUse: query.Get("evidence_use"), ProofRef: query.Get("proof_ref"),
		Phase: h.catalog.EvidencePhase}
	result, err := h.catalog.Evidence.Lookup(r.Context(), c)
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteOK(w, evidenceDataOf(result))
}

func evidenceDataOf(result application.EvidenceResult) evidenceData {
	return evidenceData{EvidenceUse: result.Use, ProofRef: result.ProofRef,
		EvidenceRef: result.EvidenceRef, VersionIDs: result.VersionIDs,
		RetentionRevision: result.RetentionRevision, CheckedAt: result.CheckedAt,
		ExpiresAt: result.ExpiresAt}
}

// serveUninjected 是尚未注入用例的正式目录分面：按 405 例外或 503003 失败关闭。
func (h *Handler) serveUninjected(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	platform.WriteFault(w, specconst.New(specconst.DependencyDown))
}

// requireMethod 按目录定义的 Allow 给出无正文 405，不新增错误码。
func requireMethod(w http.ResponseWriter, r *http.Request, allow string) bool {
	if !strings.Contains(allow, r.Method) {
		platform.WriteMethodNotAllowed(w, allow)
		return false
	}
	return true
}
