// 永久失权必须核对原绑定段是否正式结束。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0054EndedBinding 单独停用仍可恢复，离职或停用并解绑后可由其他人独立核实。
func TestPER0054EndedBinding(t *testing.T) {
	for _, state := range []string{"DISABLED", "LEFT"} {
		t.Run(state, func(t *testing.T) {
			a := replacementEnv0054(t)
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			b := db.HcmPersonBinding.GetX(ctx, a.row.OwnerBindingID)
			if state == "DISABLED" {
				db.User.UpdateOneID(uint32(b.UserID)).SetStatus(user.StatusDisabled).ExecX(ctx)
			} else {
				a.left0054(t, b.PersonKey)
			}
			// 离职事实与结束绑定各自不足以替代核实。
			q := entryAction(a.ready, "VERIFY_EXIT_REPLACEMENT")
			a.checker.call(t, approvalPath+"preview", q, 409)
			db.HcmPersonBinding.UpdateOne(b).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
			approvalConfirm(t, a.checker, q)
		})
	}
}

// left0054 为原经办建立与员工分开的已结束合成雇佣。
func (a *closing0017) left0054(t *testing.T, key string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	p := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(a.row.ID).SetPersonKey(key).SetPersonNo("old01").SetDisplayName("原经办").SetProofRef("verified").SetState("ACTIVE").SaveX(ctx)
	r := registeredExecution{takeoverSample: &takeoverSample{approvalEnv: a.approvalEnv, before: a.row}}
	r.endedJob16(t, p.ID, a.day)
}
