// Package transport 只做 HTTP 编解码与分发，不直接操作数据库或判断业务权限。
package transport

import (
	"errors"
	"net/http"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// 探针路径不属于 14 项正式目录，不承载业务数据或授权判定。
const (
	healthPath = "/healthz"
	readyPath  = "/readyz"
	probeAllow = "GET"
)

// Options 是唯一组合根注入的传输层选项，不含具体基础设施类型。
type Options struct {
	UseCases   *application.UseCases
	Authz      *application.AuthzTable
	Submission *application.SubmissionUseCases
	Catalog    CatalogOptions
	Scope      domain.Scope
	CallerRef  string
	FixedRefs  []string
}

// Handler 持有注入的应用用例与授权表，14 项目录在同一监听上按分面注册。
type Handler struct {
	useCases        *application.UseCases
	authz           *application.AuthzTable
	submission      *application.SubmissionUseCases
	catalog         CatalogOptions
	candidateEnable bool
	scope           domain.Scope
	callerRef       string
	fixedRefs       []string
}

// NewMux 构造唯一路由处理器并套用公共入口中间件；用例或规则表缺失即失败。
func NewMux(opts Options) (http.Handler, error) {
	if opts.UseCases == nil || opts.Authz == nil {
		return nil, errors.New("缺少应用用例或授权规则表")
	}
	if err := opts.Authz.Validate(); err != nil {
		return nil, err
	}
	if opts.Catalog.EvidencePhase == "" {
		opts.Catalog.EvidencePhase = placeholderPhase
	}
	return platform.WithTrace(&Handler{useCases: opts.UseCases, authz: opts.Authz,
		submission: opts.Submission, catalog: opts.Catalog,
		candidateEnable: opts.Catalog.CandidateEnable, scope: opts.Scope,
		callerRef: opts.CallerRef, fixedRefs: opts.FixedRefs}), nil
}

// ServeHTTP 只分发已注册的正式目录；未注册或候选未开启统一按 404001 失败关闭。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	kind, allow := h.resolve(r.URL.Path)
	switch kind {
	case routeProbe:
		h.serveProbe(w, r)
	case routeCreate:
		h.handleSubmissions(w, r)
	case routeReadSubmission:
		h.handleSubmissionByID(w, r)
	case routeParts:
		h.handleParts(w, r, allow)
	case routeCommitAccept:
		h.handleCommitAccept(w, r, allow)
	case routeOperationRead:
		h.handleOperationRead(w, r, allow)
	case routeFact:
		h.handleFact(w, r, allow)
	case routeListVersions:
		h.handleListVersions(w, r, allow)
	case routeGetVersion:
		h.handleGetVersion(w, r, allow)
	case routeGetArtifact:
		h.handleGetArtifact(w, r, allow)
	case routeHeadDecision:
		h.handleHeadDecision(w, r, allow)
	case routeTicket:
		h.handleTicket(w, r, allow)
	case routeContent:
		h.handleContent(w, r, allow)
	case routeCandidateClosure:
		h.handleCandidateClosure(w, r, allow)
	case routeCandidateHold:
		h.handleCandidateHold(w, r, allow)
	default:
		platform.WriteFault(w, specconst.New(specconst.NotFound))
	}
}

// serveProbe 只回答分面探针，不承载业务数据或授权判定。
func (h *Handler) serveProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		platform.WriteMethodNotAllowed(w, probeAllow)
		return
	}
	if r.URL.Path == healthPath {
		w.WriteHeader(http.StatusOK)
		return
	}
	if ready, _ := Readiness(h.useCases); !ready {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// Readiness 按分面返回最小依赖可用性；Engine 证据端不参与已接纳读链的放行。
func Readiness(useCases *application.UseCases) (bool, map[application.PortKind]bool) {
	facets := map[application.PortKind]bool{}
	required := []application.PortKind{
		application.PortDatabase, application.PortIdentity, application.PortTaskVisibility,
	}
	ready := true
	for _, kind := range required {
		available := useCases.PortAvailable(kind)
		facets[kind] = available
		if !available {
			ready = false
		}
	}
	facets[application.PortEngineProof] = useCases.PortAvailable(application.PortEngineProof)
	return ready, facets
}
