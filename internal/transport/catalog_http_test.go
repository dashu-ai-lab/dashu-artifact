// 03–07 目录 HTTP 编解码的表驱动正反例；窄端口由桩实现，不触达适配器或外部权威。
package transport

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

type stubCatalogPartPort struct {
	observed application.PartObservation
	written  application.PartObservation
	writes   int
}

func (p *stubCatalogPartPort) Read(context.Context, application.PartQuery) (application.PartObservation, error) {
	return p.observed, nil
}

func (p *stubCatalogPartPort) Write(_ context.Context, _ application.PartQuery,
	_ []byte) (application.PartObservation, error) {
	p.writes++
	return p.written, nil
}

// catalogPartObservation 构造权威段态；写资格由权威观测给出，不由请求自报。
func catalogPartObservation(state string, qualified bool) application.PartObservation {
	size := int64(27)
	digest := domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength)
	return application.PartObservation{UploadID: "up_1", PartNo: domain.ManifestFirstSlot,
		State: state, SizeBytes: &size, Digest: &digest,
		WriteEligible: qualified, AuthoritativeNotStarted: qualified, NoInFlightWriter: qualified}
}

// catalogHandler 构造同一监听上的注入分面；未注入的能力保持失败关闭。
func catalogHandler(t *testing.T, opts CatalogOptions) http.Handler {
	t.Helper()
	useCases, err := application.NewUseCases(infrastructure.SystemClock{}, testDeps(allFacets(true)))
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	handler, err := NewMux(Options{UseCases: useCases, Authz: testAuthz(t), Catalog: opts,
		Scope:     domain.Scope{TenantID: "tenant", EnvironmentRef: "env"},
		CallerRef: "placeholder-caller"})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}
	return handler
}

// catalogPartBody 返回原字节与 sha-256=:...: 摘要头取值。
func catalogPartBody(t *testing.T) ([]byte, string) {
	t.Helper()
	body := []byte("artifact-part-original-bytes")
	raw, err := hex.DecodeString(strings.TrimPrefix(domain.ContentDigest(body), domain.DigestPrefix))
	if err != nil {
		t.Fatalf("解析认证摘要失败: %v", err)
	}
	return body, "sha-256=:" + base64.StdEncoding.EncodeToString(raw) + ":"
}

// catalogPartRequest 构造 03／04 的原路径与请求头，不夹带自报业务事实。
func catalogPartRequest(t *testing.T, method, path string, body []byte, digest string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(string(body)))
	req.Header.Set(specconst.HeaderContentType, "application/octet-stream")
	if digest != "" {
		req.Header.Set(contentDigestHeader, digest)
	}
	return req
}

