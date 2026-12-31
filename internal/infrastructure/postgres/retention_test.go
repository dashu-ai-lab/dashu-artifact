// 角色门禁、保留门禁与恢复边界的组件正反例；目录／锁序查询用脚本化窄分面替代。
package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type valueRow struct {
	values []any
	err    error
}

func (r valueRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	for i, target := range dest {
		switch d := target.(type) {
		case *bool:
			*d = r.values[i].(bool)
		case *int:
			*d = r.values[i].(int)
		case *string:
			*d = r.values[i].(string)
		}
	}
	return nil
}

type scriptedExecutor struct {
	rows []pgx.Row
	err  error
	sqls []string
}

func (e *scriptedExecutor) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	e.sqls = append(e.sqls, sql)
	if e.err != nil {
		return valueRow{err: e.err}
	}
	if len(e.rows) == 0 {
		return valueRow{err: pgx.ErrNoRows}
	}
	row := e.rows[0]
	e.rows = e.rows[1:]
	return row
}

func (e *scriptedExecutor) Exec(_ context.Context, sql string,
	_ ...any) (pgconn.CommandTag, error) {
	e.sqls = append(e.sqls, sql)
	return pgconn.CommandTag{}, e.err
}

func roleRows(flags []bool, counts ...int) []pgx.Row {
	rows := []pgx.Row{valueRow{values: []any{flags[0], flags[1], flags[2], flags[3]}}}
	for _, count := range counts {
		rows = append(rows, valueRow{values: []any{count}})
	}
	return rows
}

func TestRoleGateRejectsPrivilegedRole(t *testing.T) {
	cases := []struct {
		name string
		rows []pgx.Row
		code int
	}{
		{"超管", roleRows([]bool{true, false, false, false}, 0, 0), specconst.PolicyDown},
		{"建库", roleRows([]bool{false, true, false, false}, 0, 0), specconst.PolicyDown},
		{"建角色", roleRows([]bool{false, false, true, false}, 0, 0), specconst.PolicyDown},
		{"BYPASSRLS", roleRows([]bool{false, false, false, true}, 0, 0), specconst.PolicyDown},
		{"对象所有权", roleRows([]bool{false, false, false, false}, 1, 0), specconst.PolicyDown},
		{"整表 UPDATE", roleRows([]bool{false, false, false, false}, 0, 1), specconst.PolicyDown},
		{"最小角色", roleRows([]bool{false, false, false, false}, 0, 0), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gate, err := NewRoleGate(roleSchemaArtifact)
			if err != nil {
				t.Fatalf("门禁构造失败: %v", err)
			}
			err = gate.Check(context.Background(), &scriptedExecutor{rows: tc.rows})
			if tc.code == 0 {
				if err != nil {
					t.Fatalf("最小角色应放行: %v", err)
				}
				return
			}
			requireFaultCode(t, err, tc.code)
		})
	}
}

func TestRoleGateFailClosedOnCatalog(t *testing.T) {
	if _, err := NewRoleGate("other"); !errors.Is(err, errContentIncomplete) &&
		(err == nil || !strings.Contains(err.Error(), "503002")) {
		t.Fatalf("非成果单 Schema 应按 503002 拒绝: %v", err)
	}
	gate, _ := NewRoleGate(roleSchemaArtifact)
	ex := &scriptedExecutor{err: errors.New("目录不可读")}
	requireFaultCode(t, gate.Check(context.Background(), ex), specconst.DatabaseDown)
}

func cleanupRequest() CleanupRequest {
	return CleanupRequest{Scope: domain.Scope{TenantID: fixtureTenant, EnvironmentRef: fixtureEnvironment},
		EventID: fixtureProofID, ObjectOrVersionRef: fixtureVersionID,
		DecisionRef: "cleanup-decision", OperationKey: "cleanup-operation",
		EvidenceRef: "cleanup-evidence", WindowApproved: true, ObjectListEmpty: true}
}

