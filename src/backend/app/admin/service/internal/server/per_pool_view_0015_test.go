// 真实入职原件资格、资料换版、缺员受阻、终止和预留退还。
package server_test

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/directory"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"

	"go-wind-admin/pkg/entgo/viewer"
)

// originalCatalog0015 审批同一来源必须同时覆盖工作台和所有必看资料，含原件用途。
func originalCatalog0015(items []object) []object {
	return grantOriginal0015(rosterItems(items))
}

// grantOriginal0015 已装配的不同合成目录共用本卡审批必看项。
func grantOriginal0015(items []object) []object {
	for _, it := range items {
		if it["action"] == "approve" {
			p := it["profile"].(object)
			p["states"] = []string{"PENDING", "APPROVING"}
			p["fields"] = object{"staffNo": []string{"read"}, "arrivalDate": []string{"read"}, "name": []string{"read"},
				"identity.number": []string{"read"}, "salary": []string{"read"}, "identity.photo": []string{"original"}}
		}
	}
	return items
}

// views0015 仅注入测试服务，材料详情与逐件日志判断由 0021 独立验证。
type views0015 struct {
	keys     *data.SecretKeys // 隔离企业的同名查重密钥
	full     int64            // 当前拥有完整材料的合成修订。
	accepted per.ViewRoute    // 本人同一来源下材料服务已核实的完整查看。
	fail     bool             // 模拟核看服务查询失败。
}

// NameSourceStore 审批使用当前测试企业的查重能力，缺失时由生产入口拒绝。
func (v *views0015) NameSourceStore() data.SecretRepo { return data.SecretRepo{Keys: v.keys} }

// CompleteOriginals 合成库只标明本修订集合是否完整。
func (v *views0015) CompleteOriginals(_ context.Context, tx *ent.Tx, q directory.ApprovalRevisions) (map[int64]bool, error) {
	if tx == nil || q.Tenant != 1 || q.Book != 1 || !slices.Contains(q.IDs, v.full) {
		return nil, nil
	}
	return map[int64]bool{v.full: true}, nil
}

// RequireViewed 查询错误和其他步骤、代次、绑定、来源上的已看记录不能通过。
func (v *views0015) RequireViewed(_ context.Context, tx *ent.Tx, r per.ViewRoute) error {
	if tx == nil || v.fail {
		return errors.New("核看服务不可用")
	}
	// 只有正常完成查询后，才可能确认缺少本次核看。
	if !r.Valid() || r != v.accepted {
		return flow.ErrIncomplete
	}
	return nil
}

// asset0015 仅声明本修订具备必看件，不创建材料或查看记录。
func asset0015(t *testing.T, a *approvalEnv, d *ent.HcmPerDocket) {
	t.Helper()
	a.views.full = d.RevisionID
}

// completeView0015 从原单读取当前任务与来源，模拟同一实际人在材料侧已逐件核看。
func completeView0015(t *testing.T, a *approvalEnv, username string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID), hcmtask.State("OPEN")).OnlyX(ctx)
	row := db.HcmPerTaskPool.Query().Where(hcmpertaskpool.TaskID(task.ID), hcmpertaskpool.ClosedAtIsNil()).OnlyX(ctx)
	uid := db.User.Query().Where(user.Username(username)).OnlyIDX(ctx)
	a.views.accepted = per.ViewRoute{Tenant: d.TenantID, Book: d.BookID, User: int64(uid), Binding: row.BindingID, Case: d.CaseID, Revision: d.RevisionID,
		OwnerEpoch: d.OwnerEpoch, Task: task.ID, Step: task.StepNo, Pool: row.ID, Generation: task.Generation, Purpose: "APPROVAL"}
}

// submitEntry0015 缺少材料与具备原件查看资格是两个独立前提。
func submitEntry0015(t *testing.T, a *approvalEnv) (object, *ent.HcmPerDocket) {
	t.Helper()
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	d := docket0015(t, a, "entry", "registration")
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	asset0015(t, a, d)
	return approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT")), d
}

// originalUse0015 经正式核准目录收回或恢复审批的身份证原件用途。审批动作资格不变，原件用途单独核验。
// 审批必看照片属资料矩阵硬下限，不能靠直接写入矩阵模拟失权。
func originalUse0015(t *testing.T, allowed bool) {
	t.Helper()
	catalogs := payrollCatalogs(t)
	found := false
	for _, c := range catalogs {
		for i := range c.Items {
			p := c.Items[i].Profile
			// 只变更终审动作的证件原件用途，其他资料及动作保持原样。
			if c.Items[i].Action != "approve" || p == nil {
				continue
			}
			found = true
			setOriginalUse15(p.Fields, allowed)
		}
	}
	if !found {
		t.Fatal("核准目录缺少审批事项")
	}
	publishPayrollCatalog(t, catalogs)
}

