// 恢复命令、审计和权限提交的原子性及重试。
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
)

// TestRecoverAuditReplay 恢复一次后同键只回读，不重复推进版本，同键换批准依据拒绝。
func TestRecoverAuditReplay(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(true)
	c := f.db.Client
	guard := c.HcmTenantGuard.Query().OnlyX(f.ctx).Version
	epoch := c.HcmAccountEpoch.GetX(f.ctx, int64(f.uid)).Version
	// 第一次恢复只推进一版，原审计仍在。
	if err := recoverAdmin(f.ctx, f.db); err != nil {
		t.Fatal(err)
	}
	f.assertRestored(t, guard, epoch)
	if err := recoverAdmin(f.ctx, f.db); err != nil {
		t.Fatal("同请求回读失败", err)
	}
	f.assertReplayConflict(t, guard)
}

// assertReplayConflict 同一个请求不能替换批准依据。
func (f *recoveryCase) assertReplayConflict(t *testing.T, guard int64) {
	t.Helper()
	c := f.db.Client
	t.Setenv("PLAT_RECOVERY_APPROVAL", rand.Text())
	if err := recoverAdmin(f.ctx, f.db); err == nil {
		t.Fatal("同请求替换了批准依据")
	}
	if c.HcmCommand.Query().CountX(f.ctx) != 1 || c.HcmEvent.Query().CountX(f.ctx) != 2 || c.HcmAssignment.Query().CountX(f.ctx) != 2 ||
		c.HcmTenantGuard.Query().OnlyX(f.ctx).Version != guard+1 {
		t.Fatal("重放重复生效")
	}
}

// assertRestored 命令关联对应审计，不保留可登录资料和人员明文键。
func (f *recoveryCase) assertRestored(t *testing.T, guard, epoch int64) {
	t.Helper()
	c := f.db.Client
	if c.HcmTenantGuard.Query().OnlyX(f.ctx).Version != guard+1 || c.HcmAccountEpoch.GetX(f.ctx, int64(f.uid)).Version != epoch+1 {
		t.Fatal("恢复未同步推进企业配置和账号失效版本")
	}
	cmd := c.HcmCommand.Query().OnlyX(f.ctx)
	event := c.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).OnlyX(f.ctx)
	// 始终保留最初审计，恢复人标识与本机执行身份分离。
	if !c.HcmEvent.Query().Where(hcmevent.EventCode("ADMIN_INITIALIZED")).ExistX(f.ctx) || event.EventCode != "ADMIN_RECOVERED" ||
		!strings.HasPrefix(event.ActorKey, "local:") || cmd.ActorKey != event.ActorKey || cmd.RequestKey != os.Getenv("PLAT_RECOVERY_REQUEST_ID") ||
		cmd.TraceID != event.TraceID || event.BookID == nil || *event.BookID != f.book.ID || event.PreviousVersion == nil || *event.PreviousVersion != guard ||
		event.NewVersion == nil || *event.NewVersion != guard+1 {
		t.Fatal("恢复与初始审计缺失或未正确关联")
	}
	f.assertEvidence(t, event.Details)
}

// assertEvidence 核对本次独立批准依据、范围和人员关联引用。
func (f *recoveryCase) assertEvidence(t *testing.T, raw []byte) {
	t.Helper()
	var evidence map[string]any
	// 仅保存授权引用，不写凭据、人员键或原始目录。
	if json.Unmarshal(raw, &evidence) != nil || evidence["approval"] != os.Getenv("PLAT_RECOVERY_APPROVAL") ||
		evidence["bindingId"] == nil || evidence["grantId"] == nil || evidence["assignmentId"] == nil || evidence["scopeId"] == nil ||
		evidence["until"] != os.Getenv("PLAT_RECOVERY_UNTIL") || bytes.Contains(raw, []byte(f.secret)) ||
		bytes.Contains(raw, []byte(os.Getenv("PLAT_RECOVERY_PERSON_KEY"))) {
		t.Fatal("恢复证据缺失或泄露登录资料")
	}
}

// TestRecoverAuditRollback 注入事件写失败时，授权、受理、账号失效代次和配置版本必须全部回滚。
func TestRecoverAuditRollback(t *testing.T) {
	f := prepareRecovery(t)
	f.expire(true)
	c := f.db.Client
	v := c.HcmTenantGuard.Query().OnlyX(f.ctx).Version
	epoch := c.HcmAccountEpoch.GetX(f.ctx, int64(f.uid)).Version
	// 在所有授权已尝试写入后阻断审计。
	attempted := failEvent(f.db)
	if err := recoverAdmin(f.ctx, f.db); err == nil || !*attempted {
		t.Fatal("审计失败未阻断恢复")
	}
	if c.HcmCommand.Query().ExistX(f.ctx) || c.HcmGrant.Query().CountX(f.ctx) != 1 || c.HcmAssignment.Query().CountX(f.ctx) != 1 ||
		c.HcmMemberScope.Query().CountX(f.ctx) != 1 || c.MembershipRole.Query().CountX(f.ctx) != 1 ||
		c.HcmTenantGuard.Query().OnlyX(f.ctx).Version != v || c.HcmAccountEpoch.GetX(f.ctx, int64(f.uid)).Version != epoch {
		t.Fatal("审计失败后留下权限、命令或版本变更")
	}
}
