// 08–12 目录 HTTP 形状的表驱动正反例；桩端口不触达数据库或远端权威。
package transport

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

type stubRouteVisibilityPort struct {
	authorizeE error
	cursorOK   bool
	limit      int
	list       application.ListResult
	listE      error
	version    application.VersionSummary
	artifact   application.VersionSummary
}

func (p *stubRouteVisibilityPort) Authorize(context.Context, application.ListQuery) error {
	return p.authorizeE
}

func (p *stubRouteVisibilityPort) CursorBinding(context.Context,
	application.ListQuery) (bool, error) {
	return p.cursorOK, nil
}

func (p *stubRouteVisibilityPort) List(_ context.Context,
	q application.ListQuery) (application.ListResult, error) {
	p.limit = q.Limit
	return p.list, p.listE
}

func (p *stubRouteVisibilityPort) Version(context.Context, domain.Scope,
	string, string, string) (application.VersionSummary, error) {
	return p.version, nil
}

func (p *stubRouteVisibilityPort) Artifact(context.Context, domain.Scope,
	string, string) (application.VersionSummary, error) {
	return p.artifact, nil
}

type stubRouteDecisionPort struct {
	verifyE error
	casE    error
	receipt application.DecisionReceipt
}

func (p *stubRouteDecisionPort) Verify(context.Context, application.DecisionRequest) error {
	return p.verifyE
}

func (p *stubRouteDecisionPort) CompareAndCommit(context.Context,
	application.DecisionRequest) (application.DecisionReceipt, error) {
	return p.receipt, p.casE
}

type stubRouteTicketPort struct {
	authorizeE error
	lookup     application.TicketLookup
	evidence   application.TicketEvidence
	receipt    application.TicketReceipt
}

func (p *stubRouteTicketPort) Authorize(context.Context, application.TicketRequest) error {
	return p.authorizeE
}

func (p *stubRouteTicketPort) Evidence(context.Context,
	application.TicketRequest) (application.TicketEvidence, error) {
	return p.evidence, nil
}

func (p *stubRouteTicketPort) Original(context.Context,
	application.TicketRequest) (application.TicketLookup, error) {
	return p.lookup, nil
}

func (p *stubRouteTicketPort) Issue(context.Context,
	application.TicketRequest) (application.TicketReceipt, error) {
	return p.receipt, nil
}

// visibilityFixture 打包三个注入分面，便于分段构造 HTTP 正反例。
type visibilityFixture struct {
	read     *stubRouteVisibilityPort
	decision *stubRouteDecisionPort
	ticket   *stubRouteTicketPort
}

// visibilityTestPort 构造 08–12 共用的权威桩，不硬编码受众或动作实际值。
func visibilityTestPort() *visibilityFixture {
	digest := domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength)
	version := application.VersionSummary{ID: "art_1", VersionID: "v_1", Digest: digest,
		Name: "file.txt", MediaType: "text/plain", SizeBytes: 128,
		State: application.VisibilityAccepted}
	return &visibilityFixture{
		read: &stubRouteVisibilityPort{cursorOK: true,
			list:    application.ListResult{Items: []application.VersionSummary{version}},
			version: version, artifact: version},
		decision: &stubRouteDecisionPort{receipt: application.DecisionReceipt{
			DecisionRef: "decision_1", Status: application.DecisionAccepted,
			HeadRef: "head_1"}},
		ticket: &stubRouteTicketPort{
			evidence: application.TicketEvidence{State: "ACCEPTED", ProofRef: "proof_1",
				URL:       "https://placeholder.example/ticket_1",
				ExpiresAt: "2026-12-30T00:05:00Z", VersionID: "v_1", Digest: digest,
				Action: domain.TicketActionRead},
			receipt: application.TicketReceipt{URL: "https://placeholder.example/ticket_1",
				ExpiresAt: "2026-12-30T00:05:00Z", Artifact: "art_1"}}}
}

// visibilityHandler 注入 08–12 分面并沿用唯一组合根的占位身份。
func visibilityHandler(t *testing.T, f *visibilityFixture) http.Handler {
	t.Helper()
	visibility, err := application.NewVisibilityUseCases(f.read)
	if err != nil {
		t.Fatalf("装配可见性用例失败: %v", err)
	}
	decision, err := application.NewHeadDecisionUseCases(f.decision, "placeholder-caller")
	if err != nil {
		t.Fatalf("装配 head 决定用例失败: %v", err)
	}
	ticket, err := application.NewTicketUseCases(f.ticket)
	if err != nil {
		t.Fatalf("装配票据用例失败: %v", err)
	}
	return catalogHandler(t, CatalogOptions{Visibility: visibility,
		HeadDecision: decision, Ticket: ticket, DeviceRef: "placeholder-device",
		ProjectRef: "placeholder-project"})
}

type visibilityRouteCase struct {
	name       string
	method     string
	path       string
	body       string
	mutate     func(*visibilityFixture)
	code       int
	wantStatus int
}

