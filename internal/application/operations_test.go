// 03–07 目录用例边界的表驱动正反例；窄端口由桩实现，不触达数据库或外部权威。
package application

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// partScope 是可信作用域的固定构造，测试不以自报身份头替代作用域。
func partScope() domain.Scope {
	return domain.Scope{TenantID: "tenant", EnvironmentRef: "env"}
}

// partBody 返回原明文字节与按 RFC 9530 编码的 Content-Digest，不复用阶段证据。
func partBody(t *testing.T) ([]byte, string, string, int64) {
	t.Helper()
	body := []byte("artifact-part-original-bytes")
	raw, err := hex.DecodeString(strings.TrimPrefix(domain.ContentDigest(body), domain.DigestPrefix))
	if err != nil {
		t.Fatalf("解析认证摘要失败: %v", err)
	}
	digest := "sha-256=:" + base64.StdEncoding.EncodeToString(raw) + ":"
	return body, partMediaType, digest, int64(len(body))
}

// partObservation 构造权威只读观测；四项段态之外不推断任何状态。
func partObservation(state string, qualified bool) PartObservation {
	size := int64(27)
	digest := domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength)
	return PartObservation{UploadID: "up_1", PartNo: domain.ManifestFirstSlot,
		State: state, SizeBytes: &size, Digest: &digest,
		WriteEligible: qualified, AuthoritativeNotStarted: qualified, NoInFlightWriter: qualified}
}

type stubPartPort struct {
	observed  PartObservation
	readErr   error
	written   PartObservation
	writeErr  error
	writes    int
	writeBody []byte
}

func (p *stubPartPort) Read(context.Context, PartQuery) (PartObservation, error) {
	return p.observed, p.readErr
}

func (p *stubPartPort) Write(_ context.Context, _ PartQuery, body []byte) (PartObservation, error) {
	p.writes++
	p.writeBody = append([]byte(nil), body...)
	return p.written, p.writeErr
}

func faultCode(err error) int {
	var fault *specconst.Fault
	if errors.As(err, &fault) {
		return fault.Code()
	}
	return 0
}

// TestPartReadOnlyVerifiedCarriesFacts 复核只读查证只有 VERIFIED 带实际长度与摘要。
func TestPartReadOnlyVerifiedCarriesFacts(t *testing.T) {
	cases := []struct {
		name     string
		state    string
		wantData bool
	}{
		{"仅 VERIFIED 回显事实", domain.PartVerified, true},
		{"PENDING 不回显事实", domain.PartPending, false},
		{"INTENT 不回显事实", domain.PartIntent, false},
		{"UNKNOWN 不回显事实", domain.PartUnknown, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := &stubPartPort{observed: partObservation(tc.state, false)}
			useCases, err := NewPartUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			state, err := useCases.Read(context.Background(),
				PartQuery{Scope: partScope(), UploadID: "up_1", PartNo: domain.ManifestFirstSlot})
			if err != nil {
				t.Fatalf("只读查证失败: %v", err)
			}
			if (state.SizeBytes != nil && state.Digest != nil) != tc.wantData {
				t.Fatalf("长度／摘要回显不合规: %+v", state)
			}
			if state.State != tc.state || port.writes != 0 {
				t.Fatal("只读查证不得改写段态或触发物理写")
			}
		})
	}
}

