// AVI-01–AVI-04 的表驱动正反例；桩端口不回查 Engine、不缓存权限、不触达远端权威。
package application

import (
	"context"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

func visibilityScope() domain.Scope {
	return domain.Scope{TenantID: "tenant", EnvironmentRef: "env"}
}

func visibilityVersion(state string) VersionSummary {
	return VersionSummary{ID: "art_1", VersionID: "v_1", Name: "file.txt",
		MediaType: "text/plain", SizeBytes: 128, State: state,
		Digest: domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength)}
}

type stubVisibilityReadPort struct {
	authorizeE error
	cursorE    error
	listE      error
	versionE   error
	artifactE  error
	cursorOK   bool
	list       ListResult
	version    VersionSummary
	artifact   VersionSummary
	authorizes int
	lists      int
	lastLimit  int
}

func (p *stubVisibilityReadPort) Authorize(context.Context, ListQuery) error {
	p.authorizes++
	return p.authorizeE
}

func (p *stubVisibilityReadPort) CursorBinding(context.Context, ListQuery) (bool, error) {
	return p.cursorOK, p.cursorE
}

func (p *stubVisibilityReadPort) List(_ context.Context, q ListQuery) (ListResult, error) {
	p.lists++
	p.lastLimit = q.Limit
	return p.list, p.listE
}

func (p *stubVisibilityReadPort) Version(context.Context, domain.Scope,
	string, string, string) (VersionSummary, error) {
	return p.version, p.versionE
}

func (p *stubVisibilityReadPort) Artifact(context.Context, domain.Scope,
	string, string) (VersionSummary, error) {
	return p.artifact, p.artifactE
}

func visibilityPort() *stubVisibilityReadPort {
	return &stubVisibilityReadPort{cursorOK: true,
		list: ListResult{Items: []VersionSummary{visibilityVersion(VisibilityAccepted)},
			NextCursor: "next_1"},
		version:  visibilityVersion(VisibilityAccepted),
		artifact: visibilityVersion(VisibilityAccepted)}
}

type visibilityCase struct {
	name      string
	mutate    func(*stubVisibilityReadPort, *ListQuery)
	code      int
	wantLimit int
	wantItems int
	wantLists int
}

// visibilityShapeCases 是分页默认／上限、游标归属与隐藏边界的正反例。
func visibilityShapeCases() []visibilityCase {
	return []visibilityCase{
		{"默认 limit 50", func(*stubVisibilityReadPort, *ListQuery) {}, 0,
			domain.ListLimitDefault, 1, 1},
		{"上限 100 通过", func(_ *stubVisibilityReadPort, q *ListQuery) {
			q.Limit = domain.ListLimitMaximum
		}, 0, domain.ListLimitMaximum, 1, 1},
		{"超过上限拒绝分页", func(_ *stubVisibilityReadPort, q *ListQuery) {
			q.Limit = domain.ListLimitMaximum + 1
		}, specconst.Invalid, 0, 0, 0},
		{"缺主体拒绝分页", func(_ *stubVisibilityReadPort, q *ListQuery) {
			q.SubjectRef = ""
		}, specconst.Invalid, 0, 0, 0},
		{"游标来自其他权限修订", func(p *stubVisibilityReadPort, q *ListQuery) {
			q.Cursor, p.cursorOK = "cursor_1", false
		}, specconst.NotFound, 0, 0, 0},
		{"DEBUG 与取消批次不可见", func(p *stubVisibilityReadPort, _ *ListQuery) {
			p.list.Items = []VersionSummary{visibilityVersion("DEBUG"),
				visibilityVersion("QUARANTINED"), visibilityVersion(VisibilityAccepted)}
		}, 0, domain.ListLimitDefault, 1, 1},
	}
}

// visibilityFaultCases 是权限来源故障失败关闭的正反例。
func visibilityFaultCases() []visibilityCase {
	return []visibilityCase{
		{"权限来源 503002 不返回空列表", func(p *stubVisibilityReadPort, _ *ListQuery) {
			p.authorizeE = specconst.New(specconst.PolicyDown)
		}, specconst.PolicyDown, 0, 0, 0},
		{"权限来源 503003 不返回空列表", func(p *stubVisibilityReadPort, _ *ListQuery) {
			p.authorizeE = specconst.New(specconst.DependencyDown)
		}, specconst.DependencyDown, 0, 0, 0},
		{"列表权威 504001 不返回空列表", func(p *stubVisibilityReadPort, _ *ListQuery) {
			p.listE = specconst.New(specconst.UpstreamTimeout)
		}, specconst.UpstreamTimeout, 0, 0, 1},
	}
}

// TestVisibilityList 复核稳定游标、默认／上限与权威故障不伪装空列表。
func TestVisibilityList(t *testing.T) {
	cases := append(visibilityShapeCases(), visibilityFaultCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := visibilityPort()
			q := ListQuery{Scope: visibilityScope(), SubjectRef: "subject_1",
				PermissionRevision: "rev_1"}
			tc.mutate(port, &q)
			useCases, err := NewVisibilityUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			result, err := useCases.List(context.Background(), q)
			if faultCode(err) != tc.code || port.lists != tc.wantLists {
				t.Fatalf("期望错误码 %d／列表 %d 次，实际 %v／%d 次", tc.code,
					tc.wantLists, err, port.lists)
			}
			if tc.code != 0 {
				return
			}
			if port.lastLimit != tc.wantLimit || len(result.Items) != tc.wantItems {
				t.Fatalf("分页边界或可见项不合规: limit=%d items=%d", port.lastLimit,
					len(result.Items))
			}
			for _, item := range result.Items {
				if item.State != VisibilityAccepted || item.Name == "" || item.Digest == "" {
					t.Fatalf("元数据形状不合规: %+v", item)
				}
			}
		})
	}
}

