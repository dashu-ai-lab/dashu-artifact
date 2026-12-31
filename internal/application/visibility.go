// AVI-01／AVI-02／AVI-03／AVI-04 的用例边界：逐次在线可见性、稳定游标与 head 决定 CAS。
// 本包不缓存权限、不按时间挑版本、不回查 Engine 代替已持久接纳事实，也不改第一次决定回执。
package application

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var (
	errVisibilityShape = errors.New("可见性坐标、游标或分页边界不成立")
	errDecisionShape   = errors.New("head 决定绑定或 CAS 前提不成立")
	errNoApprovedHead  = errors.New("逻辑成果尚无获准 head")
)

// 正式可见状态；DEBUG、取消、过期未接纳、未知与隔离批次不在正式成果之列。
const (
	VisibilityAccepted = "ACCEPTED"
	DecisionConflicted = "CONFLICTED"
	DecisionAccepted   = "ACCEPTED"
)

// VersionSummary 是 AVI-02 可证的六个字段，不含隐藏总数、正文或对象定位。
type VersionSummary struct {
	ID        string
	VersionID string
	Digest    string
	Name      string
	MediaType string
	SizeBytes int64
	State     string
}

// ListQuery 绑定主体与权限修订的稳定游标；limit 默认 50、上限 100。
type ListQuery struct {
	Scope              domain.Scope
	SubjectRef         string
	PermissionRevision string
	Cursor             string
	Limit              int
}

// ListResult 只回已授权元数据与下一页锚点，不回隐藏总数。
type ListResult struct {
	Items      []VersionSummary
	NextCursor string
}

// VisibilityReadPort 每次读取先在线验权，再由任务中心可见性只读端给权威事实。
type VisibilityReadPort interface {
	Authorize(ctx context.Context, q ListQuery) error
	CursorBinding(ctx context.Context, q ListQuery) (bool, error)
	List(ctx context.Context, q ListQuery) (ListResult, error)
	Version(ctx context.Context, scope domain.Scope, subject, artifactID,
		versionID string) (VersionSummary, error)
	Artifact(ctx context.Context, scope domain.Scope, subject, artifactID string) (VersionSummary, error)
}

// VisibilityUseCases 不缓存权限、不降级演示数据、不以 Engine 故障伪装空列表。
type VisibilityUseCases struct{ port VisibilityReadPort }

func NewVisibilityUseCases(port VisibilityReadPort) (*VisibilityUseCases, error) {
	if port == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errVisibilityShape)
	}
	return &VisibilityUseCases{port: port}, nil
}

// List 复核默认／上限、游标归属与逐次在线验权后返回已授权元数据。
func (u *VisibilityUseCases) List(ctx context.Context, q ListQuery) (ListResult, error) {
	if err := validListQuery(&q); err != nil {
		return ListResult{}, err
	}
	bound, err := u.port.CursorBinding(ctx, q)
	if err != nil {
		return ListResult{}, catalogFault(err)
	}
	if !bound {
		return ListResult{}, specconst.Wrap(specconst.NotFound, errVisibilityShape)
	}
	if err = u.port.Authorize(ctx, q); err != nil {
		return ListResult{}, catalogFault(err)
	}
	result, err := u.port.List(ctx, q)
	if err != nil {
		return ListResult{}, catalogFault(err)
	}
	return acceptedOnly(result), nil
}

// Version 只回指定不可变版本元数据，不以 head、旧票据或运行详情替代。
func (u *VisibilityUseCases) Version(ctx context.Context, scope domain.Scope,
	subject, artifactID, versionID string) (VersionSummary, error) {
	if !scope.Valid() || subject == "" || artifactID == "" || versionID == "" {
		return VersionSummary{}, specconst.Wrap(specconst.Invalid, errVisibilityShape)
	}
	q := ListQuery{Scope: scope, SubjectRef: subject, Limit: domain.ListLimitDefault}
	if err := u.port.Authorize(ctx, q); err != nil {
		return VersionSummary{}, catalogFault(err)
	}
	version, err := u.port.Version(ctx, scope, subject, artifactID, versionID)
	if err != nil {
		return VersionSummary{}, catalogFault(err)
	}
	return acceptedVersion(version)
}

// Artifact 只回当前明确获准 head 的元数据；无获准 head 不挑版本。
func (u *VisibilityUseCases) Artifact(ctx context.Context, scope domain.Scope,
	subject, artifactID string) (VersionSummary, error) {
	if !scope.Valid() || subject == "" || artifactID == "" {
		return VersionSummary{}, specconst.Wrap(specconst.Invalid, errVisibilityShape)
	}
	q := ListQuery{Scope: scope, SubjectRef: subject, Limit: domain.ListLimitDefault}
	if err := u.port.Authorize(ctx, q); err != nil {
		return VersionSummary{}, catalogFault(err)
	}
	current, err := u.port.Artifact(ctx, scope, subject, artifactID)
	if err != nil {
		return VersionSummary{}, catalogFault(err)
	}
	if current.VersionID == "" {
		return VersionSummary{}, specconst.Wrap(specconst.NotFound, errNoApprovedHead)
	}
	return acceptedVersion(current)
}