// TestPartUploadWriteDecision 复核 PENDING 续写资格与其余段态不触发第二次物理写。
func TestPartUploadWriteDecision(t *testing.T) {
	cases := []struct {
		name      string
		state     string
		qualified bool
		readErr   error
		wantWrite int
		wantCode  int
	}{
		{"权威资格齐备才续写原字节", domain.PartPending, true, nil, 1, 0},
		{"PENDING 但无当前写资格", domain.PartPending, false, nil, 0, specconst.Forbidden},
		{"VERIFIED 幂等不重写", domain.PartVerified, true, nil, 0, 0},
		{"INTENT 不再物理写", domain.PartIntent, true, nil, 0, specconst.ConflictState},
		{"UNKNOWN 不再物理写", domain.PartUnknown, true, nil, 0, specconst.ConflictState},
		{"查证超时不再物理写", domain.PartPending, true,
			specconst.New(specconst.UpstreamTimeout), 0, specconst.UpstreamTimeout},
		{"查证 404001 不再物理写", domain.PartPending, true,
			specconst.New(specconst.NotFound), 0, specconst.NotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := &stubPartPort{observed: partObservation(tc.state, tc.qualified),
				readErr: tc.readErr, written: partObservation(domain.PartVerified, false)}
			useCases, err := NewPartUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			body, mediaType, digest, length := partBody(t)
			state, err := useCases.Upload(context.Background(),
				PartQuery{Scope: partScope(), UploadID: "up_1", PartNo: domain.ManifestFirstSlot},
				mediaType, length, digest, body)
			if faultCode(err) != tc.wantCode {
				t.Fatalf("期望错误码 %d，实际 %v", tc.wantCode, err)
			}
			if port.writes != tc.wantWrite {
				t.Fatalf("物理写次数 %d，期望 %d", port.writes, tc.wantWrite)
			}
			if tc.wantWrite == 1 && string(port.writeBody) != string(body) {
				t.Fatal("续写须为原字节，不得换段键或改正文")
			}
			if tc.wantWrite == 0 && state.State != "" && state.State != tc.state {
				t.Fatal("未写的段态应保留原状态")
			}
			if tc.wantCode != 0 && (state.SizeBytes != nil || state.Digest != nil) {
				t.Fatal("失败关闭不回显未确证的实际长度／摘要")
			}
		})
	}
}

// TestPartUploadBodyShape 复核媒体类型、Content-Length、Content-Digest 与固定段计划。
func TestPartUploadBodyShape(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*string, *int64, *string, *[]byte, *PartQuery)
		code   int
	}{
		{"边界内通过", func(*string, *int64, *string, *[]byte, *PartQuery) {}, 0},
		{"媒体类型不符", func(m *string, _ *int64, _ *string, _ *[]byte, _ *PartQuery) {
			*m = specconst.JSONMediaType
		}, specconst.InvalidFormat},
		{"Content-Length 不符", func(_ *string, l *int64, _ *string, _ *[]byte, _ *PartQuery) {
			*l++
		}, specconst.InvalidFormat},
		{"摘要前缀不符", func(_ *string, _ *int64, d *string, _ *[]byte, _ *PartQuery) {
			*d = "sha-512=:AA==:"
		}, specconst.InvalidFormat},
		{"摘要与原字节不符", func(_ *string, _ *int64, d *string, _ *[]byte, _ *PartQuery) {
			*d = "sha-256=:" + base64.StdEncoding.EncodeToString(make([]byte, 32)) + ":"
		}, specconst.Invalid},
		{"段号低于固定计划", func(_ *string, _ *int64, _ *string, _ *[]byte, q *PartQuery) {
			q.PartNo = 0
		}, specconst.Invalid},
		{"段号超出固定计划", func(_ *string, _ *int64, _ *string, _ *[]byte, q *PartQuery) {
			q.PartNo = partPlanSlots + 1
		}, specconst.Invalid},
		{"作用域缺失", func(_ *string, _ *int64, _ *string, _ *[]byte, q *PartQuery) {
			q.Scope = domain.Scope{}
		}, specconst.Invalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := &stubPartPort{observed: partObservation(domain.PartPending, true),
				written: partObservation(domain.PartVerified, false)}
			useCases, err := NewPartUseCases(port)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			body, mediaType, digest, length := partBody(t)
			q := PartQuery{Scope: partScope(), UploadID: "up_1", PartNo: domain.ManifestFirstSlot}
			tc.mutate(&mediaType, &length, &digest, &body, &q)
			_, err = useCases.Upload(context.Background(), q, mediaType, length, digest, body)
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
			wantWrites := 0
			if tc.code == 0 {
				wantWrites = 1
			}
			if port.writes != wantWrites {
				t.Fatalf("形状不符仍触发物理写 %d 次", port.writes)
			}
		})
	}
}

