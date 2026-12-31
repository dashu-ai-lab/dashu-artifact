// 创建受理输入边界的表驱动正反例，不触达网络、数据库或适配器。
package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

func submissionInput() SubmissionInput {
	return SubmissionInput{Scope: domain.Scope{TenantID: "tenant", EnvironmentRef: "env"},
		CallerRef: "caller", SubmissionKey: strings.Repeat("k", domain.IdempotencyKeyMinBytes),
		ManifestDigest: domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength),
		RequestDigest:  domain.DigestPrefix + strings.Repeat("b", domain.DigestHexLength),
		BodyBytes:      domain.ManifestBodyLimitBytes, Slots: []int{1, 2}}
}

func TestValidateSubmissionInput(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*SubmissionInput)
		code   int
	}{
		{"边界内通过", func(*SubmissionInput) {}, 0},
		{"正文超限", func(in *SubmissionInput) { in.BodyBytes++ }, specconst.Invalid},
		{"原键过短", func(in *SubmissionInput) { in.SubmissionKey = "short" }, specconst.InvalidFormat},
		{"原键过长", func(in *SubmissionInput) {
			in.SubmissionKey = strings.Repeat("k", domain.IdempotencyKeyMaxBytes+1)
		}, specconst.InvalidFormat},
		{"非 ASCII 原键", func(in *SubmissionInput) {
			in.SubmissionKey = strings.Repeat("键", domain.IdempotencyKeyMinBytes)
		}, specconst.InvalidFormat},
		{"slot 不连续", func(in *SubmissionInput) { in.Slots = []int{1, 3} }, specconst.InvalidFormat},
		{"slot 重复", func(in *SubmissionInput) { in.Slots = []int{1, 1} }, specconst.InvalidFormat},
		{"slot 不从 1 起", func(in *SubmissionInput) { in.Slots = []int{2} }, specconst.InvalidFormat},
		{"空项目", func(in *SubmissionInput) { in.Slots = nil }, specconst.InvalidFormat},
		{"全零摘要", func(in *SubmissionInput) {
			in.ManifestDigest = domain.DigestPrefix + strings.Repeat("0", domain.DigestHexLength)
		}, specconst.Invalid},
		{"坏请求摘要", func(in *SubmissionInput) { in.RequestDigest = "BAD" }, specconst.Invalid},
		{"空作用域", func(in *SubmissionInput) { in.Scope.TenantID = "" }, specconst.Invalid},
		{"空调用方", func(in *SubmissionInput) { in.CallerRef = "" }, specconst.Invalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := submissionInput()
			tc.mutate(&in)
			err := ValidateSubmissionInput(in)
			if tc.code == 0 {
				if err != nil {
					t.Fatalf("边界内输入被拒: %v", err)
				}
				return
			}
			var fault *specconst.Fault
			if !errors.As(err, &fault) || fault.Code() != tc.code {
				t.Fatalf("期望错误码 %d: %v", tc.code, err)
			}
			if !strings.Contains(err.Error(), "400") || !strings.Contains(err.Error(), fault.Message()) {
				t.Fatalf("异常须同时带错误码与错误描述: %v", err)
			}
		})
	}
}

func TestSubmissionUseCasesFailClosed(t *testing.T) {
	_, err := NewSubmissionUseCases(nil)
	var fault *specconst.Fault
	if !errors.As(err, &fault) || fault.Code() != specconst.DependencyDown {
		t.Fatalf("缺窄端口应失败关闭: %v", err)
	}
	useCases, err := NewSubmissionUseCases(&stubSubmissionPort{})
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	if _, err = useCases.Get(nil, domain.Scope{}, ""); err == nil {
		t.Fatal("空作用域与批次标识不得进入读回")
	}
}

type fakeBindingPort struct {
	binding ExecutionBinding
	err     error
	calls   int
}

func (p *fakeBindingPort) BindingOf(_ context.Context,
	_ domain.SubmissionCoordinates) (ExecutionBinding, error) {
	p.calls++
	return p.binding, p.err
}

