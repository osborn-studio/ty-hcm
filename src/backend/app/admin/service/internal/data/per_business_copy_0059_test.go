// 接收账套只保留上传与预检，正式密文应按子命令及该命令对应的业务修订挂接。
package data

import (
	"context"
	"go-wind-admin/pkg/entgo/viewer"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// destination59 在业务账套 3 受理第一行，账套 2 只接收工作簿。
func destination59(t *testing.T, ctx context.Context, db *ent.Client) Adoption {
	t.Helper()
	tx, err := db.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seed59(t, ctx, tx.Client())
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	a := adopt20()
	a.Use.Case, a.Use.Scope = 14, "case/14/card"
	a.Use.Book, a.Use.Command, a.Use.Company = 3, 11, "甲公司"
	return a
}

// seed59 单据与当前修订一并受理，提交前不对外可见。
func seed59(t *testing.T, ctx context.Context, db *ent.Client) {
	t.Helper()
	db.HcmBook.Create().SetID(3).SetTenantID(1).SetCode("COPY").SetName("业务").SetTimeZone("UTC").ExecX(ctx)
	db.HcmCase.Create().SetID(14).SetTenantID(1).SetBookID(3).SetBusinessCode("PER").SetCompanyKey("甲公司").SetObjectKey("group").SetCurrentNo(1).ExecX(ctx)
	db.HcmCommand.Create().SetID(11).SetTenantID(1).SetBookID(3).SetActorKey("synthetic").SetActionCode("PER_ISSUE").SetObjectKey("group").
		SetRequestKey("attempt").SetRequestDigest(strings.Repeat("d", 64)).SetTraceID("synthetic").SetOutcome("COMPLETED").SetResultRef("14").ExecX(ctx)
	db.HcmRevision.Create().SetID(6).SetTenantID(1).SetBookID(3).SetCaseID(14).SetRevisionNo(1).SetOwnerMemberID(3).
		SetOwnerBindingID(9).SetSubjectKey("subject").SetFormKey("entry").SetFormVersion("1").SetPayload([]byte("{}")).SetApprovalState("DRAFT").ExecX(ctx)
	// 接收账套没有实体业务行，原分组也在业务账套。
	group59(t, ctx, db)
	db.HcmPerImportLine.Create().SetTenantID(1).SetAttemptKey("attempt").SetSubjectKey("subject").SetCompanyKey("甲公司").
		SetRegistrationID(10).SetBatchID(9).SetGroupID(1).SetItemID(1).SetRowNo(2).SetBookID(3).SetSourceBookID(3).
		SetCommandID(11).SetCaseID(14).SetRevisionID(6).SetState("DRAFT").ExecX(ctx)

}

// copyInto59 从实际上传锁内验签原件，只尝试挂第一人的行。
func copyInto59(ctx context.Context, r UploadRepo, p UploadPlan, a Adoption) error {
	return r.Workbook(ctx, p, func(c context.Context, tx *ent.Tx, b *ImportSource) error {
		if _, err := b.OriginalRows(tx, p, perfile.HireLayout); err != nil {
			return err
		}
		_, err := b.Adopt(c, []int{2}, a)
		return err
	})
}

// TestPER0059BusinessCopy 上传者与子命令须分别经过原始校验，不能用接收账套接管正式用途。
func TestPER0059BusinessCopy(t *testing.T) {
	r, ctx, _ := fixture20(t)
	body := corrected58(t)
	p := plan20(body)
	p.Category, p.Extension = "IMPORT", "xlsx"
	begin20(t, ctx, r, p)
	if _, err := r.Receive(ctx, part20(p, 1, body)); err != nil {
		t.Fatal(err)
	}
	a := destination59(t, ctx, r.Store.DB)
	denyCrossed59(t, r, p, a)
	if err := copyInto59(ctx, r, p, a); err != nil {
		t.Fatal("实际业务账套未能归单", err)
	}
	// 落库的是业务用途，原上传归属不变。
	db := r.Store.DB
	s, u := db.HcmPerSecret.Query().OnlyX(ctx), db.HcmPerRetention.Query().OnlyX(ctx)
	if s.CommandID == nil || *s.CommandID != 11 || s.CaseID == nil || *s.CaseID != 14 || u.BookID != 3 || u.SecretID != s.ID || db.HcmPerUpload.Query().OnlyX(ctx).BookID != 2 {
		t.Fatal("接收账套与业务用途混用")
	}
}

// denyCrossed59 上传声明串账、子命令串账、原单和人员错配均不得生成正式密文。
func denyCrossed59(t *testing.T, r UploadRepo, p UploadPlan, a Adoption) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	wrong := p
	wrong.Book = 3
	if copyInto59(ctx, r, wrong, a) == nil {
		t.Fatal("伪造上传账套")
	}
	// 每次只改变一个目标维度，原上传声明保持不变。
	for _, change := range []func(*SecretUse){
		func(u *SecretUse) { u.Book = 2 }, func(u *SecretUse) { u.Command = 5 }, func(u *SecretUse) { u.Case++ }, func(u *SecretUse) { u.Subject = "他人" }, func(u *SecretUse) { u.Company = "乙公司" },
	} {
		bad := a
		change(&bad.Use)
		if copyInto59(ctx, r, p, bad) == nil {
			t.Fatal("错误业务用途被采用")
		}
	}
	// 普通附件的同账套要求独立保留。
	if p.belongs(a.Use) || r.Store.DB.HcmPerSecret.Query().ExistX(ctx) {
		t.Fatal("越权生成副本")
	}
}

