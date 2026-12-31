// 内容分支窄端口的组件正反例：断口失败关闭、原键查证、AAD 绑定与库存敏感数据边界。
package postgres

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/dashu-ai-lab/dashu-artifact/internal/application"
	"github.com/dashu-ai-lab/dashu-artifact/internal/domain"
	"github.com/dashu-ai-lab/dashu-artifact/internal/platform/specconst"
)

const (
	stubPrivateKey = "stub-private-key"
	stubNonce      = "stub-nonce"
	stubKeyVersion = "stub-key-version"
	stubBytes      = 8
)

type stubWriter struct {
	outcome application.WriteOutcome
	err     error
	specs   []application.ContentSpec
}

func (w *stubWriter) ConditionalWrite(_ context.Context,
	spec application.ContentSpec) (application.WriteOutcome, error) {
	w.specs = append(w.specs, spec)
	return w.outcome, w.err
}

type stubReader struct {
	outcome application.WriteOutcome
	err     error
	keys    []application.ContentKey
}

func (r *stubReader) ReadProof(_ context.Context,
	key application.ContentKey) (application.WriteOutcome, error) {
	r.keys = append(r.keys, key)
	return r.outcome, r.err
}

type stubKeys struct {
	refs  application.KeyRefs
	err   error
	calls int
}

func (k *stubKeys) PrepareKey(_ context.Context,
	_ application.ContentKey) (application.KeyRefs, error) {
	k.calls++
	return k.refs, k.err
}

func stubRefs() application.KeyRefs {
	return application.KeyRefs{KeyRef: "stub-key-ref", EnvelopeID: fixtureProofID,
		KeyVersionRef: stubKeyVersion, WrappedKeyRef: "stub-wrapped-ref", Algorithm: "stub-schema"}
}

func stubFact(kind string) application.ContentFact {
	return application.ContentFact{Key: application.ContentKey{
		Scope:        domain.Scope{TenantID: fixtureTenant, EnvironmentRef: fixtureEnvironment},
		SubmissionID: fixtureSubmissionID, Slot: domain.ManifestFirstSlot,
		UploadID: fixtureUploadID, PartNo: domain.ManifestFirstSlot, PrivateKey: stubPrivateKey,
	}, StorageKind: kind, Nonce: stubNonce, PlainBytes: stubBytes, PlainDigest: fixtureDigestA,
		WriteFenceRef: "stub-fence", ArtifactID: fixtureArtifactID, VersionID: fixtureVersionID,
		DisplayName: "stub-version", MediaType: "application/json", StorageLocatorRef: "stub-locator"}
}

func stubRegistrar(t *testing.T, candidate bool, w application.ConditionalWriter,
	r application.ContentProofReader, k application.KeyEnvelopePort) *ContentRegistrar {
	t.Helper()
	reg, err := NewContentRegistrar(w, r, k, candidate)
	if err != nil {
		t.Fatalf("装配内容分支失败: %v", err)
	}
	return reg
}

func verifiedOutcome(kind string) application.WriteOutcome {
	version := "stub-object-version"
	if kind == domain.StorageKindInline {
		version = ""
	}
	return application.WriteOutcome{State: domain.PartVerified, ObjectVersion: version,
		CipherDigest: fixtureDigestB, StoredBytes: stubBytes}
}

func TestContentRegistrarFailClosed(t *testing.T) {
	w, r, k := &stubWriter{}, &stubReader{}, &stubKeys{refs: stubRefs()}
	t.Run("缺窄端口", func(t *testing.T) {
		_, err := NewContentRegistrar(nil, r, k, false)
		requireFaultCode(t, err, specconst.DependencyDown)
	})
	t.Run("INLINE 承载未签认失败关闭", func(t *testing.T) {
		reg := stubRegistrar(t, false, w, r, k)
		_, err := reg.RegisterContent(context.Background(), nil, stubFact(domain.StorageKindInline))
		requireFaultCode(t, err, specconst.DependencyDown)
		if len(w.specs) != 0 || k.calls != 0 {
			t.Fatal("失败关闭不得触达 KMS 或条件写")
		}
	})
	t.Run("显式候选开启才允许 INLINE", func(t *testing.T) {
		reg := stubRegistrar(t, true, w, r, k)
		if err := reg.checkBranch(stubFact(domain.StorageKindInline)); err != nil {
			t.Fatalf("隔离候选开启仍被拒: %v", err)
		}
	})
	t.Run("OBJECT 与未知分支", func(t *testing.T) {
		reg := stubRegistrar(t, false, w, r, k)
		if err := reg.checkBranch(stubFact(domain.StorageKindObject)); err != nil {
			t.Fatalf("OBJECT 分支被误拒: %v", err)
		}
		requireFaultCode(t, reg.checkBranch(stubFact("UNKNOWN")), specconst.Invalid)
	})
}

