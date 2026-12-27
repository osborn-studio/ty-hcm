// 合成入职员工开户，验证普通创建约束和未激活边界互不影响。
package accountwrite

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"strings"
	"testing"
)

// TestPER0023Pending 新人姓名完整保存，HR 不给密码，也不取得权限。
func TestPER0023Pending(t *testing.T) {
	c, ctx := newClient(t), sysContext(t)
	in := EntryAccount{Tenant: newTenant(t, c).ID, Login: "entry-new", Name: strings.Repeat("合", 120), At: at}
	tx, err := c.Tx(ctx)
	expect(t, err, nil)
	id, err := CreatePending(ctx, tx, in)
	expect(t, err, nil)
	expect(t, tx.Commit(), nil)
	// 未激活账号没有可用散列。
	u := c.User.GetX(ctx, id)
	k := c.UserCredential.Query().OnlyX(ctx)
	if *u.Realname != in.Name || *u.Status != user.StatusPending || k.Credential != nil || *k.Status != usercredential.StatusUnverified || !*k.IsPrimary || *k.Identifier != in.Login {
		t.Fatal("待激活身份或凭据异常")
	}
	checkNoAccess(t, c, id)
	if epoch(t, c, id).Version != 1 {
		t.Fatal("初始代次错误")
	}
}

// TestPER0023Limits 按字符校验实名，拒绝重复登录名和无效姓名。
func TestPER0023Limits(t *testing.T) {
	c, ctx := newClient(t), sysContext(t)
	in := EntryAccount{Tenant: newTenant(t, c).ID, Login: "entry-limit", At: at}
	tx, err := c.Tx(ctx)
	expect(t, err, nil)
	rejectEntryNames(t, tx, in)
	// 一字姓名可用，已占用登录名不可再用。
	in.Name = "名"
	_, err = CreatePending(ctx, tx, in)
	expect(t, err, nil)
	_, err = CreatePending(ctx, tx, in)
	expect(t, err, ErrConflict)
	expect(t, tx.Rollback(), nil)
	if c.User.Query().CountX(ctx) != 0 {
		t.Fatal("调用方回滚后仍有账号")
	}
}

// rejectEntryNames 在写库前拦截无效值。
func rejectEntryNames(t *testing.T, tx *ent.Tx, in EntryAccount) {
	for _, s := range []string{"", " ", strings.Repeat("名", 121), "名\x00", "\xff", "姓\n名", "甲\u007f乙"} {
		in.Name = s
		_, err := CreatePending(sysContext(t), tx, in)
		expect(t, err, ErrInvalid)
	}
}