func TestPlanCleanupNeverTrustsEmptyList(t *testing.T) {
	cases := []struct {
		name     string
		holds    int
		inFlight int
		empty    bool
		allowed  bool
	}{
		{"空列表但有激活 hold", 1, 0, true, false},
		{"空列表但有在途写", 0, 1, true, false},
		{"列表非空", 0, 0, false, false},
		{"全部复核通过", 0, 0, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ex := &scriptedExecutor{rows: []pgx.Row{
				valueRow{values: []any{tc.holds}}, valueRow{values: []any{tc.inFlight}},
				valueRow{values: []any{eventIntended}},
			}}
			req := cleanupRequest()
			req.ObjectListEmpty = tc.empty
			decision, err := PlanCleanup(context.Background(), ex, req)
			if err != nil || decision.Allowed != tc.allowed {
				t.Fatalf("清理门禁判定不符: %+v err=%v", decision, err)
			}
			if !tc.allowed && decision.State != eventRejected {
				t.Fatalf("拒绝须登记 REJECTED 墓碑事实: %s", decision.State)
			}
			if !strings.Contains(strings.Join(ex.sqls, "\n"), sqlInsertRetentionEvent) {
				t.Fatal("清理门禁须登记只追加墓碑")
			}
		})
	}
}

func TestPlanCleanupValidation(t *testing.T) {
	req := cleanupRequest()
	req.WindowApproved = false
	ex := &scriptedExecutor{rows: []pgx.Row{valueRow{values: []any{0}}, valueRow{values: []any{0}}}}
	requireFaultCode(t, mustPlanError(t, ex, req), specconst.PolicyDown)
	req = cleanupRequest()
	req.EvidenceRef = ""
	requireFaultCode(t, mustPlanError(t, &scriptedExecutor{}, req), specconst.PolicyDown)
	req = cleanupRequest()
	req.OperationKey = ""
	requireFaultCode(t, mustPlanError(t, &scriptedExecutor{}, req), specconst.Invalid)
	requireFaultCode(t, RegisterHold(context.Background(), &scriptedExecutor{},
		req.Scope, fixtureProofID, fixtureVersionID, "UNKNOWN", "decision"), specconst.Invalid)
	if err := RegisterHold(context.Background(), &scriptedExecutor{}, req.Scope,
		fixtureProofID, fixtureVersionID, holdLegal, "decision"); err != nil {
		t.Fatalf("合法 hold 登记失败: %v", err)
	}
}

func mustPlanError(t *testing.T, ex Executor, req CleanupRequest) error {
	t.Helper()
	_, err := PlanCleanup(context.Background(), ex, req)
	return err
}

func TestRecoveryBoundary(t *testing.T) {
	scope := domain.Scope{TenantID: fixtureTenant, EnvironmentRef: fixtureEnvironment}
	cases := []struct {
		name     string
		count    int
		usable   bool
		queryErr error
	}{
		{"旧票据不复活", 0, false, nil},
		{"当前票据仍逐次验权", 1, true, nil},
		{"目录不可用失败关闭", 0, false, errors.New("不可读")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ex := &scriptedExecutor{rows: []pgx.Row{valueRow{values: []any{tc.count}}}, err: tc.queryErr}
			usable, err := TicketUsable(context.Background(), ex, scope, fixtureTicketID)
			if tc.queryErr != nil {
				requireFaultCode(t, err, specconst.DatabaseDown)
				return
			}
			if err != nil || usable != tc.usable {
				t.Fatalf("票据边界不符: usable=%v err=%v", usable, err)
			}
			leaseEx := &scriptedExecutor{rows: []pgx.Row{valueRow{values: []any{tc.count}}}}
			usable, err = LeaseUsable(context.Background(), leaseEx, scope, fixtureOperationID)
			if err != nil || usable != tc.usable {
				t.Fatalf("租约边界不符: usable=%v err=%v", usable, err)
			}
		})
	}
}

func TestRetentionInventoryNoPayload(t *testing.T) {
	for _, statement := range []string{sqlCountActiveHolds, sqlCountInFlight,
		sqlInsertRetentionHold, sqlInsertRetentionEvent, sqlSelectEventState,
		sqlCountUsableTicket, sqlCountUsableLease, sqlInsertKeyEnvelope} {
		lower := strings.ToLower(statement)
		for _, forbidden := range []string{"bytea", "ciphertext", "wrapped_key bytea",
			"vendor_response", "plain_body", "full_log"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("保留或包封 SQL 不得保存正文／原始报文: %s", forbidden)
			}
		}
	}
}
