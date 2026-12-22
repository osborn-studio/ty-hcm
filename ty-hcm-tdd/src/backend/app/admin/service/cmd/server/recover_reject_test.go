// 核准、时钟、当前管理覆盖与实际登录条件的独立反例。
package main

import (
	"crypto/rand"
	"errors"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/adminrecovery"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
)

// TestRecoverConditions 有管理人时禁止操作，无管理人也不能跳过独立证明。
func TestRecoverConditions(t *testing.T) {
	f := prepareRecovery(t)
	if err := recoverAdmin(f.ctx, f.db); !errors.Is(err, adminrecovery.ErrConflict) {
		t.Fatal("未阻止接管仍有管理人的账套", err)
	}
	f.expire(true)
	// 每一项异常都必须在提交前单独阻断。
	for key, value := range map[string]string{
		"PLAT_SCOPE_CATALOG_FILE": "", "PLAT_VERIFIED_PEOPLE_FILE": "", "PLAT_RECOVERY_PERSON_KEY": rand.Text(),
		"PLAT_RECOVERY_USER_ID": "99999", "PLAT_RECOVERY_TENANT_ID": "99999", "PLAT_RECOVERY_BOOK_ID": "99999",
		"PLAT_RECOVERY_UNTIL": time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			f.mustReject(t)
		})
	}
	// 锁定账号不能接管。
	f.db.Client.User.UpdateOneID(f.uid).SetLockedUntil(time.Now().Add(time.Hour)).SaveX(f.ctx)
	f.mustReject(t)
}

// mustReject 核实拒绝没有受理和授权残留。
func (f *recoveryCase) mustReject(t *testing.T) {
	t.Helper()
	c := f.db.Client
	// 检查受理结果和管理事实，不仅检查返回错误。
	if err := recoverAdmin(f.ctx, f.db); err == nil || c.HcmCommand.Query().ExistX(f.ctx) || c.HcmAssignment.Query().CountX(f.ctx) != 1 ||
		c.HcmEvent.Query().CountX(f.ctx) != 1 || c.HcmGrant.Query().CountX(f.ctx) != 1 {
		t.Fatal("未核实完整依据仍恢复了管理权")
	}
}

// TestRecoverMalformedCredential 损坏的非空口令摘要无法完成实际登录，不能据此声称已恢复。
func TestRecoverMalformedCredential(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(true)
	// 保持账号正常但使其凭据不可用于登录。
	f.db.Client.UserCredential.Update().Where(usercredential.UserID(f.uid)).SetCredential(rand.Text()).SaveX(f.ctx)
	f.mustReject(t)
}

// TestRecoverReplayAfterRevocation 成功后撤销目录核准，再次提交相同请求也必须被拒绝。
func TestRecoverReplayAfterRevocation(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(true)
	if err := recoverAdmin(f.ctx, f.db); err != nil {
		t.Fatal(err)
	}
	// 从源目录移除授权，原命令仍保留。
	if err := os.WriteFile(os.Getenv("PLAT_SCOPE_CATALOG_FILE"), []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := recoverAdmin(f.ctx, f.db); err == nil || f.db.Client.HcmCommand.Query().CountX(f.ctx) != 1 {
		t.Fatal("未复验当前目录")
	}
}
