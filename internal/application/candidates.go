// ACT-08／AHA-06 的候选分面：显式开关之外不注册，逐动作验权，只回本域可证事实或 503003。
// 释放只接受经 A14 查得的权威持久决定，不以 TTL、根任务状态或 Engine 状态推断。
package application

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var (
	errCandidateShape  = errors.New("候选动作、原验收锚点或围栏不成立")
	errNoCandidateFact = errors.New("本域无可证候选事实，按 503003 失败关闭")
)

// 候选分面与 F01–F07 缺口分支标识；全部只由显式开关注册，不计 14 项目录。
const (
	CandidateWorkflowClosure = "WORKFLOW_CLOSURE"
	CandidateAcceptanceHold  = "ACCEPTANCE_HOLD"
	CandidateA4Evidence      = "A4_EVIDENCE"

	GapDebug        = "F01_DEBUG"
	GapLocal        = "F02_LOCAL"
	GapMultiFile    = "F03_MULTI_FILE"
	GapObjectBranch = "F04_OBJECT_BRANCH"
	GapBackground   = "F05_BACKGROUND"
	GapReadContract = "F06_READ_CONTRACT"
	GapProfileShape = "F07_PROFILE_SHAPE"
)

// A14 权威持久决定状态；PENDING／UNKNOWN／错误／到期都不释放。
const (
	DecisionAcceptedState       = "ACCEPTED"
	DecisionClosedWithoutAccept = "CLOSED_WITHOUT_ACCEPTANCE"
	DecisionPendingState        = "PENDING"
	DecisionUnknownState        = "UNKNOWN"
	DecisionSourceA14           = "A14"
)

// 释放触发来源；只有 A14 权威决定事实允许释放。
const (
	TriggerA14Decision     = "A14_DECISION"
	TriggerTicketTTL       = "TICKET_TTL"
	TriggerRootTaskState   = "ROOT_TASK_STATE"
	TriggerEngineSucceeded = "ENGINE_SUCCEEDED"
	TriggerTimeout         = "TIMEOUT"
)

// CandidateDecision 是同一 acceptance_id 的权威持久决定事实。
type CandidateDecision struct {
	AcceptanceID string
	State        string
	Source       string
}

// CandidateFact 只回本域可证事实；Known 为 false 时不得推断或伪造明细。
type CandidateFact struct {
	Kind   string
	Known  bool
	Detail string
}

// CandidateRelease 是清理关闸与保护申请共用的串行裁决结果。
type CandidateRelease struct {
	AcceptanceID string
	Released     bool
	State        string
}

// CandidatePort 分离逐动作验权、A14 决定查询与本域可证事实读取。
type CandidatePort interface {
	Authorize(ctx context.Context, action string) error
	Decision(ctx context.Context, acceptanceID string) (CandidateDecision, error)
	Fact(ctx context.Context, kind string) (CandidateFact, error)
}

// CandidateUseCases 保持候选默认阻断；不签发责任域受众／动作实际值。
type CandidateUseCases struct{ port CandidatePort }

func NewCandidateUseCases(port CandidatePort) (*CandidateUseCases, error) {
	if port == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errCandidateShape)
	}
	return &CandidateUseCases{port: port}, nil
}

// CloseOriginalWrite 是 W1 止写／关闭查证，只按同一 acceptance_id 的 A14 决定释放。
func (u *CandidateUseCases) CloseOriginalWrite(ctx context.Context,
	acceptanceID, trigger string) (CandidateRelease, error) {
	if acceptanceID == "" || trigger == "" {
		return CandidateRelease{}, specconst.Wrap(specconst.Invalid, errCandidateShape)
	}
	if err := u.port.Authorize(ctx, CandidateWorkflowClosure); err != nil {
		return CandidateRelease{}, catalogFault(err)
	}
	if trigger != TriggerA14Decision {
		return CandidateRelease{AcceptanceID: acceptanceID}, nil
	}
	decision, err := u.port.Decision(ctx, acceptanceID)
	if err != nil {
		return CandidateRelease{}, catalogFault(err)
	}
	return releaseOf(acceptanceID, decision), nil
}

// Hold 是 A0 保护申请／查询；只回本域可证事实，否则 503003。
func (u *CandidateUseCases) Hold(ctx context.Context,
	acceptanceID, action string) (CandidateFact, error) {
	if acceptanceID == "" || action == "" {
		return CandidateFact{}, specconst.Wrap(specconst.Invalid, errCandidateShape)
	}
	if err := u.port.Authorize(ctx, action); err != nil {
		return CandidateFact{}, catalogFault(err)
	}
	return u.knownFact(ctx, CandidateAcceptanceHold)
}

// A4Evidence 是私有动作证据分面；错绑或缺证按 503003 失败关闭。
func (u *CandidateUseCases) A4Evidence(ctx context.Context,
	action string) (CandidateFact, error) {
	if action == "" {
		return CandidateFact{}, specconst.Wrap(specconst.Invalid, errCandidateShape)
	}
	if err := u.port.Authorize(ctx, action); err != nil {
		return CandidateFact{}, catalogFault(err)
	}
	return u.knownFact(ctx, CandidateA4Evidence)
}

// Gap 只受理 F01–F07 已登记缺口分支，不把未冻结形状升为基线。
func (u *CandidateUseCases) Gap(ctx context.Context, kind string) (CandidateFact, error) {
	if !validGap(kind) {
		return CandidateFact{}, specconst.Wrap(specconst.NotFound, errCandidateShape)
	}
	if err := u.port.Authorize(ctx, kind); err != nil {
		return CandidateFact{}, catalogFault(err)
	}
	return u.knownFact(ctx, kind)
}

// knownFact 把未知、错配或未确证结果统一收敛为 503003。
func (u *CandidateUseCases) knownFact(ctx context.Context,
	kind string) (CandidateFact, error) {
	fact, err := u.port.Fact(ctx, kind)
	if err != nil {
		return CandidateFact{}, catalogFault(err)
	}
	if !fact.Known || fact.Kind != kind {
		return CandidateFact{}, specconst.Wrap(specconst.DependencyDown, errNoCandidateFact)
	}
	return fact, nil
}

// releaseOf 只认 ACCEPTED 或 CLOSED_WITHOUT_ACCEPTANCE 的权威持久决定。
func releaseOf(acceptanceID string, decision CandidateDecision) CandidateRelease {
	release := CandidateRelease{AcceptanceID: acceptanceID, State: decision.State}
	if decision.AcceptanceID != acceptanceID || decision.Source != DecisionSourceA14 {
		return release
	}
	release.Released = decision.State == DecisionAcceptedState ||
		decision.State == DecisionClosedWithoutAccept
	return release
}

// validGap 只认 F01–F07 七个缺口标识。
func validGap(kind string) bool {
	switch kind {
	case GapDebug, GapLocal, GapMultiFile, GapObjectBranch, GapBackground,
		GapReadContract, GapProfileShape:
		return true
	default:
		return false
	}
}
