// 核看按同一人、同一来源、同一修订及整套原件验证，旧键不能补新集合。
package data

import (
	"context"
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	v "go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0021Changes 重建必看集合时，任何一项授权或任务变化都不能沿用已展示证据。
func TestPER0021Changes(t *testing.T) {
	f := originals21(t)
	f.view(t, 0)
	f.view(t, 1)
	f.require(t, true)
	original := f.grant
	for _, change := range changes21() {
		f.grant = original
		change(&f.grant)
		f.require(t, false)
	}
	// 换版后即使沿用原始密文编号也要逐件重看。
	f.grant = original
	first := &f.set.Files[0]
	first.Edition++
	f.repo.Store.DB.HcmPerAsset.UpdateOneID(first.ID).SetEdition(first.Edition).AddVersion(1).ExecX(f.ctx)
	f.require(t, false)
}

// changes21 只换单项依据，每一项都必须破坏旧证明。
func changes21() []func(*per.ViewGrant) {
	return []func(*per.ViewGrant){
		func(g *per.ViewGrant) { g.Route.Revision++ },
		func(g *per.ViewGrant) { g.Route.OwnerEpoch++ },
		func(g *per.ViewGrant) { g.Route.Generation++ },
		func(g *per.ViewGrant) { g.Route.Step++ },
		func(g *per.ViewGrant) { g.Route.Pool++ },
		func(g *per.ViewGrant) { g.Route.Task++ },
		// 以下变更不涉及原件或任务。
		func(g *per.ViewGrant) { g.Route.User++ },
		func(g *per.ViewGrant) { g.Route.Binding++ },
		func(g *per.ViewGrant) { g.Source = "synthetic-new" },
		func(g *per.ViewGrant) { g.Qualification++ },
		func(g *per.ViewGrant) { g.Allowed = false },
	}
}

// TestPER0021Delegate 撤销一条委托再用另一条，纵使实际查看人相同也不共享回执。
func TestPER0021Delegate(t *testing.T) {
	f := originals21(t)
	f.grant.Delegated = true
	f.grant.Principal = 31
	f.grant.PrincipalBinding = 32
	f.grant.PrincipalQualification = 1
	first := f.view(t, 0)
	f.view(t, 1)
	f.require(t, true)
	// 被代理人的资格版也属于原始授权。
	f.grant.PrincipalQualification++
	f.require(t, false)
	if f.repo.Shown(f.ctx, first) == nil {
		t.Fatal("换代理资格后重放旧键")
	}
	f.view(t, 0)
	f.require(t, false)
	f.view(t, 1)
	f.require(t, true)
}

// TestPER0021Keys 两个不完整传输、互换展示键或失败状态都不能凑齐回执。
func TestPER0021Keys(t *testing.T) {
	f := originals21(t)
	one, two := f.start(t, 0), f.start(t, 0)
	if one.ReadKey == two.ReadKey || f.repo.Returned(f.ctx, one) != nil || f.repo.Shown(f.ctx, two) == nil {
		t.Fatal("跨传输借用完整回执")
	}
	if f.repo.Shown(f.ctx, per.ViewTicket{Request: f.request(1), ReadKey: one.ReadKey}) == nil {
		t.Fatal("跨件套用")
	}
	// 首次已展示，重复回传不产生新证明。
	first := f.repo.Shown(f.ctx, one)
	if first != nil || f.repo.Shown(f.ctx, one) == nil {
		t.Fatal("重复签收")
	}
	if f.repo.Failed(f.ctx, two) != nil || f.repo.Returned(f.ctx, two) == nil {
		t.Fatal("失败后继续")
	}
	f.require(t, false)
}

// TestPER0021Preview 普通预览、详情及经办查看不签审批证明。
func TestPER0021Preview(t *testing.T) {
	f := originals21(t)
	grant, set := f.grant, f.set
	f.set.Files = f.set.Files[:1]
	for _, purpose := range []string{"PREVIEW", "OWNER"} {
		f.grant.Route = ordinary21(purpose)
		key := f.start(t, 0)
		if f.repo.Returned(f.ctx, key) != nil || f.repo.Shown(f.ctx, key) == nil {
			t.Fatal("普通预览取得审批证明")
		}
	}
	f.grant.Route = ordinary21("DETAIL")
	detail := f.detailReceipt(t)
	// 改成获权的审批步骤也不能借用详情的查看键或补齐另一面。
	f.grant, f.set = grant, set
	detail.Request = f.request(0)
	if f.repo.Shown(f.ctx, detail) == nil {
		t.Fatal("详情展示键被用作审批回执")
	}
	f.view(t, 1)
	f.require(t, false)
}

// detailReceipt 详情已展示只在自身用途留痕，不构成审批核看。
func (f *fixture21) detailReceipt(t *testing.T) per.ViewTicket {
	t.Helper()
	key := f.view(t, 0)
	f.require(t, false)
	if f.repo.Shown(f.ctx, key) == nil {
		t.Fatal("详情展示回执重复登记")
	}
	rows := f.repo.Store.DB.HcmPerViewLog.Query().Where(v.ReadKey(key.ReadKey), v.Phase("VIEWED")).AllX(f.ctx)
	if len(rows) != 1 || rows[0].Purpose != "DETAIL" || !sameView(rows[0], key.Request.Route) {
		t.Fatal("详情展示回执缺失或用途不符")
	}
	return key
}

// ordinary21 非审批来源不传任务池。
func ordinary21(purpose string) per.ViewRoute {
	return per.ViewRoute{Tenant: 1, Book: 2, User: 7, Binding: 9, Case: 4, Revision: 6, OwnerEpoch: 1, Purpose: purpose}
}

// TestPER0021Unavailable 依赖缺失时均不能走旧的默认授权路径。
func TestPER0021Unavailable(t *testing.T) {
	f := originals21(t)
	base := f.repo
	f.repo.Authorize = nil
	f.denied(t, f.request(0))
	f.repo = base
	f.repo.Revision = nil
	f.denied(t, f.request(0))
	f.repo = base
	f.repo.Pool = nil
	f.denied(t, f.request(0))
	// 现场核验另验 0036。
	f.repo = base
	f.set.Files = f.set.Files[:1]
	f.grant.Route = ordinary21("VERIFY")
	f.denied(t, f.request(0))
}

// TestPER0021Expired 原件换版、到期或撤权后下一块立即停办。
func TestPER0021Expired(t *testing.T) {
	f := originals21(t)
	one := f.start(t, 0)
	if _, err := f.repo.Continue(f.ctx, one); err != nil {
		t.Fatal("有效件不允许续传")
	}
	f.grant.Allowed = false
	if _, err := f.repo.Continue(f.ctx, one); err == nil {
		t.Fatal("失权续传")
	}
	// 恢复授权也须带新资格版。
	f.grant.Allowed = true
	f.grant.Qualification++
	if f.repo.Returned(f.ctx, one) == nil {
		t.Fatal("撤权再授权沿用旧键")
	}
	f.expired(t)
}

// expired 过期或任一面失效，另一面也不能签整套核看回执。
func (f *fixture21) expired(t *testing.T) {
	two := f.start(t, 1)
	f.repo.Store.DB.HcmPerRetention.Update().SetDueAt(time.Now().UTC()).ExecX(f.ctx)
	if _, err := f.repo.Continue(f.ctx, two); err == nil || f.repo.Returned(f.ctx, two) == nil {
		t.Fatal("过期仍续传")
	}
	f.denied(t, f.request(0))
}

// TestPER0021CommitGrant 真实授准事务提交前中断，密文不可交付。
func TestPER0021CommitGrant(t *testing.T) {
	f := originals21(t)
	f.repo.Pool = func(_ context.Context, tx *ent.Tx, _ per.ViewGrant) error {
		tx.OnCommit(func(ent.Committer) ent.Committer {
			return ent.CommitFunc(func(context.Context, *ent.Tx) error { return errors.New("synthetic-commit") })
		})
		return nil
	}
	f.denied(t, f.request(0))
	if f.repo.Store.DB.HcmPerViewLog.Query().Where(v.Phase("GRANTED")).CountX(f.ctx) != 0 {
		t.Fatal("提交失败仍有凭据")
	}
}

// TestPER0021Verify 现场核验单独取得资格，不能代替审批原件核对。
func TestPER0021Verify(t *testing.T) {
	f := originals21(t)
	approval, files := f.grant.Route, f.set.Files
	f.set.Files = files[:1]
	f.grant.Route = ordinary21("VERIFY")
	f.repo.Verify = permit21
	key := f.view(t, 0)
	f.require(t, false)
	f.repo.Verify = nil
	f.denied(t, f.request(0))
	// 同一人同一件改走有效审批步骤，核验键不能签收，也不能补齐缺的正面。
	f.grant.Route, f.set.Files = approval, files
	key.Request = f.request(0)
	if f.repo.Shown(f.ctx, key) == nil || f.repo.Store.DB.HcmPerViewLog.Query().Where(v.Purpose("APPROVAL")).ExistX(f.ctx) {
		t.Fatal("现场核验取得审批回执")
	}
	f.view(t, 1)
	f.require(t, false)
	f.view(t, 0)
	f.require(t, true)
}

// TestPER0021Name 同名组变更要重新核权，不能混用审批池、核对组及旧查阅。
func TestPER0021Name(t *testing.T) {
	f := originals21(t)
	f.set.Files = f.set.Files[:1]
	r := ordinary21("NAME")
	r.Generation, r.Pool, r.Review = 1, 7, 9
	f.grant.Route = r
	f.denied(t, f.request(0))
	f.grant.Group = sumText([]byte("synthetic-group"))
	key := f.start(t, 0)
	// 同一个核对人换到另一完整集合，原授准随即失效。
	f.grant.Group = sumText([]byte("synthetic-replacement"))
	if _, err := f.repo.Continue(f.ctx, key); err == nil || f.repo.Returned(f.ctx, key) == nil {
		t.Fatal("核对沿用另一候选组")
	}
	f.repo.Pool = nil
	f.denied(t, f.request(0))
}
