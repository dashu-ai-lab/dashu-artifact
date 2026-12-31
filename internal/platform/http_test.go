package platform

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

// decode 读取三字段信封，测试不自行构造第二套响应形状。
func decode(t *testing.T, rec *httptest.ResponseRecorder) Envelope {
	t.Helper()
	var env Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("解析信封失败: %v", err)
	}
	return env
}

// TestStatusEquation 表驱动复核已登记码满足 floor(code/1000)==HTTP 状态。
func TestStatusEquation(t *testing.T) {
	codes := []int{
		specconst.InvalidFormat, specconst.Missing, specconst.Invalid,
		specconst.Unauthorized, specconst.Expired, specconst.Forbidden,
		specconst.NotFound, specconst.ConflictState, specconst.KeyMismatch,
		specconst.RateLimited, specconst.QuotaExhausted, specconst.Internal,
		specconst.BadUpstream, specconst.DatabaseDown, specconst.PolicyDown,
		specconst.DependencyDown, specconst.CapacityExhaust, specconst.UpstreamTimeout,
	}
	for _, code := range codes {
		t.Run(specconst.New(code).Error(), func(t *testing.T) {
			fault := specconst.New(code)
			if fault.Status() != code/specconst.StatusDivisor {
				t.Fatalf("状态 %d 与错误码 %d 不一致", fault.Status(), code)
			}
			if fault.Message() == "" {
				t.Fatal("缺可安全展示描述")
			}
		})
	}
	t.Run("未知码收敛为内部异常", func(t *testing.T) {
		if got := specconst.New(999999).Code(); got != specconst.Internal {
			t.Fatalf("未知码得到 %d", got)
		}
	})
}

// TestWriteFault 表驱动复核层间裸错误、401/405/503 与状态等式。
func TestWriteFault(t *testing.T) {
	raw := errors.New("上游原文不可外传")
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   int
	}{
		{"裸错误上抛", raw, http.StatusInternalServerError, specconst.Internal},
		{"未覆盖档位", specconst.New(specconst.Invalid), 400, specconst.Invalid},
		{"认证失败", specconst.New(specconst.Unauthorized), 401, specconst.Unauthorized},
		{"依赖不可用", specconst.New(specconst.DependencyDown), 503, specconst.DependencyDown},
		{"上游超时", specconst.New(specconst.UpstreamTimeout), 504, specconst.UpstreamTimeout},
		{"带原因链的层间异常", specconst.Wrap(specconst.DatabaseDown, raw), 503, specconst.DatabaseDown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			WriteFault(rec, tc.err)
			if rec.Code != tc.wantStatus {
				t.Fatalf("HTTP 状态 %d，期望 %d", rec.Code, tc.wantStatus)
			}
			env := decode(t, rec)
			if env.Code != tc.wantCode || env.Message == "" || env.Data != nil {
				t.Fatalf("失败信封不合规: %+v", env)
			}
			if env.Code/specconst.StatusDivisor != rec.Code {
				t.Fatalf("状态等式不成立: %d / %d", env.Code, rec.Code)
			}
			if rec.Header().Get(specconst.HeaderCache) != specconst.CacheNoStore {
				t.Fatal("缺 Cache-Control: no-store")
			}
			challenge := rec.Header().Get(specconst.HeaderChallenge)
			if tc.wantStatus == 401 && challenge != specconst.BearerChallenge {
				t.Fatal("401 缺 WWW-Authenticate: Bearer")
			}
			if strings.Contains(rec.Body.String(), raw.Error()) {
				t.Fatal("上游原文不应外传")
			}
		})
	}
	t.Run("原因链保留", func(t *testing.T) {
		if !errors.Is(FaultOf(raw), raw) {
			t.Fatal("未知错误应保留原因链")
		}
	})
}

