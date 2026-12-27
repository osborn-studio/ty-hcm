// 回查真实导入行、原文件项与草稿，缺少任一关联都不能按未受理重发。
package directory

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// savedHire58 在隔离库保留真实原行和登记归属。
func savedHire58(ctx context.Context, db *ent.Client) ImportCheckpoint {
	c := savedAttempt(1)
	key := perfile.ImportIdentity{RegKey: "0007"}.Origin(1)
	c.Attempt.Ref.Key, c.Attempt.Unit.Key, c.Attempt.Unit.Lines[0].Origin = key, key, key
	// 使用与受理相同的行摘要及企业登记，不以来源键冒充原件。
	row := perfile.Row{Tab: string(perfile.HireLayout), Line: 2, Values: map[string]string{"入职登记号": "0007", "公司": "公司"}}
	origin := perfile.ImportOriginal{Digest: row.Sum(), Identity: perfile.ImportIdentity{RegKey: "0007", Company: "公司", Subject: "本人", Book: 2}}
	c.Attempt.Ref.Digest = perfile.ImportDigest(key, []perfile.ImportOriginal{origin})
	c.Attempt.Unit.Digest = c.Attempt.Ref.Digest
	db.HcmPerRegistration.Create().SetID(10).SetTenantID(1).SetRegKey("0007").SetSubjectKey("本人").SetCompanyKey("公司").
		SetIssueBookID(2).SetIssuerMember(3).SetScopeDigest(key).SetBodyDigest(c.Attempt.Ref.Digest).SetState("ACCEPTED").SetCaseID(5).ExecX(ctx)
	// 本账套组、原文件项及业务行。
	db.HcmPerGroup.Create().SetID(1).SetTenantID(1).SetBookID(2).SetBatchID(3).SetGroupKey(key).SetDigest(c.Attempt.Ref.Digest).
		SetState("ACCEPTED").SetCaseID(5).SetRevisionID(6).ExecX(ctx)
	db.HcmPerItem.Create().SetID(1).SetTenantID(1).SetBookID(2).SetGroupID(1).SetSourceSystem("PER").SetSourceKind("HIRE").
		SetSourceKey(key).SetSourceVersion("1").SetSheetKey("HIRE").SetRowNo(2).SetDigest(row.Sum()).SetIssues([]byte("[]")).SetDataRef("原件").ExecX(ctx)
	saveMirror58(ctx, db, c.Attempt.Ref)
	return c
}

// saveMirror58 子命令、修订与分人行均为同一尝试。
func saveMirror58(ctx context.Context, db *ent.Client, r perstore.ImportRef) {
	db.HcmCommand.Create().SetID(11).SetTenantID(1).SetBookID(2).SetActorKey("经办").SetActionCode("PER_ISSUE").SetObjectKey(r.Key).
		SetRequestKey(r.Attempt).SetRequestDigest(r.Digest).SetTraceID("合成").SetOutcome("COMPLETED").SetResultRef("5").ExecX(ctx)
	db.HcmRevision.Create().SetID(6).SetTenantID(1).SetBookID(2).SetCaseID(5).SetRevisionNo(1).SetOwnerMemberID(1).
		SetOwnerBindingID(2).SetFormKey("entry").SetFormVersion("1").SetPayload([]byte("{}")).SetApprovalState("DRAFT").ExecX(ctx)
	// 本次已收，尚未正式生效。
	db.HcmPerImportLine.Create().SetTenantID(1).SetAttemptKey(r.Attempt).SetSubjectKey("本人").SetCompanyKey("公司").
		SetRegistrationID(10).SetBatchID(3).SetGroupID(1).SetItemID(1).SetRowNo(2).SetBookID(2).SetSourceBookID(2).
		SetCommandID(11).SetCaseID(5).SetRevisionID(6).SetState("DRAFT").ExecX(ctx)
}

// TestPER0058StoredRecovery 回执必须和主库一致，错报未收、命令串账均不得续办。
func TestPER0058StoredRecovery(t *testing.T) {
	ctx, db := dirEntFixture(t)
	c := savedHire58(ctx, db)
	receipt := originalDraft(c)
	at := time.Unix(1800000000, 0)
	r := ImportRecovery{Lease: perstore.ImportLease{First: at.Add(-time.Hour), Until: &at, State: "PROCESSING"}, Groups: []ImportCheckpoint{c}}
	r.Lookup = func([]perstore.ImportRef) (map[string]perstore.ImportReceipt, error) {
		return map[string]perstore.ImportReceipt{c.Attempt.Ref.Attempt: receipt}, nil
	}
	// 在同一人组上依次对照正确凭据、伪空回执及错账命令。
	check := func(want string) { checkRecovery58(t, r, db, want) }
	check("ADOPT")
	receipt = perstore.ImportReceipt{State: "VERIFIED_EMPTY", Ref: c.Attempt.Ref}
	check("VERIFY")
	receipt = originalDraft(c)
	db.HcmCommand.UpdateOneID(11).SetBookID(9).ExecX(ctx)
	check("VERIFY")
}

