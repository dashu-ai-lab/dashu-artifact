// 内容分支隔离空库正反例：一次性临时实例内提交，实例随夹具脚本结束销毁。
// 不新增列、不改 DDL、不落密文／明文正文或供应商原始报文。
package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"

	"github.com/jackc/pgx/v5"
)

const (
	fixtureEnvelopeID        = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	fixtureSecondUploadID    = "dddddddd-dddd-dddd-dddd-dddddddddddd"
	fixtureSecondVersionID   = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
	contentNonce             = "content-nonce-one"
	contentSchema            = "fixture-crypto-schema"
	contentObjectVersion     = "fixture-object-version"
	contentKeyRef            = "fixture-key-ref"
	contentWrappedRef        = "fixture-wrapped-key-ref"
	contentKeyVersion        = "fixture-key-version"
	contentPrivateKey        = "fixture-private-key-ref"
	contentFenceRef          = "fixture-write-fence"
	contentLocatorRef        = "fixture-locator-ref"
	fixtureInsertReservation = `INSERT INTO artifact.storage_reservation
 (tenant_id, environment_ref, submission_id, quota_scope_ref, policy_ref,
  reserved_bytes, reserved_items, state)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
)

func contentScope(name string) domain.Scope {
	return domain.Scope{TenantID: "content-" + name, EnvironmentRef: fixtureEnvironment}
}

func contentRefs() application.KeyRefs {
	return application.KeyRefs{KeyRef: contentKeyRef, EnvelopeID: fixtureEnvelopeID,
		KeyVersionRef: contentKeyVersion, WrappedKeyRef: contentWrappedRef, Algorithm: contentSchema}
}

func contentOutcome(kind string) application.WriteOutcome {
	version := contentObjectVersion
	if kind == domain.StorageKindInline {
		version = ""
	}
	return application.WriteOutcome{State: domain.PartVerified, ObjectVersion: version,
		CipherDigest: fixtureDigestB, StoredBytes: fixturePartBytes}
}

func contentFact(scope domain.Scope, kind string) application.ContentFact {
	return application.ContentFact{Key: application.ContentKey{Scope: scope,
		SubmissionID: fixtureSubmissionID, Slot: domain.ManifestFirstSlot,
		UploadID: fixtureUploadID, PartNo: domain.ManifestFirstSlot,
		PrivateKey: contentPrivateKey}, StorageKind: kind, Nonce: contentNonce,
		PlainBytes: fixturePartBytes, PlainDigest: fixtureDigestA, WriteFenceRef: contentFenceRef,
		ArtifactID: fixtureArtifactID, VersionID: fixtureVersionID,
		DisplayName: "fixture-version", MediaType: "application/json",
		StorageLocatorRef: contentLocatorRef}
}

// createContentBatch 让冻结清单项与固定段的分支和内容事实一致，不外推 INLINE／OBJECT。
func createContentBatch(t *testing.T, tx pgx.Tx, scope domain.Scope, kind string) {
	t.Helper()
	item, part := fixtureItem(scope), fixturePart(scope)
	item.StorageKind, part.StorageKind = kind, kind
	part.PrivateKey = contentPrivateKey
	if _, err := CreateBatch(context.Background(), tx, fixtureBatch(scope), item, part,
		fixtureCommand(scope)); err != nil {
		t.Fatalf("创建内容分支批次失败: %v", err)
	}
}

// seedContentScope 提交夹具前置事实：围栏、容量作用域、批次、清单项、固定段与预占。
func seedContentScope(t *testing.T, conn *pgx.Conn, scope domain.Scope, kind string) {
	t.Helper()
	tx := beginFixture(t, conn)
	seedScope(t, tx, scope)
	createContentBatch(t, tx, scope, kind)
	_, err := tx.Exec(context.Background(), sqlInsertArtifact, scope.TenantID,
		scope.EnvironmentRef, fixtureArtifactID, "owner")
	if err != nil {
		t.Fatalf("登记逻辑成果失败: %v", err)
	}
	_, err = tx.Exec(context.Background(), fixtureInsertReservation, scope.TenantID,
		scope.EnvironmentRef, fixtureSubmissionID, fixtureQuotaScope, "pol",
		int64(fixturePartBytes), int64(1), "RESERVED")
	if err != nil {
		t.Fatalf("登记容量预占失败: %v", err)
	}
	if err = tx.Commit(context.Background()); err != nil {
		t.Fatalf("提交夹具前置事实失败: %v", err)
	}
}

// seedSecondPart 在同一作用域内增加另一冻结清单项与固定段，供 nonce 复用反例使用。
func seedSecondPart(t *testing.T, conn *pgx.Conn, scope domain.Scope) {
	t.Helper()
	tx := beginFixture(t, conn)
	_, err := tx.Exec(context.Background(), sqlInsertSubmissionItem, scope.TenantID,
		scope.EnvironmentRef, fixtureSubmissionID, domain.ManifestFirstSlot+1,
		fixtureSecondUploadID, "second-name", "application/json", "ATTACHMENT",
		int64(fixturePartBytes), fixtureDigestA, domain.StorageKindObject,
		int64(fixturePartBytes), 1, fixtureDigestB)
	if err != nil {
		t.Fatalf("登记第二清单项失败: %v", err)
	}
	_, err = tx.Exec(context.Background(), sqlInsertObjectPart, scope.TenantID,
		scope.EnvironmentRef, fixtureSubmissionID, fixtureSecondUploadID,
		domain.ManifestFirstSlot, domain.StorageKindObject, domain.PartPending,
		int64(fixturePartBytes), fixtureDigestA, contentPrivateKey+"-second")
	if err != nil {
		t.Fatalf("登记第二段事实失败: %v", err)
	}
	if err = tx.Commit(context.Background()); err != nil {
		t.Fatalf("提交第二段前置事实失败: %v", err)
	}
}

func partState(t *testing.T, conn *pgx.Conn, scope domain.Scope, uploadID string) string {
	t.Helper()
	var state string
	err := conn.QueryRow(context.Background(), `SELECT state FROM artifact.upload_part
 WHERE tenant_id = $1 AND environment_ref = $2 AND upload_id = $3`,
		scope.TenantID, scope.EnvironmentRef, uploadID).Scan(&state)
	if err != nil {
		t.Fatalf("查证段态失败: %v", err)
	}
	return state
}

// assertVerifiedFacts 复核段事实、包封引用与定位在同一事务后均可核对，且库内无字节正文列。
func assertVerifiedFacts(t *testing.T, conn *pgx.Conn, scope domain.Scope, kind string) {
	t.Helper()
	var state, nonce, cipher, locator string
	var objectVersion *string
	err := conn.QueryRow(context.Background(), `SELECT p.state, p.nonce, p.cipher_digest,
 p.object_version, v.storage_locator_ref FROM artifact.upload_part p
 JOIN artifact.artifact_version v ON v.tenant_id = p.tenant_id
 AND v.environment_ref = p.environment_ref AND v.submission_id = p.submission_id
 AND v.slot = $4 WHERE p.tenant_id = $1 AND p.environment_ref = $2 AND p.upload_id = $3`,
		scope.TenantID, scope.EnvironmentRef, fixtureUploadID,
		domain.ManifestFirstSlot).Scan(&state, &nonce, &cipher, &objectVersion, &locator)
	if err != nil {
		t.Fatalf("段事实与版本事实未原子登记: %v", err)
	}
	if state != domain.PartVerified || nonce != contentNonce || cipher != fixtureDigestB ||
		locator != contentLocatorRef {
		t.Fatalf("已验证事实不符: state=%s nonce=%s digest=%s locator=%s", state, nonce, cipher, locator)
	}
	if (kind == domain.StorageKindObject) != (objectVersion != nil) {
		t.Fatalf("OBJECT 须带确切版本、INLINE 须为空: %v", objectVersion)
	}
	var envelopes, bytesColumns int
	if err = conn.QueryRow(context.Background(), `SELECT count(*) FROM artifact.key_envelope
 WHERE tenant_id = $1 AND environment_ref = $2`, scope.TenantID, scope.EnvironmentRef).Scan(&envelopes); err != nil {
		t.Fatalf("查证包封引用失败: %v", err)
	}
	err = conn.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.columns
 WHERE table_schema = 'artifact' AND (data_type = 'bytea'
 OR column_name IN ('ciphertext', 'wrapped_key', 'vendor_response', 'raw_response'))`).Scan(&bytesColumns)
	if err != nil || envelopes != 1 || bytesColumns != 0 {
		t.Fatalf("库存越界: envelopes=%d bytea=%d err=%v", envelopes, bytesColumns, err)
	}
}

