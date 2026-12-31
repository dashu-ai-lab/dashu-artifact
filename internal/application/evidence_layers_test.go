// ACT-04 三层证据的表驱动正反例；桩端口不触达正文、对象或远端权威。
package application

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

type stubIntegrityPort struct {
	fact      OriginalFact
	record    IntegrityCheckRecord
	originalE error
	verifyE   error
	appendE   error
	originals int
	verifies  int
	appends   int
}

func (p *stubIntegrityPort) Original(context.Context, string) (OriginalFact, error) {
	p.originals++
	return p.fact, p.originalE
}

func (p *stubIntegrityPort) OnlineVerify(context.Context,
	VerificationRequest) (IntegrityCheckRecord, error) {
	p.verifies++
	return p.record, p.verifyE
}

func (p *stubIntegrityPort) Append(context.Context, IntegrityCheckRecord) error {
	p.appends++
	return p.appendE
}

// integrityPort 构造三层分离的默认正向桩，在线证据与旧缓存不同键。
func integrityPort() *stubIntegrityPort {
	return &stubIntegrityPort{
		fact: OriginalFact{ProofRef: "proof_1", SubmissionID: "sub_1", OperationID: "op_1",
			ManifestDigest: domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength),
			VersionIDs:     []string{"v_1"}, ContentDestroyed: true},
		record: IntegrityCheckRecord{CheckID: "check_1", ProofRef: "proof_1",
			VersionSetDigest: domain.DigestPrefix + strings.Repeat("b", domain.DigestHexLength),
			Outcome:          IntegrityVerified, EvidenceRef: "ev_1", CheckedAt: 10, ExpiresAt: 20}}
}

func integrityRequest() VerificationRequest {
	return VerificationRequest{ProofRef: "proof_1", SubjectRef: "subject_1", Now: 10}
}

// TestReadOriginalTombstone 复核内容已销毁仍可查墓碑原事实，不伪造新证据。
func TestReadOriginalTombstone(t *testing.T) {
	cases := []struct {
		name    string
		proof   string
		err     error
		code    int
		wantErr bool
	}{
		{"内容已销毁仍回原事实", "proof_1", nil, 0, false},
		{"缺原证明引用", "", nil, specconst.Missing, true},
		{"权威 404001 不推断未写", "proof_1", specconst.New(specconst.NotFound),
			specconst.NotFound, true},
		{"权威超时不推断未写", "proof_1", specconst.New(specconst.UpstreamTimeout),
			specconst.UpstreamTimeout, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := integrityPort()
			port.originalE = tc.err
			useCases, err := NewIntegrityEvidenceUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			fact, err := useCases.ReadOriginal(context.Background(), tc.proof)
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
			if tc.wantErr {
				return
			}
			if !fact.ContentDestroyed || fact.ProofRef != "proof_1" || port.verifies != 0 ||
				port.appends != 0 {
				t.Fatalf("墓碑原事实或只追加边界不合规: %+v", fact)
			}
		})
	}
}

type integrityCase struct {
	name        string
	mutate      func(*stubIntegrityPort, *VerificationRequest)
	code        int
	wantAppends int
}