// group59 按已验签的工作簿物理行在实际办理账套建立单人原组。
func group59(t *testing.T, ctx context.Context, db *ent.Client) {
	t.Helper()
	rows, err := perfile.HireLayout.Check(corrected58(t))
	if err != nil {
		t.Fatal(err)
	}
	f := perfile.ImportIdentity{RegKey: "0001", Subject: "subject", Company: "甲公司", Book: 3}
	key := f.Origin(1)
	digest := perfile.ImportDigest(key, []perfile.ImportOriginal{{Digest: rows[0].Sum(), Identity: f}})
	db.HcmPerRegistration.Create().SetID(10).SetTenantID(1).SetRegKey(f.RegKey).SetSubjectKey(f.Subject).SetCompanyKey(f.Company).
		SetIssueBookID(3).SetIssuerMember(3).SetScopeDigest(key).SetBodyDigest(digest).SetState("ACCEPTED").SetCaseID(14).ExecX(ctx)
	// 受理批、原组和冻结文件行归业务账套，上传仍在接收账套。
	db.HcmPerBatch.Create().SetID(9).SetTenantID(1).SetBookID(3).SetKind("IMPORT").SetOwnerID(7).SetBindingID(9).SetCommandID(11).
		SetScopeDigest(key).SetSnapshotVersion(1).SetCriteria([]byte(`{"version":1}`)).SetDigest(digest).SetState("RECEIVED").SetExpiresAt(time.Now().Add(time.Hour)).ExecX(ctx)
	db.HcmPerGroup.Create().SetID(1).SetTenantID(1).SetBookID(3).SetBatchID(9).SetGroupKey(key).SetDigest(digest).SetState("ACCEPTED").SetSelectedAt(time.Now()).SetCaseID(14).SetRevisionID(6).ExecX(ctx)
	db.HcmPerItem.Create().SetID(1).SetTenantID(1).SetBookID(3).SetGroupID(1).SetSourceSystem("PER").SetSourceKind("HIRE").SetSourceKey(key).
		SetSourceVersion("1").SetSheetKey("HIRE").SetRowNo(2).SetDigest(rows[0].Sum()).SetIssues([]byte("[]")).SetDataRef("synthetic").ExecX(ctx)
}