func boundInput(t *testing.T) (SubmissionInput, ExecutionBinding) {
	t.Helper()
	coords := domain.SubmissionCoordinates{Scope: domain.Scope{
		TenantID: "tenant", EnvironmentRef: "env"}, SourceKind: domain.SourceKindWorkflow,
		Purpose: domain.PurposeRelease, TaskID: "task", AttemptID: "attempt",
		SourceExecutionID: "run", Epoch: 1}
	key, err := domain.DeriveSubmissionKey(coords)
	if err != nil {
		t.Fatalf("派生原键失败: %v", err)
	}
	in := submissionInput()
	in.SubmissionKey, in.Coordinates = key, coords
	in.EmployeeRef, in.HolderRef, in.ProjectRef = "employee", "holder", "project"
	return in, ExecutionBinding{Exists: true, SubmissionKey: key,
		EmployeeRef: in.EmployeeRef, HolderRef: in.HolderRef, ProjectRef: in.ProjectRef}
}

func TestReserveRejectsNonDerivedKeyOrChangedIdentity(t *testing.T) {
	in, binding := boundInput(t)
	cases := []struct {
		name   string
		mutate func(*SubmissionInput, *ExecutionBinding)
	}{
		{"原键且绑定一致", func(*SubmissionInput, *ExecutionBinding) {}},
		{"自造幂等键", func(i *SubmissionInput, _ *ExecutionBinding) {
			i.SubmissionKey = strings.Repeat("x", domain.IdempotencyKeyMinBytes)
		}},
		{"换员工", func(i *SubmissionInput, _ *ExecutionBinding) { i.EmployeeRef = "other" }},
		{"换持有者", func(i *SubmissionInput, _ *ExecutionBinding) { i.HolderRef = "other" }},
		{"换项目", func(i *SubmissionInput, _ *ExecutionBinding) { i.ProjectRef = "other" }},
		{"换执行坐标", func(i *SubmissionInput, _ *ExecutionBinding) { i.Coordinates.TaskID = "other" }},
		{"登记键被换", func(_ *SubmissionInput, b *ExecutionBinding) { b.SubmissionKey = "other" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			changed, registered := in, binding
			tc.mutate(&changed, &registered)
			port := &fakeBindingPort{binding: registered}
			useCases, err := NewSubmissionUseCases(&stubSubmissionPort{}, port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			_, err = useCases.Reserve(context.Background(), changed)
			if tc.name == "原键且绑定一致" {
				var passed *specconst.Fault
				if !errors.As(err, &passed) || passed.Code() != specconst.DatabaseDown {
					t.Fatalf("绑定通过后仍应走窄端口，不以本地判定伪造受理: %v", err)
				}
				if port.calls != 1 {
					t.Fatalf("须按原坐标查证原键域: calls=%d", port.calls)
				}
				return
			}
			var fault *specconst.Fault
			if !errors.As(err, &fault) || fault.Code() != specconst.ConflictState ||
				!strings.Contains(err.Error(), "409001") ||
				!strings.Contains(err.Error(), fault.Message()) {
				t.Fatalf("换键／换身份须带 409001 与描述拒绝: %v", err)
			}
		})
	}
}

func TestReserveBindingLookupFailure(t *testing.T) {
	in, binding := boundInput(t)
	useCases, err := NewSubmissionUseCases(&stubSubmissionPort{},
		&fakeBindingPort{binding: binding, err: errors.New("原键域不可读")})
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	_, err = useCases.Reserve(context.Background(), in)
	var fault *specconst.Fault
	if !errors.As(err, &fault) || fault.Code() != specconst.DatabaseDown {
		t.Fatalf("原键域不可读须按 503001 失败关闭: %v", err)
	}
}

// stubSubmissionPort 只用于用例层失败关闭验证，不伪造权威回执。
type stubSubmissionPort struct{}

func (*stubSubmissionPort) Reserve(_ context.Context,
	_ SubmissionInput) (SubmissionReceipt, error) {
	return SubmissionReceipt{}, specconst.New(specconst.DatabaseDown)
}

func (*stubSubmissionPort) Get(_ context.Context, _ domain.Scope,
	_ string) (SubmissionReceipt, error) {
	return SubmissionReceipt{}, specconst.New(specconst.DatabaseDown)
}
