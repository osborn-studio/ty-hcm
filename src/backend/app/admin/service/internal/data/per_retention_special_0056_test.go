// 说明和报告只在既有库内引用能定位证卡归属或受控上传报告时取得清除资格。
package data

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/per"
)

// writeSpecial56 用真实密钥簿和用途登记一条合成密文。
func writeSpecial56(t *testing.T, ctx context.Context, r SecretRepo, use SecretUse, item, value string) SecretRef {
	t.Helper()
	tx, err := r.DB.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	ref, err := r.Write(ctx, tx, SecretWrite{Use: use, Item: item, Kind: kindSpecial56(item), Plain: []byte(value)})
	if err != nil || tx.Commit() != nil {
		t.Fatal("合成特殊密文写入失败", err)
	}
	return ref
}

// kindSpecial56 只有证件号需要证件种类。
func kindSpecial56(item string) string {
	if item == "ID" {
		return "PASSPORT"
	}
	return ""
}

// purgeScopeSpecial56 走生产守卫读取一次范围，不提交任何修改。
func purgeScopeSpecial56(t *testing.T, ctx context.Context, db *ent.Client, ref SecretRef) (per.PurgeScope, error) {
	t.Helper()
	tx, err := db.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	return PurgeGuard(ctx, tx, per.PurgeKey{Tenant: ref.Tenant, ID: ref.ID, UID: ref.UID, Item: ref.Item, Epoch: 0})
}

// TestPER0056ReasonScope 仅证件更正原因与证卡照片核验说明可取得清除资格。
func TestPER0056ReasonScope(t *testing.T) {
	db, ctx := db19(t)
	r := repo19(t, db, keys19("REASON", "REPORT", "ID"))
	use := use19()
	use.Case, use.Person = 0, 0
	use.Scope = "profile:31:ID/reason"
	ref := writeSpecial56(t, ctx, r, use, "REASON", "synthetic-reason")
	if scope, err := purgeScopeSpecial56(t, ctx, db, ref); err != nil || !scope.Certificate || !scope.Covers("REASON") {
		t.Fatal("证件更正原因未定位为可清除", scope, err)
	}
	for _, scopeKey := range []string{"profile:31:NAME/reason", "profile:31:PHONE/reason", "entry/proxy"} {
		use.Scope = scopeKey
		ref = writeSpecial56(t, ctx, r, use, "REASON", "synthetic-reason")
		if _, err := purgeScopeSpecial56(t, ctx, db, ref); err == nil {
			t.Fatal("未定位证卡归属的说明被清除", scopeKey)
		}
	}
}

// TestPER0056RecognitionReasonScope 照片核验说明沿原照片类别判断，非证卡照片不套证件期限。
func TestPER0056RecognitionReasonScope(t *testing.T) {
	db, ctx := db19(t)
	r := repo19(t, db, keys19("REASON", "ID"))
	assetUse := use19()
	assetRef := writeSpecial56(t, ctx, r, assetUse, "ID", "synthetic-id")
	asset := db.HcmPerAsset.Create().SetTenantID(1).SetSecretID(assetRef.ID).SetCategory("ID_FRONT").SetSeq(1).SetEdition(1).
		SetFieldSet([]byte(`{}`)).SetFirstAt(time.Now().UTC()).SetSizeBytes(2).SaveX(ctx)
	rev := db.HcmRevision.Query().Order(ent.Asc("id")).FirstX(ctx)
	reasonUse := use19()
	reasonUse.Case, reasonUse.Person, reasonUse.Scope = 4, 0, assetUse.Scope
	reason := writeSpecial56(t, ctx, r, reasonUse, "REASON", "synthetic-review-reason")
	db.HcmPerReview.Create().SetTenantID(1).SetBookID(2).SetMemberID(3).SetBindingID(9).SetActorKey("synthetic").SetCommandID(3).
		SetRevisionID(rev.ID).SetKind("FIELD").SetObjectKey("ID").SetGeneration(1).SetBasisDigest(strings.Repeat("a", 64)).
		SetSourceKey(fmt.Sprintf("ASSET/%d/1", asset.ID)).SetReasonRef(reason.ID).SetState("COMPLETED").ExecX(ctx)
	if scope, err := purgeScopeSpecial56(t, ctx, db, reason); err != nil || !scope.Certificate || !scope.Covers("REASON") {
		t.Fatal("证卡照片核验说明未定位为可清除", scope, err)
	}
	// 同一说明若指向非证卡类别，不能借照片核验取得原件最短期限。
	asset.Update().SetCategory("OTHER").ExecX(ctx)
	if _, err := purgeScopeSpecial56(t, ctx, db, reason); err == nil {
		t.Fatal("非证卡照片说明被清除")
	}
}

// TestPER0056ReportScope 预检问题报告须与真实上传及原命令对应才可清除。
func TestPER0056ReportScope(t *testing.T) {
	db, ctx := db19(t)
	r := repo19(t, db, keys19("REPORT"))
	cmd := db.HcmCommand.Create().SetID(3).SetTenantID(1).SetBookID(2).SetActorKey("synthetic").SetActionCode("PER_UPLOAD").
		SetObjectKey("import").SetRequestKey("upload-report").SetRequestDigest(strings.Repeat("a", 64)).SetTraceID("trace").
		SetOutcome("COMPLETED").SetResultRef("result").SaveX(ctx)
	upload := db.HcmPerUpload.Create().SetTenantID(1).SetBookID(2).SetMemberID(3).SetBindingID(9).SetActorKey("synthetic").
		SetCommandID(cmd.ID).SetRootID(1).SetAttempt(1).SetTargetKey("import").SetFirstAt(time.Now().UTC()).
		SetDeadline(time.Now().UTC().Add(time.Hour)).SetExpectedDigest(strings.Repeat("a", 64)).SetState("RECEIVING").SaveX(ctx)
	upload.Update().SetRootID(upload.ID).ExecX(ctx)
	use := use19()
	use.Case, use.Person, use.Scope = 0, 0, fmt.Sprintf("import/%d/report", upload.ID)
	ref := writeSpecial56(t, ctx, r, use, "REPORT", "synthetic-report")
	if scope, err := purgeScopeSpecial56(t, ctx, db, ref); err != nil || !scope.Certificate || !scope.Covers("REPORT") {
		t.Fatal("受控上传问题报告未定位为可清除", scope, err)
	}
	// 无对应上传记录的伪作用域和普通报告不能套用该资格。
	for _, scopeKey := range []string{"import/999999/report", "upload/report"} {
		use.Scope = scopeKey
		ref = writeSpecial56(t, ctx, r, use, "REPORT", "synthetic-report")
		if _, err := purgeScopeSpecial56(t, ctx, db, ref); err == nil {
			t.Fatal("未定位上传报告的说明被清除", scopeKey)
		}
	}
	// 已登记用途仍能按既有检查回到未到期，不因定位规则自身删除。
	if n := db.HcmPerRetention.Query().Where(u.SecretID(ref.ID)).CountX(ctx); n != 1 {
		t.Fatal("报告用途登记缺失")
	}
}
