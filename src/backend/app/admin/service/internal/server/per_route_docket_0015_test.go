// 同店只允许原店版本，跨店必须完整登记两侧。目标岗位只按本单原件确定。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0015OtherStore 与审批步骤相同的门店关系也必须用于登记资料版本。
func TestPER0015OtherStore(t *testing.T) {
	for name, same := range map[string]bool{"同店重复登记": true, "跨店缺少接收": false} {
		t.Run(name, func(t *testing.T) {
			a, _ := readyRoute15(t)
			draft, d := (storeRoute15{"TRANSFER", same}).register(t, a)
			db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
			u := db.HcmPerDocket.UpdateOneID(d.ID).AddVersion(1)
			// 两个反例只破坏接收门店，保留真实来源和两侧授权。
			if same {
				u.SetOtherOrgID(4001).ExecX(ctx)
			} else {
				u.ClearOtherOrgID().ExecX(ctx)
			}
			out := a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
			if out["reason"] != "PER_CONFLICT" || db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).ExistX(ctx) {
				t.Fatal("错误接收门店仍进入审批")
			}
		})
	}
}

// TestPER0015ReceiverFields 独立接收人只有目标店的四项权限，不能从预览、确认或重放看到调薪等资料。
func TestPER0015ReceiverFields(t *testing.T) {
	a := routeTeam15(t)
	a.routeGrants15(t, "transfer")
	receiver := a.approvalAgent(t, "approve")
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := db.User.Query().Where(user.Username("approval_agent")).OnlyIDX(ctx)
	a.transferGrant(t, id, "transfer_receive", "b")
	a.publish11(t, a.routeConfig11(t, "transfer", routeSteps11("m3")), 0)
	draft, _ := (storeRoute15{"TRANSFER", false}).register(t, a)
	row := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	q := approvalAction(row, "APPROVE")
	// 预览、决定、原号回查分别验证。
	checkReception15(t, receiver.call(t, approvalPath+"preview", q, 200))
	received := approvalConfirm(t, receiver, q)
	checkReception15(t, received)
	approvalConfirm(t, a.checker, approvalAction(received, "APPROVE"))
	checkReception15(t, receiver.call(t, approvalPath+"change", q, 200))
}

// checkReception15 回执只在已授权的字段内提供核对内容，不能夹带完整调动信息。
func checkReception15(t *testing.T, v object) {
	t.Helper()
	for _, key := range []string{"transferFrom", "transferTo", "segmentNo", "employmentNo", "receivingEmploymentNo", "handoffId"} {
		if v[key] != nil && v[key] != "" {
			t.Fatal("接收回执泄露未授权字段", key)
		}
	}
	data, ok := v["data"].(map[string]any)
	if !ok || data["positionKey"] != "post2" || data["arrivalDate"] == nil || data["staffNo"] != "0007" {
		t.Fatal("接收人无法核对目标岗位、工号或日期")
	}
}

// TestPER0015MissingFinal 无登记旧入口也不能只检查第一步，终审无权绝不先送去接收。
func TestPER0015MissingFinal(t *testing.T) {
	a, _ := readyRoute15(t)
	draft := (storeRoute15{"TRANSFER", false}).draft(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	grant := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.transfer_approve"), hcmdirectgrant.ObjectID("b")).OnlyX(ctx)
	revokePolicy11(t, a.approvalEnv, object{"id": grant.ID, "version": grant.Version})
	out := a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	if out["reason"] != "PER_CONFLICT" || db.HcmTask.Query().Where(hcmtask.State("OPEN")).ExistX(ctx) {
		t.Fatal("只有接收人仍被提交")
	}
}