// validListQuery 固定默认与上限；超限或缺主体／作用域即拒绝该次分页。
func validListQuery(q *ListQuery) error {
	if !q.Scope.Valid() || q.SubjectRef == "" {
		return specconst.Wrap(specconst.Invalid, errVisibilityShape)
	}
	if q.Limit == 0 {
		q.Limit = domain.ListLimitDefault
	}
	if q.Limit < 1 || q.Limit > domain.ListLimitMaximum {
		return specconst.Wrap(specconst.Invalid, errVisibilityShape)
	}
	return nil
}

// acceptedOnly 过滤非正式可见状态，不披露被隐藏名称或总数。
func acceptedOnly(result ListResult) ListResult {
	items := make([]VersionSummary, 0, len(result.Items))
	for _, item := range result.Items {
		if item.State == VisibilityAccepted {
			items = append(items, item)
		}
	}
	result.Items = items
	return result
}

// acceptedVersion 复核确切版本状态与摘要，未知或不合法按不可见失败关闭。
func acceptedVersion(version VersionSummary) (VersionSummary, error) {
	if version.State != VisibilityAccepted || version.VersionID == "" ||
		!domain.ValidDigest(version.Digest) {
		return VersionSummary{}, specconst.Wrap(specconst.NotFound, errVisibilityShape)
	}
	return version, nil
}

// DecisionRequest 是 AVI-04 的原决定绑定；ExpectedHeadRef 为 nil 表示首次明确为 null。
type DecisionRequest struct {
	Scope             domain.Scope
	CallerRef         string
	DecisionRef       string
	IdempotencyKey    string
	ExpectedHeadRef   *string
	NewHeadRef        string
	AcceptedTaskID    string
	AcceptedAttemptID string
}

// DecisionReceipt 是原回执终态；冲突回执也持久化，不改写第一次决定回执。
type DecisionReceipt struct {
	DecisionRef string
	Status      string
	HeadRef     string
}

// HeadDecisionPort 分离锁外核验与原决定键的锁内 CAS 原子提交。
type HeadDecisionPort interface {
	Verify(ctx context.Context, req DecisionRequest) error
	CompareAndCommit(ctx context.Context, req DecisionRequest) (DecisionReceipt, error)
}

// HeadDecisionUseCases 只接受注入的决定身份，普通续改调用方一律 403001。
type HeadDecisionUseCases struct {
	port           HeadDecisionPort
	decisionCaller string
}

func NewHeadDecisionUseCases(port HeadDecisionPort,
	decisionCaller string) (*HeadDecisionUseCases, error) {
	if port == nil || decisionCaller == "" {
		return nil, specconst.Wrap(specconst.DependencyDown, errDecisionShape)
	}
	return &HeadDecisionUseCases{port: port, decisionCaller: decisionCaller}, nil
}

// Decide 锁外核验后锁内 CAS；冲突持久 409001、同键异参 409002 均不二次推进 head。
func (u *HeadDecisionUseCases) Decide(ctx context.Context,
	req DecisionRequest) (DecisionReceipt, error) {
	if err := validDecision(req, u.decisionCaller); err != nil {
		return DecisionReceipt{}, err
	}
	if err := u.port.Verify(ctx, req); err != nil {
		return DecisionReceipt{}, catalogFault(err)
	}
	receipt, err := u.port.CompareAndCommit(ctx, req)
	if err != nil {
		return DecisionReceipt{}, catalogFault(err)
	}
	if receipt.DecisionRef != req.DecisionRef ||
		(receipt.Status != DecisionAccepted && receipt.Status != DecisionConflicted) {
		return DecisionReceipt{}, specconst.Wrap(specconst.DependencyDown, errDecisionShape)
	}
	if receipt.Status == DecisionConflicted {
		return receipt, specconst.Wrap(specconst.ConflictState, errDecisionShape)
	}
	return receipt, nil
}

// validDecision 复核决定身份、原键、原坐标与首次明确 null 的 head 期望。
func validDecision(req DecisionRequest, decisionCaller string) error {
	if !req.Scope.Valid() || req.DecisionRef == "" || req.IdempotencyKey == "" ||
		req.NewHeadRef == "" || req.AcceptedTaskID == "" || req.AcceptedAttemptID == "" {
		return specconst.Wrap(specconst.Missing, errDecisionShape)
	}
	if req.CallerRef != decisionCaller {
		return specconst.Wrap(specconst.Forbidden, errDecisionShape)
	}
	if req.ExpectedHeadRef != nil && *req.ExpectedHeadRef == "" {
		return specconst.Wrap(specconst.Invalid, errDecisionShape)
	}
	return nil
}
