// 14 项正式目录与 3 个默认关闭私有候选的路径解析；方法／路径严格按成果 API 分册接口目录。
// 控制面 /api/v2 与 121 项公开基线不在此注册；候选默认不解析为可达目录。
package transport

import (
	"strings"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
)

// 目录路径前缀；Location 只由已登记的 02/06 路径组合，不另定格式。
const (
	pathUploads        = "/internal/v1/artifact-uploads/"
	pathOperations     = "/internal/v1/artifact-operations/"
	pathFact           = "/internal/v1/artifact-commitments"
	pathTasks          = "/internal/v1/tasks/"
	pathArtifacts      = "/internal/v1/artifacts/"
	pathAccess         = "/api/v1/artifact-access/"
	pathClosure        = "/internal/v1/artifact-write-closures"
	pathAcceptanceHold = "/internal/v1/artifact-acceptance-holds/"
	suffixParts        = "/parts/"
	suffixCommitments  = "/commitments"
	suffixArtifacts    = "/artifacts"
	suffixVersions     = "/versions/"
	suffixHeadDecision = "/head-decisions"
	suffixTickets      = "/access-tickets"
	suffixContent      = "/content"
	allowGetPut        = "GET, PUT"
	allowGetHead       = "GET, HEAD"
)

type routeKind int

const (
	routeNone routeKind = iota
	routeProbe
	routeCreate
	routeReadSubmission
	routeParts
	routeCommitAccept
	routeOperationRead
	routeFact
	routeListVersions
	routeGetVersion
	routeGetArtifact
	routeHeadDecision
	routeTicket
	routeContent
	routeCandidateClosure
	routeCandidateHold
)

// CatalogOptions 是已注入的可证目录分面；未注入用例的目录按失败关闭处理，不伪造数据。
// 候选开关默认 false，受众／动作实际值只留在占位配置，不在路由层硬编码。
type CatalogOptions struct {
	Parts              *application.PartUseCases
	Operations         *application.OperationUseCases
	Evidence           *application.EvidenceUseCases
	Visibility         *application.VisibilityUseCases
	HeadDecision       *application.HeadDecisionUseCases
	Ticket             *application.TicketUseCases
	Content            *application.ContentAccessUseCases
	ContentBytes       application.ContentBytesPort
	Candidate          *application.CandidateUseCases
	ContentBinding     application.ContentBinding
	EvidencePhase      string
	PermissionRevision string
	DeviceRef          string
	ProjectRef         string
	DecisionCaller     string
	CandidateEnable    bool
}

// resolve 返回目录种类与目录定义的 Allow 值；候选未开启时保持不可达。
func (h *Handler) resolve(path string) (routeKind, string) {
	switch {
	case path == healthPath || path == readyPath:
		return routeProbe, probeAllow
	case path == submissionsPath:
		return routeCreate, createAllow
	case strings.HasSuffix(path, suffixCommitments) &&
		strings.HasPrefix(path, submissionsPrefix):
		return routeCommitAccept, createAllow
	case strings.HasPrefix(path, submissionsPrefix):
		return routeReadSubmission, readAllow
	case strings.HasPrefix(path, pathUploads) && strings.Contains(path, suffixParts):
		return routeParts, allowGetPut
	case strings.HasPrefix(path, pathOperations):
		return routeOperationRead, readAllow
	case path == pathFact:
		return routeFact, readAllow
	case strings.HasPrefix(path, pathTasks) && strings.HasSuffix(path, suffixArtifacts):
		return routeListVersions, readAllow
	case strings.HasPrefix(path, pathArtifacts) && strings.Contains(path, suffixVersions):
		return routeGetVersion, readAllow
	case strings.HasPrefix(path, pathArtifacts) && strings.HasSuffix(path, suffixHeadDecision):
		return routeHeadDecision, createAllow
	case strings.HasPrefix(path, pathArtifacts) && strings.HasSuffix(path, suffixTickets):
		return routeTicket, createAllow
	case strings.HasPrefix(path, pathArtifacts):
		return routeGetArtifact, readAllow
	case strings.HasPrefix(path, pathAccess) && strings.HasSuffix(path, suffixContent):
		return routeContent, allowGetHead
	case h.candidateEnable && path == pathClosure:
		return routeCandidateClosure, createAllow
	case h.candidateEnable && strings.HasPrefix(path, pathAcceptanceHold):
		return routeCandidateHold, allowGetPut
	default:
		return routeNone, ""
	}
}

// partialID 取路径尾段；含额外斜杠的非法路径返回空串，按 404001 失败关闭。
func partialID(path, prefix, suffix string) string {
	value := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	if value == "" || strings.Contains(value, "/") {
		return ""
	}
	return value
}
