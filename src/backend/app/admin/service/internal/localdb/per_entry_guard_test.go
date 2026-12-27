// 复用隔离测试库和签名安装入口，验证 0009 完整保护下本线事务。
package localdb

import (
	"context"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/pkg/entgo/viewer"
)

// entryGuardDB 先建兼容目录，再凭本次模式的停写与签名证据启用正式目录。
func entryGuardDB(t *testing.T) *Database {
	t.Helper()
	d := perInstallFixture(t)
	ctx := t.Context()
	require.NoError(t, migrations.CreatePERCompatible(ctx, d.Client.Schema))
	require.NoError(t, migrations.Apply(ctx, d.db))
	verifyEntryGuard(t, d)
	return d
}

// verifyEntryGuard 用当前真实账面重签许可，在安装或重启检查中批量核对全部人事引用。
func verifyEntryGuard(t *testing.T, d *Database) {
	t.Helper()
	ctx := t.Context()
	p := perPermitFixture(t, d)
	p.Before = perRead(t, d)
	p.Restored, p.Fence.Version, p.Created = p.Before, "0011", p.Before.Fingerprint
	// 许可目标仅取迁移包登记值，安装与重启后再独立核对实际目录。
	p.Installed = migrations.PERGuardFingerprint()
	signPERPermit(t, p)
	require.NoError(t, d.Prepare(ctx))
	after := perRead(t, d)
	require.Equal(t, "0011", after.Stage)
	require.Equal(t, migrations.PERGuardFingerprint(), after.Fingerprint)
}

// entryGuard 只持有合成的经办和事务依赖。
type entryGuard struct {
	db    *Database       // 本测试独占随机模式
	ctx   context.Context // 系统身份只供夹具使用
	hr    Account         // 经办人
	draft data.EntryIssue // 核定发单内容
}

// guardedEntry 提供实际的企业、账套、门店和经办绑定。
func guardedEntry(t *testing.T) entryGuard {
	t.Helper()
	f := entryGuard{db: entryGuardDB(t), ctx: viewer.NewSystemViewerContext(t.Context())}
	a, err := f.db.Account(f.ctx, "entryowner", rand.Text())
	require.NoError(t, err)
	f.hr = a
	c, ctx := f.db.Client, f.ctx
	c.HcmTenantGuard.Create().SetID(int64(a.TenantID)).ExecX(ctx)
	b := c.HcmBook.Create().SetTenantID(int64(a.TenantID)).SetCode("primary").SetName("合成账套").SetStatus("ENABLED").SetTimeZone("Asia/Shanghai").SaveX(ctx)
	// 必须使用同一企业的实际组织和经办成员。
	org := c.OrgUnit.Create().SetTenantID(a.TenantID).SetCode("branch").SetName("合成门店").SetStatus("ON").SaveX(ctx)
	binding := c.HcmPersonBinding.Create().SetUserID(int64(a.UserID)).SetPersonKey("operator").SetBoundAt(time.Now().Add(-time.Hour)).SetEvidenceRef("proof").SaveX(ctx)
	f.draft = data.EntryIssue{Registration: f.registration(b.ID), Binding: binding.ID, Store: org.ID, Start: "2028-02-29", Mode: "SELF",
		Writable: []string{"name", "phone", "identity.number", "identity.kind", "identity.photo"}}
	f.draft.Registration.Command = f.command("issue", "operator")
	return f
}

// checker 在同一企业创建独立人员，保留实际账号、成员和绑定。
func (f entryGuard) checker() (int64, int64) {
	c, ctx := f.db.Client, f.ctx
	u := c.User.Create().SetTenantID(f.hr.TenantID).SetUsername("other").SaveX(ctx)
	c.HcmAccountEpoch.Create().SetID(int64(u.ID)).ExecX(ctx)
	m := c.Membership.Create().SetTenantID(f.hr.TenantID).SetUserID(u.ID).SetIsPrimary(true).SaveX(ctx)
	b := c.HcmPersonBinding.Create().SetUserID(int64(u.ID)).SetPersonKey("other").SetBoundAt(f.draft.Registration.At).SetEvidenceRef("other").SaveX(ctx)
	return int64(m.ID), b.ID
}

