// 3 个私有候选与 14 项正式目录的清点、逐动作验权与失败关闭正反例。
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

type stubRouteCandidatePort struct {
	authorizeE error
	decision   application.CandidateDecision
	fact       application.CandidateFact
}

func (p *stubRouteCandidatePort) Authorize(_ context.Context, _ string) error {
	return p.authorizeE
}

func (p *stubRouteCandidatePort) Decision(_ context.Context,
	_ string) (application.CandidateDecision, error) {
	return p.decision, nil
}

func (p *stubRouteCandidatePort) Fact(_ context.Context,
	kind string) (application.CandidateFact, error) {
	return p.fact, nil
}

func candidateTestPort() *stubRouteCandidatePort {
	return &stubRouteCandidatePort{decision: application.CandidateDecision{
		AcceptanceID: "accept_1", State: application.DecisionAcceptedState,
		Source: application.DecisionSourceA14},
		fact: application.CandidateFact{Kind: application.CandidateAcceptanceHold,
			Known: true, Detail: "placeholder-fact"}}
}

// catalogPaths 是 14 项正式目录的代表路径，只用于清点注册，不推断响应形状。
func catalogPaths() []string {
	return []string{
		submissionsPath, submissionsPrefix + "sub_1",
		pathUploads + "up_1/parts/1", pathUploads + "up_1/parts/1",
		submissionsPrefix + "sub_1" + suffixCommitments, pathOperations + "op_1",
		pathFact, pathTasks + "task_1" + suffixArtifacts,
		pathArtifacts + "art_1" + suffixVersions + "v_1", pathArtifacts + "art_1",
		pathArtifacts + "art_1" + suffixHeadDecision,
		pathArtifacts + "art_1" + suffixTickets, pathAccess + "ticket_1" + suffixContent,
		pathAccess + "ticket_1" + suffixContent,
	}
}

// candidatePaths 是 3 个默认关闭私有候选与一条控制面公开路径。
func candidatePaths() []string {
	return []string{pathClosure, pathAcceptanceHold + "accept_1",
		pathAcceptanceHold + "accept_1", "/api/v2/artifacts"}
}

// TestDefaultCatalogRoutes 复核默认启动只有 14 项可达、3 个候选与控制面 404001。
func TestDefaultCatalogRoutes(t *testing.T) {
	handler := catalogHandler(t, CatalogOptions{})
	paths := catalogPaths()
	if len(paths) != domain.CatalogOperationCount {
		t.Fatalf("正式目录清点 %d 项，期望 %d 项", len(paths), domain.CatalogOperationCount)
	}
	for index, path := range paths {
		t.Run(domain.CatalogOperations[index], func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code == http.StatusNotFound {
				t.Fatalf("正式目录 %s 不应返回 404001", path)
			}
		})
	}
	for _, path := range candidatePaths() {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			var env platform.Envelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("解析信封失败: %v", err)
			}
			if rec.Code != http.StatusNotFound || env.Code != specconst.NotFound {
				t.Fatalf("默认候选应 404001: status=%d env=%+v", rec.Code, env)
			}
		})
	}
}

type candidateRouteCase struct {
	name       string
	method     string
	path       string
	body       string
	mutate     func(*stubRouteCandidatePort)
	code       int
	wantStatus int
}

// candidateEnabledCases 是显式开启后的逐动作验权与只回可证事实正反例。
func candidateEnabledCases() []candidateRouteCase {
	return []candidateRouteCase{
		{"A14 决定释放", http.MethodPost, pathClosure,
			`{"acceptance_id":"accept_1","trigger":"A14_DECISION"}`,
			func(*stubRouteCandidatePort) {}, specconst.SuccessCode, http.StatusOK},
		{"TTL 不释放", http.MethodPost, pathClosure,
			`{"acceptance_id":"accept_1","trigger":"TICKET_TTL"}`,
			func(*stubRouteCandidatePort) {}, specconst.SuccessCode, http.StatusOK},
		{"逐动作验权被拒", http.MethodPost, pathClosure,
			`{"acceptance_id":"accept_1","trigger":"A14_DECISION"}`,
			func(p *stubRouteCandidatePort) {
				p.authorizeE = specconst.New(specconst.Forbidden)
			}, specconst.Forbidden, http.StatusForbidden},
		{"保护查询可证事实", http.MethodGet, pathAcceptanceHold + "accept_1", "",
			func(*stubRouteCandidatePort) {}, specconst.SuccessCode, http.StatusOK},
		{"保护申请可证事实", http.MethodPut, pathAcceptanceHold + "accept_1", "",
			func(*stubRouteCandidatePort) {}, specconst.SuccessCode, http.StatusOK},
		{"事实不可证 503003", http.MethodGet, pathAcceptanceHold + "accept_1", "",
			func(p *stubRouteCandidatePort) { p.fact.Known = false },
			specconst.DependencyDown, http.StatusServiceUnavailable},
		{"候选路径非法", http.MethodGet, pathAcceptanceHold + "accept_1/x", "",
			func(*stubRouteCandidatePort) {}, specconst.NotFound, http.StatusNotFound},
		{"候选方法不符 405", http.MethodDelete, pathClosure, "",
			func(*stubRouteCandidatePort) {}, 0, http.StatusMethodNotAllowed},
	}
}

// TestCandidateEnabledStillAuthorizesEachAction 复核显式开启仍逐动作验权。
func TestCandidateEnabledStillAuthorizesEachAction(t *testing.T) {
	for _, tc := range candidateEnabledCases() {
		t.Run(tc.name, func(t *testing.T) {
			port := candidateTestPort()
			tc.mutate(port)
			useCases, err := application.NewCandidateUseCases(port)
			if err != nil {
				t.Fatalf("装配候选用例失败: %v", err)
			}
			handler := catalogHandler(t, CatalogOptions{CandidateEnable: true,
				Candidate: useCases})
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("状态 %d，期望 %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusMethodNotAllowed {
				if rec.Body.Len() != 0 ||
					rec.Header().Get(specconst.HeaderAllow) != createAllow {
					t.Fatal("405 例外不合规")
				}
				return
			}
			var env platform.Envelope
			if err = json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("解析信封失败: %v", err)
			}
			if env.Code != tc.code {
				t.Fatalf("期望错误码 %d，实际 %+v", tc.code, env)
			}
			if tc.code != specconst.SuccessCode || !strings.Contains(tc.body, "trigger") {
				return
			}
			encoded, err := json.Marshal(env.Data)
			if err != nil {
				t.Fatalf("序列化 data 失败: %v", err)
			}
			var data candidateData
			if err = json.Unmarshal(encoded, &data); err != nil {
				t.Fatalf("解析候选 data 失败: %v", err)
			}
			wantReleased := strings.Contains(tc.body, "A14_DECISION")
			if data.Released != wantReleased || data.AcceptanceID != "accept_1" {
				t.Fatalf("释放结论不合规: %+v", data)
			}
		})
	}
}

// TestCandidateEnabledWithoutUseCase 复核显式开启但未注入用例时只显式 503003。
func TestCandidateEnabledWithoutUseCase(t *testing.T) {
	handler := catalogHandler(t, CatalogOptions{CandidateEnable: true})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		pathAcceptanceHold+"accept_1", nil))
	var env platform.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("解析信封失败: %v", err)
	}
	if rec.Code != http.StatusServiceUnavailable || env.Code != specconst.DependencyDown {
		t.Fatalf("候选未注入应显式 503003: status=%d env=%+v", rec.Code, env)
	}
}
