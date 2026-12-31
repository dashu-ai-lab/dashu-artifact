// ACT-05／ACT-06／ACT-07 的用例边界：不含 epoch 的原坐标围栏、原键查证与既成事实。
// 本包不改写 epoch、不按时间挑版本、不重发模型／MCP／工具动作、不把取消当作撤回提交。
package application

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var (
	errFenceShape  = errors.New("原坐标围栏或纪元事实不成立")
	errOldEpoch    = errors.New("旧纪元未安全关闭或无在途写结清")
	errRecoveryKey = errors.New("恢复查证缺原键或原坐标")
)

// 围栏与恢复结论的具名状态，不与提交／操作状态轴合并。
const (
	FenceOpen     = "OPEN"
	FenceAccepted = "ACCEPTED"
	FenceClosed   = "CLOSED"
	FenceRecovery = "RECOVERY"

	RecoveryCommitted = "COMMITTED"
	RecoveryUnknown   = "UNKNOWN"
	RecoveryMismatch  = "MISMATCH"
	RecoveryRequired  = "RECOVERY_REQUIRED"
)

// FenceCoordinates 是 uk_execution_fence_coords 的不含 epoch 原坐标锚点。
type FenceCoordinates struct {
	Scope      domain.Scope
	TaskID     string
	AttemptID  string
	SourceKind string
	Purpose    string
	SourceExec string
}

// FenceObservation 是权威围栏只读事实；epoch 只由恢复决定推进，不由请求改写。
type FenceObservation struct {
	FenceID            string
	Epoch              int64
	State              string
	OldEpochClosed     bool
	RecoveryAuthorized bool
	NoInFlightWriter   bool
}

// Admission 是可接纳正式批次的唯一结果；不产生第二份批次。
type Admission struct {
	FenceID      string
	Epoch        int64
	SubmissionID string
}

// RecoveryQuery 只含原键／原私有对象键锚点，不含新键或新执行动作。
type RecoveryQuery struct {
	Scope            domain.Scope
	SubmissionKey    string
	CommitKey        string
	OperationID      string
	ProofRef         string
	PrivateObjectKey string
}

// RecoveryOutcome 是主库只读查证结论，不授正文、发布或员工可读。
type RecoveryOutcome struct {
	State            string
	ProofRef         string
	VersionIDs       []string
	HeadRef          string
	Epoch            int64
	KeepOriginalHold bool
	Published        bool
	EmployeeReadable bool
	SelectedByTime   bool
}

// HeadOutcome 只反映独立 head 决定 CAS 的结果，不按提交时间挑版本。
type HeadOutcome struct {
	HeadRef        string
	SelectedByTime bool
}

// FencePort 是围栏、原键查证、取消与 head 决定的权威窄端口。
type FencePort interface {
	Read(ctx context.Context, c FenceCoordinates) (FenceObservation, error)
	Admit(ctx context.Context, c FenceCoordinates, epoch int64) (Admission, error)
	Recover(ctx context.Context, q RecoveryQuery) (RecoveryOutcome, error)
	Cancel(ctx context.Context, q RecoveryQuery) (RecoveryOutcome, error)
	Head(ctx context.Context, scope domain.Scope, artifactID string) (HeadOutcome, error)
}

// EpochFenceUseCases 以可信服务身份与原坐标判围栏，不接受自报 epoch 覆盖。
type EpochFenceUseCases struct{ port FencePort }

func NewEpochFenceUseCases(port FencePort) (*EpochFenceUseCases, error) {
	if port == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errFenceShape)
	}
	return &EpochFenceUseCases{port: port}, nil
}

// Admit 复核原坐标、纪元与旧纪元关闭事实后才允许一份可接纳正式批次。
func (u *EpochFenceUseCases) Admit(ctx context.Context, c FenceCoordinates,
	epoch int64) (Admission, error) {
	if err := validFenceCoordinates(c, epoch); err != nil {
		return Admission{}, err
	}
	state, err := u.port.Read(ctx, c)
	if err != nil {
		return Admission{}, catalogFault(err)
	}
	if !validFenceState(state) || state.Epoch != epoch {
		return Admission{}, specconst.Wrap(specconst.ConflictState, errFenceShape)
	}
	if !eligibleAdmission(state) {
		return Admission{}, specconst.Wrap(specconst.ConflictState, errOldEpoch)
	}
	admission, err := u.port.Admit(ctx, c, state.Epoch)
	if err != nil {
		return Admission{}, catalogFault(err)
	}
	if admission.FenceID != state.FenceID || admission.Epoch != state.Epoch ||
		admission.SubmissionID == "" {
		return Admission{}, specconst.Wrap(specconst.DependencyDown, errFenceShape)
	}
	return admission, nil
}