func TestVerifyOutsideLockOriginalKey(t *testing.T) {
	w := &stubWriter{err: errors.New("条件写应答丢失")}
	r := &stubReader{outcome: verifiedOutcome(domain.StorageKindObject)}
	reg := stubRegistrar(t, false, w, r, &stubKeys{refs: stubRefs()})
	f := stubFact(domain.StorageKindObject)
	aad, err := application.BindAAD(aadFactOf(f, stubKeyVersion))
	if err != nil {
		t.Fatalf("AAD 绑定失败: %v", err)
	}
	spec := application.ContentSpec{Key: f.Key, AAD: aad, StorageKind: f.StorageKind,
		Nonce: f.Nonce, KeyVersionRef: stubKeyVersion, ExpectedBytes: f.PlainBytes,
		PlainDigest: f.PlainDigest}
	outcome, err := reg.VerifyOutsideLock(context.Background(), application.PreparedContent{Spec: spec})
	if err != nil || outcome.State != domain.PartVerified {
		t.Fatalf("原键查证未取回确切版本: %+v err=%v", outcome, err)
	}
	if len(w.specs) != 1 || len(r.keys) != 1 || r.keys[0] != spec.Key {
		t.Fatal("丢应答不得换键、不得重复条件写，只按原私有键查证")
	}
	if w.specs[0].AAD != aad || w.specs[0].Nonce != f.Nonce {
		t.Fatal("AAD 与 nonce 未随锁外条件写绑定")
	}
}

func TestVerifyOutsideLockUnknown(t *testing.T) {
	w := &stubWriter{outcome: application.WriteOutcome{State: domain.PartUnknown}}
	r := &stubReader{outcome: application.WriteOutcome{State: domain.PartUnknown}}
	reg := stubRegistrar(t, false, w, r, &stubKeys{refs: stubRefs()})
	spec := application.ContentSpec{Key: stubFact(domain.StorageKindObject).Key,
		StorageKind: domain.StorageKindObject}
	outcome, err := reg.VerifyOutsideLock(context.Background(), application.PreparedContent{Spec: spec})
	if err != nil || outcome.State != domain.PartUnknown {
		t.Fatalf("未知不得推断未写或伪造成功: %+v err=%v", outcome, err)
	}
	if len(w.specs) != 1 || len(r.keys) != 1 {
		t.Fatal("未知只按原键查证一次，不换键覆盖")
	}
}

func TestContentInventoryNoBytePayload(t *testing.T) {
	statements := []string{sqlInsertKeyEnvelope, sqlCountPartNonce, sqlMarkPartIntent,
		sqlMarkPartVerified, sqlMarkPartUnknown, sqlInsertArtifactVersion, sqlInsertUploadPart}
	for _, statement := range statements {
		lower := strings.ToLower(statement)
		for _, forbidden := range []string{"ciphertext", "wrapped_key bytea", "bytea",
			"vendor_response", "raw_response", "plain_body"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("运行时 SQL 不得承载字节正文或供应商原始报文: %s", forbidden)
			}
		}
	}
	types := []any{application.ContentFact{}, application.ContentSpec{},
		application.WriteOutcome{}, application.KeyRefs{}, application.PreparedContent{}}
	for _, value := range types {
		typ := reflect.TypeOf(value)
		for i := 0; i < typ.NumField(); i++ {
			field := typ.Field(i).Type
			if field.Kind() == reflect.Slice && field.Elem().Kind() == reflect.Uint8 {
				t.Fatalf("%s.%s 不得带字节正文", typ.Name(), typ.Field(i).Name)
			}
		}
	}
	if !validOutcome(verifiedOutcome(domain.StorageKindObject), domain.StorageKindObject) ||
		!validOutcome(verifiedOutcome(domain.StorageKindInline), domain.StorageKindInline) ||
		validOutcome(verifiedOutcome(domain.StorageKindInline), domain.StorageKindObject) {
		t.Fatal("OBJECT 必须带确切版本，INLINE 不得带对象版本")
	}
}
