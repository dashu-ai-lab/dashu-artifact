// AVI-05–AVI-08 的表驱动正反例；桩端口不签发票据 URL 之外的正文或对象直链。
package application

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

type stubTicketPort struct {
	authorizeE error
	evidenceE  error
	originalE  error
	issueE     error
	evidence   TicketEvidence
	lookup     TicketLookup
	receipt    TicketReceipt
	authorizes int
	issues     int
}

func (p *stubTicketPort) Authorize(context.Context, TicketRequest) error {
	p.authorizes++
	return p.authorizeE
}

func (p *stubTicketPort) Evidence(context.Context, TicketRequest) (TicketEvidence, error) {
	return p.evidence, p.evidenceE
}

func (p *stubTicketPort) Original(context.Context, TicketRequest) (TicketLookup, error) {
	return p.lookup, p.originalE
}

func (p *stubTicketPort) Issue(context.Context, TicketRequest) (TicketReceipt, error) {
	p.issues++
	return p.receipt, p.issueE
}

func ticketRequest() TicketRequest {
	return TicketRequest{Scope: visibilityScope(), IdempotencyKey: "key_1",
		VersionID: "v_1", Digest: domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength),
		Action: domain.TicketActionRead, SubjectRef: "subject_1", DeviceRef: "device_1",
		ProjectRef: "project_1"}
}

func ticketPort() *stubTicketPort {
	return &stubTicketPort{evidence: TicketEvidence{State: "ACCEPTED", ProofRef: "proof_1",
		URL: "https://placeholder.example/ticket_1", ExpiresAt: "2026-12-30T00:05:00Z",
		VersionID: "v_1", Digest: domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength),
		Action: domain.TicketActionRead},
		receipt: TicketReceipt{URL: "https://placeholder.example/ticket_1",
			ExpiresAt: "2026-12-30T00:05:00Z", Artifact: "art_1"}}
}

type ticketCase struct {
	name       string
	mutate     func(*stubTicketPort, *TicketRequest)
	code       int
	wantIssues int
}

// ticketShapeCases 是唯一动作、确切 Ref 与同参重放的正反例。
func ticketShapeCases() []ticketCase {
	return []ticketCase{
		{"首次签发", func(*stubTicketPort, *TicketRequest) {}, 0, 1},
		{"同参重放回原回执", func(p *stubTicketPort, _ *TicketRequest) {
			p.lookup = TicketLookup{Receipt: p.receipt, Exists: true}
		}, 0, 0},
		{"已过期 409001 无旧 URL", func(p *stubTicketPort, _ *TicketRequest) {
			p.lookup = TicketLookup{Receipt: p.receipt, Exists: true, Expired: true}
		}, specconst.ConflictState, 0},
		{"原截止被续长", func(p *stubTicketPort, _ *TicketRequest) {
			p.lookup = TicketLookup{Receipt: TicketReceipt{URL: p.receipt.URL,
				ExpiresAt: "2026-12-31T00:05:00Z"}, Exists: true}
		}, specconst.ConflictState, 0},
		{"动作错绑不转交 URL", func(p *stubTicketPort, _ *TicketRequest) {
			p.evidence.Action = domain.TicketActionDownload
		}, specconst.DependencyDown, 0},
		{"A4 证据未获准", func(p *stubTicketPort, _ *TicketRequest) {
			p.evidence.State = "PENDING"
		}, specconst.DependencyDown, 0},
		{"确切 Ref 错配", func(p *stubTicketPort, _ *TicketRequest) {
			p.evidence.VersionID = "v_2"
		}, specconst.DependencyDown, 0},
		{"摘要错配", func(p *stubTicketPort, _ *TicketRequest) {
			p.evidence.Digest = "BAD"
		}, specconst.DependencyDown, 0},
		{"非唯一动作", func(_ *stubTicketPort, r *TicketRequest) {
			r.Action = "OTHER"
		}, specconst.Invalid, 0},
		{"缺设备绑定", func(_ *stubTicketPort, r *TicketRequest) {
			r.DeviceRef = ""
		}, specconst.Invalid, 0},
	}
}

