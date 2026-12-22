// 在随机 PostgreSQL 模式使用真实平台开通、目录与授权表。
package rolepolicy

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	// 复用真实开通和平台授权前提。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/provision"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
)

// fixture 每个用例独占数据库模式和核准文件。
type fixture struct {
	t     *testing.T           // 用例
	ctx   context.Context      // 系统视图
	tx    *ent.Tx              // 调用方事务
	q     Query                // 管理操作
	cat   scopecatalog.Catalog // 核准事项
	rules []Rule               // 样例模板
}

// isolated 使用系统提供的测试入口隔离数据。
func isolated(t *testing.T, ctx context.Context) *ent.Client {
	t.Helper()
	dsn := os.Getenv("PLAT_TEST_DSN")
	if dsn == "" {
		t.Skip("未提供隔离库")
	}
	db, err := localdb.OpenTest(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	return db.Client
}

// issue 核准一个企业及唯一管理人。
func issue(t *testing.T, db *ent.Client, ctx context.Context) provision.Receipt {
	t.Helper()
	at := time.Now().UTC().Truncate(time.Second)
	r, err := provision.Apply(ctx, db, provision.Input{CustomerKey: "corp", Name: "测试集团", Kind: "GROUP", TimeZone: "Asia/Shanghai",
		BookCode: "GROUP", BookName: "集团总账套", Username: "policy_admin", AdminName: "合成首管", Password: rand.Text(),
		PersonKey: "reviewed", From: at.Add(-time.Hour), Until: at.Add(24 * time.Hour), RequestKey: rand.Text(), Operator: "operator", Evidence: "approval"})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// setup 按真实开通后的稳定编号准备角色。
func setup(t *testing.T, code string) *fixture {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := isolated(t, ctx)
	r := issue(t, db, ctx)
	// 测试上下文先于 Cleanup 被取消，事务由清理函数显式回滚。
	tx, err := db.Tx(context.WithoutCancel(ctx))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e := tx.Rollback(); e != nil {
			t.Error(e)
		}
	})
	id := tx.Role.Query().Where(role.Code(code)).OnlyIDX(ctx)
	f := &fixture{t: t, ctx: ctx, tx: tx, q: Query{TenantID: uint32(r.TenantID), UserID: uint32(r.AdminUserID), RoleID: id,
		BookIDs: []int64{r.InitialBookID}, At: time.Now().UTC().Truncate(time.Second).Add(time.Second), Reason: "独立核准"}}
	f.prepare()
	return f
}

// prepare 以本账套核准两种独立动作，工资组属于完整对象条件。
func (f *fixture) prepare() {
	objects := []scopecatalog.Object{{ID: "east", Name: "东店", Kind: "STORE", Key: "1"}, {ID: "west", Name: "西店", Kind: "STORE", Key: "2", Group: "g"}}
	f.cat = scopecatalog.Catalog{TenantID: f.q.TenantID, BookID: strconv.FormatInt(f.q.BookIDs[0], 10), Version: "v1",
		Managers: []scopecatalog.Manager{{UserID: f.q.UserID, PersonKey: "reviewed"}},
		Items: []scopecatalog.Item{{ID: "view", Name: "查看", Resource: "roster", Action: "view", Objects: objects},
			{ID: "edit", Name: "编辑", Resource: "roster", Action: "edit", Objects: objects}}}
	f.publish(f.cat)
	// 两个动作选择不同门店。
	view := Rule{BookID: f.q.BookIDs[0], ItemID: "view", SourceVersion: "v1", ObjectIDs: []string{"east"}, Until: f.q.At.Add(4 * time.Hour)}
	edit := view
	edit.ItemID, edit.ObjectIDs = "edit", []string{"west"}
	f.rules = []Rule{view, edit}
}

// publish 测试期间只切换隔离目录。
func (f *fixture) publish(cats ...scopecatalog.Catalog) {
	f.t.Helper()
	data, err := json.Marshal(cats)
	if err != nil {
		f.t.Fatal(err)
	}
	path := filepath.Join(f.t.TempDir(), "policy.json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		f.t.Fatal(err)
	}
	f.t.Setenv("PLAT_SCOPE_CATALOG_FILE", path)
}

