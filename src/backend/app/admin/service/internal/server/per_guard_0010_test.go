// 真实双连接核对目录、整合编辑和档案合并的共同取锁顺序。
package server_test

import (
	"context"
	"crypto/rand"
	"sync/atomic"
	"testing"

	"entgo.io/ent/dialect/sql"
	"github.com/lib/pq"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0010DirectoryLocks 目录模式与整合编辑在写目录审计时必须持有账号、企业授权和原企业行锁。
func TestPER0010DirectoryLocks(t *testing.T) {
	f := directoryFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	seen := observeDirectoryLocks(t, f)
	f.call(t, "org-units", directoryInput0010(), 200)
	if !seen.Load() {
		t.Error("目录写入没有锁齐账号、企业控制和目录行")
	}
	// 用户编辑经另一入口，也检查相同的三行。
	a := approvalSetup(t)
	seen = observeDirectoryLocks(t, a.fixture)
	a.approvalAgent(t, "approve")
	if !seen.Load() {
		t.Error("整合编辑未持有全部目录锁")
	}
}

// directoryInput0010 使用唯一合成组织码和受理号。
func directoryInput0010() object {
	return object{"requestKey": rand.Text(), "data": object{"code": "A", "name": "合成测试店", "type": "COMPANY", "status": "ON"}}
}

// observeDirectoryLocks 另一连接只能跳过已经被写事务锁住的行，探测前核实三类行真实存在。
func observeDirectoryLocks(t *testing.T, f *fixture) *atomic.Bool {
	t.Helper()
	db, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	db.HcmTenantGuard.GetX(ctx, 1)
	db.Tenant.GetX(ctx, 1)
	db.HcmAccountEpoch.GetX(ctx, 1)
	var seen atomic.Bool
	db.DirectoryChange.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, mu ent.Mutation) (ent.Value, error) {
			skip := sql.WithLockAction(sql.SkipLocked)
			// 只取当前管理员与本企业，排除无关账号。
			seen.Store(len(db.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(1)).ForUpdate(skip).AllX(ctx)) == 0 &&
				len(db.HcmTenantGuard.Query().Where(hcmtenantguard.ID(1)).ForUpdate(skip).AllX(ctx)) == 0 &&
				len(db.Tenant.Query().Where(tenant.ID(1)).ForUpdate(skip).AllX(ctx)) == 0)
			return next.Mutate(c, mu)
		})
	})
	return &seen
}

// TestPER0010DirectoryRetries 已确认回滚允许整笔重试，三次失败后回可提示冲突，不留孤立组织。
func TestPER0010DirectoryRetries(t *testing.T) {
	f := directoryFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	db, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	var calls atomic.Int32
	db.DirectoryChange.Use(failDirectory0010(&calls))
	in := directoryInput0010()
	f.call(t, "org-units", in, 409)
	if calls.Load() != 3 || db.OrgUnit.Query().CountX(ctx) != 0 || db.DirectoryChange.Query().CountX(ctx) != 0 {
		t.Fatal("回滚上限错误或留下组织事实")
	}
	// 之后同号允许重新发起，前两次故障后才成功并能重放。
	f.call(t, "org-units", in, 200)
	f.call(t, "org-units", in, 200)
	if calls.Load() != 6 || db.OrgUnit.Query().CountX(ctx) != 1 || db.DirectoryChange.Query().CountX(ctx) != 1 {
		t.Fatal("目录有限重试后重复创建")
	}
}

// failDirectory0010 交替模拟死锁和序列化失败，原目录写已经发生。
func failDirectory0010(calls *atomic.Int32) ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, m ent.Mutation) (ent.Value, error) {
			n := calls.Add(1)
			if n < 6 {
				if n%2 == 1 {
					return nil, &pq.Error{Code: "40P01"}
				}
				return nil, &pq.Error{Code: "40001"}
			}
			return next.Mutate(c, m)
		})
	}
}

// TestPER0010EditorRetry 账号和目录审计同事务回滚，重新验证预览后仍只能办理一次。开户时不能再顺带对人，改用已开的账号核对。
func TestPER0010EditorRetry(t *testing.T) {
	f := templateFixture(t)
	catalog(t, f, "editor")
	in, _ := soleLinkInput(t, f)
	d := in["directory"].(object)
	d["data"], d["updateMask"] = object{"description": "关联备注"}, []string{"description"}
	f.call(t, editorPath+"/preview", in, 200)
	var calls atomic.Int32
	calls.Store(3)
	f.db.Client.DirectoryChange.Use(failDirectory0010(&calls))
	first := f.call(t, editorPath+"/apply", in, 200)
	if f.call(t, editorPath+"/apply", in, 200)["id"] != first["id"] || calls.Load() != 6 {
		t.Fatal("重试未复用原编辑请求")
	}
	onlyDirectoryRows(t, f, "users", 2)
	// 回滚过的几次都不能留下关联。
	if f.db.Client.HcmPersonBinding.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("重试后关联不唯一")
	}
}

// TestPER0010DirectoryLost 成功提交后回执丢失，只能核权查主库，不能再次调用写入。
func TestPER0010DirectoryLost(t *testing.T) {
	f := directoryFixture(t)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	db, ctx := f.db.Client, viewer.NewSystemViewerContext(t.Context())
	var calls atomic.Int32
	db.DirectoryChange.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, m ent.Mutation) (ent.Value, error) {
			tx, err := m.(*ent.DirectoryChangeMutation).Tx()
			if err != nil {
				return nil, err
			}
			// 只有真实写入过审计的事务才模拟回执丢失。
			tx.OnCommit(lostPER0010Receipt(&calls))
			return next.Mutate(c, m)
		})
	})
	// 同号回执须与主库审计指向同一组织。
	got := f.call(t, "org-units", directoryInput0010(), 200)
	if got["id"] == nil || calls.Load() != 1 || db.DirectoryChange.Query().CountX(ctx) != 1 || db.OrgUnit.Query().CountX(ctx) != 1 {
		t.Fatal("提交失联重复落库")
	}
}