// integrityShapeCases 是本次在线证据与三层分离的正反例。
func integrityShapeCases() []integrityCase {
	return []integrityCase{
		{"在线核验后只追加一次", func(*stubIntegrityPort, *VerificationRequest) {}, 0, 1},
		{"缺主体不进入在线核验", func(_ *stubIntegrityPort, r *VerificationRequest) {
			r.SubjectRef = ""
		}, specconst.Missing, 0},
		{"缺主库时点不进入在线核验", func(_ *stubIntegrityPort, r *VerificationRequest) {
			r.Now = 0
		}, specconst.Missing, 0},
		{"旧缓存不得替代核验", func(p *stubIntegrityPort, r *VerificationRequest) {
			r.CachedCheckID = p.record.CheckID
		}, specconst.ConflictState, 0},
		{"ETag 不得替代核验", func(p *stubIntegrityPort, r *VerificationRequest) {
			r.ETag = "strong-etag"
			p.record.Outcome = IntegrityUnknown
		}, specconst.ConflictState, 0},
		{"当前 head 不得替代核验", func(p *stubIntegrityPort, r *VerificationRequest) {
			r.CurrentHead = "head_1"
			p.record.CheckID = ""
		}, specconst.ConflictState, 0},
		{"调用者摘要不得替代核验", func(p *stubIntegrityPort, r *VerificationRequest) {
			r.CallerDigest = p.record.VersionSetDigest
			p.record.VersionSetDigest = "BAD"
		}, specconst.ConflictState, 0},
		{"证明错配不回其他证据", func(p *stubIntegrityPort, _ *VerificationRequest) {
			p.record.ProofRef = "proof_2"
		}, specconst.ConflictState, 0},
		{"未知结论不与明确失败合并", func(p *stubIntegrityPort, _ *VerificationRequest) {
			p.record.Outcome = IntegrityUnknown
		}, specconst.ConflictState, 0},
		{"摘要错配结论", func(p *stubIntegrityPort, _ *VerificationRequest) {
			p.record.Outcome = IntegrityMismatch
		}, specconst.ConflictState, 0},
		{"过期结论", func(p *stubIntegrityPort, _ *VerificationRequest) {
			p.record.Outcome = IntegrityExpired
		}, specconst.ConflictState, 0},
		{"有效期不晚于查证时点", func(p *stubIntegrityPort, _ *VerificationRequest) {
			p.record.ExpiresAt = p.record.CheckedAt
		}, specconst.ConflictState, 0},
		{"证据来自查证时点之前", func(p *stubIntegrityPort, _ *VerificationRequest) {
			p.record.CheckedAt = 1
		}, specconst.ConflictState, 0},
	}
}

// integrityFaultCases 是权威故障分流与只追加失败关闭的正反例。
func integrityFaultCases() []integrityCase {
	return []integrityCase{
		{"在线核验超时不推断未写", func(p *stubIntegrityPort, _ *VerificationRequest) {
			p.verifyE = specconst.New(specconst.UpstreamTimeout)
		}, specconst.UpstreamTimeout, 0},
		{"在线核验 404001 不推断未写", func(p *stubIntegrityPort, _ *VerificationRequest) {
			p.verifyE = specconst.New(specconst.NotFound)
		}, specconst.NotFound, 0},
		{"只追加失败不返回正向证据", func(p *stubIntegrityPort, _ *VerificationRequest) {
			p.appendE = specconst.New(specconst.DatabaseDown)
		}, specconst.DatabaseDown, 1},
	}
}

// TestIntegrityVerify 复核每次在线核验、只追加与不回正文。
func TestIntegrityVerify(t *testing.T) {
	cases := append(integrityShapeCases(), integrityFaultCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := integrityPort()
			req := integrityRequest()
			tc.mutate(port, &req)
			useCases, err := NewIntegrityEvidenceUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			view, err := useCases.Verify(context.Background(), req)
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
			if port.appends != tc.wantAppends {
				t.Fatalf("只追加 %d 次，期望 %d 次", port.appends, tc.wantAppends)
			}
			if tc.code != 0 {
				return
			}
			if view.Layer != LayerIntegrityEvidence || view.CheckID != "check_1" ||
				view.ContentBytes != nil || !view.Original.ContentDestroyed ||
				view.ExpiresAt <= view.CheckedAt {
				t.Fatalf("三层证据视图不合规: %+v", view)
			}
		})
	}
}

// TestProofNotCredential 复核证明或限时证据不授正文读取或恢复写入。
func TestProofNotCredential(t *testing.T) {
	useCases, err := NewIntegrityEvidenceUseCases(integrityPort())
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	if code := faultCode(useCases.RejectProofAsCredential()); code != specconst.Forbidden {
		t.Fatalf("证明不得成为访问凭证，实际错误码 %d", code)
	}
}

// TestIntegrityCheckAppendOnly 静态断言运行时 SQL 对 integrity_check 只追加。
func TestIntegrityCheckAppendOnly(t *testing.T) {
	text, err := os.ReadFile("../infrastructure/postgres/runtime_sql.go")
	if err != nil {
		t.Fatalf("读取运行时 SQL 失败: %v", err)
	}
	code := transactionCode(text)
	forbidden := map[string]*regexp.Regexp{
		"更新历史查证": regexp.MustCompile(`(?i)UPDATE\s+artifact\.integrity_check`),
		"删除历史查证": regexp.MustCompile(`(?i)DELETE\s+FROM\s+artifact\.integrity_check`),
		"覆盖历史查证": regexp.MustCompile(`(?i)ON\s+CONFLICT[\s\S]*DO\s+UPDATE`),
	}
	for name, pattern := range forbidden {
		if pattern.MatchString(code) {
			t.Fatalf("integrity_check 出现 %s", name)
		}
	}
}