// TestPartRoute 表驱动复核 03–04 的可证形状、错误分类与失败关闭。
func TestPartRoute(t *testing.T) {
	body, digest := catalogPartBody(t)
	badDigest := "sha-256=:" + base64.StdEncoding.EncodeToString(make([]byte, domain.DigestHexLength/2)) + ":"
	cases := []struct {
		name      string
		method    string
		path      string
		state     string
		qualified bool
		digest    string
		injected  bool
		wantCode  int
		wantWrite int
		wantFacts bool
	}{
		{"GET VERIFIED 带实际长度与摘要", http.MethodGet, pathUploads + "up_1/parts/1",
			domain.PartVerified, false, "", true, specconst.SuccessCode, 0, true},
		{"GET PENDING 不带实际长度与摘要", http.MethodGet, pathUploads + "up_1/parts/1",
			domain.PartPending, false, "", true, specconst.SuccessCode, 0, false},
		{"PUT 权威资格齐备才写原字节", http.MethodPut, pathUploads + "up_1/parts/1",
			domain.PartPending, true, digest, true, specconst.SuccessCode, 1, true},
		{"PUT 摘要错配不写", http.MethodPut, pathUploads + "up_1/parts/1",
			domain.PartPending, true, badDigest, true, specconst.Invalid, 0, false},
		{"PUT INTENT 不二次物理写", http.MethodPut, pathUploads + "up_1/parts/1",
			domain.PartIntent, true, digest, true, specconst.ConflictState, 0, false},
		{"PUT 无当前写资格不写", http.MethodPut, pathUploads + "up_1/parts/1",
			domain.PartPending, false, digest, true, specconst.Forbidden, 0, false},
		{"段号非法按 404001 失败关闭", http.MethodGet, pathUploads + "up_1/parts/abc",
			domain.PartVerified, false, "", true, specconst.NotFound, 0, false},
		{"未注入用例按 503003 失败关闭", http.MethodGet, pathUploads + "up_1/parts/1",
			domain.PartVerified, false, "", false, specconst.DependencyDown, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := &stubCatalogPartPort{observed: catalogPartObservation(tc.state, tc.qualified),
				written: catalogPartObservation(domain.PartVerified, false)}
			opts := CatalogOptions{}
			if tc.injected {
				parts, err := application.NewPartUseCases(port)
				if err != nil {
					t.Fatalf("装配段用例失败: %v", err)
				}
				opts.Parts = parts
			}
			handler := catalogHandler(t, opts)
			useBody := body
			if tc.method == http.MethodGet {
				useBody = nil
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, catalogPartRequest(t, tc.method, tc.path, useBody, tc.digest))
			var env platform.Envelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("解析信封失败: %v", err)
			}
			if env.Code != tc.wantCode {
				t.Fatalf("期望错误码 %d，实际 %+v", tc.wantCode, env)
			}
			if port.writes != tc.wantWrite {
				t.Fatalf("物理写次数 %d，期望 %d", port.writes, tc.wantWrite)
			}
			if tc.wantCode != specconst.SuccessCode || !tc.wantFacts {
				return
			}
			encoded, err := json.Marshal(env.Data)
			if err != nil {
				t.Fatalf("序列化 data 失败: %v", err)
			}
			var data partData
			if err = json.Unmarshal(encoded, &data); err != nil {
				t.Fatalf("解析段 data 失败: %v", err)
			}
			if (data.SizeBytes != nil && data.Digest != nil) != tc.wantFacts {
				t.Fatalf("实际长度／摘要回显不合规: %+v", data)
			}
		})
	}
}

// catalogSubmissionKey 是 4.2 已复核跨语言向量的原提交键，不在此另造键格式。
const catalogSubmissionKey = "artifact-submit-v1-f45540064645f5e5d1697733609c86e1b4bc5b313d3306363fb1b5901adf180a"

type stubCatalogOperationPort struct {
	facts     application.CommitFacts
	accepted  application.OperationReceipt
	readValue application.OperationReceipt
}

func (p *stubCatalogOperationPort) Original(context.Context, domain.Scope,
	string) (application.CommitFacts, error) {
	return p.facts, nil
}

func (p *stubCatalogOperationPort) Accept(context.Context,
	application.CommitRequest) (application.OperationReceipt, error) {
	return p.accepted, nil
}

func (p *stubCatalogOperationPort) Read(context.Context, domain.Scope,
	string) (application.OperationReceipt, error) {
	return p.readValue, nil
}

// catalogOperationHandler 注入 05／06 分面，使用已复核的原键派生封存键。
func catalogOperationHandler(t *testing.T, port *stubCatalogOperationPort) http.Handler {
	t.Helper()
	operations, err := application.NewOperationUseCases(port)
	if err != nil {
		t.Fatalf("装配操作用例失败: %v", err)
	}
	return catalogHandler(t, CatalogOptions{Operations: operations})
}

// catalogCommitKey 由 4.2 已复核向量派生，不在传输层自造键。
func catalogCommitKey(t *testing.T) string {
	t.Helper()
	key, err := domain.DeriveCommitKey(catalogSubmissionKey)
	if err != nil {
		t.Fatalf("派生封存键失败: %v", err)
	}
	return key
}

