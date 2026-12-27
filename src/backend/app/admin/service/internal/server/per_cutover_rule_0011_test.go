// 旧规则保持原单冻结引用，切换后新送审须重查当日核准原件。
package server_test

import (
	"encoding/json"
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0011CutoverRule 同一旧发布在切换前可受理，切换后只能按已冻结原号继续。
func TestPER0011CutoverRule(t *testing.T) {
	t.Run("新送审", func(t *testing.T) {
		a, draft, d := docketTerms14(t)
		old := pendingAction(t, a.reader, approvalAction(draft, "SUBMIT"))
		cutover18(t, a.approvalEnv)
		before := legacyCounts18(t, a.fixture)
		t.Run("预览", func(t *testing.T) { a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409) })
		t.Run("提交", func(t *testing.T) { a.reader.call(t, approvalPath+"change", old, 409) })
		row := a.db.Client.HcmRevision.GetX(viewer.NewSystemViewerContext(t.Context()), d.RevisionID)
		if row.ApprovalState != "DRAFT" || row.FlowRuleID != nil || !slices.Equal(before, legacyCounts18(t, a.fixture)) {
			t.Fatal("旧规则生成了新受理、任务或占用")
		}
	})
	t.Run("已冻结", frozenBeforeCutover11)
}

// frozenBeforeCutover11 切换不能改变在途单的冻结规则。
func frozenBeforeCutover11(t *testing.T) {
	a, draft, d := docketTerms14(t)
	out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	ctx := viewer.NewSystemViewerContext(t.Context())
	before := a.db.Client.HcmRevision.GetX(ctx, d.RevisionID)
	cutover18(t, a.approvalEnv)
	approved := approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
	after := a.db.Client.HcmRevision.GetX(ctx, d.RevisionID)
	if approved["state"] != "APPROVED" || before.FlowRuleID == nil || after.FlowRuleID == nil || *before.FlowRuleID != *after.FlowRuleID {
		t.Fatal("切换使已冻结的登记单失效或换版")
	}
}

// approvedTerms11 两个已授权账号分别准备和核准，真实签发该店转正规则。
func approvedTerms11(t *testing.T) (*termEnv, object) {
	t.Helper()
	a := setupTermCatalog(t, func(items []object) []object { return policyActions11(termItems(items)) })
	perDirect(t, a.fixture, a.userID, per.ConfigLoad)
	perDirect(t, a.fixture, a.account, per.ConfigConfirm)
	d := a.routeConfig11(t, "term", routeSteps11(""))
	a.confirmDraft11(t, configActor11(t, a.reader), configActor11(t, a.checker), d)
	draft, _ := termDocket0015(t, a)
	return a, draft
}

// TestPER0011PolicyMismatch 单改签发版号，原节点和生效日期仍正确，不能借用其他修订的核准。
func TestPER0011PolicyMismatch(t *testing.T) {
	a, draft := approvedTerms11(t)
	cutover18(t, a.approvalEnv)
	q := pendingAction(t, a.reader, approvalAction(draft, "SUBMIT"))
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmFlowRule.Update().Where(hcmflowrule.FormKey("term")).AddRevisionNo(1).ExecX(ctx)
	before := legacyCounts18(t, a.fixture)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	a.reader.call(t, approvalPath+"change", q, 409)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("错挂核准修订仍写入")
	}
}

// TestPER0011PolicyNodes 新指派人也有同店审批权，但从未签发过给他的节点。
func TestPER0011PolicyNodes(t *testing.T) {
	a, draft := approvedTerms11(t)
	a.approvalAgent(t, "term_approve")
	cutover18(t, a.approvalEnv)
	ctx := viewer.NewSystemViewerContext(t.Context())
	f := a.db.Client.HcmFlowRule.Query().Where(hcmflowrule.FormKey("term")).OnlyX(ctx)
	var steps []flow.Node
	ensure(t, json.Unmarshal(f.Nodes, &steps))
	steps[0].PersonKey = "m3"
	raw, err := json.Marshal(steps)
	ensure(t, err)
	// 指派身份与核准原件不一致，新预览不能取得签署。
	a.db.Client.HcmFlowRule.UpdateOne(f).SetNodes(raw).ExecX(ctx)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
}