// TestPER0015OriginalBlocked 原有成员仍具审批资格但资料权限全部失效，先重查再受阻。
func TestPER0015OriginalBlocked(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	agent := a.approvalAgent(t, "recover", "exception_return")
	out, d := submitEntry0015(t, a)
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 400)
	// 任何核看前都不能批准，单纯查看待办不生成凭据。
	originalUse0015(t, false)
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
	blocked := approvalConfirm(t, agent, approvalAction(out, "SUSPEND"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).OnlyX(ctx).State != "BLOCKED" || db.HcmPerSeat.Query().OnlyX(ctx).State != "HELD" {
		t.Fatal("受阻前未核实无人或提前释放了预留")
	}
	q := approvalAction(blocked, "EXCEPTION_RETURN")
	q["reason"] = "重查仍无人可以核看，退回本次申请"
	approvalConfirm(t, agent, q)
	checkReturned0015(t, db, d)
}

// checkReturned0015 后继草稿不能改写原受理的退回结果和释放凭据。
func checkReturned0015(t *testing.T, db *ent.Client, d *ent.HcmPerDocket) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.GetX(ctx, d.RevisionID)
	seat := db.HcmPerSeat.Query().Where(hcmperseat.RevisionID(d.RevisionID)).OnlyX(ctx)
	if r.ApprovalState != "RETURNED" || seat.State != "RELEASED" || seat.Version != 2 || seat.ReleasedAt == nil || db.HcmExecution.Query().Where(hcmexecution.RevisionID(d.RevisionID)).CountX(ctx) != 0 {
		t.Fatal("原修订未正确释放或错误发出执行")
	}
	if db.HcmRevision.Query().Where(hcmrevision.PreviousID(d.RevisionID), hcmrevision.ApprovalState("DRAFT")).CountX(ctx) != 1 {
		t.Fatal("退回未生成唯一后继草稿")
	}
}

// TestPER0015OriginalProof 查询失败、核看不全、不同来源都不能通过。
func TestPER0015OriginalProof(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	out, _ := submitEntry0015(t, a)
	q := approvalAction(out, "APPROVE")
	a.checker.call(t, approvalPath+"preview", q, 400)
	completeView0015(t, a, "independent_checker")
	a.views.accepted.Pool++
	a.checker.call(t, approvalPath+"preview", q, 400)
	completeView0015(t, a, "independent_checker")
	// 既有查看记录不能掩盖本次原件服务查询故障。
	change := pendingAction(t, a.checker, approvalAction(out, "APPROVE"))
	checkViewFault15(t, a, q, change)
	a.checker.call(t, approvalPath+"change", change, 200)
	if a.db.Client.HcmExecution.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("没有按本人本次完整核看批准")
	}
}

// checkViewFault15 故障时预览和正式确认都要中止并保持原任务。
func checkViewFault15(t *testing.T, a *approvalEnv, q, change object) {
	t.Helper()
	a.views.fail = true
	a.checker.call(t, approvalPath+"preview", q, 503)
	a.checker.call(t, approvalPath+"change", change, 503)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmExecution.Query().ExistX(ctx) || db.HcmRevision.Query().OnlyX(ctx).ApprovalState != "PENDING" || db.HcmTask.Query().OnlyX(ctx).State != "OPEN" {
		t.Fatal("查询失败后仍批准、推进任务或生成执行")
	}
	a.views.fail = false
}

// TestPER0015OriginalAgain 恢复资格后原代已关闭，重新派给同一人也要重新看。
func TestPER0015OriginalAgain(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	agent := a.approvalAgent(t, "recover", "exception_return")
	out, _ := submitEntry0015(t, a)
	completeView0015(t, a, "independent_checker")
	old := pendingAction(t, a.checker, approvalAction(out, "APPROVE"))
	originalUse0015(t, false)
	blocked := approvalConfirm(t, agent, approvalAction(out, "SUSPEND"))
	originalUse0015(t, true)
	// 撤销后重新获权走新代指派，旧代查看证明不可复用。
	q := approvalAction(blocked, "REASSIGN")
	q["reason"] = "已恢复原件查看资格"
	next := approvalConfirm(t, agent, q)
	a.checker.call(t, approvalPath+"change", old, 409)
	a.checker.call(t, approvalPath+"preview", approvalAction(next, "APPROVE"), 400)
	completeView0015(t, a, "independent_checker")
	approvalConfirm(t, a.checker, approvalAction(next, "APPROVE"))
}

// setOriginalUse15 原件许可单独调整，其他已核准的用途保持原样。
func setOriginalUse15(fields map[string][]string, allowed bool) {
	uses := slices.DeleteFunc(fields["identity.photo"], func(use string) bool { return use == "original" })
	if allowed {
		uses = append(uses, "original")
	}
	// 目录不接受空用途，收回后整项移除。
	if len(uses) == 0 {
		delete(fields, "identity.photo")
		return
	}
	fields["identity.photo"] = uses
}