// catalogOperationPort 构造权威事实与原操作回执，二者不互相推断。
func catalogOperationPort(status string) *stubCatalogOperationPort {
	return &stubCatalogOperationPort{
		facts: application.CommitFacts{SubmissionKey: catalogSubmissionKey,
			AllPartsVerified: true},
		accepted: application.OperationReceipt{OperationID: "op_1", SubmissionID: "sub_1",
			Status: domain.OperationAccepted},
		readValue: application.OperationReceipt{OperationID: "op_1", SubmissionID: "sub_1",
			Status: status, ProofRef: "proof_1", FailureCode: "failure_1"}}
}

// TestCommitAcceptRoute 复核 05 的 commit_key、202 Location 与不生成证明。
func TestCommitAcceptRoute(t *testing.T) {
	cases := []struct {
		name     string
		method   string
		path     string
		key      string
		verified bool
		wantCode int
	}{
		{"原键受理 202", http.MethodPost, submissionsPrefix + "sub_1/commitments",
			catalogCommitKey(t), true, specconst.SuccessCode},
		{"错键不受理", http.MethodPost, submissionsPrefix + "sub_1/commitments",
			"wrong-commit-key", true, specconst.ConflictState},
		{"缺封存原键", http.MethodPost, submissionsPrefix + "sub_1/commitments",
			"", true, specconst.Missing},
		{"全段未验证不受理", http.MethodPost, submissionsPrefix + "sub_1/commitments",
			catalogCommitKey(t), false, specconst.ConflictState},
		{"非法路径失败关闭", http.MethodPost, submissionsPrefix + "sub_1/x/commitments",
			catalogCommitKey(t), true, specconst.NotFound},
		{"方法不符按 405 例外", http.MethodGet, submissionsPrefix + "sub_1/commitments",
			catalogCommitKey(t), true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := catalogOperationPort(domain.OperationAccepted)
			port.facts.AllPartsVerified = tc.verified
			handler := catalogOperationHandler(t, port)
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.key != "" {
				req.Header.Set(idempotencyHeader, tc.key)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if tc.method == http.MethodGet {
				if rec.Code != http.StatusMethodNotAllowed || rec.Body.Len() != 0 ||
					rec.Header().Get(specconst.HeaderAllow) != createAllow {
					t.Fatalf("405 例外不合规: status=%d body=%q", rec.Code, rec.Body.String())
				}
				return
			}
			var env platform.Envelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("解析信封失败: %v", err)
			}
			if env.Code != tc.wantCode {
				t.Fatalf("期望错误码 %d，实际 %+v", tc.wantCode, env)
			}
			if tc.wantCode != specconst.SuccessCode {
				return
			}
			if rec.Code != http.StatusAccepted || rec.Header().Get(specconst.HeaderLocation) !=
				pathOperations+"op_1" {
				t.Fatalf("202 Location 不合规: status=%d location=%s", rec.Code,
					rec.Header().Get(specconst.HeaderLocation))
			}
			encoded, err := json.Marshal(env.Data)
			if err != nil {
				t.Fatalf("序列化 data 失败: %v", err)
			}
			var data operationData
			if err = json.Unmarshal(encoded, &data); err != nil {
				t.Fatalf("解析操作 data 失败: %v", err)
			}
			if data.Status != domain.OperationAccepted || data.Proof != nil || data.FailureCode != nil {
				t.Fatalf("202 不得生成证明或失败码: %+v", data)
			}
		})
	}
}

// TestOperationReadRoute 复核 06 的排他语义与未知不伪造失败。
func TestOperationReadRoute(t *testing.T) {
	cases := []struct {
		name        string
		status      string
		wantProof   bool
		wantFailure bool
		wantCode    int
	}{
		{"ACCEPTED 无证明", domain.OperationAccepted, false, false, specconst.SuccessCode},
		{"VERIFYING 无证明", domain.OperationVerifying, false, false, specconst.SuccessCode},
		{"SUCCEEDED 仅附 proof", domain.OperationSucceeded, true, false, specconst.SuccessCode},
		{"FAILED 仅附 failure_code", domain.OperationFailed, false, true, specconst.SuccessCode},
		{"RECOVERY_REQUIRED 不伪造失败", domain.OperationRecoveryRequired,
			false, false, specconst.SuccessCode},
		{"未登记状态失败关闭", "UNKNOWN", false, false, specconst.DependencyDown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := catalogOperationHandler(t, catalogOperationPort(tc.status))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, pathOperations+"op_1", nil))
			var env platform.Envelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("解析信封失败: %v", err)
			}
			if env.Code != tc.wantCode {
				t.Fatalf("期望错误码 %d，实际 %+v", tc.wantCode, env)
			}
			if tc.wantCode != specconst.SuccessCode {
				return
			}
			encoded, err := json.Marshal(env.Data)
			if err != nil {
				t.Fatalf("序列化 data 失败: %v", err)
			}
			var data operationData
			if err = json.Unmarshal(encoded, &data); err != nil {
				t.Fatalf("解析操作 data 失败: %v", err)
			}
			if (data.Proof != nil) != tc.wantProof || (data.FailureCode != nil) != tc.wantFailure {
				t.Fatalf("证明／失败码排他语义不合规: %+v", data)
			}
		})
	}
}

