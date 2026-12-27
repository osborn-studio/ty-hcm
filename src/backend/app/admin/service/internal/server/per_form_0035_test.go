// 本人入口只复用公共锁、当版原单和经过本人授权的资料，不从草稿读取实发号。
package server_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// self0035 复用本次真实登录身份和有效人员绑定，账号准入由用户管理提供。
func self0035(t *testing.T, a *approvalEnv, d *ent.HcmPerDocket) data.EntryReader {
	t.Helper()
	return selfLogin0035(t, a, d, "employee-entry")
}

// selfLogin0035 两人分别按原单找到自己的登记和当前绑定。
func selfLogin0035(t *testing.T, a *approvalEnv, d *ent.HcmPerDocket, name string) data.EntryReader {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	u := db.User.Create().SetTenantID(1).SetUsername(name).SetRealname("合成申请人").SetStatus("NORMAL").SaveX(ctx)
	epoch := db.HcmAccountEpoch.Create().SetID(int64(u.ID)).SaveX(ctx)
	m := db.Membership.Create().SetTenantID(1).SetUserID(u.ID).SetStatus("ACTIVE").SaveX(ctx)
	b := db.HcmPersonBinding.Create().SetUserID(int64(u.ID)).SetPersonKey(d.SubjectKey).SetEvidenceRef("self").SaveX(ctx)
	member := roles.Actor{TenantID: 1, BookID: d.BookID, UserID: u.ID, MembershipID: m.ID, Epoch: epoch.Version}
	reg := db.HcmPerRegistration.Query().Where(hcmperregistration.CaseID(d.CaseID)).OnlyX(ctx)
	access := db.HcmPerEntryAccess.Create().SetTenantID(1).SetBookID(d.BookID).SetCaseID(d.CaseID).SetRegistrationID(reg.ID).
		SetMemberID(int64(m.ID)).SetUserID(int64(u.ID)).SetBindingID(b.ID).SetEpoch(epoch.Version).SetState("WRITABLE").SetDedicated(true).SaveX(ctx)
	page := data.DocketPage{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, OwnerEpoch: d.OwnerEpoch, FillEpoch: d.FillEpoch}
	right := per.DeskAccess{Tenant: 1, Root: d.SubjectKey, Current: true, Self: true, Allowed: []string{"SAVE", "SUBMIT", "SUPPLEMENT", "CONFIRM"}}
	return data.EntryReader{Page: page, Actor: member, Grant: right, Access: access}
}

// TestPER0035Applied 本人办成只读，新人最终工号取自真实用途，对未知员工和未授权账号都不返回内容。
func TestPER0035Applied(t *testing.T) {
	a, ap, r := approved0031(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	(&takeoverSample{approvalEnv: a, before: r}).confirmArrival(t)
	approvalConfirm(t, a.reader, entryAction(ap, "DISPATCH"))
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	q := self0035(t, a, d)
	check := func(query data.EntryReader) error { return a.appliedPrompt0035(t, query) }
	ensure(t, check(q))
	refuseSelf0035(t, q, check)
	q.Access = db.HcmPerEntryAccess.UpdateOne(q.Access).SetExpiresAt(time.Now().Add(-time.Hour)).AddVersion(1).SaveX(ctx)
	if !errors.Is(check(q), roles.ErrNotFound) {
		t.Fatal("入口过期仍能读取")
	}
}

// refuseSelf0035 换本人、替换单据号或入口失效都不得透露存在性，旧代须重开。
func refuseSelf0035(t *testing.T, q data.EntryReader, check func(data.EntryReader) error) {
	t.Helper()
	for _, deny := range []func(*data.EntryReader){
		func(v *data.EntryReader) { v.Grant.Root = "other" }, func(v *data.EntryReader) { v.Grant.Current = false }, func(v *data.EntryReader) { v.Actor.Epoch++ }, func(v *data.EntryReader) { v.Actor.MembershipID++ },
		func(v *data.EntryReader) { v.Page.Case++ }, func(v *data.EntryReader) { v.Grant.Principal = "boss" },
	} {
		// 每次只改变一项，越权和对象不存在应给出相同错误。
		v := q
		deny(&v)
		if err := check(v); !errors.Is(err, roles.ErrNotFound) {
			t.Fatal("越权与不存在提示不一致", err)
		}
	}
	q.Page.FillEpoch++
	if !errors.Is(check(q), roles.ErrConflict) {
		t.Fatal("旧代越过当前办理版本")
	}
}

// TestPER0035ReadStep 原因只返回本次点名项，逾期不自取消，换代后旧页不得写入。
func TestPER0035ReadStep(t *testing.T) {
	a, _, _ := entry0037(t, false)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	q := self0035(t, a, d)
	writer := fmt.Sprintf("registration:%d:user:%d", q.Access.RegistrationID, q.Access.UserID)
	d = db.HcmPerDocket.UpdateOne(d).SetStage("SUPPLEMENT").SetFillMode("SELF").SetWriterRef(writer).SetAllowedFields([]byte(`["phone","identity.photo"]`)).AddFillEpoch(1).AddVersion(1).SaveX(ctx)
	q.Page.Version, q.Page.FillEpoch = d.Version, d.FillEpoch
	// 当前退补仅提供点名项的原因，在用卡只允许确认。
	details := data.SelfDetails{Reasons: map[string]string{"phone": "请核对电话", "identity.photo": "请补交背面"}, ReadOnly: []string{"bank.number"}}
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		v, err := q.Read(ctx, tx, details)
		if err == nil && (len(v.Writable) != 2 || len(v.Confirm) != 1 || v.Reasons["identity.photo"] != "请补交背面") {
			t.Fatal("未按原单返回本次可填或可确认项")
		}
		return err
	}).Err)
	a.unbind0035(t, d, q, details)
}

// unbind0035 解绑后原入口即使持有完整的旧版本也不能读取。
func (a *approvalEnv) unbind0035(t *testing.T, d *ent.HcmPerDocket, q data.EntryReader, details data.SelfDetails) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	db.HcmPersonBinding.UpdateOneID(*q.Access.BindingID).SetEndedAt(time.Now()).AddVersion(1).ExecX(ctx)
	attempt := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		_, err := q.Read(ctx, tx, details)
		return err
	})
	if !errors.Is(attempt.Err, roles.ErrNotFound) {
		t.Fatal("已解绑仍能读取", attempt.Err)
	}
	if row := db.HcmPerDocket.GetX(ctx, d.ID); row.Version != d.Version || row.Stage != "SUPPLEMENT" {
		t.Fatal("读取改变原办理状态")
	}

}

// appliedPrompt0035 办成后仅按当前工作读取实发号和获权金额。
func (a *approvalEnv) appliedPrompt0035(t *testing.T, query data.EntryReader) error {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	return roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		v, err := query.Read(ctx, tx, data.SelfDetails{Arrangement: per.EntryArrangement{PayAmount: "0.01"}})
		if err == nil && (v.StaffNo != "ST99999" || len(v.Actions) > 0 || v.Arrangement.PayAmount != "0.01" || len(v.Writable) != 0) {
			t.Fatal("已办显示草稿、内部字段或错误动作")
		}
		return err
	}).Err

}