// visibilityRouteCases 是分页、确切版本、head 决定与票据的 HTTP 正反例。
func visibilityRouteCases() []visibilityRouteCase {
	digest := domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength)
	return []visibilityRouteCase{
		{"默认 limit 50", http.MethodGet, pathTasks + "task_1/artifacts", "",
			func(*visibilityFixture) {}, specconst.SuccessCode, http.StatusOK},
		{"limit 超过上限", http.MethodGet, pathTasks + "task_1/artifacts?limit=101", "",
			func(*visibilityFixture) {}, specconst.Invalid, http.StatusBadRequest},
		{"limit 非法格式", http.MethodGet, pathTasks + "task_1/artifacts?limit=bad", "",
			func(*visibilityFixture) {}, specconst.InvalidFormat, http.StatusBadRequest},
		{"权限来源 503002", http.MethodGet, pathTasks + "task_1/artifacts", "",
			func(f *visibilityFixture) {
				f.read.authorizeE = specconst.New(specconst.PolicyDown)
			}, specconst.PolicyDown, http.StatusServiceUnavailable},
		{"游标越权探测", http.MethodGet, pathTasks + "task_1/artifacts?cursor=other", "",
			func(f *visibilityFixture) { f.read.cursorOK = false },
			specconst.NotFound, http.StatusNotFound},
		{"确切版本元数据", http.MethodGet, pathArtifacts + "art_1" + suffixVersions + "v_1", "",
			func(*visibilityFixture) {}, specconst.SuccessCode, http.StatusOK},
		{"无获准 head 不挑版本", http.MethodGet, pathArtifacts + "art_1", "",
			func(f *visibilityFixture) { f.read.artifact.VersionID = "" },
			specconst.NotFound, http.StatusNotFound},
		{"head 决定 CAS", http.MethodPost, pathArtifacts + "art_1" + suffixHeadDecision,
			`{"decision_ref":"decision_1","expected_head_ref":null,"new_head_ref":"head_1",` +
				`"accepted_task_id":"task_1","accepted_attempt_id":"attempt_1"}`,
			func(*visibilityFixture) {}, specconst.SuccessCode, http.StatusOK},
		{"CAS 冲突 409001", http.MethodPost, pathArtifacts + "art_1" + suffixHeadDecision,
			`{"decision_ref":"decision_1","new_head_ref":"head_1",` +
				`"accepted_task_id":"task_1","accepted_attempt_id":"attempt_1"}`,
			func(f *visibilityFixture) {
				f.decision.receipt.Status = application.DecisionConflicted
			}, specconst.ConflictState, http.StatusConflict},
		{"票据三字段", http.MethodPost, pathArtifacts + "art_1" + suffixTickets,
			`{"version_id":"v_1","digest":"` + digest + `","action":"READ"}`,
			func(*visibilityFixture) {}, specconst.SuccessCode, http.StatusOK},
		{"票据方法不符 405", http.MethodGet, pathArtifacts + "art_1" + suffixTickets, "",
			func(*visibilityFixture) {}, 0, http.StatusMethodNotAllowed},
	}
}

// TestVisibilityRoutes 复核 08–12 目录的响应形状与错误分类。
func TestVisibilityRoutes(t *testing.T) {
	for _, tc := range visibilityRouteCases() {
		t.Run(tc.name, func(t *testing.T) {
			f := visibilityTestPort()
			tc.mutate(f)
			handler := visibilityHandler(t, f)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set(idempotencyHeader, "key_1")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("状态 %d，期望 %d", rec.Code, tc.wantStatus)
			}
			if tc.method == http.MethodGet && tc.wantStatus == http.StatusMethodNotAllowed {
				if rec.Body.Len() != 0 || rec.Header().Get(specconst.HeaderAllow) != createAllow {
					t.Fatal("405 例外不合规")
				}
				return
			}
			var env platform.Envelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("解析信封失败: %v", err)
			}
			if env.Code != tc.code {
				t.Fatalf("期望错误码 %d，实际 %+v", tc.code, env)
			}
			if tc.code != specconst.SuccessCode {
				return
			}
			if strings.Contains(tc.path, "artifacts?") ||
				strings.HasSuffix(tc.path, suffixArtifacts) {
				if f.read.limit != domain.ListLimitDefault {
					t.Fatalf("默认 limit %d，期望 %d", f.read.limit, domain.ListLimitDefault)
				}
			}
			if strings.HasSuffix(tc.path, suffixTickets) {
				encoded, err := json.Marshal(env.Data)
				if err != nil {
					t.Fatalf("序列化 data 失败: %v", err)
				}
				var fields map[string]any
				if err = json.Unmarshal(encoded, &fields); err != nil {
					t.Fatalf("解析票据 data 失败: %v", err)
				}
				if len(fields) != 3 {
					t.Fatalf("公开 Ticket 字段数 %d，期望 3", len(fields))
				}
			}
		})
	}
}
