// 仅在隔离测试库还原旧版已冻结复核，不给新发布或送审开放旧规则入口。
package server_test

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/pkg/entgo/viewer"
)

// oldReviewItems15 旧入职两步只有复核、审批权，绝无接收店确认权限。
func oldReviewItems15(rows []object) []object {
	rows = approvalItems(rows)
	fields := object{"staffNo": []string{"read"}, "arrivalDate": []string{"read"}}
	p := object{"fields": fields, "states": []string{"PENDING"}, "flow": "review", "node": "review"}
	return append(rows, object{"id": "per.review", "resource": "personnel", "action": "review", "name": "人事复核", "profile": p, "objects": rows[0]["objects"]})
}

// TestPER0015LegacyReview 同版旧规则不能再送新单，已经冻结的在途单仍以旧权限完成两步。
func TestPER0015LegacyReview(t *testing.T) {
	a := approvalWith(t, oldReviewItems15)
	perDirect(t, a.fixture, a.account, "review")
	sent := a.submitApproval(t)
	a.seedReview15(t)
	old := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	if old["state"] != "PENDING" || approvalConfirm(t, a.checker, approvalAction(old, "APPROVE"))["state"] != "APPROVED" {
		t.Fatal("冻结的旧复核步骤未能完成审批")
	}
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	tasks := db.HcmTask.Query().Where(hcmtask.State("APPROVED")).Order(ent.Asc(hcmtask.FieldStepNo)).AllX(ctx)
	if len(tasks) != 2 || tasks[0].NodeCode != "review" || tasks[1].NodeCode != "approve" {
		t.Fatal("已冻结复核被改成接收或被跳过")
	}
	// 同一发布版的新草稿必须重新发布。
	out := a.reader.call(t, approvalPath+"preview", approvalAction(secondSourceDraft(t, a), "SUBMIT"), 409)
	if out["reason"] != "PER_CONFLICT" || out["message"] != "原审批步骤已停用，请重新发布审批规则。" || db.HcmTask.Query().CountX(ctx) != 2 {
		t.Fatal("旧规则新送审未明确提示重新发布")
	}
}

// seedReview15 复用真实授权、指派、材料和业务行，仅把合成数据还原成旧版两步单人指派和冻结依据。
func (a *approvalEnv) seedReview15(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.Query().OnlyX(ctx)
	rule := db.HcmFlowRule.GetX(ctx, *row.FlowRuleID)
	var nodes []flow.Node
	ensure(t, json.Unmarshal(rule.Nodes, &nodes))
	review := nodes[0]
	review.Code, review.Action = "review", "review"
	nodes = append([]flow.Node{review}, nodes...)
	raw, err := json.Marshal(nodes)
	ensure(t, err)
	// 冻结前的两个版本共享同一位指定人，绑定和原材料不变。
	db.HcmFlowRule.UpdateOne(rule).SetNodes(raw).ExecX(ctx)
	snap, body := historicalProof15(t, row, nodes)
	db.HcmRevision.UpdateOne(row).SetSnapshot(snap).SetPayload(body).ExecX(ctx)
	db.HcmTask.UpdateOne(db.HcmTask.Query().OnlyX(ctx)).SetNodeCode("review").ExecX(ctx)
}

// historicalProof15 只还原原单冻结步数并保留原有业务摘要及证据。
func historicalProof15(t *testing.T, row *ent.HcmRevision, nodes []flow.Node) ([]byte, []byte) {
	t.Helper()
	var snapshot, payload map[string]any
	ensure(t, json.Unmarshal(row.Snapshot, &snapshot))
	ensure(t, json.Unmarshal(row.Payload, &payload))
	snapshot["basis"].(map[string]any)["Steps"] = 2
	snapshot["rule"].(map[string]any)["Nodes"] = nodes
	payload["Progress"].(map[string]any)["Frozen"].(map[string]any)["Steps"] = 2
	snap, err := json.Marshal(snapshot)
	ensure(t, err)
	body, err := json.Marshal(payload)
	ensure(t, err)
	return snap, body
}

// TestPER0015ClosedWindow 签发明天的新版本只收口原规则的发布窗口，已受理同店单仍按原版一步批准。
func TestPER0015ClosedWindow(t *testing.T) {
	a, _ := readyRoute15(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	c := storeRoute15{"TRANSFER", true}
	draft, d := c.register(t, a)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	q := a.routeConfig11(t, "transfer", routeSteps11(""))
	from, err := time.Parse(time.DateOnly, q.Draft.From)
	ensure(t, err)
	q.Draft.Revision, q.Draft.From = 2, from.AddDate(0, 0, 1).Format(time.DateOnly)
	// 使用正式核准路径关闭旧窗口，保留原规则内容。
	id := db.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKey(q.Draft.Key)).OnlyIDX(ctx)
	installPeriods15(t, a.fixture)
	a.publish11(t, q, id)
	c.finish(t, a, sent, d.RevisionID)
}

// installPeriods15 在本例隔离模式使用正式版本保护，避免初版排他约束拒绝开放规则续版。
func installPeriods15(t *testing.T, f *fixture) {
	t.Helper()
	// OpenTest 的 0007 初版将待核件也算在排他区间，按正式安装脚本恢复现用约束。
	conn, _ := guardDB14(t, f)
	ddl, err := os.ReadFile("../data/migrations/per_policy_guard.sql")
	ensure(t, err)
	_, err = conn.ExecContext(t.Context(), string(ddl))
	ensure(t, err)
}
