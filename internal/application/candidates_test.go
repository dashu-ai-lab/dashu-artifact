// ACT-08／AHA-06 候选分面的表驱动正反例；桩端口不签发受众值或冻结候选线规。
package application

import (
	"context"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

type stubCandidatePort struct {
	authorizeE error
	decisionE  error
	factE      error
	decision   CandidateDecision
	fact       CandidateFact
	authorized []string
}

func (p *stubCandidatePort) Authorize(_ context.Context, action string) error {
	p.authorized = append(p.authorized, action)
	return p.authorizeE
}

func (p *stubCandidatePort) Decision(_ context.Context,
	_ string) (CandidateDecision, error) {
	return p.decision, p.decisionE
}

func (p *stubCandidatePort) Fact(_ context.Context, kind string) (CandidateFact, error) {
	return p.fact, p.factE
}

func candidatePort() *stubCandidatePort {
	return &stubCandidatePort{decision: CandidateDecision{AcceptanceID: "accept_1",
		State: DecisionAcceptedState, Source: DecisionSourceA14},
		fact: CandidateFact{Kind: CandidateAcceptanceHold, Known: true,
			Detail: "placeholder-fact"}}
}

// TestCandidateReleaseOnlyByA14Decision 复核只有权威持久决定可释放保护。
func TestCandidateReleaseOnlyByA14Decision(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(*stubCandidatePort)
		trigger  string
		code     int
		released bool
	}{
		{"A14 ACCEPTED 释放", func(*stubCandidatePort) {}, TriggerA14Decision, 0, true},
		{"A14 未接纳关闭释放", func(p *stubCandidatePort) {
			p.decision.State = DecisionClosedWithoutAccept
		}, TriggerA14Decision, 0, true},
		{"PENDING 不释放", func(p *stubCandidatePort) {
			p.decision.State = DecisionPendingState
		}, TriggerA14Decision, 0, false},
		{"UNKNOWN 不释放", func(p *stubCandidatePort) {
			p.decision.State = DecisionUnknownState
		}, TriggerA14Decision, 0, false},
		{"非 A14 来源不释放", func(p *stubCandidatePort) {
			p.decision.Source = "ENGINE"
		}, TriggerA14Decision, 0, false},
		{"错配验收锚点不释放", func(p *stubCandidatePort) {
			p.decision.AcceptanceID = "accept_2"
		}, TriggerA14Decision, 0, false},
		{"票据 TTL 不释放", func(*stubCandidatePort) {}, TriggerTicketTTL, 0, false},
		{"根任务状态不释放", func(*stubCandidatePort) {}, TriggerRootTaskState, 0, false},
		{"Engine SUCCEEDED 不释放", func(*stubCandidatePort) {},
			TriggerEngineSucceeded, 0, false},
		{"超时不释放", func(*stubCandidatePort) {}, TriggerTimeout, 0, false},
		{"决定查询失败失败关闭", func(p *stubCandidatePort) {
			p.decisionE = specconst.New(specconst.UpstreamTimeout)
		}, TriggerA14Decision, specconst.UpstreamTimeout, false},
		{"逐动作验权被拒", func(p *stubCandidatePort) {
			p.authorizeE = specconst.New(specconst.Forbidden)
		}, TriggerA14Decision, specconst.Forbidden, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := candidatePort()
			tc.mutate(port)
			useCases, err := NewCandidateUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			release, err := useCases.CloseOriginalWrite(context.Background(),
				"accept_1", tc.trigger)
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
			if tc.code != 0 {
				return
			}
			if release.Released != tc.released || len(port.authorized) != 1 ||
				port.authorized[0] != CandidateWorkflowClosure {
				t.Fatalf("释放或逐动作验权不合规: %+v", release)
			}
		})
	}
}

// TestCandidateFactsAndGaps 复核候选只回本域可证事实或 503003，缺口不升基线。
func TestCandidateFactsAndGaps(t *testing.T) {
	gaps := []string{GapDebug, GapLocal, GapMultiFile, GapObjectBranch,
		GapBackground, GapReadContract, GapProfileShape}
	cases := []struct {
		name   string
		kind   string
		gap    bool
		mutate func(*stubCandidatePort)
		code   int
	}{
		{"A0 保护申请可证事实", CandidateAcceptanceHold, false, func(*stubCandidatePort) {}, 0},
		{"A4 私有动作证据", CandidateA4Evidence, false, func(p *stubCandidatePort) {
			p.fact.Kind = CandidateA4Evidence
		}, 0},
		{"F01 缺口", gaps[0], true, func(p *stubCandidatePort) { p.fact.Kind = gaps[0] }, 0},
		{"F03 缺口", gaps[2], true, func(p *stubCandidatePort) { p.fact.Kind = gaps[2] }, 0},
		{"F07 缺口", gaps[6], true, func(p *stubCandidatePort) { p.fact.Kind = gaps[6] }, 0},
		{"未登记缺口 404001", "F08_OTHER", true, func(*stubCandidatePort) {},
			specconst.NotFound},
		{"事实不可证 503003", CandidateAcceptanceHold, false, func(p *stubCandidatePort) {
			p.fact.Known = false
		}, specconst.DependencyDown},
		{"事实错绑 503003", CandidateAcceptanceHold, false, func(p *stubCandidatePort) {
			p.fact.Kind = "OTHER"
		}, specconst.DependencyDown},
		{"动作验权被拒", CandidateAcceptanceHold, false, func(p *stubCandidatePort) {
			p.authorizeE = specconst.New(specconst.Forbidden)
		}, specconst.Forbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := candidatePort()
			tc.mutate(port)
			useCases, err := NewCandidateUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			var fact CandidateFact
			if tc.gap {
				fact, err = useCases.Gap(context.Background(), tc.kind)
			} else if tc.kind == CandidateA4Evidence {
				fact, err = useCases.A4Evidence(context.Background(), "placeholder-a4-action")
			} else {
				fact, err = useCases.Hold(context.Background(), "accept_1",
					candidateActionPlaceholder())
			}
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
			if tc.code == 0 && (!fact.Known || fact.Kind != tc.kind) {
				t.Fatalf("候选事实不合规: %+v", fact)
			}
		})
	}
}

// candidateActionPlaceholder 是测试用待签发动作占位值，不是责任域实际值。
func candidateActionPlaceholder() string { return "placeholder-hold-action" }

// TestAllRegisteredGaps 复核 F01–F07 七个缺口都在登记范围内，不多不少。
func TestAllRegisteredGaps(t *testing.T) {
	kinds := []string{GapDebug, GapLocal, GapMultiFile, GapObjectBranch,
		GapBackground, GapReadContract, GapProfileShape}
	if len(kinds) != 7 {
		t.Fatalf("缺口登记数 %d", len(kinds))
	}
	for _, kind := range kinds {
		if !validGap(kind) {
			t.Fatalf("缺口 %s 未登记", kind)
		}
	}
	if validGap("F08_OTHER") {
		t.Fatal("不得新增未登记缺口")
	}
}
