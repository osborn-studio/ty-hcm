// 飞书会话与口令会话权限一致，解绑只影响飞书会话。绑定和编号均为合成数据。
package identity

import (
	"context"
	"crypto/rand"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
)

// passwordRow 只选口令记录，避免用例误改同一账号的绑定行。
var passwordRow = usercredential.IdentityTypeEQ(usercredential.IdentityTypeUsername)

// brokenLinks 每项只破坏一个条件，证明任一条件都单独生效。
var brokenLinks = map[string]func(*ent.UserCredentialUpdateOne){
	"仅写删除时间":   func(u *ent.UserCredentialUpdateOne) { u.SetDeletedAt(time.Now()) },
	"状态为停用":    func(u *ent.UserCredentialUpdateOne) { u.SetStatus("DISABLED") },
	"状态为已解除":   func(u *ent.UserCredentialUpdateOne) { u.SetStatus("REMOVED") },
	"不是企业统一登录": func(u *ent.UserCredentialUpdateOne) { u.SetIdentityType("SOCIAL_OAUTH") },
	"凭证不是统一登录": func(u *ent.UserCredentialUpdateOne) { u.SetCredentialType("PASSWORD_HASH") },
	"来自其他登录平台": func(u *ent.UserCredentialUpdateOne) { u.SetProvider("other-000000000000") },
	"记录改属其他账号": func(u *ent.UserCredentialUpdateOne) { u.AddUserID(1) },
	"记录没有所属账号": func(u *ent.UserCredentialUpdateOne) { u.ClearUserID() },
}

// accountChanges 账号、口令、人员和企业的变化，不触碰绑定行。
var accountChanges = map[string]func(fixture){
	"停用账号": func(f fixture) { f.db.User.UpdateOneID(f.userID).SetStatus("DISABLED").ExecX(f.ctx) },
	"改口令": func(f fixture) {
		f.db.UserCredential.Update().Where(passwordRow).SetCredential(rand.Text()).ExecX(f.ctx)
	},
	"换绑人员": rebindPerson,
	"停用企业": func(f fixture) { f.db.Tenant.UpdateOneID(f.tenantID).SetStatus("OFF").ExecX(f.ctx) },
}

// rebindPerson 结束原人员关联并换成另一人，不推进代次以单独验证人员核对。
func rebindPerson(f fixture) {
	f.db.HcmPersonBinding.Update().SetEndedAt(time.Now()).ExecX(f.ctx)
	f.db.HcmPersonBinding.Create().SetUserID(int64(f.userID)).SetPersonKey("next").SetEvidenceRef("approved").SaveX(f.ctx)
}

// linkFeishu 按设计附录 B 的形态写入一条有效绑定。
func (f fixture) linkFeishu() uint32 {
	account := rand.Text()
	return f.db.UserCredential.Create().SetTenantID(f.tenantID).SetUserID(f.userID).
		SetIdentityType("ENTERPRISE_SSO").SetCredentialType("SSO_TOKEN").SetProvider("feishu-000000000000").
		SetProviderAccountID(account).SetIdentifier(account).SetIsPrimary(false).SetStatus("ENABLED").SaveX(f.ctx).ID
}

// unlinkFeishu 与正式解绑写入的列相同，不推进账号代次。
func unlinkFeishu(ctx context.Context, db *ent.Client, id uint32) {
	db.UserCredential.UpdateOneID(id).SetStatus("REMOVED").SetDeletedAt(time.Now()).
		ClearProviderAccountID().ClearIdentifier().ExecX(ctx)
}

// loginFeishu 用没有登录身份的上下文签发，与飞书回调的实际情形一致。
func (f fixture) loginFeishu(t *testing.T, id uint32) Tokens {
	t.Helper()
	tok, err := f.manager.LoginFeishu(t.Context(), f.tenantID, id)
	expect(t, err, nil)
	// 两类令牌都要有，才能分别验证访问和续期。
	if tok.Access == "" || tok.Refresh == "" || tok.Access == tok.Refresh {
		t.Fatal("飞书会话签发结果有误")
	}
	return tok
}

