// 创建受理与批次读回的用例边界：只登记目录与分册可证锚点，不自造报文字段或必填性。
// 本包不访问 SQL、网络协议或适配器；原键重放语义由窄端口按权威结果查证。
package application

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// ASCII 上界只用于原幂等键字符集复核，不是业务阈值。
const (
	asciiUpperBound = 127
)

var (
	errSubmissionPortMissing = errors.New("创建受理窄端口未注入")
	errSubmissionIncomplete  = errors.New("受理输入的可证锚点不完整")
	errKeyFormat             = errors.New("原幂等键不是 16–128 ASCII")
	errSlotSequence          = errors.New("清单 slot 不从 1 连续升序")
	errBodyTooLarge          = errors.New("清单 Body 超过已确认字节上限")
	errKeyNotDerived         = errors.New("非原 LP(x) 派生键或原执行坐标不合法")
	errBindingChanged        = errors.New("同执行换身份或换键试图产生第二份正式批次")
)

// SubmissionInput 是受理边界的可证输入；动态凭据、时钟与追踪头不进入摘要。
type SubmissionInput struct {
	Scope          domain.Scope
	CallerRef      string
	SubmissionKey  string
	ManifestDigest string
	RequestDigest  string
	BodyBytes      int
	Slots          []int
	Coordinates    domain.SubmissionCoordinates
	EmployeeRef    string
	HolderRef      string
	ProjectRef     string
}

// ExecutionBinding 是原键域已登记的可信绑定；换身份不得复用同一执行。
type ExecutionBinding struct {
	Exists        bool
	SubmissionKey string
	EmployeeRef   string
	HolderRef     string
	ProjectRef    string
}

// ExecutionBindingPort 按原执行坐标只读查证已登记的原键与可信绑定。
type ExecutionBindingPort interface {
	BindingOf(ctx context.Context, coords domain.SubmissionCoordinates) (ExecutionBinding, error)
}

// UploadPlan 只回显锁定的固定段计划锚点，不含桶名、对象路径或厂商秘密。
type UploadPlan struct {
	Slot              int    `json:"slot"`
	UploadID          string `json:"upload_id"`
	PartNo            int    `json:"part_no"`
	ExpectedSizeBytes int64  `json:"expected_size_bytes"`
}

// SubmissionReceipt 是原受理回执的可证字段；Created 只用于区分首次与原重放。
type SubmissionReceipt struct {
	SubmissionID   string
	SubmissionKey  string
	ManifestDigest string
	State          string
	Uploads        []UploadPlan
	Created        bool
}

// SubmissionPort 是受理／读回的窄端口；同键异参由端口按权威结果以 409002 拒绝。
type SubmissionPort interface {
	Reserve(ctx context.Context, in SubmissionInput) (SubmissionReceipt, error)
	Get(ctx context.Context, scope domain.Scope, submissionID string) (SubmissionReceipt, error)
}

// SubmissionUseCases 只持一个窄端口，不构造连接或第二组合根。
type SubmissionUseCases struct {
	port     SubmissionPort
	bindings ExecutionBindingPort
}

// NewSubmissionUseCases 构造函数注入窄端口与可选的原键域查证分面；缺端口按 503003 失败关闭。
func NewSubmissionUseCases(port SubmissionPort,
	bindings ...ExecutionBindingPort) (*SubmissionUseCases, error) {
	if port == nil || len(bindings) > 1 {
		return nil, specconst.Wrap(specconst.DependencyDown, errSubmissionPortMissing)
	}
	useCases := &SubmissionUseCases{port: port}
	if len(bindings) == 1 && bindings[0] != nil {
		useCases.bindings = bindings[0]
	}
	return useCases, nil
}

