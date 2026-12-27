// 通过真实委托和审批入口核对两条原件授权的持久来源。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0015DelegatedSource 代理看原件后实际批准，首次分派和回执都保留当时双方的独立授权号。
func TestPER0015DelegatedSource(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	agent := a.approvalAgent(t, "approve")
	d := a.approveDelegate(t, "a")
	out, docket := submitEntry0015(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(docket.RevisionID)).OnlyX(ctx)
	key := fmt.Sprintf("delegate:%d:%d", d.ID, d.Version)
	ids := map[int64]string{}
	// 以数据库内实际授权号核对双方来源，不能只比较最终办理人。
	for _, g := range db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.approve")).AllX(ctx) {
		ids[g.MembershipID] = fmt.Sprintf("direct:%d", g.ID)
	}
	want := [2]string{ids[d.DelegateMemberID], ids[d.PrincipalMemberID]}
	completeView0015(t, a, "approval_agent")
	q := approvalAction(out, "APPROVE")
	approvalConfirm(t, agent, q)
	agent.call(t, approvalPath+"change", q, 200)
	checkPair15(t, task.Resolution, key, want)
	checkPair15(t, db.HcmTask.GetX(ctx, task.ID).Resolution, key, want)
}

// checkPair15 已办理任务将原始分派包在 Dispatch 内，顺序固定为受托人、委托人。
func checkPair15(t *testing.T, raw []byte, key string, want [2]string) {
	t.Helper()
	var v struct {
		Dispatch json.RawMessage      // 已办任务的原分派。
		Pairs    map[string][2]string // 逐个委托记录双方实际授权。
	}
	ensure(t, json.Unmarshal(raw, &v))
	if v.Dispatch != nil {
		ensure(t, json.Unmarshal(v.Dispatch, &v))
	}
	if want[0] == "" || want[1] == "" || want[0] == want[1] || v.Pairs[key] != want {
		t.Fatal("未保留委托双方实际使用的原件授权行")
	}
}