// registration 不预分配原单、正式工作、员工或工号。
func (f entryGuard) registration(book int64) data.EntryRegistration {
	return data.EntryRegistration{AfterVerified: checkRegistration23, Tenant: f.hr.TenantID, Book: book, Issuer: f.hr.MembershipID, Company: "company", Key: "registration", Subject: "registration",
		VerifiedRef: "verified", BodyDigest: strings.Repeat("a", 64), ScopeDigest: strings.Repeat("b", 64), Login: "employee", Name: "合成员工", At: time.Now().UTC().Truncate(time.Second)}
}

// command 验证仓储真实命令引用，不模拟外层授权和重试流程。
func (f entryGuard) command(action, actor string) int64 {
	a := f.draft.Registration
	return f.db.Client.HcmCommand.Create().SetTenantID(int64(a.Tenant)).SetBookID(a.Book).SetActorKey(actor).SetActionCode(action).
		SetObjectKey(a.Key).SetRequestKey(rand.Text()).SetRequestDigest(a.BodyDigest).SetTraceID(rand.Text()).SetOutcome("ACCEPTED").SetResultRef("accepted").SaveX(f.ctx).ID
}

// write 每次尝试都独立提交，包含延迟约束的检查。
func (f entryGuard) write(fn func(*ent.Tx) error) error {
	tx, err := f.db.Client.Tx(f.ctx)
	if err != nil {
		return err
	}
	return finishEntryTx(tx, fn(tx))
}

// finishEntryTx 在工作协程内先结束事务，再由测试主协程检查结果。
func finishEntryTx(tx *ent.Tx, err error) error {
	if err != nil {
		if rollback := tx.Rollback(); rollback != nil {
			return rollback
		}
		return err
	}
	return tx.Commit()
}

// compete 两个独立连接持有各自命令，同时处理同一版本，只能提交一个。
func (f entryGuard) compete(t *testing.T, fn func(*ent.Tx, int64) error, actor string) error {
	t.Helper()
	first, second := f.command("first", actor), f.command("second", actor)
	return f.race(t, func(tx *ent.Tx) error { return fn(tx, first) }, func(tx *ent.Tx) error { return fn(tx, second) })
}

// twoTransactions 各持一个连接后同时争用本单，不能先提交再启动另一方。
func (f entryGuard) twoTransactions(t *testing.T, one, two func(*ent.Tx) error) (error, error) {
	t.Helper()
	start, done := make(chan struct{}), make(chan error, 2)
	for _, fn := range []func(*ent.Tx) error{one, two} {
		tx, err := f.db.Client.Tx(f.ctx)
		require.NoError(t, err)
		go func() { <-start; done <- finishEntryTx(tx, fn(tx)) }()
	}
	// 两个事务都已取得连接，再打开起点。
	close(start)
	return <-done, <-done
}

// race 不同命令争用同一版本时仍须恰有一方成功。
func (f entryGuard) race(t *testing.T, one, two func(*ent.Tx) error) error {
	t.Helper()
	a, b := f.twoTransactions(t, one, two)
	require.NotEqual(t, a == nil, b == nil)
	if a != nil {
		return a
	}
	return b
}

// issue 只在已核准的发单条件下触发受限开户。
func (f entryGuard) issue() (int64, error) {
	var id int64
	err := f.write(func(tx *ent.Tx) error {
		var err error
		id, err = data.IssueEntry(f.ctx, tx, f.draft, f.seal)
		return err
	})
	return id, err
}

// seal 只建立合成的密封引用，不实现资料加密或上传。
func (f entryGuard) seal(ctx context.Context, tx *ent.Tx, id int64) (data.EntryRefs, error) {
	a := f.draft.Registration
	row, err := tx.HcmPerSecret.Create().SetTenantID(int64(a.Tenant)).SetCaseID(id).SetCommandID(a.Command).SetItem("offer").
		SetUID(rand.Text()).SetCipher([]byte(rand.Text())).SetKeyVersion(1).SetDigest(a.BodyDigest).Save(ctx)
	if err != nil {
		return data.EntryRefs{}, err
	}
	return data.EntryRefs{Offer: row.ID}, nil
}
