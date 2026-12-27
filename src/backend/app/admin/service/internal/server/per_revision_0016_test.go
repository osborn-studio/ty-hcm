// 真正审批池的异动退回后复核原任务、材料要求和逐个修订的经办参与身份。
package server_test

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// termReturn0016 在真实异动目录追加本店退回权。
func termReturn0016(items []object) []object {
	items = termItems(items)
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
	return append(items, object{"id": "per.term_return", "resource": "personnel", "action": "term_return", "name": "退回异动", "objects": items[0]["objects"], "profile": approvalProfile("return", fields)})
}

// TestPER0016ReturnTerm 普通转正无材料，不要求凭空提供原件才能退回重开。
func TestPER0016ReturnTerm(t *testing.T) {
	a := setupTermCatalog(t, termReturn0016)
	a.publishTerms(t)
	perDirect(t, a.fixture, a.account, "term_return")
	draft, d := termDocket0015(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmPerDocket.UpdateOne(d).SetStage("SUBMIT").ExecX(ctx)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	handler0016(t, a.approvalEnv, d)
	// 退回无附件异动后，原稿和新稿均须保留各自经办记录。
	q := approvalAction(sent, "RETURN")
	q["reason"] = "核对生效日期"
	got := approvalConfirm(t, a.checker, q)
	if got["revisionNo"] != "2" || got["state"] != "DRAFT" {
		t.Fatal("未重开无材料的在办异动")
	}
	next := db.HcmPerDocket.GetX(ctx, d.ID)
	if next.RevisionID == d.RevisionID || db.HcmFileRef.Query().Where(f.RevisionIDIn(d.RevisionID, next.RevisionID)).ExistX(ctx) {
		t.Fatal("重开错修订或凭空造材料")
	}
	handler0016(t, a.approvalEnv, next)
}

// handler0016 每个后继修订中的有效经办必须能按参与人和代次还原。
func handler0016(t *testing.T, a *approvalEnv, d *ent.HcmPerDocket) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	n := db.HcmPerInvolvement.Query().Where(i.RoleCode("HANDLER"), i.RevisionID(d.RevisionID), i.RoleBindingID(d.OwnerBindingID),
		i.RoleMemberID(d.OwnerMember), i.OwnerEpoch(d.OwnerEpoch), i.RootCaseID(d.RootCaseID)).CountX(ctx)
	if n != 1 {
		t.Fatal("当前修订与经办代次未各保留一份 HANDLER", n)
	}
}

// TestPER0016MissingMaterial 登记入职原件不可读时整笔拒绝，不能借异动规则开空稿。
func TestPER0016MissingMaterial(t *testing.T) {
	a := approvalAt(t, takeoverItems, "4001")
	onboardFixture(t, a)
	out := a.submitApproval(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().OnlyX(ctx)
	d := seedDocket0016(t, a, r)
	q := approvalAction(out, "RETURN")
	q["reason"] = "核对资料"
	pendingAction(t, a.checker, q)
	db.Intercept(missingMaterial0016())
	a.checker.call(t, approvalPath+"change", q, 409)
	if db.HcmRevision.Query().OnlyX(ctx).ApprovalState != "PENDING" || db.HcmPerDocket.GetX(ctx, d.ID).RevisionID != r.ID || db.HcmPerClaim.Query().OnlyX(ctx).State != "OPEN" {
		t.Fatal("缺少必需材料后留下部分退回状态")
	}
}

// missingMaterial0016 仅模拟引用读取缺失，不删改原件或放松数据库约束。
func missingMaterial0016() ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			if row, ok := q.(*ent.HcmFileRefQuery); ok {
				row.Where(f.ID(-1))
			}
			return next.Query(ctx, q)
		})
	})
}