func TestFixtureContentVerifiedFacts(t *testing.T) {
	conn := connectFixture(t)
	t.Run("正向_OBJECT 原子登记", func(t *testing.T) {
		scope := contentScope("object")
		seedContentScope(t, conn, scope, domain.StorageKindObject)
		w := &stubWriter{outcome: contentOutcome(domain.StorageKindObject)}
		r := &stubReader{}
		reg := stubRegistrar(t, false, w, r, &stubKeys{refs: contentRefs()})
		state, err := reg.RegisterContent(context.Background(), conn,
			contentFact(scope, domain.StorageKindObject))
		if err != nil || state != domain.PartVerified {
			t.Fatalf("内容分支登记失败: state=%s err=%v cause=%v", state, err, errors.Unwrap(err))
		}
		if len(w.specs) != 1 || !strings.HasPrefix(w.specs[0].AAD, domain.DigestPrefix) {
			t.Fatal("锁外条件写须单次且带 AAD 绑定")
		}
		assertVerifiedFacts(t, conn, scope, domain.StorageKindObject)
	})
	t.Run("正向_丢应答按原私有键查证", func(t *testing.T) {
		scope := contentScope("ambiguous")
		seedContentScope(t, conn, scope, domain.StorageKindObject)
		w := &stubWriter{err: errors.New("条件写应答丢失")}
		r := &stubReader{outcome: contentOutcome(domain.StorageKindObject)}
		reg := stubRegistrar(t, false, w, r, &stubKeys{refs: contentRefs()})
		f := contentFact(scope, domain.StorageKindObject)
		state, err := reg.RegisterContent(context.Background(), conn, f)
		if err != nil || state != domain.PartVerified {
			t.Fatalf("原键查证未取回确切版本: state=%s err=%v", state, err)
		}
		if len(w.specs) != 1 || len(r.keys) != 1 || r.keys[0] != f.Key {
			t.Fatal("丢应答只按原私有键查证，不换键、不重发条件写")
		}
		assertVerifiedFacts(t, conn, scope, domain.StorageKindObject)
	})
	t.Run("正向_INLIN E 仅隔离候选开启", func(t *testing.T) {
		scope := contentScope("inline-candidate")
		seedContentScope(t, conn, scope, domain.StorageKindInline)
		reg := stubRegistrar(t, true, &stubWriter{outcome: contentOutcome(domain.StorageKindInline)},
			&stubReader{}, &stubKeys{refs: contentRefs()})
		state, err := reg.RegisterContent(context.Background(), conn,
			contentFact(scope, domain.StorageKindInline))
		if err != nil || state != domain.PartVerified {
			t.Fatalf("隔离候选分支失败: state=%s err=%v", state, err)
		}
		assertVerifiedFacts(t, conn, scope, domain.StorageKindInline)
	})
}

