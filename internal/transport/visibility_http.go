// 08–12 目录的 HTTP 编解码与分发；只读可证锚点，不缓存权限、不代理或落库正文。
package transport

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// versionData 是 AVI-02 可证的六个字段，不含隐藏总数、正文或对象定位。
type versionData struct {
	ID        string `json:"id"`
	VersionID string `json:"version_id"`
	Digest    string `json:"digest"`
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
	SizeBytes int64  `json:"size_bytes"`
}

type listData struct {
	Items      []versionData `json:"items"`
	NextCursor string        `json:"next_cursor,omitempty"`
}

// decisionBody 只解析 AVI-04 已证锚点；首次 expected_head_ref 明确为 null。
type decisionBody struct {
	DecisionRef       string  `json:"decision_ref"`
	ExpectedHeadRef   *string `json:"expected_head_ref"`
	NewHeadRef        string  `json:"new_head_ref"`
	AcceptedTaskID    string  `json:"accepted_task_id"`
	AcceptedAttemptID string  `json:"accepted_attempt_id"`
}

type decisionData struct {
	DecisionRef string `json:"decision_ref"`
	Status      string `json:"status"`
	HeadRef     string `json:"head_ref,omitempty"`
}

// ticketBody 只解析确切 Ref、摘要与唯一动作；主体／设备／项目由可信上下文给出。
type ticketBody struct {
	VersionID string `json:"version_id"`
	Digest    string `json:"digest"`
	Action    string `json:"action"`
}

// handleListVersions 处理 08 列表；limit 默认与上限由应用层固化。
func (h *Handler) handleListVersions(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Visibility == nil || !h.scope.Valid() || h.callerRef == "" {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	taskID := partialID(r.URL.Path, pathTasks, suffixArtifacts)
	if taskID == "" {
		platform.WriteFault(w, specconst.New(specconst.NotFound))
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			platform.WriteFault(w, specconst.New(specconst.InvalidFormat))
			return
		}
		limit = value
	}
	result, err := h.catalog.Visibility.List(r.Context(), application.ListQuery{
		Scope: h.scope, SubjectRef: h.callerRef,
		PermissionRevision: h.catalog.PermissionRevision,
		Cursor:             r.URL.Query().Get("cursor"), Limit: limit})
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	items := make([]versionData, 0, len(result.Items))
	for _, item := range result.Items {
		items = append(items, versionDataOf(item))
	}
	platform.WriteOK(w, listData{Items: items, NextCursor: result.NextCursor})
}

// handleGetVersion 处理 09 确切版本；不以当前 head 或运行详情替代。
func (h *Handler) handleGetVersion(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Visibility == nil {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	artifactID, versionID, ok := parseVersionPath(r.URL.Path)
	if !ok {
		platform.WriteFault(w, specconst.New(specconst.NotFound))
		return
	}
	version, err := h.catalog.Visibility.Version(r.Context(), h.scope, h.callerRef,
		artifactID, versionID)
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteOK(w, versionDataOf(version))
}

// handleGetArtifact 处理 10 当前获准 head 元数据；无获准 head 不挑版本。
func (h *Handler) handleGetArtifact(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Visibility == nil {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	artifactID := partialID(r.URL.Path, pathArtifacts, "")
	if artifactID == "" {
		platform.WriteFault(w, specconst.New(specconst.NotFound))
		return
	}
	version, err := h.catalog.Visibility.Artifact(r.Context(), h.scope, h.callerRef, artifactID)
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteOK(w, versionDataOf(version))
}

// handleHeadDecision 处理 11 原决定 CAS；冲突与同键异参由应用层分流。
func (h *Handler) handleHeadDecision(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.HeadDecision == nil {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	var body decisionBody
	if err := json.NewDecoder(io.LimitReader(r.Body,
		domain.ManifestBodyLimitBytes)).Decode(&body); err != nil {
		platform.WriteFault(w, specconst.New(specconst.InvalidFormat))
		return
	}
	receipt, err := h.catalog.HeadDecision.Decide(r.Context(), application.DecisionRequest{
		Scope: h.scope, CallerRef: h.callerRef, DecisionRef: body.DecisionRef,
		IdempotencyKey:  r.Header.Get(idempotencyHeader),
		ExpectedHeadRef: body.ExpectedHeadRef, NewHeadRef: body.NewHeadRef,
		AcceptedTaskID: body.AcceptedTaskID, AcceptedAttemptID: body.AcceptedAttemptID})
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteOK(w, decisionData{DecisionRef: receipt.DecisionRef,
		Status: receipt.Status, HeadRef: receipt.HeadRef})
}

// handleTicket 处理 12 票据签发；公开 Ticket 只回三字段。
func (h *Handler) handleTicket(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Ticket == nil {
		platform.WriteFault(w, specconst.New(specconst.DependencyDown))
		return
	}
	var body ticketBody
	if err := json.NewDecoder(io.LimitReader(r.Body,
		domain.ManifestBodyLimitBytes)).Decode(&body); err != nil {
		platform.WriteFault(w, specconst.New(specconst.InvalidFormat))
		return
	}
	receipt, err := h.catalog.Ticket.Issue(r.Context(), application.TicketRequest{
		Scope: h.scope, IdempotencyKey: r.Header.Get(idempotencyHeader),
		VersionID: body.VersionID, Digest: body.Digest, Action: body.Action,
		SubjectRef: h.callerRef, DeviceRef: h.catalog.DeviceRef,
		ProjectRef: h.catalog.ProjectRef})
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteOK(w, receipt)
}

// parseVersionPath 从 09 路径取确切成果标识与版本标识，不用当前 head 替代。
func parseVersionPath(path string) (string, string, bool) {
	rest := strings.TrimPrefix(path, pathArtifacts)
	index := strings.Index(rest, suffixVersions)
	if index <= 0 || strings.Contains(rest[:index], "/") {
		return "", "", false
	}
	versionID := strings.TrimPrefix(rest[index:], suffixVersions)
	if versionID == "" || strings.Contains(versionID, "/") {
		return "", "", false
	}
	return rest[:index], versionID, true
}

func versionDataOf(version application.VersionSummary) versionData {
	return versionData{ID: version.ID, VersionID: version.VersionID,
		Digest: version.Digest, Name: version.Name, MediaType: version.MediaType,
		SizeBytes: version.SizeBytes}
}
