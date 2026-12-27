// 工作备注在隔离库使用真实的企业密封、用途登记、按份期限和查阅凭据。
package data

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// noteStore62 统一使用 0038 已登记的合成主体、工作和账号，企业密钥仅在当前测试生成。
func noteStore62(t *testing.T) WorkNotes {
	t.Helper()
	db := followupDatabase(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db.User.Create().SetID(91).SetTenantID(1).SetUsername("other-reader").SetStatus("NORMAL").ExecX(ctx)
	db.HcmAccountEpoch.Create().SetID(91).ExecX(ctx)
	db.HcmPersonBinding.Create().SetID(91).SetUserID(91).SetPersonKey("other-reader").SetEvidenceRef("合成").SetBoundAt(time.Now().Add(-time.Hour)).ExecX(ctx)
	keys := keys19("NOTE")
	defer clear(keys)
	repo := repo19(t, db, keys)
	repo.Session = roles.Actor{TenantID: 1, BookID: 1, UserID: 1, MembershipID: 1}
	return WorkNotes{Store: repo}
}

// seal62 沿用实际人员锁和已确认版本，写入命令与备注必须整笔成功。
func seal62(t *testing.T, w WorkNotes, v perstore.WorkNoteVersion) error {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return staffTransaction(ctx, w.Store.DB, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, w.Store.Session, roles.AccountOperation{}); err != nil {
			return err
		}
		tx.HcmCommand.Create().SetID(9).SetTenantID(1).SetBookID(1).SetActorKey("u:1:m:1:b:1").SetActionCode("PER_NOTE").
			SetObjectKey("EMPLOYMENT:31").SetRequestKey("note-62").SetRequestDigest(strings.Repeat("a", 64)).SetTraceID("note").
			SetOutcome("COMPLETED").SetResultRef("EMPLOYMENT:31:1").ExecX(ctx)
		// 非正文的清空动作不应调用本方法。
		id, err := w.Seal(ctx, tx, 9, v)
		if err != nil {
			return err
		}
		return tx.HcmPerNote.Create().SetTenantID(1).SetMemberID(1).SetBindingID(1).SetActorKey("actor").SetCommandID(9).
			SetEmploymentID(31).SetEdition(1).SetSecretID(id).Exec(ctx)
	})
}

// TestPER0062Sealed 身份与工作取真实版本，明文不得进入密文载体或用途。
func TestPER0062Sealed(t *testing.T) {
	w := noteStore62(t)
	v := perstore.WorkNoteVersion{Employment: 31, Edition: 1, On: "2028-02-28", Value: "合成岗位交接"}
	if err := seal62(t, w, v); err != nil {
		t.Fatal(err)
	}
	db, ctx := w.Store.DB, viewer.NewSystemViewerContext(t.Context())
	checkSealed62(t, db, v)
	q := NoteRead{Employment: 31, Edition: 1, Binding: 1}
	body, err := w.Read(ctx, q)
	defer clear(body)
	if err != nil || string(body) != v.Value || db.HcmPerViewLog.Query().CountX(ctx) != 1 {
		t.Fatal("许可或正文错误", err)
	}
	rejectNote62(t, w, q)
}

// checkSealed62 正文与使用期限按工作和版本独立，不能以人员号查最新版。
func checkSealed62(t *testing.T, db *ent.Client, v perstore.WorkNoteVersion) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row, use := db.HcmPerSecret.Query().OnlyX(ctx), db.HcmPerRetention.Query().OnlyX(ctx)
	if row.Cipher == nil || bytes.Contains(*row.Cipher, []byte(v.Value)) || row.Item != "NOTE" || row.PersonID == nil || *row.PersonID != 11 || row.CommandID == nil || *row.CommandID != 9 {
		t.Fatal("未按原命令和正式人密封")
	}
	if use.CompanyKey == nil || *use.CompanyKey != "A" || use.SubjectKey == nil || *use.SubjectKey != "person" || use.ScopeKey != "EMPLOYMENT:31:1" || use.BookID != 1 {
		t.Fatal("用途归属错误")
	}
}

// rejectNote62 冒用别的工作、版次和已撤权凭据不能取得正文。
func rejectNote62(t *testing.T, w WorkNotes, q NoteRead) {
	t.Helper()
	wrong := q
	wrong.Employment++
	deny62(t, w, wrong)
	wrong = q
	wrong.Edition++
	deny62(t, w, wrong)
	wrong = q
	wrong.Binding = 91
	deny62(t, w, wrong)
	// 已有查阅凭据不能替代当前权限与按份期限。
	denied := w
	denied.Store.Authorize = func(context.Context, *ent.Tx, SecretRead) (string, error) { return "", errors.New("已撤权") }
	deny62(t, denied, q)
	w.Store.Uses = UseGuard{}
	deny62(t, w, q)
}

// deny62 所有拒绝均不得多记成功凭据或返回部分内容。
func deny62(t *testing.T, w WorkNotes, q NoteRead) {
	t.Helper()
	body, err := w.Read(viewer.NewSystemViewerContext(t.Context()), q)
	defer clear(body)
	if err == nil || len(body) != 0 || w.Store.DB.HcmPerViewLog.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("越权查阅")
	}
}

// TestPER0062SealRollback 错用命令、非在职、无企业密钥必须回滚，不能改写原人员备注。
func TestPER0062SealRollback(t *testing.T) {
	w := noteStore62(t)
	v := perstore.WorkNoteVersion{Employment: 31, Edition: 1, On: "2028-02-28", Value: "合成岗位交接"}
	for _, edit := range []func(*WorkNotes, *perstore.WorkNoteVersion){
		func(_ *WorkNotes, v *perstore.WorkNoteVersion) { v.Edition = 2 },
		func(_ *WorkNotes, v *perstore.WorkNoteVersion) { v.On = "2028-03-01" },
		func(w *WorkNotes, _ *perstore.WorkNoteVersion) { w.Store.Keys = nil },
	} {
		a, b := w, v
		edit(&a, &b)
		if seal62(t, a, b) == nil {
			t.Fatal("错误受理")
		}
	}
	// 0038 本来的原始命令保留，试写部分全部回滚。
	db, ctx := w.Store.DB, viewer.NewSystemViewerContext(t.Context())
	if db.HcmCommand.Query().CountX(ctx) != 1 || db.HcmPerNote.Query().CountX(ctx) != 0 || db.HcmPerSecret.Query().CountX(ctx) != 0 || db.HcmPerRetention.Query().CountX(ctx) != 0 {
		t.Fatal("未回滚")
	}
}