// read 读事务不能对平台目录做补建。
func (f *fixture) read() View {
	f.t.Helper()
	v, err := Read(f.ctx, f.tx, f.q)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

// apply 更新模拟的锁后判定时刻。
func (f *fixture) apply(items []Rule) {
	f.t.Helper()
	if err := Apply(f.ctx, f.tx, f.q, items); err != nil {
		f.t.Fatal(err)
	}
	f.q.At = f.q.At.Add(time.Second)
}

// TestPolicyAdminProtection 配置管理员独立业务事项不改写管理资格，空模板也不得撤销首管。
func TestPolicyAdminProtection(t *testing.T) {
	f := setup(t, "platform:admin")
	initial := f.read()
	if len(initial.Current) != 0 || len(initial.Copyable) != 0 || len(initial.Catalogs) != 1 {
		t.Fatal("初始管理资格进入业务模板")
	}
	g := f.tx.HcmGrant.Query().OnlyX(f.ctx)
	v, err := Check(f.ctx, f.tx, f.q, f.rules)
	if err != nil || v.Fingerprint == "" || v.Fingerprint != initial.Fingerprint || f.tx.HcmGrant.Query().CountX(f.ctx) != 1 {
		t.Fatal("核准阶段写入或快照不一致", err)
	}
	// 修改再清空业务项，首管授权始终保持不变。
	f.apply(f.rules)
	f.assertPublished(initial)
	f.apply(nil)
	current := f.tx.HcmGrant.GetX(f.ctx, g.ID)
	if current.Version != g.Version || current.RevokedAt != nil || len(f.read().Current) != 0 || f.tx.HcmMemberScope.Query().CountX(f.ctx) != 1 {
		t.Fatal("管理权限混入业务模板或被清空")
	}
}

// assertPublished 回读的初始模板可以作为下次核准输入。
func (f *fixture) assertPublished(initial View) {
	f.t.Helper()
	current := f.read()
	if current.Fingerprint == initial.Fingerprint || !reflect.DeepEqual(current.Current, f.rules) || !reflect.DeepEqual(current.Copyable, f.rules) {
		f.t.Fatal("回读未还原稳定的可授范围", current)
	}
	// 同一份意图和时间推进不能产生第二个授权版本。
	f.apply(current.Current)
	if got := f.read(); got.Fingerprint != current.Fingerprint || f.tx.HcmGrant.Query().CountX(f.ctx) != 3 {
		f.t.Fatal("相同模板重复修订")
	}
}

// TestPolicyReject 整份模板在写入前完成核准。
func TestPolicyReject(t *testing.T) {
	f := setup(t, "hcm:hr")
	f.refuse(func(r *Rule) { r.BookID++ })
	f.refuse(func(r *Rule) { r.ItemID = "hcm:platform:manage" })
	f.refuse(func(r *Rule) { r.SourceVersion = "old" })
	f.refuse(func(r *Rule) { r.ObjectIDs = []string{"unknown"} })
	f.refuse(func(r *Rule) { r.ObjectIDs = []string{"east", "east"} })
	f.refuse(func(r *Rule) { r.ItemID = "view" })
	f.refuse(func(r *Rule) { r.Until = f.q.At })
	f.q.TenantID++
	if _, err := Read(f.ctx, f.tx, f.q); err == nil {
		t.Fatal("越企业读取角色")
	}
}

// refuse 只改最后一项，首项也不得写入。
func (f *fixture) refuse(change func(*Rule)) {
	f.t.Helper()
	copyRule := f.rules[1]
	change(&copyRule)
	bad := []Rule{f.rules[0], copyRule}
	if _, err := Check(f.ctx, f.tx, f.q, bad); err == nil {
		f.t.Fatal("越权模板通过核准")
	}
	if err := Apply(f.ctx, f.tx, f.q, bad); err == nil || f.tx.HcmGrant.Query().CountX(f.ctx) != 1 {
		f.t.Fatal("越权模板部分写入", err)
	}
}

// TestPolicyMissingCatalog 未获核准账套不可见且禁止误清空。
func TestPolicyMissingCatalog(t *testing.T) {
	f := setup(t, "hcm:hr")
	f.apply(f.rules)
	f.t.Setenv("PLAT_SCOPE_CATALOG_FILE", "")
	v := f.read()
	if len(v.Catalogs)+len(v.Current)+len(v.Copyable) != 0 {
		t.Fatal("未获准目录泄露")
	}
	if err := Apply(f.ctx, f.tx, f.q, f.rules); !errors.Is(err, roles.ErrForbidden) {
		t.Fatal("缺少授权目录仍可授予业务权限", err)
	}
	f.apply(nil)
	// 恢复原核准时保留原业务项。
	f.publish(f.cat)
	if !reflect.DeepEqual(f.read().Current, f.rules) || f.tx.HcmGrant.Query().Where(hcmgrant.RevokedAtNotNil()).ExistX(f.ctx) {
		t.Fatal("误清空无权账套中的原授权")
	}
}
