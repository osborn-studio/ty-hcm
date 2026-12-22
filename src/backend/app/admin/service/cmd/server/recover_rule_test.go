// 现行管理规则、过期成员投影和并发恢复。
package main

import (
	"crypto/rand"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminrecovery"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
)

// TestRecoverLiveRule 原管理员范围到期但管理规则未到期时，复用有效规则，重新投影已过期的关系。
func TestRecoverLiveRule(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(false)
	c := f.db.Client
	original := c.HcmGrant.Query().OnlyX(f.ctx)
	member := c.Membership.Query().Where(membership.UserID(f.uid)).OnlyIDX(f.ctx)
	// 模拟已结束的旧平台投影，同一成员角色不允许新建第二行。
	row := c.MembershipRole.Create().SetTenantID(uint32(f.book.TenantID)).SetRoleID(uint32(original.RoleID)).SetMembershipID(member).
		SetStartAt(time.Now().Add(-48 * time.Hour)).SetEndAt(time.Now().Add(-24 * time.Hour)).SetStatus(membershiprole.StatusActive).SaveX(f.ctx)
	if err := recoverAdmin(f.ctx, f.db); err != nil {
		t.Fatal("现行管理规则无法复用", err)
	}
	current := c.HcmGrant.Query().OnlyX(f.ctx)
	// 管理规则本身及其他成员不受影响。
	if current.ID != original.ID || current.Version != original.Version || !current.ValidUntil.Equal(original.ValidUntil) ||
		c.MembershipRole.Query().Where(membershiprole.MembershipID(member)).OnlyIDX(f.ctx) != row.ID ||
		!f.login(t, f.username, f.secret).Admin {
		t.Fatal("恢复时覆盖了原规则或平台关系缺失")
	}
}

// TestRecoverApproval 首次引导批准不能在管理权过期后重复使用。
func TestRecoverApproval(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(true)
	t.Setenv("PLAT_RECOVERY_APPROVAL", os.Getenv("PLAT_APPROVAL"))
	// 删除引导环境后也必须依据库中的原始授权判重。
	t.Setenv("PLAT_APPROVAL", "")
	if err := recoverAdmin(f.ctx, f.db); err == nil || f.db.Client.HcmCommand.Query().ExistX(f.ctx) {
		t.Fatal("重复使用了原批准依据")
	}
}

// TestRecoverConcurrent 两个不同批准请求同时恢复同一账套，只能有一个成功。
func TestRecoverConcurrent(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(true)
	in, err := recoveryInput()
	if err != nil {
		t.Fatal(err)
	}
	other := in
	other.RequestID, other.Approval = rand.Text(), rand.Text()
	results := make(chan error, 2)
	// 双方走独立真实数据库事务。
	go func() { results <- adminrecovery.Recover(f.ctx, f.db.Client, in) }()
	go func() { results <- adminrecovery.Recover(f.ctx, f.db.Client, other) }()
	a, b := <-results, <-results
	if (a == nil) == (b == nil) || f.db.Client.HcmCommand.Query().CountX(f.ctx) != 1 || f.db.Client.HcmEvent.Query().CountX(f.ctx) != 2 {
		t.Fatal("并发恢复未保持唯一有效结果", a, b)
	}
}
