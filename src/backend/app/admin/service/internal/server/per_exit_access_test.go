// 使用实际授权链和旧登录验证只清退目标雇佣提供的许可。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// exitLink 以隔离库已核准的业务命令建立来源，原账号与真实员工数据无关。
func (a *termEnv) exitLink(t *testing.T, kind string, id int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	job := db.HcmPerEmployment.Query().Where(hcmperemployment.EmploymentNo(a.job)).OnlyX(ctx)
	cmd := db.HcmCommand.Query().Where(hcmcommand.TenantID(job.TenantID), hcmcommand.BookID(a.book.ID)).FirstX(ctx)
	db.HcmPerAccessLink.Create().SetTenantID(job.TenantID).SetBookID(a.book.ID).SetEmploymentID(job.ID).
		SetKind(kind).SetGrantRowID(id).SetCommandID(cmd.ID).SetProofRef("approved-origin").SaveX(ctx)
}

// TestPERExitAccess 当前和预约许可清退，另一独立动作及拒绝保留。
func TestPERExitAccess(t *testing.T) {
	a := exitSetup(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	active := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.term_approve")).OnlyX(ctx)
	future := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.promote")).OnlyX(ctx)
	db.HcmDirectGrant.UpdateOne(future).SetValidFrom(time.Now().Add(time.Hour)).ExecX(ctx)
	deny := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.regularize")).OnlyX(ctx)
	db.HcmDirectGrant.UpdateOne(deny).SetEffect("DENY").ExecX(ctx)
	// 独立授权不在本次离职范围内。
	a.exitLink(t, "DIRECT_GRANT", active.ID)
	a.exitLink(t, "DIRECT_GRANT", future.ID)
	a.exitLink(t, "DIRECT_GRANT", deny.ID)
	a.exitSession(t)
	if db.HcmDirectGrant.Query().Where(hcmdirectgrant.IDIn(active.ID, future.ID), hcmdirectgrant.RevokedAtIsNil()).ExistX(ctx) {
		t.Fatal("允许未清退")
	}
	if db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemIDIn("per.regularize", "per.roster"), hcmdirectgrant.RevokedAtNotNil()).ExistX(ctx) {
		t.Fatal("拒绝或无关授权被删")
	}
}

// exitSession 失权前取得的令牌和刷新凭证不能复用。
func (a *termEnv) exitSession(t *testing.T) {
	t.Helper()
	copy := *a.checker
	copy.token = ""
	tokens := copy.call(t, "login", a.checker.login, 200)
	copy.token = tokens["access_token"].(string)
	out := a.exitApproved(t, a.exitSource(t, exitList()))
	if got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH")); got["execution"] != "APPLIED" {
		t.Fatal("未生效", got["execution"])
	}
	copy.call(t, perCapabilitiesPath, nil, 401)
	copy.call(t, "refresh-token", object{"refresh_token": tokens["refresh_token"], "grant_type": "refresh_token"}, 401)
}

// TestPERExitLastAdmin 未接替的末位管理人必须阻断，不能部分写入。
func TestPERExitLastAdmin(t *testing.T) {
	a := exitSetup(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	admin := db.HcmAssignment.Query().Where(hcmassignment.BookID(a.book.ID)).OnlyX(ctx)
	a.exitLink(t, "ASSIGNMENT", admin.ID)
	a.reader.call(t, exitPath+"create", a.exitSource(t, exitList()), 409)
	if db.HcmAssignment.GetX(ctx, admin.ID).RevokedAt != nil || db.HcmPerEmployment.Query().OnlyX(ctx).ValidUntil != nil {
		t.Fatal("失去管理覆盖或误截止")
	}
}
