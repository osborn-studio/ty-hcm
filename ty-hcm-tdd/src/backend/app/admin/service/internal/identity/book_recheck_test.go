// 锁内复验读取当前事务，防止排队期间撤权或切换后的请求继续办理。
package identity

import (
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
)

// TestRecheckBook 旧模式不额外选账，整合模式必须先完成选择。
func TestRecheckBook(t *testing.T) {
	f := selectFixture(t)
	expect(t, RecheckBook(f.ctx, nil, Actor{}), nil)
	// 两个管理候选不会默认选中。
	f.management(t)
	tok := f.login(t)
	pending := f.bookActor(t, tok)
	expect(t, RecheckBook(f.ctx, f.db, pending), ErrBookForbidden)
	// 完成选账后重新读取，切回同一账套也不能继续使用第一次的上下文。
	first := f.pickBook(t, tok, pending.Books[0].ID)
	a := f.bookActor(t, first)
	expect(t, RecheckBook(f.ctx, f.db, a), nil)
	second := f.pickBook(t, first, a.BookID)
	expect(t, RecheckBook(f.ctx, f.db, a), ErrBookForbidden)
	expect(t, RecheckBook(f.ctx, f.db, f.bookActor(t, second)), nil)
}

// TestRecheckBookTransaction 历史账号仍可被其他连接读到，复核只能依据本事务中已失效的版本。
func TestRecheckBookTransaction(t *testing.T) {
	f := bookPostgres(t)
	a := f.bookActor(t, f.login(t))
	tx, err := f.db.Tx(f.ctx)
	expect(t, err, nil)
	// 真实 PostgreSQL 写锁下，验证同一连接可以看见尚未提交的账号更新。
	defer func() { expect(t, tx.Rollback(), nil) }()
	expect(t, RecheckBook(f.ctx, tx.Client(), a), nil)
	tx.HcmAccountEpoch.UpdateOneID(int64(a.UserID)).AddVersion(1).ExecX(f.ctx)
	expect(t, RecheckBook(f.ctx, tx.Client(), a), ErrBookForbidden)
}

// TestRecheckBookExpiry 账号、企业、成员均须仍然有效。
func TestRecheckBookExpiry(t *testing.T) {
	f := selectFixture(t)
	a := f.bookActor(t, f.login(t))
	// 首先测试有效期端点，再分别检查停用和企业到期。
	f.db.Membership.UpdateOneID(a.MembershipID).SetEndAt(time.Now().UTC().Add(-time.Minute)).ExecX(f.ctx)
	expect(t, RecheckBook(f.ctx, f.db, a), ErrBookForbidden)
	f.db.Membership.UpdateOneID(a.MembershipID).ClearEndAt().ExecX(f.ctx)
	a = f.bookActor(t, f.login(t))
	f.db.User.UpdateOneID(a.UserID).SetStatus("DISABLED").ExecX(f.ctx)
	expect(t, RecheckBook(f.ctx, f.db, a), ErrBookForbidden)
	// 恢复账号后必须独立核对企业有效期。
	f.db.User.UpdateOneID(a.UserID).SetStatus("NORMAL").ExecX(f.ctx)
	a = f.bookActor(t, f.login(t))
	f.db.Tenant.UpdateOneID(a.TenantID).SetExpiredAt(time.Now().UTC().Add(-time.Minute)).ExecX(f.ctx)
	expect(t, RecheckBook(f.ctx, f.db, a), ErrBookForbidden)
}

// TestRecheckBookAdmin 管理账套在写入前撤销后，旧凭据不会因重新授权自行恢复选择。
func TestRecheckBookAdmin(t *testing.T) {
	f := selectFixture(t)
	a := f.bookActor(t, f.login(t))
	// 删除当前资格时，原上下文必须永久失效。
	f.db.HcmBook.UpdateOneID(a.BookID).SetStatus("DISABLED").ExecX(f.ctx)
	expect(t, RecheckBook(f.ctx, f.db, a), ErrBookForbidden)
	f.db.HcmBook.UpdateOneID(a.BookID).SetStatus("ENABLED").ExecX(f.ctx)
	expect(t, RecheckBook(f.ctx, f.db, a), ErrBookForbidden)
}

// TestRecheckBookBusiness 另有管理账套不能替代本人在所选业务账套的有效范围。
func TestRecheckBookBusiness(t *testing.T) {
	f := selectFixture(t)
	b := f.business(t)
	selected := f.pickBook(t, f.login(t), b)
	a := f.bookActor(t, selected)
	expect(t, RecheckBook(f.ctx, f.db, a), nil)
	// 只有业务角色仍在，原有账套没有任何实际可办范围。
	f.db.HcmMemberScope.Delete().Where(hcmmemberscope.BookID(b)).ExecX(f.ctx)
	expect(t, RecheckBook(f.ctx, f.db, a), ErrBookForbidden)
}

// TestRecheckBookShared 共享操作不能借旧候选沿用已撤销的另一账套管理权。
func TestRecheckBookShared(t *testing.T) {
	f := selectFixture(t)
	f.management(t)
	token := f.login(t)
	pending := f.bookActor(t, token)
	selected := f.pickBook(t, token, pending.Books[0].ID)
	a := f.bookActor(t, selected)
	// 仅撤销另一账套的管理权，原请求需重新取得事实，本次选择本身仍有效。
	f.db.HcmBook.Update().Where(hcmbook.IDNEQ(a.BookID)).SetStatus("DISABLED").ExecX(f.ctx)
	expect(t, RecheckBook(f.ctx, f.db, a), ErrBookForbidden)
	next := f.bookActor(t, selected)
	expect(t, RecheckBook(f.ctx, f.db, next), nil)
}