// refused 统一返回未登录，且没有登记任何会话。
func (f fixture) refused(t *testing.T, tenantID, id uint32) {
	t.Helper()
	before := len(f.manager.sessions)
	tok, err := f.manager.LoginFeishu(t.Context(), tenantID, id)
	expect(t, err, ErrUnauthenticated)
	// 拒绝后不得留下半成品令牌。
	if tok != (Tokens{}) || len(f.manager.sessions) != before {
		t.Fatal("拒绝签发后仍留下会话")
	}
}

// onTenantRead 首次读完企业后执行一次。此时绑定、代次和账号都已读过而锁尚未取得，正是签发的竞态窗口。
func (f fixture) onTenantRead(action func()) {
	var once sync.Once
	f.db.Tenant.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			v, err := next.Query(ctx, q)
			once.Do(action)
			return v, err
		})
	}))
}

// TestFeishuSameIdentity 两种登录方式得到相同的身份、企业、账套和期限。
func TestFeishuSameIdentity(t *testing.T) {
	for name, books := range map[string]int{"唯一账套自动选中": 1, "多个账套等待选择": 2} {
		t.Run(name, func(t *testing.T) {
			f := selectFixture(t)
			// 夹具自带一个账套，按需补足。
			for range books - 1 {
				f.management(t)
			}
			secret, linked := f.login(t), f.loginFeishu(t, f.linkFeishu())
			one, two := f.bookActor(t, secret), f.bookActor(t, linked)
			require.Len(t, two.Books, books)
			require.Equal(t, one.ContextCurrent(), two.ContextCurrent())
			// 选账上下文按登录独立，其余字段必须完全相同。
			one.Choice, two.Choice = nil, nil
			require.Equal(t, one, two)
			require.Equal(t, []int64{secret.ExpiresIn, secret.RefreshExpiresIn}, []int64{linked.ExpiresIn, linked.RefreshExpiresIn})
		})
	}
}

// TestFeishuEntryOnly 待入职专用账号用飞书登录，只能办理本人入职，限制与口令登录相同。
func TestFeishuEntryOnly(t *testing.T) {
	f, e := entrySessionFixture(t, true)
	f.manager.EnableBookSelection()
	secret, linked := f.login(t), f.loginFeishu(t, f.linkFeishu())
	want, err := f.manager.EntrySession(f.ctx, secret.Access, e.CaseID, "DETAIL")
	require.NoError(t, err)
	got, err := f.manager.EntrySession(f.ctx, linked.Access, e.CaseID, "DETAIL")
	require.NoError(t, err)
	require.Equal(t, want, got)
	// 普通访问和选账对专用会话一律关闭。
	_, err = f.manager.Resolve(f.ctx, linked.Access)
	require.ErrorIs(t, err, ErrUnauthenticated)
	_, err = f.manager.SelectBook(f.ctx, linked.Access, e.BookID)
	require.ErrorIs(t, err, ErrUnauthenticated)
}

// TestFeishuEntryUnlinked 本人入口走单独的读取路径，解绑同样生效，且口令会话仍能打开原单。
func TestFeishuEntryUnlinked(t *testing.T) {
	f, e := entrySessionFixture(t, true)
	id := f.linkFeishu()
	secret, linked := f.login(t), f.loginFeishu(t, id)
	_, err := f.manager.EntrySession(f.ctx, linked.Access, e.CaseID, "DETAIL")
	require.NoError(t, err)
	unlinkFeishu(f.ctx, f.db, id)
	_, err = f.manager.EntrySession(f.ctx, linked.Access, e.CaseID, "DETAIL")
	require.ErrorIs(t, err, ErrUnauthenticated)
	// 代次没有推进，按代次匹配的入职单不受影响。
	_, err = f.manager.EntrySession(f.ctx, secret.Access, e.CaseID, "DETAIL")
	require.NoError(t, err)
}

