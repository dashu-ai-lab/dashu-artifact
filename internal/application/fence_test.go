// ACT-05／ACT-06／ACT-07 的表驱动正反例；桩端口只回权威事实，不触达主库或远端权威。
package application

import (
	"context"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

type stubFencePort struct {
	state     FenceObservation
	admission Admission
	recovery  RecoveryOutcome
	cancel    RecoveryOutcome
	head      HeadOutcome
	readErr   error
	admitErr  error
	recoverE  error
	cancelErr error
	headErr   error
	admits    int
	recovers  int
	cancels   int
}

func (p *stubFencePort) Read(context.Context, FenceCoordinates) (FenceObservation, error) {
	return p.state, p.readErr
}

func (p *stubFencePort) Admit(context.Context, FenceCoordinates,
	int64) (Admission, error) {
	p.admits++
	return p.admission, p.admitErr
}

func (p *stubFencePort) Recover(context.Context, RecoveryQuery) (RecoveryOutcome, error) {
	p.recovers++
	return p.recovery, p.recoverE
}

func (p *stubFencePort) Cancel(context.Context, RecoveryQuery) (RecoveryOutcome, error) {
	p.cancels++
	return p.cancel, p.cancelErr
}

func (p *stubFencePort) Head(context.Context, domain.Scope, string) (HeadOutcome, error) {
	return p.head, p.headErr
}

func fenceCoordinates() FenceCoordinates {
	return FenceCoordinates{Scope: domain.Scope{TenantID: "tenant",
		EnvironmentRef: "env"}, TaskID: "task_1", AttemptID: "attempt_1",
		SourceKind: "kind_1", Purpose: "purpose_1", SourceExec: "execution_1"}
}

func fencePort() *stubFencePort {
	return &stubFencePort{state: FenceObservation{FenceID: "fence_1", Epoch: 1,
		State: FenceOpen, NoInFlightWriter: true},
		admission: Admission{FenceID: "fence_1", Epoch: 1, SubmissionID: "sub_1"},
		recovery: RecoveryOutcome{State: RecoveryCommitted, ProofRef: "proof_1",
			VersionIDs: []string{"v_1"}, HeadRef: "head_1", Published: true,
			EmployeeReadable: true, SelectedByTime: true},
		cancel: RecoveryOutcome{State: RecoveryCommitted, ProofRef: "proof_1",
			VersionIDs: []string{"v_1"}, Published: true, EmployeeReadable: true}}
}

type fenceCase struct {
	name       string
	mutate     func(*stubFencePort, *int64)
	code       int
	wantAdmits int
}

// fenceShapeCases 是围栏准入与跨纪元边界的正反例。
func fenceShapeCases() []fenceCase {
	return []fenceCase{
		{"初始纪元准入", func(*stubFencePort, *int64) {}, 0, 1},
		{"旧纪元未关闭时第二份正式批次被拒", func(p *stubFencePort, e *int64) {
			*e = 2
			p.state.Epoch, p.state.State = 2, FenceRecovery
			p.state.RecoveryAuthorized = true
		}, specconst.ConflictState, 0},
		{"旧纪元关闭事实未确证被拒", func(p *stubFencePort, e *int64) {
			*e = 2
			p.state.Epoch, p.state.State = 2, FenceClosed
			p.state.RecoveryAuthorized = true
		}, specconst.ConflictState, 0},
		{"epoch 不得改写", func(_ *stubFencePort, e *int64) {
			*e = 2
		}, specconst.ConflictState, 0},
		{"当前纪元新租约不授旧纪元写权", func(p *stubFencePort, e *int64) {
			p.state.Epoch = 2
		}, specconst.ConflictState, 0},
		{"恢复决定未授权指定原坐标", func(p *stubFencePort, e *int64) {
			*e = 2
			p.state.Epoch, p.state.State = 2, FenceClosed
			p.state.OldEpochClosed = true
		}, specconst.ConflictState, 0},
		{"在途写未结清", func(p *stubFencePort, _ *int64) {
			p.state.NoInFlightWriter = false
		}, specconst.ConflictState, 0},
		{"未登记围栏状态", func(p *stubFencePort, _ *int64) {
			p.state.State = "OTHER"
		}, specconst.ConflictState, 0},
		{"获准恢复补提交", func(p *stubFencePort, e *int64) {
			*e = 2
			p.state.Epoch, p.state.State = 2, FenceClosed
			p.state.OldEpochClosed, p.state.RecoveryAuthorized = true, true
			p.admission.Epoch, p.admission.SubmissionID = 2, "sub_2"
		}, 0, 1},
	}
}

// fenceFaultCases 是权威故障与受理回执错配的正反例。
func fenceFaultCases() []fenceCase {
	return []fenceCase{
		{"围栏权威超时不推断未写", func(p *stubFencePort, _ *int64) {
			p.readErr = specconst.New(specconst.UpstreamTimeout)
		}, specconst.UpstreamTimeout, 0},
		{"围栏 404001 不推断未写", func(p *stubFencePort, _ *int64) {
			p.readErr = specconst.New(specconst.NotFound)
		}, specconst.NotFound, 0},
		{"受理回执错配失败关闭", func(p *stubFencePort, _ *int64) {
			p.admission.FenceID = "fence_2"
		}, specconst.DependencyDown, 1},
	}
}

// TestEpochFenceAdmit 复核旧纪元未关闭、epoch 不改写与获准恢复补提交。
func TestEpochFenceAdmit(t *testing.T) {
	cases := append(fenceShapeCases(), fenceFaultCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := fencePort()
			epoch := int64(1)
			tc.mutate(port, &epoch)
			useCases, err := NewEpochFenceUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			admission, err := useCases.Admit(context.Background(), fenceCoordinates(), epoch)
			if faultCode(err) != tc.code || port.admits != tc.wantAdmits {
				t.Fatalf("期望错误码 %d／准入 %d 次，实际 %v／%d 次", tc.code,
					tc.wantAdmits, err, port.admits)
			}
			if tc.code != 0 {
				return
			}
			if admission.Epoch != epoch || admission.FenceID != port.state.FenceID {
				t.Fatalf("受理回执改写 epoch 或围栏: %+v", admission)
			}
		})
	}
}

