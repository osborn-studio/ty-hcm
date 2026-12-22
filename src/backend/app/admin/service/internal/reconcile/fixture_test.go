// 调用项目现有的开户、预设、首管、登录和角色提交服务建立合成旧版。
package reconcile

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"testing"
	"time"

	"github.com/tx7do/go-utils/crypto"
	"go-wind-admin/app/admin/service/internal/adminseed"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
)

// 时间以本轮演练起点为准。
const hour = time.Hour

// fixture 只保留临时模式和本次进程生成的演练身份。
type fixture struct {
	db       *localdb.Database // 本次测试拥有的独立模式
	ctx      context.Context   // 仅供测试的系统视图
	at       time.Time         // 统一时间基准
	secret   string            // 随机合成口令
	actor    roles.Actor       // 从登录会话取出的管理身份
	binding  int64             // 当前有效绑定
	accepted roles.Change      // 已受理请求的原始参数
	response roles.Row         // 授权回读依据
	future   int64             // 预约分项范围
}

// sample 模拟旧版已有管理能力、人员绑定、分配、授权及未决请求。
func sample(t *testing.T) *fixture {
	db, ctx := testDB(t)
	f := &fixture{db: db, ctx: ctx, at: time.Now().UTC().Truncate(time.Second), secret: rand.Text()}
	f.initialize(t)
	check(t, directory.SeedPermissions(ctx, db.Client))
	f.actor = f.login(t)
	f.role(t)
	f.reservation(t)
	f.execution(t)
	return f
}

// initialize 复用真实引导事务，按原绑定建立首个完整管理范围。
func (f *fixture) initialize(t *testing.T) {
	tx, err := f.db.Client.Tx(f.ctx)
	check(t, err)
	defer cleanup.Finish(tx.Rollback)
	a, err := localdb.AccountInTx(f.ctx, tx, "rehearsal", f.secret)
	check(t, err)
	f.bindings(tx, a.UserID)
	check(t, roles.EnsurePresetsInTx(f.ctx, tx, a.TenantID))
	id, err := localdb.BindInTx(f.ctx, tx, a)
	check(t, err)
	// 首管授权必须对应同一账号、成员和账套。
	_, err = adminseed.Create(f.ctx, tx, adminseed.Input{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID,
		RoleID: id, Code: "sample", Name: "演练账套", TimeZone: "UTC", Evidence: "隔离核准", From: f.at.Add(-hour), Until: f.at.Add(96 * hour)})
	check(t, err)
	check(t, tx.Commit())
}

// bindings 保留旧关联的关闭时间和当前绑定的独立编号。
func (f *fixture) bindings(tx *ent.Tx, uid uint32) {
	tx.HcmPersonBinding.Create().SetUserID(int64(uid)).SetPersonKey("old-person").
		SetBoundAt(f.at.Add(-72 * hour)).SetEndedAt(f.at.Add(-48 * hour)).SetEvidenceRef("before").ExecX(f.ctx)
	f.binding = tx.HcmPersonBinding.Create().SetUserID(int64(uid)).SetPersonKey("active-person").
		SetBoundAt(f.at.Add(-47 * hour)).SetEvidenceRef("after").SaveX(f.ctx).ID
}

// login 重新建立身份服务，使用实际传输协议和失效版本判定。
func (f *fixture) login(t *testing.T) roles.Actor {
	key := []byte(rand.Text()[:16])
	encoded, err := crypto.AesEncrypt([]byte(f.secret), key, key)
	check(t, err)
	manager := identity.New(f.db.Client, string(key))
	pair, err := manager.Login(f.ctx, "rehearsal", base64.StdEncoding.EncodeToString(encoded))
	check(t, err)
	// 重新解析会话，拒绝只按角色编码推断管理权限。
	a, err := manager.Resolve(f.ctx, pair.Access)
	check(t, err)
	if !a.Admin || a.BookID == 0 || a.Epoch == 0 {
		t.Fatal("未保留有效管理能力")
	}
	return roles.Actor{Admin: a.Admin, BookID: a.BookID, Epoch: a.Epoch, MembershipID: a.MembershipID, TenantID: a.TenantID, UserID: a.UserID}
}

// role 通过旧版真实角色预览及提交产生受理记录和业务事件。
func (f *fixture) role(t *testing.T) {
	store := roles.New(f.db.Client)
	c := roles.Change{Action: "CREATE", Name: "核对专员", Description: "仅合成验收", RequestKey: rand.Text()}
	impact, err := store.Preview(f.ctx, f.actor, c)
	check(t, err)
	c.GuardVersion = impact.GuardVersion
	result, err := store.Change(f.ctx, f.actor, c)
	check(t, err)
	f.accepted, f.response = c, result
	// 继续启用同一个角色，授权回查仍应返回首次受理时的版本。
	c = roles.Change{ID: result.ID, Action: "ENABLE", ExpectedVersion: result.Version, RequestKey: rand.Text()}
	impact, err = store.Preview(f.ctx, f.actor, c)
	check(t, err)
	c.GuardVersion = impact.GuardVersion
	_, err = store.Change(f.ctx, f.actor, c)
	check(t, err)
}