// checkRecovery58 用同一原批的租约时点重新执行主库核对。
func checkRecovery58(t *testing.T, r ImportRecovery, db *ent.Client, want string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	steps, e := r.RecoverStored(ctx, db, *r.Lease.Until)
	if e != nil || len(steps) != 1 || steps[0].Action != want {
		t.Fatal("回执处置", want, steps, e)
	}
}

// TestPER0058StoredMismatch 不接受异用途或凭证缺项的伪空结果。
func TestPER0058StoredMismatch(t *testing.T) {
	ctx, db := dirEntFixture(t)
	c := savedHire58(ctx, db)
	r := originalDraft(c)
	db.HcmPerImportLine.Update().SetState("REVIEW").ExecX(ctx)
	l, e := perstore.LoadImportLedger(ctx, db, []perstore.ImportRef{r.Ref})
	if e != nil || l.Confirms(c.Attempt, r) {
		t.Fatal("草稿串为核对仍被接受", e)
	}
	// 明确未收也不能夹带已成功的原单。
	selectedOnly58(ctx, db)
	l, e = perstore.LoadImportLedger(ctx, db, []perstore.ImportRef{r.Ref})
	empty := perstore.ImportReceipt{State: "VERIFIED_EMPTY", Ref: r.Ref}
	if e != nil || !l.Confirms(c.Attempt, empty) {
		t.Fatal("已核未收不能续办", e)
	}
	empty.Case = 5
	if l.Confirms(c.Attempt, empty) {
		t.Fatal("未收凭证藏原单")
	}
}

// selectedOnly58 将合成库改为只有选择证据的未办理场景。
func selectedOnly58(ctx context.Context, db *ent.Client) {
	db.HcmPerGroup.Update().SetState("SELECTED").ClearCaseID().ClearRevisionID().ExecX(ctx)
	db.HcmCommand.Delete().ExecX(ctx)
	db.HcmPerRegistration.Update().SetState("VERIFIED").ClearCaseID().ExecX(ctx)
	db.HcmPerImportLine.Update().SetState("SELECTED").ClearCommandID().ClearCaseID().ClearRevisionID().ExecX(ctx)
}

// TestPER0058StoredRegistration 已收登记即使原单引用缺失也不能重发，已关联登记须查正本。
func TestPER0058StoredRegistration(t *testing.T) {
	ctx, db := dirEntFixture(t)
	c := savedHire58(ctx, db)
	selectedOnly58(ctx, db)
	empty := perstore.ImportReceipt{State: "VERIFIED_EMPTY", Ref: c.Attempt.Ref}
	check := func() {
		t.Helper()
		l, e := perstore.LoadImportLedger(ctx, db, []perstore.ImportRef{empty.Ref})
		if e != nil || l.Confirms(c.Attempt, empty) {
			t.Error("存疑登记被当作未收", e)
		}
	}
	// 分别构造已收却缺失原单号和已关联到其他登记的记录。
	db.HcmPerRegistration.Update().SetState("ACCEPTED").ExecX(ctx)
	check()
	db.HcmPerRegistration.Update().SetState("VERIFIED").SetAliasID(99).ExecX(ctx)
	check()
}

// TestPER0058StoredOrigin 不能只核物理行号，原件来源和已核对的登记必须一致。
func TestPER0058StoredOrigin(t *testing.T) {
	ctx, db := dirEntFixture(t)
	c := savedHire58(ctx, db)
	r := originalDraft(c)
	other := perfile.ImportIdentity{RegKey: "0008"}.Origin(1)
	db.HcmPerItem.Update().SetSourceKey(other).ExecX(ctx)
	l, e := perstore.LoadImportLedger(ctx, db, []perstore.ImportRef{r.Ref})
	if e != nil || l.Confirms(c.Attempt, r) {
		t.Fatal("原件来自另一登记", e)
	}
}
