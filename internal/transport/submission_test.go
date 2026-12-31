// 01–02 目录的表驱动 HTTP 正反例；窄端口用内存桩替代，不接触真实数据库或权威环境。
package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/infrastructure"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

const (
	submissionTestKey    = "kkkkkkkkkkkkkkkk"
	submissionTestDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	submissionOtherDgst  = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	submissionTestID     = "sub-one"
)

type storedSubmission struct {
	receipt application.SubmissionReceipt
	digest  string
}

type fakeSubmissionPort struct {
	records map[string]storedSubmission
	calls   int
}

func newFakeSubmissionPort() *fakeSubmissionPort {
	return &fakeSubmissionPort{records: map[string]storedSubmission{}}
}

func (p *fakeSubmissionPort) Reserve(_ context.Context,
	in application.SubmissionInput) (application.SubmissionReceipt, error) {
	p.calls++
	key := in.CallerRef + "|" + in.SubmissionKey
	if prior, ok := p.records[key]; ok {
		if prior.digest != in.RequestDigest {
			return application.SubmissionReceipt{}, specconst.New(specconst.KeyMismatch)
		}
		prior.receipt.Created = false
		return prior.receipt, nil
	}
	receipt := application.SubmissionReceipt{SubmissionID: submissionTestID,
		SubmissionKey: in.SubmissionKey, ManifestDigest: in.ManifestDigest,
		State: domain.SubmissionReserved, Created: true,
		Uploads: []application.UploadPlan{{Slot: 1, UploadID: "upload-one", PartNo: 1,
			ExpectedSizeBytes: 8}}}
	p.records[key] = storedSubmission{receipt: receipt, digest: in.RequestDigest}
	return receipt, nil
}

func (p *fakeSubmissionPort) Get(_ context.Context, scope domain.Scope,
	id string) (application.SubmissionReceipt, error) {
	if !scope.Valid() {
		return application.SubmissionReceipt{}, specconst.New(specconst.NotFound)
	}
	for _, record := range p.records {
		if record.receipt.SubmissionID == id {
			return record.receipt, nil
		}
	}
	return application.SubmissionReceipt{}, specconst.New(specconst.NotFound)
}

func submissionHandler(t *testing.T, port application.SubmissionPort) http.Handler {
	t.Helper()
	useCases, err := application.NewUseCases(infrastructure.SystemClock{}, testDeps(allFacets(true)))
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	submission, err := application.NewSubmissionUseCases(port)
	if err != nil {
		t.Fatalf("受理用例装配失败: %v", err)
	}
	handler, err := NewMux(Options{UseCases: useCases, Authz: testAuthz(t), Submission: submission,
		Scope: domain.Scope{TenantID: "tenant", EnvironmentRef: "env"}, CallerRef: "caller"})
	if err != nil {
		t.Fatalf("路由构造失败: %v", err)
	}
	return handler
}

func testSubmissionBody(t *testing.T, digest string, slots []int) []byte {
	t.Helper()
	items := make([]map[string]int, 0, len(slots))
	for _, slot := range slots {
		items = append(items, map[string]int{"slot": slot})
	}
	body, err := json.Marshal(map[string]any{"manifest_digest": digest, "items": items})
	if err != nil {
		t.Fatalf("构造正文失败: %v", err)
	}
	return body
}