// ticketFaultCases 是逐次验权与权威故障分流的正反例。
func ticketFaultCases() []ticketCase {
	return []ticketCase{
		{"每次重放逐次验权", func(p *stubTicketPort, _ *TicketRequest) {
			p.lookup = TicketLookup{Receipt: p.receipt, Exists: true}
		}, 0, 0},
		{"权限来源 503002", func(p *stubTicketPort, _ *TicketRequest) {
			p.authorizeE = specconst.New(specconst.PolicyDown)
		}, specconst.PolicyDown, 0},
		{"签发权威 504001", func(p *stubTicketPort, _ *TicketRequest) {
			p.issueE = specconst.New(specconst.UpstreamTimeout)
		}, specconst.UpstreamTimeout, 1},
	}
}

// TestTicketIssue 复核票据绑定、绝对截止与控制面三字段边界。
func TestTicketIssue(t *testing.T) {
	cases := append(ticketShapeCases(), ticketFaultCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := ticketPort()
			req := ticketRequest()
			tc.mutate(port, &req)
			useCases, err := NewTicketUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			receipt, err := useCases.Issue(context.Background(), req)
			wantAuth := 1
			if tc.code == specconst.Invalid {
				wantAuth = 0
			}
			if faultCode(err) != tc.code || port.issues != tc.wantIssues ||
				port.authorizes != wantAuth {
				t.Fatalf("期望错误码 %d／签发 %d 次／验权 %d 次，实际 %v／%d／%d",
					tc.code, tc.wantIssues, wantAuth, err, port.issues, port.authorizes)
			}
			if tc.code != 0 {
				return
			}
			if receipt.URL == "" || receipt.ExpiresAt != port.evidence.ExpiresAt ||
				receipt.Artifact == "" {
				t.Fatalf("票据三字段不合规: %+v", receipt)
			}
		})
	}
}

// TestTicketPublicShape 复核公开 Ticket 只保留三字段，不新增字段或正文代理。
func TestTicketPublicShape(t *testing.T) {
	if fields := reflect.TypeOf(TicketReceipt{}).NumField(); fields != 3 {
		t.Fatalf("公开 Ticket 字段数 %d，期望 3", fields)
	}
}

type stubSourcePort struct {
	verifyE  error
	mu       sync.Mutex
	branches map[string]Branch
}

func (p *stubSourcePort) Verify(context.Context, SourceClosure, string) error {
	return p.verifyE
}

func (p *stubSourcePort) Continue(_ context.Context, parent ParentRef,
	attempt AttemptRef) (Branch, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.branches == nil {
		p.branches = map[string]Branch{}
	}
	branch := Branch{VersionID: "v_" + attempt.AttemptID,
		ParentVersionID: parent.VersionID, SubmissionKey: attempt.SubmissionKey}
	p.branches[attempt.AttemptID] = branch
	return branch, nil
}

func sourceClosure() SourceClosure {
	digest := domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength)
	return SourceClosure{Scope: visibilityScope(), ArtifactID: "art_1",
		Slots: []SourceSlot{{Slot: 1, Digest: digest, Sources: []string{"source_1"}}}}
}

func parentRef() ParentRef {
	return ParentRef{TaskID: "task_1", VersionID: "v_1",
		Digest:        domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength),
		SubmissionKey: "old-key", PreviewDigest: domain.DigestPrefix +
			strings.Repeat("b", domain.DigestHexLength)}
}

func attemptRef(id string) AttemptRef {
	return AttemptRef{AttemptID: id, SubmissionKey: "new-key-" + id,
		PreviewDigest: domain.DigestPrefix + strings.Repeat("b", domain.DigestHexLength)}
}

