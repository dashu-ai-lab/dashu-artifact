// ACT-01／ACT-02／ACT-03 的表驱动正反例与静态边界断言，不触达真实数据库或远端权威。
package application

import (
	"context"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

const transactionKey = "artifact-submit-v1-f45540064645f5e5d1697733609c86e1b4bc5b313d3306363fb1b5901adf180a"

type stubReservationPort struct {
	mu      sync.Mutex
	created int
	err     error
}

func (p *stubReservationPort) Reserve(context.Context, string, string) (BatchReservation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return BatchReservation{}, p.err
	}
	p.created++
	return BatchReservation{SubmissionID: "sub_1", OperationID: "op_1",
		ReceiptRef: "receipt_1", QuotaRef: "quota_1", Created: p.created == 1}, nil
}

// TestValidLockOrder 复核四档统一锁序不被合并、改写或缩短。
func TestValidLockOrder(t *testing.T) {
	cases := []struct {
		name  string
		order []string
		want  bool
	}{
		{"统一锁序通过", UnifiedLockOrder, true},
		{"缩短锁序", UnifiedLockOrder[:3], false},
		{"改写锁序", []string{"batch_parent", "quota_row", "logical_artifact_by_id",
			"frozen_children_by_pk"}, false},
		{"空锁序", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidLockOrder(tc.order); got != tc.want {
				t.Fatalf("锁序判定 %v，期望 %v", got, tc.want)
			}
		})
	}
}

// TestConcurrentReserveSameKey 复核并发同键同参只产生一批次、一预占与一原命令回执。
func TestConcurrentReserveSameKey(t *testing.T) {
	port := &stubReservationPort{}
	useCases, err := NewBatchTransactionUseCases(port)
	if err != nil {
		t.Fatalf("装配失败: %v", err)
	}
	digest := domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength)
	const goroutines = 20
	results := make([]BatchReservation, goroutines)
	var group sync.WaitGroup
	for index := range results {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			results[i], _ = useCases.Reserve(context.Background(), transactionKey, digest)
		}(index)
	}
	group.Wait()
	for index, result := range results {
		if result.SubmissionID != "sub_1" || result.OperationID != "op_1" ||
			result.ReceiptRef != "receipt_1" || result.QuotaRef != "quota_1" {
			t.Fatalf("第 %d 个并发调用返回了不同回执: %+v", index, result)
		}
	}
	if port.created != goroutines {
		t.Fatalf("端口调用 %d 次，期望 %d 次", port.created, goroutines)
	}
	created := 0
	for _, result := range results {
		if result.Created {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("新建批次 %d 次，期望 1 次", created)
	}
}

// TestReserveBoundary 复核原键、摘要与权威缺失时的失败关闭。
func TestReserveBoundary(t *testing.T) {
	cases := []struct {
		name   string
		key    string
		digest string
		err    error
		code   int
	}{
		{"边界内通过", transactionKey,
			domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength), nil, 0},
		{"换键被拒", "other-key",
			domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength), nil,
			specconst.InvalidFormat},
		{"坏摘要被拒", transactionKey, "BAD", nil, specconst.InvalidFormat},
		{"权威不可用", transactionKey,
			domain.DigestPrefix + strings.Repeat("a", domain.DigestHexLength),
			specconst.New(specconst.DatabaseDown), specconst.DatabaseDown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useCases, err := NewBatchTransactionUseCases(&stubReservationPort{err: tc.err})
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			_, err = useCases.Reserve(context.Background(), tc.key, tc.digest)
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
		})
	}
}

// transactionCode 去掉注释与字符串常量，只断言实际代码路径。
func transactionCode(raw []byte) string {
	var code strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		if index := strings.Index(line, "//"); index >= 0 {
			line = line[:index]
		}
		code.WriteString(line)
		code.WriteByte('\n')
	}
	return code.String()
}