func TestFixtureContentFailClosed(t *testing.T) {
	conn := connectFixture(t)
	t.Run("反向_INLIN E 承载未签认失败关闭", func(t *testing.T) {
		scope := contentScope("inline-closed")
		seedContentScope(t, conn, scope, domain.StorageKindInline)
		reg := stubRegistrar(t, false, &stubWriter{outcome: contentOutcome(domain.StorageKindInline)},
			&stubReader{}, &stubKeys{refs: contentRefs()})
		_, err := reg.RegisterContent(context.Background(), conn, contentFact(scope, domain.StorageKindInline))
		requireFaultCode(t, err, specconst.DependencyDown)
		if partState(t, conn, scope, fixtureUploadID) != domain.PartPending {
			t.Fatal("失败关闭不得改写段态")
		}
	})
	t.Run("反向_密钥不可用不降级明文", func(t *testing.T) {
		scope := contentScope("key-down")
		seedContentScope(t, conn, scope, domain.StorageKindObject)
		reg := stubRegistrar(t, false, &stubWriter{outcome: contentOutcome(domain.StorageKindObject)},
			&stubReader{}, &stubKeys{err: errors.New("KMS 不可用")})
		_, err := reg.RegisterContent(context.Background(), conn, contentFact(scope, domain.StorageKindObject))
		requireFaultCode(t, err, specconst.DependencyDown)
		if partState(t, conn, scope, fixtureUploadID) != domain.PartPending {
			t.Fatal("密钥不可用不得降级明文或改写段态")
		}
	})
	t.Run("正向_未知保留 UNKNOWN 与占额", func(t *testing.T) {
		scope := contentScope("unknown")
		seedContentScope(t, conn, scope, domain.StorageKindObject)
		reg := stubRegistrar(t, false,
			&stubWriter{outcome: application.WriteOutcome{State: domain.PartUnknown}},
			&stubReader{outcome: application.WriteOutcome{State: domain.PartUnknown}},
			&stubKeys{refs: contentRefs()})
		state, err := reg.RegisterContent(context.Background(), conn,
			contentFact(scope, domain.StorageKindObject))
		if err != nil || state != domain.PartUnknown {
			t.Fatalf("未知不得推断成功: state=%s err=%v", state, err)
		}
		var nonce, reservation string
		if err = conn.QueryRow(context.Background(), `SELECT p.nonce, s.state
 FROM artifact.upload_part p JOIN artifact.storage_reservation s
 ON s.tenant_id = p.tenant_id AND s.environment_ref = p.environment_ref
 AND s.submission_id = p.submission_id WHERE p.tenant_id = $1 AND p.environment_ref = $2`,
			scope.TenantID, scope.EnvironmentRef).Scan(&nonce, &reservation); err != nil {
			t.Fatalf("查证占额失败: %v", err)
		}
		if partState(t, conn, scope, fixtureUploadID) != domain.PartUnknown ||
			nonce != contentNonce || reservation != "RESERVED" {
			t.Fatalf("未知须保留原 nonce 与占额: nonce=%s reservation=%s", nonce, reservation)
		}
		var envelopes, versions int
		if err = conn.QueryRow(context.Background(), `SELECT
 (SELECT count(*) FROM artifact.key_envelope WHERE tenant_id = $1),
 (SELECT count(*) FROM artifact.artifact_version WHERE tenant_id = $1)`,
			scope.TenantID).Scan(&envelopes, &versions); err != nil || envelopes != 0 || versions != 0 {
			t.Fatalf("未知不得登记已验证事实: envelopes=%d versions=%d err=%v", envelopes, versions, err)
		}
	})
	t.Run("反向_段 nonce 复用被拒", func(t *testing.T) {
		scope := contentScope("nonce-reuse")
		seedContentScope(t, conn, scope, domain.StorageKindObject)
		reg := stubRegistrar(t, false, &stubWriter{outcome: contentOutcome(domain.StorageKindObject)},
			&stubReader{}, &stubKeys{refs: contentRefs()})
		first := contentFact(scope, domain.StorageKindObject)
		if _, err := reg.RegisterContent(context.Background(), conn, first); err != nil {
			t.Fatalf("首段登记失败: %v", err)
		}
		seedSecondPart(t, conn, scope)
		second := contentFact(scope, domain.StorageKindObject)
		second.Key.UploadID, second.Key.Slot = fixtureSecondUploadID, domain.ManifestFirstSlot+1
		second.VersionID = fixtureSecondVersionID
		_, err := reg.RegisterContent(context.Background(), conn, second)
		requireFaultCode(t, err, specconst.ConflictState)
		if partState(t, conn, scope, fixtureSecondUploadID) != domain.PartPending {
			t.Fatal("nonce 复用不得覆盖第二段")
		}
	})
}
