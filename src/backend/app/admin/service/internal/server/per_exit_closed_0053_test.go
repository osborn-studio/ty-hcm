// 已经关闭用途的资料不因离职更正重新开放。
package server_test

import (
	"testing"
	"time"

	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0053ClosedUse P105 审批回写历史、恢复到未来、撤销后都从实际读取和分块下载复查。
func TestPER0053ClosedUse(t *testing.T) {
	for _, mode := range []string{"history", "future", "revoke"} {
		t.Run(mode, func(t *testing.T) {
			a, done := restoredEnv53(t, -3)
			m := jobMaterial55(t, a)
			m.access55(t, true)
			ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
			row := db.HcmPerRetention.Query().Where(u.SecretID(m.file.Secret)).OnlyX(ctx)
			row.Update().SetState("CLOSED").SetClosedAt(time.Now()).AddVersion(1).ExecX(ctx)
			m.access55(t, false)
			// 同一人的历史工作可在更正中恢复，旧件不可重新开放。
			when := map[string]string{"history": a.day.AddDate(0, 0, 1).Format(time.DateOnly), "future": a.day.AddDate(0, 0, 4).Format(time.DateOnly)}
			sent := approvalConfirm(t, a.reader, correction53(done, when[mode]))
			approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
			m.access55(t, false)
			if db.HcmPerRetention.GetX(ctx, row.ID).State != "CLOSED" {
				t.Fatal("已封闭资料被重新启用")
			}
		})
	}
}
