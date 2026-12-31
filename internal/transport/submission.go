// 01–02 目录的 HTTP 编解码与分发：只回显可证锚点，不直接读写数据库或判断业务权限。
package transport

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// 目录路径与 Allow 取值严格按成果 API 分册接口目录；Location 只指向 02 的原批次路径。
const (
	submissionsPath   = "/internal/v1/artifact-submissions"
	submissionsPrefix = submissionsPath + "/"
	createAllow       = "POST"
	readAllow         = "GET"
	idempotencyHeader = "Idempotency-Key"
)

// submissionBody 只解析分册可证的锚点，不定义额外入站字段或必填性。
type submissionBody struct {
	ManifestDigest string `json:"manifest_digest"`
	Items          []struct {
		Slot int `json:"slot"`
	} `json:"items"`
}

// submissionData 是 ASA-03 可证的成功 data 字段，uploads 只回显锁定段计划。
type submissionData struct {
	SubmissionID   string                   `json:"submission_id"`
	SubmissionKey  string                   `json:"submission_key"`
	ManifestDigest string                   `json:"manifest_digest"`
	State          string                   `json:"state"`
	Uploads        []application.UploadPlan `json:"uploads"`
}

// handleSubmissions 处理 01 创建受理；正文超限与 slot 不连续在受理／预占前拒绝。
func (h *Handler) handleSubmissions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		platform.WriteMethodNotAllowed(w, createAllow)
		return
	}
	if h.submission == nil || !h.scope.Valid() || h.callerRef == "" {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, int64(domain.ManifestBodyLimitBytes)+1))
	if err != nil {
		platform.WriteFault(w, specconst.New(specconst.InvalidFormat))
		return
	}
	if len(body) > domain.ManifestBodyLimitBytes {
		platform.WriteFault(w, specconst.New(specconst.Invalid))
		return
	}
	var decoded submissionBody
	if err = json.Unmarshal(body, &decoded); err != nil {
		platform.WriteFault(w, specconst.New(specconst.InvalidFormat))
		return
	}
	slots := make([]int, 0, len(decoded.Items))
	for _, item := range decoded.Items {
		slots = append(slots, item.Slot)
	}
	key := r.Header.Get(idempotencyHeader)
	bound, err := bindRequestDigest(r.URL.Path, key, string(body),
		decoded.ManifestDigest, h.fixedRefs)
	if err != nil {
		platform.WriteFault(w, specconst.New(specconst.Invalid))
		return
	}
	in := application.SubmissionInput{Scope: h.scope, CallerRef: h.callerRef,
		SubmissionKey: key, ManifestDigest: decoded.ManifestDigest,
		RequestDigest: bound, BodyBytes: len(body), Slots: slots}
	receipt, err := h.submission.Reserve(r.Context(), in)
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteCreated(w, submissionsPrefix+receipt.SubmissionID, submissionDataOf(receipt))
}

// handleSubmissionByID 处理 02 原批次读回；不按时间挑版本、不推断可见性。
func (h *Handler) handleSubmissionByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		platform.WriteMethodNotAllowed(w, readAllow)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, submissionsPrefix)
	if id == "" || strings.Contains(id, "/") {
		platform.WriteFault(w, specconst.New(specconst.NotFound))
		return
	}
	if h.submission == nil || !h.scope.Valid() {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	receipt, err := h.submission.Get(r.Context(), h.scope, id)
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteOK(w, submissionDataOf(receipt))
}

// bindRequestDigest 复用领域层请求摘要分工；动态凭据、时钟与追踪头不进入绑定类型。
func bindRequestDigest(path, key, body, manifestDigest string,
	fixedRefs []string) (string, error) {
	return domain.RequestDigest(domain.RequestBinding{
		OperationDomain: domain.KeyDomainSubmission, Path: path, Key: key,
		ManifestDigest: manifestDigest, FixedRefs: fixedRefs, NormalizedBody: body})
}

// submissionDataOf 把窄端口回执收敛为 ASA-03 的可证 data，不夹带桶名／路径／秘密。
func submissionDataOf(receipt application.SubmissionReceipt) submissionData {
	return submissionData{SubmissionID: receipt.SubmissionID,
		SubmissionKey: receipt.SubmissionKey, ManifestDigest: receipt.ManifestDigest,
		State: receipt.State, Uploads: receipt.Uploads}
}