func doSubmission(handler http.Handler, method, path, key string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if key != "" {
		req.Header.Set(idempotencyHeader, key)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func TestSubmissionCreateShapes(t *testing.T) {
	port := newFakeSubmissionPort()
	handler := submissionHandler(t, port)
	body := testSubmissionBody(t, submissionTestDigest, []int{1, 2})
	recorder := doSubmission(handler, http.MethodPost, submissionsPath, submissionTestKey, body)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("创建应返回 201: code=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Location") != submissionsPrefix+submissionTestID {
		t.Fatalf("Location 须指向原批次: %s", recorder.Header().Get("Location"))
	}
	if recorder.Header().Get("X-Request-ID") == "" ||
		recorder.Header().Get("Cache-Control") != specconst.CacheNoStore {
		t.Fatal("成功响应须带请求号与 no-store")
	}
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			SubmissionID   string `json:"submission_id"`
			SubmissionKey  string `json:"submission_key"`
			ManifestDigest string `json:"manifest_digest"`
			State          string `json:"state"`
			Uploads        []struct {
				Slot              int    `json:"slot"`
				UploadID          string `json:"upload_id"`
				PartNo            int    `json:"part_no"`
				ExpectedSizeBytes int64  `json:"expected_size_bytes"`
			} `json:"uploads"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("三字段信封解析失败: %v", err)
	}
	if envelope.Code != specconst.SuccessCode || envelope.Data.SubmissionID != submissionTestID ||
		envelope.Data.SubmissionKey != submissionTestKey ||
		envelope.Data.ManifestDigest != submissionTestDigest ||
		envelope.Data.State != domain.SubmissionReserved || len(envelope.Data.Uploads) != 1 {
		t.Fatalf("可证 data 字段不符: %+v", envelope.Data)
	}
	for _, forbidden := range []string{"bucket", "s3://", "object_key", "token", "secret",
		"password", "example.invalid", "/var/"} {
		if strings.Contains(recorder.Body.String(), forbidden) {
			t.Fatalf("响应不得含桶名／路径／秘密: %s", forbidden)
		}
	}
}

func TestSubmissionReplayAndMismatch(t *testing.T) {
	port := newFakeSubmissionPort()
	handler := submissionHandler(t, port)
	body := testSubmissionBody(t, submissionTestDigest, []int{1})
	first := doSubmission(handler, http.MethodPost, submissionsPath, submissionTestKey, body)
	second := doSubmission(handler, http.MethodPost, submissionsPath, submissionTestKey, body)
	if first.Code != http.StatusCreated || second.Code != http.StatusCreated ||
		second.Header().Get("Location") != first.Header().Get("Location") ||
		second.Body.String() != first.Body.String() {
		t.Fatalf("同键同参须返原回执且不延期: %d/%d", first.Code, second.Code)
	}
	if port.calls != 2 {
		t.Fatalf("原键重放应重新核权并查证: calls=%d", port.calls)
	}
	other := testSubmissionBody(t, submissionOtherDgst, []int{1})
	mismatch := doSubmission(handler, http.MethodPost, submissionsPath, submissionTestKey, other)
	assertFault(t, mismatch, specconst.KeyMismatch)
}

func TestSubmissionCreateRejections(t *testing.T) {
	cases := []struct {
		name string
		key  string
		body func(*testing.T) []byte
		code int
	}{
		{"清单超限", submissionTestKey, func(*testing.T) []byte {
			return bytes.Repeat([]byte("x"), domain.ManifestBodyLimitBytes+1)
		}, specconst.Invalid},
		{"slot 不连续", submissionTestKey, func(t *testing.T) []byte {
			return testSubmissionBody(t, submissionTestDigest, []int{1, 3})
		}, specconst.InvalidFormat},
		{"空项目", submissionTestKey, func(t *testing.T) []byte {
			return testSubmissionBody(t, submissionTestDigest, nil)
		}, specconst.InvalidFormat},
		{"坏 JSON", submissionTestKey, func(*testing.T) []byte { return []byte("{") },
			specconst.InvalidFormat},
		{"原键过短", "short", func(t *testing.T) []byte {
			return testSubmissionBody(t, submissionTestDigest, []int{1})
		}, specconst.InvalidFormat},
		{"坏摘要", submissionTestKey, func(t *testing.T) []byte {
			return testSubmissionBody(t, "BAD", []int{1})
		}, specconst.Invalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			handler := submissionHandler(t, newFakeSubmissionPort())
			recorder := doSubmission(handler, http.MethodPost, submissionsPath, tc.key, tc.body(t))
			assertFault(t, recorder, tc.code)
		})
	}
}

func TestSubmissionReadBack(t *testing.T) {
	port := newFakeSubmissionPort()
	handler := submissionHandler(t, port)
	body := testSubmissionBody(t, submissionTestDigest, []int{1})
	doSubmission(handler, http.MethodPost, submissionsPath, submissionTestKey, body)
	recorder := doSubmission(handler, http.MethodGet, submissionsPrefix+submissionTestID, "", nil)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), submissionTestID) {
		t.Fatalf("02 原批次读回失败: code=%d body=%s", recorder.Code, recorder.Body.String())
	}
	missing := doSubmission(handler, http.MethodGet, submissionsPrefix+"missing", "", nil)
	assertFault(t, missing, specconst.NotFound)
	nested := doSubmission(handler, http.MethodGet, submissionsPrefix+"a/b", "", nil)
	assertFault(t, nested, specconst.NotFound)
}

func TestSubmissionMethodNotAllowed(t *testing.T) {
	handler := submissionHandler(t, newFakeSubmissionPort())
	cases := []struct {
		name   string
		method string
		path   string
		allow  string
	}{
		{"01 只允许 POST", http.MethodPut, submissionsPath, createAllow},
		{"02 只允许 GET", http.MethodPost, submissionsPrefix + submissionTestID, readAllow},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := doSubmission(handler, tc.method, tc.path, "", nil)
			if recorder.Code != http.StatusMethodNotAllowed || recorder.Body.Len() != 0 ||
				recorder.Header().Get("Allow") != tc.allow ||
				recorder.Header().Get("X-Request-ID") == "" {
				t.Fatalf("405 须无正文 + Allow + 请求号: code=%d body=%s",
					recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestSubmissionWithoutUseCaseFailsClosed(t *testing.T) {
	useCases, err := application.NewUseCases(infrastructure.SystemClock{}, testDeps(allFacets(true)))
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	handler, err := NewMux(Options{UseCases: useCases, Authz: testAuthz(t),
		Scope: domain.Scope{TenantID: "tenant", EnvironmentRef: "env"}, CallerRef: "caller"})
	if err != nil {
		t.Fatalf("路由构造失败: %v", err)
	}
	recorder := doSubmission(handler, http.MethodPost, submissionsPath, submissionTestKey,
		testSubmissionBody(t, submissionTestDigest, []int{1}))
	assertFault(t, recorder, specconst.DependencyDown)
}

func assertFault(t *testing.T, recorder *httptest.ResponseRecorder, code int) {
	t.Helper()
	var envelope struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("失败信封解析失败: %v", err)
	}
	if envelope.Code != code || envelope.Message == "" || string(envelope.Data) != "null" ||
		recorder.Code != code/specconst.StatusDivisor {
		t.Fatalf("失败须带错误码、描述、data:null 与真实状态: %d %+v", recorder.Code, envelope)
	}
}
