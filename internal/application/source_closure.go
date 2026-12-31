// AVI-06／AVI-07 的用例边界：来源闭包锁定、撤权传播与不可变续改分支。
// 默认 FOLLOW_SOURCE；INDEPENDENT 不由本域指定，空来源只由任务中心窄执行事实端证明。
package application

import (
	"context"
	"errors"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

var (
	errSourceShape   = errors.New("来源闭包、摘要或撤权事实不成立")
	errContinueShape = errors.New("续改原键或父版本绑定不成立")
)

// 来源闭包策略与七类读侧入口，撤权必须同时阻断全部入口。
const (
	SourceFollow      = "FOLLOW_SOURCE"
	SourceIndependent = "INDEPENDENT"

	EntryList     = "list"
	EntryDetail   = "detail"
	EntryTicket   = "ticket"
	EntryHead     = "head"
	EntryRange    = "range"
	EntryDownload = "download"
	EntryContinue = "continue"
)

// SourceSlot 是封存时冻结的逐 slot 真实来源清单与摘要。
type SourceSlot struct {
	Slot             int
	Digest           string
	Sources          []string
	EmptySourceProof bool
}

// SourceClosure 是纳入 manifest_digest／request_digest 的来源闭包。
type SourceClosure struct {
	Scope      domain.Scope
	ArtifactID string
	Policy     string
	Slots      []SourceSlot
}

// ParentRef 是续改绑定的父任务与原成果确切 Ref。
type ParentRef struct {
	TaskID        string
	VersionID     string
	Digest        string
	SubmissionKey string
	PreviewDigest string
}

// AttemptRef 是新尝试的新提交键与已确认预览摘要，不复用旧 token。
type AttemptRef struct {
	AttemptID     string
	SubmissionKey string
	PreviewDigest string
}

// Branch 是不可变历史分支，原版本、权限与旧 token 不复制。
type Branch struct {
	VersionID       string
	ParentVersionID string
	SubmissionKey   string
}

// SourcePort 逐项在线确认来源，并在同一围栏下串行裁决续改分支。
type SourcePort interface {
	Verify(ctx context.Context, c SourceClosure, subject string) error
	Continue(ctx context.Context, parent ParentRef, attempt AttemptRef) (Branch, error)
}

// SourceClosureUseCases 不缓存来源权限、不以空来源冒充无外部数据。
type SourceClosureUseCases struct{ port SourcePort }

func NewSourceClosureUseCases(port SourcePort) (*SourceClosureUseCases, error) {
	if port == nil {
		return nil, specconst.Wrap(specconst.DependencyDown, errSourceShape)
	}
	return &SourceClosureUseCases{port: port}, nil
}

// Lock 冻结逐 slot 来源集合与摘要；策略缺省 FOLLOW_SOURCE，空来源需可信证明。
func (u *SourceClosureUseCases) Lock(c *SourceClosure) error {
	if !c.Scope.Valid() || c.ArtifactID == "" || len(c.Slots) == 0 {
		return specconst.Wrap(specconst.Invalid, errSourceShape)
	}
	if c.Policy == "" {
		c.Policy = SourceFollow
	}
	if c.Policy != SourceFollow {
		return specconst.Wrap(specconst.Forbidden, errSourceShape)
	}
	for index, slot := range c.Slots {
		if slot.Slot != index+domain.ManifestFirstSlot || !domain.ValidDigest(slot.Digest) {
			return specconst.Wrap(specconst.Invalid, errSourceShape)
		}
		if len(slot.Sources) == 0 && !slot.EmptySourceProof {
			return specconst.Wrap(specconst.Forbidden, errSourceShape)
		}
	}
	return nil
}

// Gate 是任一读侧入口的逐次验权；撤权或权威不可用时整份成果全部阻断。
func (u *SourceClosureUseCases) Gate(ctx context.Context, c SourceClosure,
	subject, entry string) error {
	if !validEntry(entry) {
		return specconst.Wrap(specconst.Invalid, errSourceShape)
	}
	if err := u.port.Verify(ctx, c, subject); err != nil {
		return catalogFault(err)
	}
	return nil
}

// Continue 只按新尝试与新的原键域受理，形成不可变历史分支。
func (u *SourceClosureUseCases) Continue(ctx context.Context, parent ParentRef,
	attempt AttemptRef) (Branch, error) {
	if parent.TaskID == "" || parent.VersionID == "" ||
		!domain.ValidDigest(parent.Digest) || !domain.ValidDigest(parent.PreviewDigest) ||
		attempt.AttemptID == "" || attempt.SubmissionKey == "" ||
		attempt.PreviewDigest != parent.PreviewDigest ||
		attempt.SubmissionKey == parent.SubmissionKey {
		return Branch{}, specconst.Wrap(specconst.Forbidden, errContinueShape)
	}
	branch, err := u.port.Continue(ctx, parent, attempt)
	if err != nil {
		return Branch{}, catalogFault(err)
	}
	if branch.VersionID == "" || branch.ParentVersionID != parent.VersionID ||
		branch.SubmissionKey != attempt.SubmissionKey ||
		branch.VersionID == parent.VersionID {
		return Branch{}, specconst.Wrap(specconst.DependencyDown, errContinueShape)
	}
	return branch, nil
}

// validEntry 只认七类读侧入口，不静默放行新增入口。
func validEntry(entry string) bool {
	switch entry {
	case EntryList, EntryDetail, EntryTicket, EntryHead, EntryRange, EntryDownload,
		EntryContinue:
		return true
	default:
		return false
	}
}