// TestFeishuRevoked 账号、口令、人员或企业变化后，原飞书会话不能访问也不能续期。
func TestFeishuRevoked(t *testing.T) {
	for name, change := range accountChanges {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.db.HcmPersonBinding.Create().SetUserID(int64(f.userID)).SetPersonKey("former").SetEvidenceRef("approved").SaveX(f.ctx)
			token := f.loginFeishu(t, f.linkFeishu())
			_, err := f.manager.Resolve(f.ctx, token.Access)
			expect(t, err, nil)
			change(f)
			f.dead(t, token)
		})
	}
}

// TestFeishuUnlinked 解绑后飞书会话失效，账号代次和同一账号的口令会话不变。
func TestFeishuUnlinked(t *testing.T) {
	f := newFixture(t)
	id := f.linkFeishu()
	secret, linked := f.login(t), f.loginFeishu(t, id)
	before, err := f.manager.Resolve(f.ctx, linked.Access)
	expect(t, err, nil)
	unlinkFeishu(f.ctx, f.db, id)
	f.dead(t, linked)
	f.refused(t, f.tenantID, id)
	// 口令会话继续访问和续期，代次没有推进。
	after, err := f.manager.Resolve(f.ctx, secret.Access)
	expect(t, err, nil)
	require.Equal(t, before.Epoch, after.Epoch)
	_, err = f.manager.Refresh(f.ctx, secret.Refresh)
	expect(t, err, nil)
}

// TestFeishuRotation 续期和切换账套得到的新会话仍带绑定来源，解绑后同样失效。
func TestFeishuRotation(t *testing.T) {
	f := selectFixture(t)
	id := f.linkFeishu()
	renewed, err := f.manager.Refresh(f.ctx, f.loginFeishu(t, id).Refresh)
	expect(t, err, nil)
	// 切换账套也会复制会话，不能借此丢掉来源。
	switched := f.pickBook(t, f.loginFeishu(t, id), f.bookActor(t, renewed).BookID)
	f.bookActor(t, switched)
	unlinkFeishu(f.ctx, f.db, id)
	f.dead(t, renewed)
	f.dead(t, switched)
}

// TestFeishuIssueRace 签发前的读取完成后才发生变化，锁内复核必须发现并放弃签发。
func TestFeishuIssueRace(t *testing.T) {
	changes := map[string]func(fixture, uint32){
		"停用账号": func(f fixture, _ uint32) { accountChanges["停用账号"](f) },
		"推进代次": func(f fixture, _ uint32) {
			f.db.HcmAccountEpoch.UpdateOneID(int64(f.userID)).AddVersion(1).ExecX(f.ctx)
		},
		"换绑人员": func(f fixture, _ uint32) { rebindPerson(f) },
		"解绑":   func(f fixture, id uint32) { unlinkFeishu(f.ctx, f.db, id) },
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			id, fired := f.linkFeishu(), false
			f.onTenantRead(func() { change(f, id); fired = true })
			f.refused(t, f.tenantID, id)
			// 变更没有触发时，上面的拒绝不能说明问题。
			if !fired {
				t.Fatal("变更没有落在签发过程中")
			}
		})
	}
}

// TestFeishuIssueDuringUnlink 签发先读到有效绑定，再被解绑事务的账号锁挡住，提交后必须拒绝。
func TestFeishuIssueDuringUnlink(t *testing.T) {
	f := bookPostgres(t)
	a := f.bookActor(t, f.login(t))
	f.tenantID, f.userID = a.TenantID, a.UserID
	id := f.linkFeishu()
	tx, err := f.db.Tx(f.ctx)
	expect(t, err, nil)
	defer cleanup.Finish(tx.Rollback)
	// 解绑只锁代次行而不改版本，因此只有绑定复核能拦住这次签发。
	tx.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(int64(f.userID))).ForUpdate().OnlyX(f.ctx)
	unlinkFeishu(f.ctx, tx.Client(), id)
	seen, done := make(chan struct{}), make(chan error, 1)
	f.onTenantRead(func() { close(seen) })
	go func() {
		_, err := f.manager.LoginFeishu(f.ctx, f.tenantID, id)
		done <- err
	}()
	verifyBlocked(t, tx, seen, done)
}