// Reserve 先复核可证输入与受理前边界，再交由窄端口按原键查证权威回执。
func (u *SubmissionUseCases) Reserve(ctx context.Context,
	in SubmissionInput) (SubmissionReceipt, error) {
	if err := ValidateSubmissionInput(in); err != nil {
		return SubmissionReceipt{}, err
	}
	if err := u.verifyBinding(ctx, in); err != nil {
		return SubmissionReceipt{}, err
	}
	receipt, err := u.port.Reserve(ctx, in)
	if err != nil {
		return SubmissionReceipt{}, submissionFault(err)
	}
	return receipt, nil
}

// Get 只按可信作用域与确切批次标识读回原批次，不推断可见性或 head。
func (u *SubmissionUseCases) Get(ctx context.Context, scope domain.Scope,
	submissionID string) (SubmissionReceipt, error) {
	if !scope.Valid() || submissionID == "" {
		return SubmissionReceipt{}, specconst.Wrap(specconst.Invalid, errSubmissionIncomplete)
	}
	receipt, err := u.port.Get(ctx, scope, submissionID)
	if err != nil {
		return SubmissionReceipt{}, submissionFault(err)
	}
	return receipt, nil
}

// verifyBinding 复核原 LP(x) 派生键与已登记可信绑定；换键／换身份以 409001 拒绝。
func (u *SubmissionUseCases) verifyBinding(ctx context.Context, in SubmissionInput) error {
	if u.bindings == nil {
		return nil
	}
	if !in.Coordinates.Valid() {
		return specconst.Wrap(specconst.ConflictState, errKeyNotDerived)
	}
	expected, err := domain.DeriveSubmissionKey(in.Coordinates)
	if err != nil || in.SubmissionKey != expected {
		return specconst.Wrap(specconst.ConflictState, errKeyNotDerived)
	}
	binding, err := u.bindings.BindingOf(ctx, in.Coordinates)
	if err != nil {
		return submissionFault(err)
	}
	if !binding.Exists {
		return nil
	}
	if binding.SubmissionKey != in.SubmissionKey || binding.EmployeeRef != in.EmployeeRef ||
		binding.HolderRef != in.HolderRef || binding.ProjectRef != in.ProjectRef {
		return specconst.Wrap(specconst.ConflictState, errBindingChanged)
	}
	return nil
}

// ValidateSubmissionInput 在受理与容量预占前拒绝超限正文、不连续 slot、非 ASCII 原键与坏摘要。
func ValidateSubmissionInput(in SubmissionInput) error {
	if !in.Scope.Valid() || in.CallerRef == "" || in.BodyBytes < 0 {
		return specconst.Wrap(specconst.Invalid, errSubmissionIncomplete)
	}
	if len(in.SubmissionKey) < domain.IdempotencyKeyMinBytes ||
		len(in.SubmissionKey) > domain.IdempotencyKeyMaxBytes || !isASCII(in.SubmissionKey) {
		return specconst.Wrap(specconst.InvalidFormat, errKeyFormat)
	}
	if in.BodyBytes > domain.ManifestBodyLimitBytes {
		return specconst.Wrap(specconst.Invalid, errBodyTooLarge)
	}
	if !domain.ValidDigest(in.ManifestDigest) || !domain.ValidDigest(in.RequestDigest) {
		return specconst.Wrap(specconst.Invalid, errSubmissionIncomplete)
	}
	if len(in.Slots) == 0 {
		return specconst.Wrap(specconst.InvalidFormat, errSlotSequence)
	}
	for index, slot := range in.Slots {
		if slot != index+domain.ManifestFirstSlot {
			return specconst.Wrap(specconst.InvalidFormat, errSlotSequence)
		}
	}
	return nil
}

// isASCII 复核原键字符集；不以自报身份头替代可信服务调用方。
func isASCII(value string) bool {
	for _, c := range value {
		if c > asciiUpperBound {
			return false
		}
	}
	return true
}

// submissionFault 保留已有带码异常，其余收敛到 503001 并保留原因链。
func submissionFault(err error) error {
	var fault *specconst.Fault
	if errors.As(err, &fault) {
		return err
	}
	return specconst.Wrap(specconst.DatabaseDown, err)
}