// TestNoNetworkCallInsideLock 静态断言单库事务路径无跨域 JOIN、共享写账号或远端调用。
func TestNoNetworkCallInsideLock(t *testing.T) {
	forbidden := map[string]*regexp.Regexp{
		"跨域 JOIN": regexp.MustCompile(`(?i)\bJOIN\b`),
		"共享写账号":   regexp.MustCompile(`(?i)CREATE\s+ROLE|\bGRANT\b|SET\s+ROLE`),
		"远端调用":    regexp.MustCompile(`(?i)net/http|http\.Client|pgxpool|dblink|postgres_fdw`),
		"第二连接":    regexp.MustCompile(`(?i)sql\.Open|pgx\.Connect`),
	}
	files := []string{"transaction.go", "../infrastructure/postgres/runtime_sql.go"}
	for _, path := range files {
		t.Run(path, func(t *testing.T) {
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("读取源码失败: %v", err)
			}
			for name, pattern := range forbidden {
				if pattern.MatchString(transactionCode(text)) {
					t.Fatalf("事务路径出现 %s: %s", name, path)
				}
			}
		})
	}
}

type stubClock struct{ now int64 }

func (c *stubClock) NowUnixMilli() int64 { return c.now }

type stubFinalPort struct {
	bundles   []VerificationBundle
	collects  int
	commits   int
	reads     int
	collectEr error
	commitErr error
	outcome   FinalOutcome
	readValue FinalOutcome
	readErr   error
}

func (p *stubFinalPort) Collect(context.Context, string) (VerificationBundle, error) {
	if p.collectEr != nil {
		return VerificationBundle{}, p.collectEr
	}
	index := p.collects
	if index >= len(p.bundles) {
		index = len(p.bundles) - 1
	}
	p.collects++
	return p.bundles[index], nil
}

func (p *stubFinalPort) Commit(context.Context, string, VerificationBundle,
	int64) (FinalOutcome, error) {
	p.commits++
	return p.outcome, p.commitErr
}

func (p *stubFinalPort) Read(context.Context, string) (FinalOutcome, error) {
	p.reads++
	return p.readValue, p.readErr
}

// finalBundle 构造六项锁外校验全部成立的证据集合。
func finalBundle() VerificationBundle {
	return VerificationBundle{AllPartsVerified: true, PartOrder: true, ScanPassed: true,
		Readable: true, ObjectVersion: "ov_1",
		WholeFileDigest: domain.DigestPrefix + strings.Repeat("b", domain.DigestHexLength),
		ExpiresAt:       100}
}

// finalPort 构造默认成功终态的权威桩，不推进 head。
func finalPort() *stubFinalPort {
	return &stubFinalPort{bundles: []VerificationBundle{finalBundle()},
		outcome: FinalOutcome{Status: domain.OperationSucceeded, ProofRef: "proof_1",
			ReceiptRef: "receipt_1"},
		readValue: FinalOutcome{Status: domain.OperationSucceeded, ProofRef: "proof_1",
			ReceiptRef: "receipt_1"}}
}

// TestFinalCommit 复核锁外校验、锁内复核与「一项失败整批无成功」。
func TestFinalCommit(t *testing.T) {
	cases := []struct {
		name        string
		mutate      func(*stubFinalPort, *stubClock)
		code        int
		wantCommits int
		wantProof   bool
		wantStatus  string
	}{
		{"六项校验通过才提交", func(*stubFinalPort, *stubClock) {}, 0, 1, true,
			domain.OperationSucceeded},
		{"全段验证失败", func(p *stubFinalPort, _ *stubClock) {
			p.bundles[0].AllPartsVerified = false
		}, specconst.ConflictState, 0, false, ""},
		{"顺序校验失败", func(p *stubFinalPort, _ *stubClock) {
			p.bundles[0].PartOrder = false
		}, specconst.ConflictState, 0, false, ""},
		{"整文件摘要失败", func(p *stubFinalPort, _ *stubClock) {
			p.bundles[0].WholeFileDigest = "BAD"
		}, specconst.ConflictState, 0, false, ""},
		{"扫描失败", func(p *stubFinalPort, _ *stubClock) {
			p.bundles[0].ScanPassed = false
		}, specconst.ConflictState, 0, false, ""},
		{"确切对象版本缺失", func(p *stubFinalPort, _ *stubClock) {
			p.bundles[0].ObjectVersion = ""
		}, specconst.ConflictState, 0, false, ""},
		{"可读性失败", func(p *stubFinalPort, _ *stubClock) {
			p.bundles[0].Readable = false
		}, specconst.ConflictState, 0, false, ""},
		{"取证超时不推断未写", func(p *stubFinalPort, _ *stubClock) {
			p.collectEr = specconst.New(specconst.UpstreamTimeout)
		}, specconst.UpstreamTimeout, 0, false, ""},
		{"回滚但对象已暂存不报告成功", func(p *stubFinalPort, _ *stubClock) {
			p.outcome = FinalOutcome{Status: domain.OperationRecoveryRequired}
		}, 0, 1, false, domain.OperationRecoveryRequired},
		{"事务提交应答 503001", func(p *stubFinalPort, _ *stubClock) {
			p.commitErr = specconst.New(specconst.DatabaseDown)
		}, specconst.DatabaseDown, 1, false, ""},
		{"head 被推进按待恢复失败关闭", func(p *stubFinalPort, _ *stubClock) {
			p.outcome.HeadRef = "head_1"
		}, 0, 1, false, domain.OperationRecoveryRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port, clock := finalPort(), &stubClock{now: 10}
			tc.mutate(port, clock)
			useCases, err := NewFinalTransactionUseCases(port, clock)
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			outcome, err := useCases.Commit(context.Background(), transactionKey)
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
			if port.commits != tc.wantCommits {
				t.Fatalf("最终短事务 %d 次，期望 %d 次", port.commits, tc.wantCommits)
			}
			if tc.code != 0 {
				return
			}
			if (outcome.ProofRef != "") != tc.wantProof || outcome.Status != tc.wantStatus ||
				outcome.HeadRef != "" {
				t.Fatalf("终态不合规: %+v", outcome)
			}
		})
	}
}