// TestPartUseCasesFailClosed 复核缺端口时不允许启动段上传能力。
func TestPartUseCasesFailClosed(t *testing.T) {
	if _, err := NewPartUseCases(nil); faultCode(err) != specconst.DependencyDown {
		t.Fatal("缺权威段端口应按已登记码失败关闭")
	}
}

// vectorSubmissionKey 是 4.2 已复核跨语言向量的原提交键，不在此另造键格式。
const vectorSubmissionKey = "artifact-submit-v1-f45540064645f5e5d1697733609c86e1b4bc5b313d3306363fb1b5901adf180a"

type stubOperationPort struct {
	facts       CommitFacts
	originalErr error
	accepted    OperationReceipt
	acceptErr   error
	readValue   OperationReceipt
	readErr     error
	accepts     int
}

func (p *stubOperationPort) Original(context.Context, domain.Scope, string) (CommitFacts, error) {
	return p.facts, p.originalErr
}

func (p *stubOperationPort) Accept(context.Context, CommitRequest) (OperationReceipt, error) {
	p.accepts++
	return p.accepted, p.acceptErr
}

func (p *stubOperationPort) Read(context.Context, domain.Scope, string) (OperationReceipt, error) {
	return p.readValue, p.readErr
}

// operationPort 构造已受理的权威桩，原批次事实与受理回执分离。
func operationPort(t *testing.T) (*stubOperationPort, string) {
	t.Helper()
	commit, err := domain.DeriveCommitKey(vectorSubmissionKey)
	if err != nil {
		t.Fatalf("派生封存键失败: %v", err)
	}
	return &stubOperationPort{facts: CommitFacts{SubmissionKey: vectorSubmissionKey,
		AllPartsVerified: true}, accepted: OperationReceipt{OperationID: "op_1",
		SubmissionID: "sub_1", Status: domain.OperationAccepted}}, commit
}

// TestOperationAccept 复核 commit_key 派生、全段验证与 202 不生成证明。
func TestOperationAccept(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(*stubOperationPort, *CommitRequest)
		wantCode int
		wantCall int
	}{
		{"原键受理成功", func(*stubOperationPort, *CommitRequest) {}, 0, 1},
		{"换键或错键不受理", func(_ *stubOperationPort, r *CommitRequest) {
			r.CommitKey += "-other"
		}, specconst.ConflictState, 0},
		{"全段未验证不受理", func(p *stubOperationPort, _ *CommitRequest) {
			p.facts.AllPartsVerified = false
		}, specconst.ConflictState, 0},
		{"原批次事实缺失不受理", func(p *stubOperationPort, _ *CommitRequest) {
			p.facts.SubmissionKey = ""
		}, specconst.ConflictState, 0},
		{"缺封存原键", func(_ *stubOperationPort, r *CommitRequest) {
			r.CommitKey = ""
		}, specconst.Missing, 0},
		{"作用域不合法", func(_ *stubOperationPort, r *CommitRequest) {
			r.Scope = domain.Scope{}
		}, specconst.Missing, 0},
		{"权威事实超时不推断未写", func(p *stubOperationPort, _ *CommitRequest) {
			p.originalErr = specconst.New(specconst.UpstreamTimeout)
		}, specconst.UpstreamTimeout, 0},
		{"受理应答 404001 不推断未写", func(p *stubOperationPort, _ *CommitRequest) {
			p.acceptErr = specconst.New(specconst.NotFound)
		}, specconst.NotFound, 1},
		{"受理回执夹带证明被拒", func(p *stubOperationPort, _ *CommitRequest) {
			p.accepted.ProofRef = "proof-other"
		}, specconst.DependencyDown, 1},
		{"受理回执伪造成失败被拒", func(p *stubOperationPort, _ *CommitRequest) {
			p.accepted.FailureCode = "fake-failure"
		}, specconst.DependencyDown, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub, key := operationPort(t)
			useCases, err := NewOperationUseCases(stub)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			req := CommitRequest{Scope: partScope(), SubmissionID: "sub_1", CommitKey: key}
			tc.mutate(stub, &req)
			receipt, err := useCases.Accept(context.Background(), req)
			if faultCode(err) != tc.wantCode {
				t.Fatalf("期望错误码 %d，实际 %v", tc.wantCode, err)
			}
			if stub.accepts != tc.wantCall {
				t.Fatalf("受理次数 %d，期望 %d", stub.accepts, tc.wantCall)
			}
			if tc.wantCode != 0 {
				return
			}
			if receipt.Status != domain.OperationAccepted || receipt.ProofRef != "" ||
				receipt.FailureCode != "" {
				t.Fatal("202 只表示受理，不得生成证明或失败码")
			}
		})
	}
}