type stubCatalogEvidencePort struct {
	result application.EvidenceResult
	err    error
}

func (p *stubCatalogEvidencePort) Lookup(context.Context,
	application.FactCoordinates) (application.EvidenceResult, error) {
	return p.result, p.err
}

type stubCatalogEvidenceQualifier struct{ err error }

func (q *stubCatalogEvidenceQualifier) Verify(context.Context,
	application.FactCoordinates) error {
	return q.err
}

// catalogFactQuery 拼出 07 的原六坐标与 evidence_use，不夹带自报阶段或身份头。
func catalogFactQuery(use, proof string) string {
	return "?task_id=task_1&attempt_id=attempt_1&source_kind=kind_1&execution_id=execution_1" +
		"&epoch=1&purpose=purpose_1&evidence_use=" + use + "&proof_ref=" + proof
}

// catalogFactHandler 注入 07 分面，阶段占位值由唯一组合根给出。
func catalogFactHandler(t *testing.T, port *stubCatalogEvidencePort,
	qualifier *stubCatalogEvidenceQualifier) http.Handler {
	t.Helper()
	evidence, err := application.NewEvidenceUseCases(port, qualifier, placeholderPhase)
	if err != nil {
		t.Fatalf("装配证据用例失败: %v", err)
	}
	return catalogHandler(t, CatalogOptions{Evidence: evidence})
}

type factCase struct {
	name         string
	method       string
	query        string
	injected     bool
	use          string
	portErr      error
	qualifierErr error
	wantCode     int
	wantEvidence bool
}

// factShapeCases 是分层、坐标与阶段参数的正反例。
func factShapeCases() []factCase {
	return []factCase{
		{"FACT 只回原提交事实", http.MethodGet,
			catalogFactQuery(application.EvidenceUseFact, ""), true, application.EvidenceUseFact,
			nil, nil, specconst.SuccessCode, false},
		{"ACCEPTANCE 附限时证据", http.MethodGet,
			catalogFactQuery(application.EvidenceUseAcceptance, "proof_1"),
			true, application.EvidenceUseAcceptance, nil, nil, specconst.SuccessCode, true},
		{"自报阶段参数不生效", http.MethodGet,
			catalogFactQuery(application.EvidenceUseFact, "") + "&phase=other-phase",
			true, application.EvidenceUseFact, nil, nil, specconst.SuccessCode, false},
		{"缺原坐标失败关闭", http.MethodGet,
			"?task_id=task_1&evidence_use=FACT&epoch=1", true, application.EvidenceUseFact,
			nil, nil, specconst.Missing, false},
		{"坏纪元失败关闭", http.MethodGet, "?epoch=bad", true, application.EvidenceUseFact,
			nil, nil, specconst.InvalidFormat, false},
		{"未知证据用途失败关闭", http.MethodGet, catalogFactQuery("OTHER", ""),
			true, application.EvidenceUseFact, nil, nil, specconst.Invalid, false},
		{"ACCEPTANCE 缺 proof_ref", http.MethodGet,
			catalogFactQuery(application.EvidenceUseAcceptance, ""), true,
			application.EvidenceUseAcceptance, nil, nil, specconst.Invalid, false},
		{"proof_ref 错配不回其他证明", http.MethodGet,
			catalogFactQuery(application.EvidenceUseFact, "proof_2"), true,
			application.EvidenceUseFact, nil, nil, specconst.NotFound, false},
	}
}