// TestSourceGateBlocksAllEntries 复核仅撤权一项来源即阻断全部读侧入口。
func TestSourceGateBlocksAllEntries(t *testing.T) {
	entries := []string{EntryList, EntryDetail, EntryTicket, EntryHead, EntryRange,
		EntryDownload, EntryContinue}
	cases := []struct {
		name string
		err  error
		code int
	}{
		{"来源全部获准", nil, 0},
		{"仅撤权一项来源", specconst.New(specconst.Forbidden), specconst.Forbidden},
		{"来源权威不可用", specconst.New(specconst.DependencyDown), specconst.DependencyDown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := &stubSourcePort{verifyE: tc.err}
			useCases, err := NewSourceClosureUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			for _, entry := range entries {
				if code := faultCode(useCases.Gate(context.Background(), sourceClosure(),
					"subject_1", entry)); code != tc.code {
					t.Fatalf("入口 %s 期望错误码 %d，实际 %d", entry, tc.code, code)
				}
			}
		})
	}
}

// TestSourceLockBoundary 复核默认策略、空来源证明与 INDEPENDENT 不得自指定。
func TestSourceLockBoundary(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*SourceClosure)
		code   int
	}{
		{"默认 FOLLOW_SOURCE", func(*SourceClosure) {}, 0},
		{"自指定 INDEPENDENT 被拒", func(c *SourceClosure) {
			c.Policy = SourceIndependent
		}, specconst.Forbidden},
		{"空来源无可信证明被拒", func(c *SourceClosure) {
			c.Slots[0].Sources = nil
		}, specconst.Forbidden},
		{"空来源由窄执行事实证明", func(c *SourceClosure) {
			c.Slots[0].Sources = nil
			c.Slots[0].EmptySourceProof = true
		}, 0},
		{"slot 不连续被拒", func(c *SourceClosure) {
			c.Slots[0].Slot = 2
		}, specconst.Invalid},
		{"缺来源摘要被拒", func(c *SourceClosure) {
			c.Slots[0].Digest = "BAD"
		}, specconst.Invalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := sourceClosure()
			tc.mutate(&c)
			useCases, err := NewSourceClosureUseCases(&stubSourcePort{})
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			if code := faultCode(useCases.Lock(&c)); code != tc.code {
				t.Fatalf("期望错误码 %d，实际 %d", tc.code, code)
			}
			if tc.code == 0 && c.Policy != SourceFollow {
				t.Fatal("默认策略须为 FOLLOW_SOURCE")
			}
		})
	}
}

// TestConcurrentContinuationBranches 复核并发同父续改形成不可变分支。
func TestConcurrentContinuationBranches(t *testing.T) {
	port := &stubSourcePort{}
	useCases, err := NewSourceClosureUseCases(port)
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	const goroutines = 8
	branches := make([]Branch, goroutines)
	var group sync.WaitGroup
	for index := range branches {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			branches[i], _ = useCases.Continue(context.Background(), parentRef(),
				attemptRef(string(rune('a'+i))))
		}(index)
	}
	group.Wait()
	seen := map[string]bool{}
	for _, branch := range branches {
		if branch.ParentVersionID != "v_1" || branch.VersionID == "v_1" ||
			seen[branch.VersionID] {
			t.Fatalf("续改分支不是不可变独立分支: %+v", branch)
		}
		seen[branch.VersionID] = true
	}
	if len(seen) != goroutines {
		t.Fatalf("独立分支 %d 个，期望 %d 个", len(seen), goroutines)
	}
}

// TestOldAttemptKeyNoWriteLicense 复核旧尝试原键不得获得新成果写许可。
func TestOldAttemptKeyNoWriteLicense(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*AttemptRef)
		code   int
	}{
		{"新尝试新键受理", func(*AttemptRef) {}, 0},
		{"复用旧提交键被拒", func(a *AttemptRef) {
			a.SubmissionKey = "old-key"
		}, specconst.Forbidden},
		{"预览摘要错配被拒", func(a *AttemptRef) {
			a.PreviewDigest = "BAD"
		}, specconst.Forbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			attempt := attemptRef("a")
			tc.mutate(&attempt)
			useCases, err := NewSourceClosureUseCases(&stubSourcePort{})
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			_, err = useCases.Continue(context.Background(), parentRef(), attempt)
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
		})
	}
}