func recoveryQuery() RecoveryQuery {
	return RecoveryQuery{Scope: domain.Scope{TenantID: "tenant", EnvironmentRef: "env"},
		SubmissionKey: transactionKey, OperationID: "op_1", ProofRef: "proof_1"}
}

// TestRecoveryByOriginalKey 复核未知／错配不创建替代成果、不重发动作。
func TestRecoveryByOriginalKey(t *testing.T) {
	cases := []struct {
		name      string
		mutate    func(*stubFencePort, *RecoveryQuery)
		code      int
		wantProof bool
		wantHold  bool
	}{
		{"原键查回已提交事实", func(*stubFencePort, *RecoveryQuery) {}, 0, true, false},
		{"未知保留原键与 hold", func(p *stubFencePort, _ *RecoveryQuery) {
			p.recovery.State = RecoveryUnknown
		}, 0, false, true},
		{"证明错配保留原键与 hold", func(p *stubFencePort, _ *RecoveryQuery) {
			p.recovery.State = RecoveryMismatch
		}, 0, false, true},
		{"已提交但证明缺失", func(p *stubFencePort, _ *RecoveryQuery) {
			p.recovery.ProofRef = ""
		}, 0, false, true},
		{"换键重建被拒", func(_ *stubFencePort, q *RecoveryQuery) {
			*q = RecoveryQuery{Scope: q.Scope}
		}, specconst.Invalid, false, false},
		{"超时不推断未写", func(p *stubFencePort, _ *RecoveryQuery) {
			p.recoverE = specconst.New(specconst.UpstreamTimeout)
		}, specconst.UpstreamTimeout, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := fencePort()
			q := recoveryQuery()
			tc.mutate(port, &q)
			useCases, err := NewEpochFenceUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			outcome, err := useCases.Recover(context.Background(), q)
			if faultCode(err) != tc.code || port.admits != 0 {
				t.Fatalf("期望错误码 %d 且零次准入，实际 %v／%d 次", tc.code, err, port.admits)
			}
			if tc.code != 0 {
				return
			}
			if (outcome.ProofRef != "") != tc.wantProof ||
				outcome.KeepOriginalHold != tc.wantHold || outcome.HeadRef != "" ||
				outcome.Published || outcome.EmployeeReadable || outcome.SelectedByTime {
				t.Fatalf("恢复结论不合规: %+v", outcome)
			}
		})
	}
}

// TestCancelDoesNotRewriteCommitted 复核取消不改写 COMMITTED、不发布或列为员工可读。
func TestCancelDoesNotRewriteCommitted(t *testing.T) {
	cases := []struct {
		name  string
		state string
		code  int
		hold  bool
	}{
		{"取消不改写已提交事实", RecoveryCommitted, 0, false},
		{"取消遇未知保留 hold", RecoveryUnknown, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := fencePort()
			port.cancel.State = tc.state
			useCases, err := NewEpochFenceUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			outcome, err := useCases.Cancel(context.Background(), recoveryQuery())
			if faultCode(err) != tc.code || port.admits != 0 {
				t.Fatalf("期望错误码 %d 且零次准入，实际 %v", tc.code, err)
			}
			if outcome.State != tc.state || outcome.KeepOriginalHold != tc.hold ||
				outcome.Published || outcome.EmployeeReadable || outcome.HeadRef != "" {
				t.Fatalf("取消边界不合规: %+v", outcome)
			}
		})
	}
}

// TestHeadNotSelectedByTime 复核无获准 head 时不按提交时间挑版本。
func TestHeadNotSelectedByTime(t *testing.T) {
	cases := []struct {
		name    string
		head    HeadOutcome
		err     error
		code    int
		wantRef string
	}{
		{"有独立决定 head", HeadOutcome{HeadRef: "head_1"}, nil, 0, "head_1"},
		{"无获准 head 保持为空", HeadOutcome{}, nil, 0, ""},
		{"按时间挑选被排除", HeadOutcome{HeadRef: "head_2", SelectedByTime: true}, nil, 0, ""},
		{"head 权威超时", HeadOutcome{}, specconst.New(specconst.UpstreamTimeout),
			specconst.UpstreamTimeout, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := fencePort()
			port.head, port.headErr = tc.head, tc.err
			useCases, err := NewEpochFenceUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			head, err := useCases.Head(context.Background(), fenceCoordinates().Scope, "art_1")
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
			if tc.code == 0 && head.HeadRef != tc.wantRef {
				t.Fatalf("head 应为 %q，实际 %+v", tc.wantRef, head)
			}
		})
	}
}