// TestWriteMethodNotAllowed 复核 405 无正文、不新增编号且公共头齐备。
func TestWriteMethodNotAllowed(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		WriteMethodNotAllowed(w, "GET, HEAD")
	})
	rec := httptest.NewRecorder()
	WithTrace(next).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/known", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Body.Len() != 0 {
		t.Fatalf("405 例外被破坏: status=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get(specconst.HeaderAllow) != "GET, HEAD" {
		t.Fatal("缺 Allow")
	}
	if rec.Header().Get(specconst.HeaderRequestID) == "" ||
		rec.Header().Get(specconst.HeaderCache) != specconst.CacheNoStore {
		t.Fatal("缺请求号或 no-store")
	}
}

// TestSuccessEnvelope 复核成功信封与受理 Location 不改写状态。
func TestSuccessEnvelope(t *testing.T) {
	cases := []struct {
		name     string
		write    func(http.ResponseWriter)
		status   int
		location string
	}{
		{"200", func(w http.ResponseWriter) { WriteOK(w, map[string]string{"state": "OK"}) }, 200, ""},
		{"201", func(w http.ResponseWriter) { WriteCreated(w, "/batch/1", nil) }, 201, "/batch/1"},
		{"202", func(w http.ResponseWriter) { WriteAccepted(w, "/op/1", nil) }, 202, "/op/1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.write(rec)
			env := decode(t, rec)
			if rec.Code != tc.status || env.Code != specconst.SuccessCode || env.Message == "" {
				t.Fatalf("成功信封不合规: status=%d env=%+v", rec.Code, env)
			}
			if rec.Header().Get(specconst.HeaderLocation) != tc.location {
				t.Fatal("Location 不合规")
			}
		})
	}
}

// TestTraceResolution 表驱动复核缺／重复／非法请求号与追踪重建、可信接续。
func TestTraceResolution(t *testing.T) {
	validParent := "00-0123456789abcdef0123456789abcdef-0123456789abcdef-00"
	cases := []struct {
		name      string
		requestID []string
		parent    string
		trusted   bool
		wantNewID bool
		wantTrace string
	}{
		{"缺请求号", nil, "", false, true, ""},
		{"重复请求号", []string{"req_alpha_0001", "req_beta_0002"}, "", true, true, ""},
		{"非法请求号", []string{"req/含空格"}, "", true, true, ""},
		{"非法追踪头重建", []string{"req_alpha_0001"}, "bad-parent", true, false, ""},
		{"可信接续新 Span", []string{"req_alpha_0001"}, validParent, true, false, validParent[:35]},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/known", nil)
			for _, value := range tc.requestID {
				req.Header.Add(specconst.HeaderRequestID, value)
			}
			if tc.parent != "" {
				req.Header.Set(specconst.HeaderTrace, tc.parent)
			}
			var facts traceFacts
			next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				requestID, traceID, spanID := TraceOf(r.Context())
				facts = traceFacts{requestID: requestID, traceID: traceID, spanID: spanID}
			})
			rec := httptest.NewRecorder()
			withTrace(next, tc.trusted).ServeHTTP(rec, req)
			if facts.requestID == "" || !validRequestID(facts.requestID) {
				t.Fatalf("请求号不合规: %q", facts.requestID)
			}
			if tc.wantNewID && strings.Join(tc.requestID, ",") == facts.requestID {
				t.Fatal("重复／非法／缺失请求号未被重建")
			}
			if !tc.wantNewID && len(tc.requestID) == 1 && facts.requestID != tc.requestID[0] {
				t.Fatal("可信单请求号未透传")
			}
			parent := rec.Header().Get(specconst.HeaderTrace)
			if !traceParentPattern.MatchString(parent) {
				t.Fatalf("traceparent 不合规: %q", parent)
			}
			if tc.wantTrace != "" && !strings.HasPrefix(parent, tc.wantTrace) {
				t.Fatalf("可信 Trace ID 未接续: %q", parent)
			}
			if tc.parent == validParent && strings.Split(parent, "-")[2] == validParent[36:52] {
				t.Fatal("受控跳点未建立独立 Span")
			}
		})
	}
}
