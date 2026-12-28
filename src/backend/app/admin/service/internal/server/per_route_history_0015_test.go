// 仅在隔离测试库还原旧版已冻结复核，不给新发布或送审开放旧规则入口。
package server_test

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmflowrule"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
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
	draft, d := closedWindowDraft15(t, a, c)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	q := a.routeConfig11(t, "transfer", routeSteps11(""))
	from, err := time.Parse(time.DateOnly, q.Draft.From)
	ensure(t, err)
	q.Draft.Revision, q.Draft.From = 2, from.AddDate(0, 0, 1).Format(time.DateOnly)
	// 使用正式核准路径关闭旧窗口，保留原规则内容。
	id := db.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKey(q.Draft.Key)).OnlyIDX(ctx)
	frozen := db.HcmRevision.GetX(ctx, d.RevisionID)
	a.publish11(t, q, id)
	checkClosedRule15(t, a, frozen)
	c.finish(t, a, sent, d.RevisionID)
}

// checkClosedRule15 真实收口必须相邻，且不能改写旧受理的规则号和冻结快照。
func checkClosedRule15(t *testing.T, a *transferEnv, frozen *ent.HcmRevision) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmFlowRule.GetX(ctx, *frozen.FlowRuleID)
	next := db.HcmFlowRule.Query().Where(hcmflowrule.RuleKey(old.RuleKey), hcmflowrule.RevisionNo(old.RevisionNo+1)).OnlyX(ctx)
	current := db.HcmRevision.GetX(ctx, frozen.ID)
	if !old.ValidUntil.Equal(next.ValidFrom) || current.FlowRuleID == nil || *current.FlowRuleID != old.ID || string(current.Snapshot) != string(frozen.Snapshot) {
		t.Fatal("规则未真实收口，或续版改写已受理依据")
	}
}

// closedWindowDraft15 从签认的第二版来源建单，避免切换保护后重新采用 LEGACY 来源。
func closedWindowDraft15(t *testing.T, a *transferEnv, c storeRoute15) (object, *ent.HcmPerDocket) {
	t.Helper()
	q := c.request15(t, a, closedWindowTarget15(t, a, c))
	installPeriods15(t, a.fixture)
	keys := moveVault47(t, a.reader, a.checker)
	salary := &salary47{termEnv: a.termEnv, vault: keys.Reader(1, "SALARY", 1)}
	salary.seed47(t)
	confirmRouteSources15(t, a, q["sourceKey"].(string))
	closedWindowPost15(t, a)
	q["sourceVersion"] = "2"
	return c.registerDraft15(t, a, a.reader.call(t, transferPath+"create", q, 200))
}

// closedWindowTarget15 本例只换同店岗位，不夹带工资组合或金额变更。
func closedWindowTarget15(t *testing.T, a *transferEnv, c storeRoute15) object {
	t.Helper()
	target := c.target(t, a)
	seg := a.db.Client.HcmPerSegment.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	target["payGroup"], target["payor"], target["currency"] = seg.PayGroup, seg.PayorKey, seg.Currency
	return target
}

// confirmRouteSources15 只续签本次调动、期间与名额，旧版原件和摘要不变。
func confirmRouteSources15(t *testing.T, a *transferEnv, key string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	rows := db.HcmPerPolicy.Query().Where(hcmperpolicy.State("LEGACY"), hcmperpolicy.Kind("APPROVAL"),
		hcmperpolicy.PolicyKeyIn("transfer-"+key, "term-period-"+a.job, "own-seat")).AllX(ctx)
	if len(rows) != 3 {
		t.Fatal("调动、期间和名额必须各有一份原件")
	}
	// 名额的来源版与此次实际采用的第二版调动一致。
	routeSeatVersion15(t, rows)
	people := map[string]int64{}
	for _, person := range []string{"m1", "m2"} {
		people[person] = db.HcmPersonBinding.Query().Where(hcmpersonbinding.PersonKey(person), hcmpersonbinding.EndedAtIsNil()).OnlyIDX(ctx)
	}
	confirmVersions14(t, db, rows, people)
}

// closedWindowPost15 正式名额必须对应本店另一岗位，不再借用旧版固定占用单位。
func closedWindowPost15(t *testing.T, a *transferEnv) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	policy := db.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKey("own-seat"), hcmperpolicy.State("CONFIRMED")).OnlyX(ctx)
	org := db.HcmOrgVersion.Query().Where(hcmorgversion.OrgID(4001), hcmorgversion.Status("ON")).OnlyX(ctx)
	post := db.Position.Query().Where(position.Code("otherPost")).OnlyIDX(ctx)
	// 同一双人核准原件绑定真实组织、岗位及一个完整名额。
	db.HcmPerPostVersion.Create().SetTenantID(1).SetCompanyKey("co1").SetEmployerKey("co1").SetPolicyID(policy.ID).SetOrgID(4001).
		SetOrgVersionID(org.ID).SetDepartmentID(4001).SetPositionID(int64(post)).SetPositionKey("otherPost").SetBookID(a.book.ID).
		SetLocationKey("S1").SetQuotaKey("quota2").SetValidFrom(a.day).ExecX(ctx)
	db.HcmPerCapacity.Create().SetTenantID(1).SetCompanyKey("co1").SetPolicyID(policy.ID).SetOrgID(4001).SetPositionKey("otherPost").
		SetQuotaKey("quota2").SetValidFrom(a.day).SetLimitCount(1).ExecX(ctx)
}

// routeSeatVersion15 仅调整待签后继的内存副本，不回改旧名额原件。
func routeSeatVersion15(t *testing.T, rows []*ent.HcmPerPolicy) {
	t.Helper()
	for _, row := range rows {
		if row.PolicyKey != "own-seat" {
			continue
		}
		var spec object
		ensure(t, json.Unmarshal(row.Spec, &spec))
		spec["sourceVersion"] = "2"
		row.Spec, row.Digest = digestSpec(t, spec)
	}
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