// TestOperationReadExclusive 复核五条状态、proof 与 failure_code 的排他语义。
func TestOperationReadExclusive(t *testing.T) {
	cases := []struct {
		name        string
		status      string
		proof       string
		failure     string
		readErr     error
		wantCode    int
		wantProof   bool
		wantFailure bool
	}{
		{"ACCEPTED 无证明", domain.OperationAccepted, "p_1", "f_1", nil, 0, false, false},
		{"VERIFYING 无证明", domain.OperationVerifying, "p_1", "f_1", nil, 0, false, false},
		{"SUCCEEDED 仅附 proof", domain.OperationSucceeded, "p_1", "f_1", nil, 0, true, false},
		{"FAILED 仅附 failure_code", domain.OperationFailed, "p_1", "f_1", nil, 0, false, true},
		{"RECOVERY_REQUIRED 不伪造失败", domain.OperationRecoveryRequired, "", "", nil, 0, false, false},
		{"未登记状态失败关闭", "UNKNOWN", "p_1", "f_1", nil, specconst.DependencyDown, false, false},
		{"超时不推断未写", domain.OperationAccepted, "", "",
			specconst.New(specconst.UpstreamTimeout), specconst.UpstreamTimeout, false, false},
		{"404001 不伪造未提交结论", domain.OperationAccepted, "", "",
			specconst.New(specconst.NotFound), specconst.NotFound, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubOperationPort{readValue: OperationReceipt{OperationID: "op_1",
				SubmissionID: "sub_1", Status: tc.status, ProofRef: tc.proof,
				FailureCode: tc.failure}, readErr: tc.readErr}
			useCases, err := NewOperationUseCases(stub)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			receipt, err := useCases.Read(context.Background(), partScope(), "op_1")
			if faultCode(err) != tc.wantCode {
				t.Fatalf("期望错误码 %d，实际 %v", tc.wantCode, err)
			}
			if tc.wantCode != 0 {
				return
			}
			if (receipt.ProofRef != "") != tc.wantProof || (receipt.FailureCode != "") != tc.wantFailure {
				t.Fatalf("证明／失败码排他语义不合规: %+v", receipt)
			}
		})
	}
}

type stubEvidencePort struct {
	result EvidenceResult
	err    error
	calls  int
}

func (p *stubEvidencePort) Lookup(context.Context, FactCoordinates) (EvidenceResult, error) {
	p.calls++
	return p.result, p.err
}

type stubEvidenceQualifier struct {
	err   error
	calls int
}

func (q *stubEvidenceQualifier) Verify(context.Context, FactCoordinates) error {
	q.calls++
	return q.err
}