// TestVisibilityExactVersionAndHead 复核确切版本、无获准 head 不挑版本。
func TestVisibilityExactVersionAndHead(t *testing.T) {
	cases := []struct {
		name        string
		mutate      func(*stubVisibilityReadPort)
		useArtifact bool
		code        int
	}{
		{"确切版本元数据", func(*stubVisibilityReadPort) {}, false, 0},
		{"当前获准 head 元数据", func(*stubVisibilityReadPort) {}, true, 0},
		{"DEBUG 版本不可见", func(p *stubVisibilityReadPort) {
			p.version.State = "DEBUG"
		}, false, specconst.NotFound},
		{"无获准 head 不挑版本", func(p *stubVisibilityReadPort) {
			p.artifact.VersionID = ""
		}, true, specconst.NotFound},
		{"权威不可用不降级", func(p *stubVisibilityReadPort) {
			p.authorizeE = specconst.New(specconst.DependencyDown)
		}, true, specconst.DependencyDown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := visibilityPort()
			tc.mutate(port)
			useCases, err := NewVisibilityUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			var version VersionSummary
			if tc.useArtifact {
				version, err = useCases.Artifact(context.Background(), visibilityScope(),
					"subject_1", "art_1")
			} else {
				version, err = useCases.Version(context.Background(), visibilityScope(),
					"subject_1", "art_1", "v_1")
			}
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
			if tc.code == 0 && (version.VersionID != "v_1" || port.authorizes != 1) {
				t.Fatalf("确切 Ref 或逐次验权不合规: %+v", version)
			}
		})
	}
}

type stubHeadDecisionPort struct {
	verifyE  error
	casE     error
	receipt  DecisionReceipt
	verifies int
	cas      int
}

func (p *stubHeadDecisionPort) Verify(context.Context, DecisionRequest) error {
	p.verifies++
	return p.verifyE
}

func (p *stubHeadDecisionPort) CompareAndCommit(context.Context,
	DecisionRequest) (DecisionReceipt, error) {
	p.cas++
	return p.receipt, p.casE
}

func decisionRequest() DecisionRequest {
	return DecisionRequest{Scope: visibilityScope(), CallerRef: "placeholder-decision-caller",
		DecisionRef: "decision_1", IdempotencyKey: "key_1", NewHeadRef: "head_1",
		AcceptedTaskID: "task_1", AcceptedAttemptID: "attempt_1"}
}

// TestHeadDecisionCAS 复核原决定身份、首次明确 null、CAS 冲突与同键异参。
func TestHeadDecisionCAS(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(*stubHeadDecisionPort, *DecisionRequest)
		code     int
		wantCAS  int
		wantHead string
	}{
		{"首次明确 null 成功", func(*stubHeadDecisionPort, *DecisionRequest) {}, 0, 1, "head_1"},
		{"普通续改调用方 403001", func(_ *stubHeadDecisionPort, r *DecisionRequest) {
			r.CallerRef = "placeholder-continue-caller"
		}, specconst.Forbidden, 0, ""},
		{"后续 head 比较", func(_ *stubHeadDecisionPort, r *DecisionRequest) {
			prior := "head_0"
			r.ExpectedHeadRef = &prior
		}, 0, 1, "head_1"},
		{"CAS 冲突持久 409001", func(p *stubHeadDecisionPort, _ *DecisionRequest) {
			p.receipt.Status = DecisionConflicted
			p.receipt.HeadRef = ""
		}, specconst.ConflictState, 1, ""},
		{"同键异参 409002", func(p *stubHeadDecisionPort, _ *DecisionRequest) {
			p.casE = specconst.New(specconst.KeyMismatch)
		}, specconst.KeyMismatch, 1, ""},
		{"锁外核验 503002", func(p *stubHeadDecisionPort, _ *DecisionRequest) {
			p.verifyE = specconst.New(specconst.PolicyDown)
		}, specconst.PolicyDown, 0, ""},
		{"缺已接纳坐标", func(_ *stubHeadDecisionPort, r *DecisionRequest) {
			r.AcceptedAttemptID = ""
		}, specconst.Missing, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := &stubHeadDecisionPort{receipt: DecisionReceipt{DecisionRef: "decision_1",
				Status: DecisionAccepted, HeadRef: "head_1"}}
			req := decisionRequest()
			tc.mutate(port, &req)
			useCases, err := NewHeadDecisionUseCases(port, "placeholder-decision-caller")
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			receipt, err := useCases.Decide(context.Background(), req)
			if faultCode(err) != tc.code || port.cas != tc.wantCAS {
				t.Fatalf("期望错误码 %d／CAS %d 次，实际 %v／%d 次", tc.code,
					tc.wantCAS, err, port.cas)
			}
			if tc.code == 0 && (receipt.HeadRef != tc.wantHead || port.verifies != 1) {
				t.Fatalf("head 决定回执不合规: %+v", receipt)
			}
		})
	}
}
