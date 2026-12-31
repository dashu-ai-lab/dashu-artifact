// integrity_check 只追加登记的表驱动正反例；桩执行器不触达隔离库或真实角色。
package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type stubIntegrityExecutor struct {
	statement string
	args      []any
	err       error
	calls     int
}

func (e *stubIntegrityExecutor) Exec(_ context.Context, sql string,
	args ...any) (pgconn.CommandTag, error) {
	e.calls++
	e.statement, e.args = sql, args
	return pgconn.CommandTag{}, e.err
}

func (e *stubIntegrityExecutor) QueryRow(context.Context, string, ...any) pgx.Row {
	return nil
}

// integrityFaultCode 从层间异常提取已登记错误码，未带码返回 0。
func integrityFaultCode(err error) int {
	var fault *specconst.Fault
	if errors.As(err, &fault) {
		return fault.Code()
	}
	return 0
}

func integrityFact() IntegrityFact {
	return IntegrityFact{Scope: domain.Scope{TenantID: fixtureTenant,
		EnvironmentRef: fixtureEnvironment}, CheckID: fixtureProofID, ProofRef: fixtureProofID,
		VersionSetDigest: fixtureDigestA, RetentionRevision: 1, Outcome: "VERIFIED",
		EvidenceRef: "ev_1", CheckedAt: time.Unix(10, 0).UTC(),
		ExpiresAt: time.Unix(20, 0).UTC()}
}

// TestAppendIntegrityCheck 复核列名与 17 表评审稿逐列对齐、且无更新或删除语句。
func TestAppendIntegrityCheck(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*IntegrityFact)
		code   int
	}{
		{"边界内只追加", func(*IntegrityFact) {}, 0},
		{"作用域不完整", func(f *IntegrityFact) { f.Scope = domain.Scope{} }, specconst.Invalid},
		{"缺查证标识", func(f *IntegrityFact) { f.CheckID = "" }, specconst.Invalid},
		{"摘要格式不符", func(f *IntegrityFact) { f.VersionSetDigest = "BAD" },
			specconst.Invalid},
		{"未知结论", func(f *IntegrityFact) { f.Outcome = "OTHER" }, specconst.Invalid},
		{"未登记结论", func(f *IntegrityFact) { f.RetentionRevision = -1 },
			specconst.Invalid},
		{"有效期不晚于查证时点", func(f *IntegrityFact) { f.ExpiresAt = f.CheckedAt },
			specconst.Invalid},
		{"查证时点为零值", func(f *IntegrityFact) { f.CheckedAt = time.Time{} },
			specconst.Invalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := integrityFact()
			tc.mutate(&f)
			ex := &stubIntegrityExecutor{}
			err := AppendIntegrityCheck(context.Background(), ex, f)
			code := integrityFaultCode(err)
			if code != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
			wantCalls := 0
			if tc.code == 0 {
				wantCalls = 1
			}
			if ex.calls != wantCalls || (tc.code == 0 && len(ex.args) != 10) {
				t.Fatalf("只追加调用 %d 次／参数 %d 个", ex.calls, len(ex.args))
			}
			if tc.code != 0 {
				return
			}
			for _, column := range []string{"check_id", "proof_ref", "version_set_digest",
				"retention_revision", "outcome", "evidence_ref", "checked_at", "expires_at"} {
				if !strings.Contains(ex.statement, column) {
					t.Fatalf("登记语句缺列 %s", column)
				}
			}
			if strings.Contains(strings.ToUpper(ex.statement), "UPDATE") ||
				strings.Contains(strings.ToUpper(ex.statement), "DELETE") {
				t.Fatal("只追加语句不得含更新或删除")
			}
		})
	}
}