// evidenceCoordinates 返回原六坐标、evidence_use 与注入的阶段占位值。
func evidenceCoordinates(use string) FactCoordinates {
	return FactCoordinates{Scope: partScope(), TaskID: "task_1", AttemptID: "attempt_1",
		SourceKind: "kind_1", ExecutionID: "execution_1", Epoch: 1, Purpose: "purpose_1",
		EvidenceUse: use, Phase: "placeholder-phase"}
}

// acceptanceEvidence 是锁外核验后的限时完整性证据，不含正文或恢复许可。
func acceptanceEvidence(proof string) EvidenceResult {
	return EvidenceResult{Use: EvidenceUseAcceptance, ProofRef: proof, EvidenceRef: "ev_1",
		VersionIDs: []string{"v_1"}, RetentionRevision: 1, CheckedAt: "2026-12-30T00:00:00Z",
		ExpiresAt: "2026-12-30T00:05:00Z"}
}

// evidenceFixture 把坐标、权威查证与阶段资格打包，便于分段构造正反例。
type evidenceFixture struct {
	c         *FactCoordinates
	port      *stubEvidencePort
	qualifier *stubEvidenceQualifier
}

type evidenceCase struct {
	name         string
	mutate       func(*evidenceFixture)
	wantCode     int
	wantVerify   int
	wantLookup   int
	wantEvidence bool
	wantProof    string
}

// evidenceShapeCases 是分层、坐标与阶段资格的正反例。
func evidenceShapeCases() []evidenceCase {
	return []evidenceCase{
		{"FACT 只回原提交事实", func(*evidenceFixture) {}, 0, 1, 1, false, "proof_1"},
		{"ACCEPTANCE 附限时完整性证据", func(f *evidenceFixture) {
			f.c.EvidenceUse, f.c.ProofRef = EvidenceUseAcceptance, "proof_1"
			f.port.result = acceptanceEvidence("proof_1")
		}, 0, 1, 1, true, "proof_1"},
		{"缺原坐标不进入权威查证", func(f *evidenceFixture) {
			f.c.ExecutionID = ""
		}, specconst.Missing, 0, 0, false, ""},
		{"缺 evidence_use 不进入权威查证", func(f *evidenceFixture) {
			f.c.EvidenceUse = ""
		}, specconst.Missing, 0, 0, false, ""},
		{"未知 evidence_use 失败关闭", func(f *evidenceFixture) {
			f.c.EvidenceUse = "OTHER"
		}, specconst.Invalid, 0, 0, false, ""},
		{"纪元未知填零失败关闭", func(f *evidenceFixture) {
			f.c.Epoch = 0
		}, specconst.Invalid, 0, 0, false, ""},
		{"越界不披露存在性", func(f *evidenceFixture) {
			f.c.Scope = domain.Scope{}
		}, specconst.NotFound, 0, 0, false, ""},
		{"阶段证据跨阶段复用被拒", func(f *evidenceFixture) {
			f.c.Phase = "other-phase"
		}, specconst.Forbidden, 0, 0, false, ""},
		{"ACCEPTANCE 缺 proof_ref 被拒", func(f *evidenceFixture) {
			f.c.EvidenceUse = EvidenceUseAcceptance
		}, specconst.Invalid, 0, 0, false, ""},
		{"proof_ref 错配不回其他证明", func(f *evidenceFixture) {
			f.c.ProofRef = "proof_2"
		}, specconst.NotFound, 1, 1, false, ""},
		{"限时证据缺锚点失败关闭", func(f *evidenceFixture) {
			f.c.EvidenceUse, f.c.ProofRef = EvidenceUseAcceptance, "proof_1"
			f.port.result = EvidenceResult{Use: EvidenceUseAcceptance, ProofRef: "proof_1"}
		}, specconst.BadUpstream, 1, 1, false, ""},
	}
}

