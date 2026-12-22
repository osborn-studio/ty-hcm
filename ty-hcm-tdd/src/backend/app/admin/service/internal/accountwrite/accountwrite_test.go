// 账号写入测试使用独立内存库和平台真实模型，全部为合成数据。
package accountwrite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// at 是用例统一的办理时刻，全部时刻使用 UTC 以便内存库按文本比较。
var at = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

// day 是用例统一的时间步长。
const day = 24 * time.Hour

// expect 核验错误类型。
func expect(t *testing.T, err, want error) {
	t.Helper()
	// 逐项比对预期业务错误。
	if !errors.Is(err, want) {
		t.Fatalf("得到 %v，预期 %v", err, want)
	}
}

// sysContext 模拟外层受控流程提供的系统视图。
func sysContext(t *testing.T) context.Context {
	t.Helper()
	return viewer.NewSystemViewerContext(t.Context())
}

// newClient 建立单连接内存库并在其上自动建表，避免不同连接看到不同数据。
func newClient(t *testing.T) *ent.Client {
	t.Helper()
	client, _ := newClientDB(t)
	return client
}

// newClientDB 额外返回底层连接，供故障注入用例安装临时触发器。
func newClientDB(t *testing.T) (*ent.Client, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	expect(t, err, nil)
	// 单连接保证事务内写入对同一连接立即可见。
	db.SetMaxOpenConns(1)
	opt := enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	client := enttest.NewClient(t, opt)
	t.Cleanup(func() { expect(t, client.Close(), nil) })
	return client, db
}

// newTenant 新建一个已启用、未到期的合成企业。
func newTenant(t *testing.T, c *ent.Client) *ent.Tenant {
	t.Helper()
	return c.Tenant.Create().SetCode(rand.Text()).SetName("合成企业" + rand.Text()[:6]).SetStatus("ON").SaveX(sysContext(t))
}

// subject 是外层已经建好的账号：指定状态的账号、失效版本和有效主成员。
type subject struct {
	tenant *ent.Tenant     // 所属企业
	user   *ent.User       // 平台账号
	member *ent.Membership // 该企业内的主成员
}

// newSubject 新建带失效版本和有效主成员的账号，status 指定账号状态。
func newSubject(t *testing.T, c *ent.Client, tenant *ent.Tenant, status user.Status) subject {
	t.Helper()
	ctx := sysContext(t)
	name := rand.Text()
	u := c.User.Create().SetTenantID(tenant.ID).SetUsername(name).SetRealname("合成账号").SetStatus(status).SaveX(ctx)
	m := c.Membership.Create().SetTenantID(tenant.ID).SetUserID(u.ID).SetIsPrimary(true).
		SetStatus(membership.StatusActive).SetStartAt(at.Add(-day)).SaveX(ctx)
	c.HcmAccountEpoch.Create().SetID(int64(u.ID)).ExecX(ctx)
	return subject{tenant: tenant, user: u, member: m}
}

// apply 模拟外层以系统视图办理：在同一事务内调用 Apply，成功且 keep 为真时提交，否则回滚。
func apply(t *testing.T, c *ent.Client, in Input, keep bool) (uint32, error) {
	t.Helper()
	return applyIn(t, c, sysContext(t), in, keep)
}

// applyIn 模拟外层以指定视图办理：在同一事务内调用 Apply，成功且 keep 为真时提交，否则回滚。
func applyIn(t *testing.T, c *ent.Client, ctx context.Context, in Input, keep bool) (uint32, error) {
	t.Helper()
	tx, err := c.Tx(ctx)
	// 外层无法开启事务时用例不成立。
	if err != nil {
		t.Fatal(err)
	}
	id, err := Apply(ctx, tx, in)
	// 业务校验失败不得提交。
	if err == nil && keep {
		err = tx.Commit()
	} else {
		expect(t, tx.Rollback(), nil)
	}
	return id, err
}

// snapshot 记录账号办理可能触及的各表行数，用于比对办理前后的残留。
func snapshot(t *testing.T, c *ent.Client) map[string]int {
	t.Helper()
	ctx := sysContext(t)
	return map[string]int{
		"tenant":     c.Tenant.Query().CountX(ctx),
		"user":       c.User.Query().CountX(ctx),
		"credential": c.UserCredential.Query().CountX(ctx),
		"membership": c.Membership.Query().CountX(ctx),
		"epoch":      c.HcmAccountEpoch.Query().CountX(ctx),
		"binding":    c.HcmPersonBinding.Query().CountX(ctx),
		"role":       c.MembershipRole.Query().CountX(ctx),
		"assignment": c.HcmAssignment.Query().CountX(ctx),
		"scope":      c.HcmMemberScope.Query().CountX(ctx),
		"delegation": c.HcmDelegation.Query().CountX(ctx),
	}
}

// expectSame 断言两次快照逐表一致，即被拒绝的办理没有留下任何写入。
func expectSame(t *testing.T, before, after map[string]int) {
	t.Helper()
	// 逐表核对行数不变。
	for name, n := range before {
		// 任意差异都说明写入逃逸了回滚。
		if after[name] != n {
			t.Fatalf("%s 行数由 %d 变为 %d", name, n, after[name])
		}
	}
}

// hash 生成一次性的合成口令散列，使用最低成本以缩短用例耗时。
func hash(t *testing.T) string {
	t.Helper()
	h, err := password.NewBCryptCrypto(4).Encrypt(rand.Text())
	expect(t, err, nil)
	return h
}

// createInput 生成显式指定登录名、姓名和散列的新建账号输入。
func createInput(t *testing.T, tenant *ent.Tenant) Input {
	t.Helper()
	return Input{TenantID: tenant.ID, Action: "CREATE", Username: "synthetic-" + rand.Text(),
		Realname: "合成账号", PasswordHash: hash(t), At: at}
}

// epoch 回读账号当前的失效版本。
func epoch(t *testing.T, c *ent.Client, uid uint32) *ent.HcmAccountEpoch {
	t.Helper()
	return c.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(int64(uid))).OnlyX(sysContext(t))
}