// TestFeishuLinkInvalid 绑定缺任一条件，已签发的会话失效，也不能再签发。
func TestFeishuLinkInvalid(t *testing.T) {
	for name, spoil := range brokenLinks {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			id := f.linkFeishu()
			token := f.loginFeishu(t, id)
			_, err := f.manager.Resolve(f.ctx, token.Access)
			expect(t, err, nil)
			// 只改一个条件，其余保持有效绑定的样子。
			row := f.db.UserCredential.UpdateOneID(id)
			spoil(row)
			row.ExecX(f.ctx)
			f.dead(t, token)
			f.refused(t, f.tenantID, id)
		})
	}
}

// TestFeishuOtherTenant 请求、绑定和账号三处企业必须一致，不存在的记录同样拒绝。
func TestFeishuOtherTenant(t *testing.T) {
	f := newFixture(t)
	other := f.db.Tenant.Create().SetCode(rand.Text()).SetName(rand.Text()).SetStatus("ON").SaveX(f.ctx).ID
	f.refused(t, other, f.linkFeishu())
	// 绑定行写在其他企业名下，即使指向本企业账号也不采用。
	foreign := f
	foreign.tenantID = other
	id := foreign.linkFeishu()
	f.refused(t, f.tenantID, id)
	f.refused(t, other, id)
	// 零在会话里代表口令登录，不能作为绑定编号。
	f.refused(t, f.tenantID, 0)
}

// TestFeishuAccountRefused 绑定仍有效但账号不可用时不签发。
func TestFeishuAccountRefused(t *testing.T) {
	states := map[string]func(fixture){
		"账号停用": accountChanges["停用账号"],
		"企业停用": accountChanges["停用企业"],
		"账号删除": func(f fixture) { f.db.User.UpdateOneID(f.userID).SetDeletedAt(time.Now()).ExecX(f.ctx) },
		"账号锁定": func(f fixture) {
			f.db.User.UpdateOneID(f.userID).SetLockedUntil(time.Now().Add(time.Hour)).ExecX(f.ctx)
		},
	}
	// 绑定在账号变化后才写入，拒绝只能来自账号或企业检查。
	for name, change := range states {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			change(f)
			f.refused(t, f.tenantID, f.linkFeishu())
		})
	}
}

// TestFeishuPasswordRequired 会话依赖口令摘要判断改密，没有有效口令记录就不能签发。
func TestFeishuPasswordRequired(t *testing.T) {
	states := map[string]func(fixture){
		"口令停用": func(f fixture) {
			f.db.UserCredential.Update().Where(passwordRow).SetStatus("DISABLED").ExecX(f.ctx)
		},
		"口令删除": func(f fixture) {
			f.db.UserCredential.Update().Where(passwordRow).SetDeletedAt(time.Now()).ExecX(f.ctx)
		},
		"散列为空": func(f fixture) { f.db.UserCredential.Update().Where(passwordRow).ClearCredential().ExecX(f.ctx) },
		"没有记录": func(f fixture) { f.db.UserCredential.Delete().Where(passwordRow).ExecX(f.ctx) },
	}
	// 只动口令记录，账号和绑定都保持有效。
	for name, change := range states {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			change(f)
			f.refused(t, f.tenantID, f.linkFeishu())
		})
	}
}

// TestFeishuQueryCost 每次访问只有飞书会话多查一次绑定，口令会话查询次数不变。
func TestFeishuQueryCost(t *testing.T) {
	f := newFixture(t)
	secret, linked := f.login(t), f.loginFeishu(t, f.linkFeishu())
	count := 0
	f.db.UserCredential.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			count++
			return next.Query(ctx, q)
		})
	}))
	// 口令会话只读口令记录，飞书会话再加绑定记录。
	for _, c := range []struct {
		token string // 访问令牌
		want  int    // 凭据表查询次数
	}{{secret.Access, 1}, {linked.Access, 2}} {
		count = 0
		_, err := f.manager.Resolve(f.ctx, c.token)
		expect(t, err, nil)
		require.Equal(t, c.want, count)
	}
}