// evidenceFaultCases 是权威故障分流与「不重发外部副作用」的正反例。
func evidenceFaultCases() []evidenceCase {
	return []evidenceCase{
		{"身份权威 503002 不重发", func(f *evidenceFixture) {
			f.qualifier.err = ClassifyAuthorityFault("identity")
		}, specconst.PolicyDown, 1, 0, false, ""},
		{"资格权威 503003 不重发", func(f *evidenceFixture) {
			f.qualifier.err = ClassifyAuthorityFault("eligibility")
		}, specconst.DependencyDown, 1, 0, false, ""},
		{"主库 503001 不重发", func(f *evidenceFixture) {
			f.qualifier.err = ClassifyAuthorityFault("database")
		}, specconst.DatabaseDown, 1, 0, false, ""},
		{"坏响应 502001 不重发", func(f *evidenceFixture) {
			f.qualifier.err = ClassifyAuthorityFault("bad_response")
		}, specconst.BadUpstream, 1, 0, false, ""},
		{"超时 504001 不重发", func(f *evidenceFixture) {
			f.qualifier.err = ClassifyAuthorityFault("timeout")
		}, specconst.UpstreamTimeout, 1, 0, false, ""},
		{"404001 不推断未写", func(f *evidenceFixture) {
			f.port.err = specconst.New(specconst.NotFound)
		}, specconst.NotFound, 1, 1, false, ""},
	}
}

// TestEvidenceLookup 复核 FACT／ACCEPTANCE 分层、原六坐标与错误分类分流。
func TestEvidenceLookup(t *testing.T) {
	cases := append(evidenceShapeCases(), evidenceFaultCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := &stubEvidencePort{result: EvidenceResult{Use: EvidenceUseFact,
				ProofRef: "proof_1", EvidenceRef: "ev_1", ExpiresAt: "2026-12-30T00:05:00Z"}}
			qualifier := &stubEvidenceQualifier{}
			useCases, err := NewEvidenceUseCases(port, qualifier, "placeholder-phase")
			if err != nil {
				t.Fatalf("装配证据用例失败: %v", err)
			}
			c := evidenceCoordinates(EvidenceUseFact)
			tc.mutate(&evidenceFixture{c: &c, port: port, qualifier: qualifier})
			result, err := useCases.Lookup(context.Background(), c)
			if faultCode(err) != tc.wantCode {
				t.Fatalf("期望错误码 %d，实际 %v", tc.wantCode, err)
			}
			if qualifier.calls != tc.wantVerify || port.calls != tc.wantLookup {
				t.Fatalf("资格核验 %d 次／查证 %d 次，期望 %d／%d", qualifier.calls,
					port.calls, tc.wantVerify, tc.wantLookup)
			}
			if tc.wantCode != 0 {
				return
			}
			if result.ProofRef != tc.wantProof || (result.EvidenceRef != "") != tc.wantEvidence {
				t.Fatalf("证据分层不合规: %+v", result)
			}
		})
	}
}

// TestClassifyAuthorityFault 复核 ASA-08 权威故障只使用已登记编号。
func TestClassifyAuthorityFault(t *testing.T) {
	cases := []struct {
		source string
		code   int
	}{
		{"database", specconst.DatabaseDown}, {"identity", specconst.PolicyDown},
		{"engine", specconst.PolicyDown}, {"eligibility", specconst.DependencyDown},
		{"visibility", specconst.DependencyDown}, {"bad_response", specconst.BadUpstream},
		{"timeout", specconst.UpstreamTimeout}, {"unknown", specconst.DependencyDown},
	}
	for _, tc := range cases {
		t.Run(tc.source, func(t *testing.T) {
			if code := faultCode(ClassifyAuthorityFault(tc.source)); code != tc.code {
				t.Fatalf("期望错误码 %d，实际 %d", tc.code, code)
			}
		})
	}
	if _, err := NewEvidenceUseCases(nil, nil, "placeholder-phase"); faultCode(err) != specconst.DependencyDown {
		t.Fatal("缺权威证据端口应按已登记码失败关闭")
	}
}
