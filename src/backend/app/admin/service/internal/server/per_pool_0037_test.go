// P29 同一规则角色的两个成员实际领取各自授权，只给一人身份证原件用途。
package server_test

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	log "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/per"
)

// pair0037 让两位已核准成员同属一个规则角色，账号和原件权均由实际目录授予。
func pair0037(t *testing.T) (*intake0035, *fixture) {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	a := approvalChecker(t, entryAt(t, personnelFixture(t, reviewCatalog0037), "4001", "upload", "withdraw", "verify"))
	agent := a.approvalAgent(t, "return")
	role := role0015(t, a)
	installSeat0032(t, a.fixture)
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	// 与其他送审用例相同，上传、七项核验和候选资格均走实际资料服务。
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "ROLE", "roleId": role}), 200)
	a.prepare0037(t)
	v := a.openIntake0035(t, draft)
	v.fillReviewed0037(t, false)
	return v, agent
}

// TestPER0037SharedPool 同一张待办，只有具备原件资格的人能核看和同意。
func TestPER0037SharedPool(t *testing.T) {
	v, limited := pair0037(t)
	out := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	if v.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ClosedAtIsNil()).CountX(v.ctx) != 1 {
		t.Fatal("规则角色中的未获权者进入了可审批的池")
	}
	button0037(t, limited, false)
	button0037(t, v.checker, true)
	limited.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
	v.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 400)
	// 未获权者即便复制完整请求也不能读取本单原件，另一人看完仍不转授。
	v.poolView0037(t, limited, "m2", false)
	v.poolView0037(t, v.checker, "m2", true)
	limited.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
	approvalConfirm(t, v.checker, approvalAction(out, "APPROVE"))
	if v.db.Client.HcmPerViewLog.Query().Where(log.Purpose("APPROVAL"), log.AssetID(v.file.ID), log.Phase("VIEWED")).CountX(v.ctx) != 1 {
		t.Fatal("核看留证次数不符")
	}
}

// button0037 角色成员只有退回权时，不能取得审批待办或同意动作。
func button0037(t *testing.T, user *fixture, canApprove bool) {
	t.Helper()
	desk := user.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	if !canApprove {
		if sizeOf(desk["items"]) != 0 {
			t.Fatal("仅有角色却取得审批待办")
		}
		return
	}
	if sizeOf(desk["items"]) != 1 {
		t.Fatal("同池待办数量不符", canApprove, desk["pending"])
	}
	// 获权审批人应同时看见退回与同意。
	actions, _ := desk["items"].([]any)[0].(object)["actions"].([]any)
	if !slices.Contains(actions, any("RETURN")) || slices.Contains(actions, any("APPROVE")) != canApprove {
		t.Fatal("同意按钮与独立授权不一致", actions)
	}
}

// poolView0037 由各自未关闭的来源定位查看者，不能因所属同一个角色而共享本人的原件回执。
func (v *intake0035) poolView0037(t *testing.T, f *fixture, key string, allowed bool) {
	t.Helper()
	ctx := identity22(t, f)
	svc, err := v.platform.PersonnelOriginals(ctx)
	ensure(t, err)
	q := v.poolRequest0037(t, key)
	count := v.db.Client.HcmPerViewLog.Query().CountX(ctx)
	var body bytes.Buffer
	token, err := svc.Download(ctx, q, func(_ context.Context, b []byte) (int, error) { return body.Write(b) })
	// 无权时拒绝必须发生于第一字节送出之前。
	if !allowed {
		if err == nil || token != "" || body.Len() != 0 || v.db.Client.HcmPerViewLog.Query().CountX(ctx) != count {
			t.Fatal("越权核看或生成回执")
		}
		return
	}
	ensure(t, err)
	if token == "" || !bytes.Equal(body.Bytes(), v.body) {
		t.Fatal("未取得本单原件")
	}
	ensure(t, svc.Displayed(ctx, per.ViewTicket{Request: q, ReadKey: token}))
}

// poolRequest0037 两人以同一份核看请求检查当前登录身份与来源是否一致。
func (v *intake0035) poolRequest0037(t *testing.T, key string) per.ViewRequest {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(v.d.RevisionID), hcmtask.State("OPEN")).OnlyX(ctx)
	pool := db.HcmPerTaskPool.Query().Where(hcmpertaskpool.TaskID(task.ID), hcmpertaskpool.ActorKey(key), hcmpertaskpool.ClosedAtIsNil()).OnlyX(ctx)
	b := db.HcmPersonBinding.GetX(ctx, pool.BindingID)
	route := per.ViewRoute{Tenant: 1, Book: v.d.BookID, Case: v.d.CaseID, Revision: v.d.RevisionID, OwnerEpoch: v.d.OwnerEpoch, User: b.UserID, Binding: b.ID,
		Task: task.ID, Step: task.StepNo, Pool: pool.ID, Generation: task.Generation, Purpose: "APPROVAL"}
	return per.ViewRequest{Asset: v.file.ID, Edition: v.file.Edition, Route: route}
}

// TestPER0037NoViewer 真实原件完整且七项核准，候选全部失去原件权仍不能受理。
func TestPER0037NoViewer(t *testing.T) {
	v, _ := pair0037(t)
	before := v.reviewSet0037(t)
	originalUse0015(t, false)
	out := v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	ctx, db := v.ctx, v.db.Client
	if out["reason"] != "PER_CONFLICT" || db.HcmTask.Query().ExistX(ctx) || db.HcmPerNumberHold.Query().ExistX(ctx) || db.HcmPerSeat.Query().ExistX(ctx) || v.reviewSet0037(t) != before {
		t.Fatal("无人能核原件时产生占用或清除核验", out["reason"])
	}
}