// Recover 只按原键查证；未知或错配保留原键与 hold，不创建替代成果或重发动作。
func (u *EpochFenceUseCases) Recover(ctx context.Context,
	q RecoveryQuery) (RecoveryOutcome, error) {
	if err := validRecoveryQuery(q); err != nil {
		return RecoveryOutcome{}, err
	}
	outcome, err := u.port.Recover(ctx, q)
	if err != nil {
		return RecoveryOutcome{}, catalogFault(err)
	}
	return recoveryFact(outcome), nil
}

// Cancel 不改写 COMMITTED 既成事实，也不发布或列为员工可读。
func (u *EpochFenceUseCases) Cancel(ctx context.Context,
	q RecoveryQuery) (RecoveryOutcome, error) {
	if err := validRecoveryQuery(q); err != nil {
		return RecoveryOutcome{}, err
	}
	outcome, err := u.port.Cancel(ctx, q)
	if err != nil {
		return RecoveryOutcome{}, catalogFault(err)
	}
	outcome = recoveryFact(outcome)
	if outcome.State == RecoveryCommitted {
		outcome.Published, outcome.EmployeeReadable = false, false
	}
	return outcome, nil
}

// Head 只回独立决定的 head；无获准 head 时保持为空，不按时间挑版本。
func (u *EpochFenceUseCases) Head(ctx context.Context, scope domain.Scope,
	artifactID string) (HeadOutcome, error) {
	if !scope.Valid() || artifactID == "" {
		return HeadOutcome{}, specconst.Wrap(specconst.Invalid, errFenceShape)
	}
	outcome, err := u.port.Head(ctx, scope, artifactID)
	if err != nil {
		return HeadOutcome{}, catalogFault(err)
	}
	if outcome.SelectedByTime {
		return HeadOutcome{}, nil
	}
	return outcome, nil
}

// eligibleAdmission 复核旧纪元安全关闭、恢复决定授权与在途写结清。
func eligibleAdmission(state FenceObservation) bool {
	if !state.NoInFlightWriter {
		return false
	}
	if state.Epoch == 1 && state.State == FenceOpen {
		return true
	}
	return state.State == FenceClosed && state.OldEpochClosed && state.RecoveryAuthorized
}

// validFenceCoordinates 复核可信作用域、六坐标与纪元下界。
func validFenceCoordinates(c FenceCoordinates, epoch int64) error {
	if !c.Scope.Valid() || c.TaskID == "" || c.AttemptID == "" || c.SourceKind == "" ||
		c.Purpose == "" || c.SourceExec == "" || epoch < 1 {
		return specconst.Wrap(specconst.Invalid, errFenceShape)
	}
	return nil
}

// validFenceState 只认四条围栏状态与权威围栏标识。
func validFenceState(state FenceObservation) bool {
	if state.FenceID == "" || state.Epoch < 1 {
		return false
	}
	switch state.State {
	case FenceOpen, FenceAccepted, FenceClosed, FenceRecovery:
		return true
	default:
		return false
	}
}

// validRecoveryQuery 要求至少一个原锚点，拒绝换键重建。
func validRecoveryQuery(q RecoveryQuery) error {
	if !q.Scope.Valid() || (q.SubmissionKey == "" && q.CommitKey == "" &&
		q.OperationID == "" && q.ProofRef == "" && q.PrivateObjectKey == "") {
		return specconst.Wrap(specconst.Invalid, errRecoveryKey)
	}
	return nil
}

// recoveryFact 只在 COMMITTED 且证明齐备时回确切 Ref 集，其余状态一律不附证明。
func recoveryFact(outcome RecoveryOutcome) RecoveryOutcome {
	switch outcome.State {
	case RecoveryCommitted:
		if outcome.ProofRef == "" {
			outcome.State = RecoveryRequired
		}
	case RecoveryUnknown, RecoveryMismatch, RecoveryRequired:
		outcome.KeepOriginalHold = true
	default:
		outcome.State = RecoveryRequired
		outcome.KeepOriginalHold = true
	}
	if outcome.State != RecoveryCommitted {
		outcome.ProofRef, outcome.VersionIDs = "", nil
		outcome.KeepOriginalHold = true
	}
	outcome.HeadRef, outcome.SelectedByTime = "", false
	outcome.Published, outcome.EmployeeReadable = false, false
	return outcome
}