// TestFinalEvidenceAge 复核等锁过期后重新取证且不续长证据期限。
func TestFinalEvidenceAge(t *testing.T) {
	expired := finalBundle()
	expired.ExpiresAt = 5
	cases := []struct {
		name         string
		bundles      []VerificationBundle
		wantCollects int
		wantCommits  int
		code         int
	}{
		{"首次取证有效", []VerificationBundle{finalBundle()}, 1, 1, 0},
		{"等锁过期后重新取证", []VerificationBundle{expired, finalBundle()}, 2, 1, 0},
		{"重新取证仍过期", []VerificationBundle{expired, expired}, 2, 0, specconst.Expired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := finalPort()
			port.bundles = tc.bundles
			useCases, err := NewFinalTransactionUseCases(port, &stubClock{now: 10})
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			_, err = useCases.Commit(context.Background(), transactionKey)
			if faultCode(err) != tc.code {
				t.Fatalf("期望错误码 %d，实际 %v", tc.code, err)
			}
			if port.collects != tc.wantCollects || port.commits != tc.wantCommits {
				t.Fatalf("取证 %d 次／提交 %d 次，期望 %d／%d", port.collects,
					port.commits, tc.wantCollects, tc.wantCommits)
			}
		})
	}
}

// TestFinalReadOriginalKey 复核应答丢失只按原键查证，不换键重建或重跑执行。
func TestFinalReadOriginalKey(t *testing.T) {
	cases := []struct {
		name   string
		key    string
		status string
		err    error
		code   int
	}{
		{"原键查回成功终态", transactionKey, domain.OperationSucceeded, nil, 0},
		{"原键查回待恢复", transactionKey, domain.OperationRecoveryRequired, nil, 0},
		{"换键被拒", "other-key", domain.OperationSucceeded, nil, specconst.InvalidFormat},
		{"未知状态失败关闭", transactionKey, "UNKNOWN", nil, specconst.DependencyDown},
		{"超时不推断未写", transactionKey, domain.OperationSucceeded,
			specconst.New(specconst.UpstreamTimeout), specconst.UpstreamTimeout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			port := finalPort()
			port.readValue.Status = tc.status
			port.readErr = tc.err
			useCases, err := NewFinalTransactionUseCases(port, &stubClock{now: 10})
			if err != nil {
				t.Fatalf("装配失败: %v", err)
			}
			outcome, err := useCases.Read(context.Background(), tc.key)
			if faultCode(err) != tc.code || port.commits != 0 {
				t.Fatalf("期望错误码 %d 且零次提交，实际 %v／%d", tc.code, err, port.commits)
			}
			if tc.code == 0 && (outcome.Status != tc.status || (outcome.ProofRef != "") !=
				(tc.status == domain.OperationSucceeded)) {
				t.Fatalf("原键终态不合规: %+v", outcome)
			}
		})
	}
}