// factFaultCases 是权威故障分流、失败关闭与 405 例外。
func factFaultCases() []factCase {
	return []factCase{
		{"权威 503002 分流", http.MethodGet, catalogFactQuery(application.EvidenceUseFact, ""),
			true, application.EvidenceUseFact, nil,
			application.ClassifyAuthorityFault("identity"), specconst.PolicyDown, false},
		{"权威 504001 分流", http.MethodGet, catalogFactQuery(application.EvidenceUseFact, ""),
			true, application.EvidenceUseFact, nil,
			application.ClassifyAuthorityFault("timeout"), specconst.UpstreamTimeout, false},
		{"404001 不推断未写", http.MethodGet, catalogFactQuery(application.EvidenceUseFact, ""),
			true, application.EvidenceUseFact, specconst.New(specconst.NotFound), nil,
			specconst.NotFound, false},
		{"未注入用例失败关闭", http.MethodGet, catalogFactQuery(application.EvidenceUseFact, ""),
			false, application.EvidenceUseFact, nil, nil, specconst.DependencyDown, false},
		{"方法不符按 405 例外", http.MethodPost, catalogFactQuery(application.EvidenceUseFact, ""),
			true, application.EvidenceUseFact, nil, nil, 0, false},
	}
}

// TestFactRoute 复核 07 分层、六坐标校验与权威故障分流。
func TestFactRoute(t *testing.T) {
	cases := append(factShapeCases(), factFaultCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := &stubCatalogEvidencePort{result: application.EvidenceResult{Use: tc.use,
				ProofRef: "proof_1", EvidenceRef: "ev_1", VersionIDs: []string{"v_1"},
				RetentionRevision: 1, CheckedAt: "2026-12-30T00:00:00Z",
				ExpiresAt: "2026-12-30T00:05:00Z"}, err: tc.portErr}
			qualifier := &stubCatalogEvidenceQualifier{err: tc.qualifierErr}
			var handler http.Handler
			if tc.injected {
				handler = catalogFactHandler(t, port, qualifier)
			} else {
				handler = catalogHandler(t, CatalogOptions{})
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(tc.method, pathFact+tc.query, nil))
			if tc.method == http.MethodPost {
				if rec.Code != http.StatusMethodNotAllowed || rec.Body.Len() != 0 ||
					rec.Header().Get(specconst.HeaderAllow) != readAllow {
					t.Fatalf("405 例外不合规: status=%d body=%q", rec.Code, rec.Body.String())
				}
				return
			}
			var env platform.Envelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("解析信封失败: %v", err)
			}
			if env.Code != tc.wantCode {
				t.Fatalf("期望错误码 %d，实际 %+v", tc.wantCode, env)
			}
			if tc.wantCode != specconst.SuccessCode {
				return
			}
			encoded, err := json.Marshal(env.Data)
			if err != nil {
				t.Fatalf("序列化 data 失败: %v", err)
			}
			var data evidenceData
			if err = json.Unmarshal(encoded, &data); err != nil {
				t.Fatalf("解析证据 data 失败: %v", err)
			}
			if (data.EvidenceRef != "" || data.ExpiresAt != "") != tc.wantEvidence ||
				data.EvidenceUse != tc.use {
				t.Fatalf("证据分层不合规: %+v", data)
			}
		})
	}
}

// TestPartRouteMethodNotAllowed 复核 405 无正文与 Allow，不新增编号。
func TestPartRouteMethodNotAllowed(t *testing.T) {
	handler := catalogHandler(t, CatalogOptions{})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, pathUploads+"up_1/parts/1", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Body.Len() != 0 ||
		rec.Header().Get(specconst.HeaderAllow) != allowGetPut {
		t.Fatalf("405 例外不合规: status=%d allow=%s body=%q", rec.Code,
			rec.Header().Get(specconst.HeaderAllow), rec.Body.String())
	}
}
