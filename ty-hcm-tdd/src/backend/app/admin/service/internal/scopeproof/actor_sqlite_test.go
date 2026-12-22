// 身份、角色、账套和分配任一过期都不能沿用旧授权。
package scopeproof

import (
	"testing"
	"time"
)

// TestActorBoundaries 按取时点分别改变各类必要条件。
func TestActorBoundaries(t *testing.T) {
	for name, change := range map[string]func(*fixture){
		"非本人":  func(f *fixture) { f.key.UserID++ },
		"成员离职": func(f *fixture) { f.db.Membership.Update().SetEndAt(f.key.At).ExecX(f.ctx) },
		"企业过期": func(f *fixture) { f.db.Tenant.Update().SetExpiredAt(f.key.At).ExecX(f.ctx) },
		"账号锁定": func(f *fixture) { f.db.User.Update().SetLockedUntil(f.key.At.Add(time.Hour)).ExecX(f.ctx) },
		"身份终止": func(f *fixture) { f.db.HcmPersonBinding.Update().SetEndedAt(f.key.At).ExecX(f.ctx) },
		"更换人员": func(f *fixture) { f.db.HcmAssignment.Update().SetBindingID(f.bind + 1).ExecX(f.ctx) },
		// 下列场景具有正确的账号身份，但授权不可用。
		"分配到期":   func(f *fixture) { f.key.At = f.key.At.AddDate(0, 0, 7) },
		"分配撤销":   func(f *fixture) { f.db.HcmAssignment.Update().SetRevokedAt(f.key.At).ExecX(f.ctx) },
		"角色关联到期": func(f *fixture) { f.db.MembershipRole.Update().SetEndAt(f.key.At).ExecX(f.ctx) },
		"角色关闭":   func(f *fixture) { f.db.Role.Update().SetStatus("OFF").ExecX(f.ctx) },
		"平台管理":   func(f *fixture) { f.db.Role.Update().SetCode("platform:admin").ExecX(f.ctx) },
		"角色草稿":   func(f *fixture) { f.db.HcmRoleProfile.Update().SetState("DRAFT").ExecX(f.ctx) },
		"账套停用":   func(f *fixture) { f.db.HcmBook.Update().SetStatus("DISABLED").ExecX(f.ctx) },
	} {
		t.Run(name, func(t *testing.T) { f := setup(t); change(f); f.empty() })
	}
}
