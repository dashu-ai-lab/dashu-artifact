// 3 个默认关闭私有候选的 HTTP 分面；只在显式开关下解析，仍逐动作验权。
package transport

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// 候选动作只放待签发占位值，不硬编码责任域受众／动作实际值。
const (
	candidateActionClose   = "placeholder-close-action"
	candidateActionAcquire = "placeholder-acquire-action"
	candidateActionGet     = "placeholder-get-action"
)

type closureBody struct {
	AcceptanceID string `json:"acceptance_id"`
	Trigger      string `json:"trigger"`
}

type candidateData struct {
	AcceptanceID string `json:"acceptance_id"`
	Released     bool   `json:"released"`
	State        string `json:"state,omitempty"`
}

type candidateFactData struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// handleCandidateClosure 是 W1 止写／关闭查证候选；默认不解析为可达目录。
func (h *Handler) handleCandidateClosure(w http.ResponseWriter, r *http.Request,
	allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Candidate == nil {
		serveCandidateUninjected(w, r, allow)
		return
	}
	var body closureBody
	if err := json.NewDecoder(io.LimitReader(r.Body,
		domain.ManifestBodyLimitBytes)).Decode(&body); err != nil {
		platform.WriteFault(w, specconst.New(specconst.InvalidFormat))
		return
	}
	release, err := h.catalog.Candidate.CloseOriginalWrite(r.Context(),
		body.AcceptanceID, body.Trigger)
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteOK(w, candidateData{AcceptanceID: release.AcceptanceID,
		Released: release.Released, State: release.State})
}

// handleCandidateHold 是 A0 保护申请／查询候选；同一 acceptance_id 为唯一幂等锚点。
func (h *Handler) handleCandidateHold(w http.ResponseWriter, r *http.Request,
	allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	if h.catalog.Candidate == nil {
		serveCandidateUninjected(w, r, allow)
		return
	}
	acceptanceID := partialID(r.URL.Path, pathAcceptanceHold, "")
	if acceptanceID == "" {
		platform.WriteFault(w, specconst.New(specconst.NotFound))
		return
	}
	action := candidateActionGet
	if r.Method == http.MethodPut {
		action = candidateActionAcquire
	}
	fact, err := h.catalog.Candidate.Hold(r.Context(), acceptanceID, action)
	if err != nil {
		platform.WriteFault(w, err)
		return
	}
	platform.WriteOK(w, candidateFactData{Kind: fact.Kind, Detail: fact.Detail})
}

// serveCandidateUninjected 是候选已开启但未注入用例时的失败关闭。
func serveCandidateUninjected(w http.ResponseWriter, r *http.Request, allow string) {
	if !requireMethod(w, r, allow) {
		return
	}
	platform.WriteFault(w, specconst.New(specconst.DependencyDown))
}
