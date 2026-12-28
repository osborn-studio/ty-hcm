// 全流程按原件的门店关系核对实际冻结步骤，不以表单名代替本单事实。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/pkg/entgo/viewer"
)

// storeRoute15 业务类别和实际接收店共同决定首步。
type storeRoute15 struct {
	axis string // 核准来源所列异动轴。
	same bool   // 同店换岗或同店兼岗。
}

// form 兼岗与支援实际使用同一个固定表单。
func (c storeRoute15) form() string {
	if c.axis == "TRANSFER" {
		return "transfer"
	}
	return "secondment"
}

// target 同店另设真实岗位与独立占用，避免借用旧主职的名额。
func (c storeRoute15) target(t *testing.T, a *transferEnv) object {
	t.Helper()
	target := a.destination("co1")
	if c.same {
		ctx := viewer.NewSystemViewerContext(t.Context())
		a.db.Client.Position.Create().SetTenantID(1).SetOrgUnitID(4001).SetCode("otherPost").SetName("本店其他岗位").SetStatus("ON").ExecX(ctx)
		target["store"], target["object"], target["position"] = "4001", "a", "otherPost"
		target["occupancy"], target["worksite"], target["segmentNo"] = "own-seat", "S1", "own-segment"
	}
	return target
}

// source 营业日与岗位均由批准来源提供，不能由客户端声明是否跨店。
func (c storeRoute15) source(t *testing.T, a *transferEnv, target object) object {
	t.Helper()
	if c.axis != "TRANSFER" {
		spec := a.loanSpec(t)
		target["payGroup"] = spec["target"].(object)["payGroup"]
		spec["target"] = target
		if c.axis == "PART_TIME" {
			delete(spec, "parentOccupancy")
			delete(spec, "parentSegment")
			spec["amount"], spec["share"], spec["axis"] = "0.25", "extra", c.axis
		}
		return a.loanSource(t, spec)
	}
	// 调动来源和实际占用分别审核。
	key, day := "move-"+rand.Text(), a.day.Format(time.DateOnly)
	a.policy(t, "APPROVAL", "transfer-"+key, object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "employmentNo": a.job, "store": a.store,
		"axis": "TRANSFER", "effectiveOn": day, "service": "PER_TRANSFER", "authority": "LOCAL", "owner": "hr-office", "target": target})
	return object{"objectId": "a", "effectiveOn": day, "sourceKey": key, "sourceVersion": "1", "requestId": rand.Text()}
}

// draft 真实草稿保留原店和接收店分别核对的依据。
func (c storeRoute15) draft(t *testing.T, a *transferEnv) object {
	t.Helper()
	return c.draftFor(t, a, c.target(t, a))
}

// draftFor 原公司和目标公司分别来自两侧核准原件，不能用经办人的公司覆盖目标。
func (c storeRoute15) draftFor(t *testing.T, a *transferEnv, target object) object {
	t.Helper()
	q := c.request15(t, a, target)
	path := map[string]string{"transfer": transferPath, "secondment": loanPath}[c.form()]
	return a.reader.call(t, path+"create", q, 200)
}

// request15 原核准来源与名额先准备齐全，再由建单入口采用指定版本。
func (c storeRoute15) request15(t *testing.T, a *transferEnv, target object) object {
	t.Helper()
	q := c.source(t, a, target)
	if c.axis != "SECONDMENT" {
		share, amount := "share1", "1"
		if c.axis == "PART_TIME" {
			share, amount = "extra", "0.25"
		}
		a.policy(t, "APPROVAL", target["occupancy"].(string), object{"bookId": fmt.Sprint(a.book.ID), "company": target["company"], "store": target["store"],
			"sourceKey": q["sourceKey"], "sourceVersion": "1", "segmentNo": target["segmentNo"], "arrivalDate": q["effectiveOn"],
			"quota": target["quota"], "unit": "unit-" + target["store"].(string), "share": share, "amount": amount, "reserve": true})
	}
	return q
}

// register 用实际人员键形成受理，只有跨店登记需要第二个组织。
func (c storeRoute15) register(t *testing.T, a *transferEnv) (object, *ent.HcmPerDocket) {
	t.Helper()
	draft := c.draft(t, a)
	return c.registerDraft15(t, a, draft)
}

// registerDraft15 正式来源与旧来源共用实际人员登记，不改原单或冻结依据。
func (c storeRoute15) registerDraft15(t *testing.T, a *transferEnv, draft object) (object, *ent.HcmPerDocket) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	person := db.HcmPerPerson.Query().OnlyX(ctx)
	d := docket0015(t, a.approvalEnv, c.form(), person.PersonKey)
	if !c.same {
		d = db.HcmPerDocket.UpdateOneID(d.ID).SetOtherOrgID(4002).AddVersion(1).SaveX(ctx)
	}
	return draft, d
}

// assertSteps15 同时核对冻结步数、原节点、真实任务的办理人和只生成一份执行。
func (a *transferEnv) assertSteps15(t *testing.T, id int64, actions []string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.GetX(ctx, id)
	var snap struct {
		Rule  flow.Rule  // 本单实际步骤。
		Basis flow.Basis // 本修订受理依据。
	}
	ensure(t, json.Unmarshal(r.Snapshot, &snap))
	tasks := db.HcmTask.Query().Where(hcmtask.RevisionID(id), hcmtask.State("APPROVED")).Order(ent.Asc(hcmtask.FieldStepNo)).AllX(ctx)
	if r.ApprovalState != "APPROVED" || len(snap.Rule.Nodes) != len(actions) || len(tasks) != len(actions) || int(snap.Basis.Steps) != len(actions) ||
		db.HcmExecution.Query().Where(hcmexecution.RevisionID(id)).CountX(ctx) != 1 {
		t.Fatal("冻结步骤、任务或执行数量不符")
	}
	// 真实办理人绑定到每个节点，不只看最终状态。
	for i, name := range actions {
		v := tasks[i]
		if int(v.StepNo) != i+1 || v.NodeCode != name || snap.Rule.Nodes[i].Action != name || v.HandledBy == nil || float64(*v.HandledBy) != a.account {
			t.Fatal("节点或办理人不符", name)
		}
	}
}

// finish 接收完成后必须仍待终审，同店直接终审。重试不能多生一份执行。
func (c storeRoute15) finish(t *testing.T, a *transferEnv, row object, id int64) {
	t.Helper()
	actions := []string{"approve"}
	if !c.same {
		actions = []string{"receive", "approve"}
		row = approvalConfirm(t, a.checker, approvalAction(row, "APPROVE"))
		if row["state"] != "PENDING" || a.db.Client.HcmExecution.Query().Where(hcmexecution.RevisionID(id)).ExistX(viewer.NewSystemViewerContext(t.Context())) {
			t.Fatal("接收步骤直接终审")
		}
	}
	q := approvalAction(row, "APPROVE")
	// 最后一步单独提交并用相同请求号重放。
	if approvalConfirm(t, a.checker, q)["state"] != "APPROVED" {
		t.Fatal("终审未通过")
	}
	a.checker.call(t, approvalPath+"change", q, 200)
	a.assertSteps15(t, id, actions)
}

// TestPER0015ActualSteps 五种真实批准，发布用同一套配置核准与受理步骤。
func TestPER0015ActualSteps(t *testing.T) {
	for name, c := range map[string]storeRoute15{"跨店调动": {"TRANSFER", false}, "同店换岗": {"TRANSFER", true}, "别店兼岗": {"PART_TIME", false},
		"同店兼岗": {"PART_TIME", true}, "临时支援": {"SECONDMENT", false}} {
		t.Run(name, func(t *testing.T) {
			a := routeTeam15(t)
			a.routeGrants15(t, c.form())
			a.publish11(t, a.routeConfig11(t, c.form(), routeSteps11("m2")), 0)
			draft, d := c.register(t, a)
			out := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
			c.finish(t, a, out, d.RevisionID)
		})
	}
}

// TestPER0015SameSource 同店换岗或兼岗仍须由独立来源提供目标岗位与份额。
func TestPER0015SameSource(t *testing.T) {
	for _, axis := range []string{"TRANSFER", "PART_TIME"} {
		t.Run(axis, func(t *testing.T) {
			a := routeTeam15(t)
			c := storeRoute15{axis, true}
			a.transferGrant(t, a.userID, c.form(), "a")
			if row := c.draft(t, a); row["state"] != "DRAFT" || row["handoverOnly"] == true {
				t.Fatal("同店合格岗位未形成可送审原件")
			}
		})
	}
}

// TestPER0015ReceiveRequired 跨店单不能套用只含终审的规则，应提示缺少接收店确认且不产生任务。
func TestPER0015ReceiveRequired(t *testing.T) {
	a := routeTeam15(t)
	a.routeGrants15(t, "transfer")
	a.publish11(t, a.routeConfig11(t, "transfer", routeSteps11("")), 0)
	draft, d := (storeRoute15{"TRANSFER", false}).register(t, a)
	out := a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	if out["reason"] != "PER_CONFLICT" || out["message"] != "跨店办理缺少接收店确认，请重新发布审批规则。" ||
		a.db.Client.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).ExistX(viewer.NewSystemViewerContext(t.Context())) {
		t.Fatal("缺接收步骤仍然派发或未提示缺少接收确认", out["reason"], out["message"])
	}
}

// TestPER0015PublishShape 旧发布入口同样不接受入职、离职、其他异动、更正或历史的两级审批。
func TestPER0015PublishShape(t *testing.T) {
	a := legacyFixture18(t)
	for _, path := range []string{"exits", "resolutions", "terms", "imports/history", "approvals"} {
		q := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
		r := q["change"].(object)["rule"].(object)
		r["nodes"] = append(r["nodes"].([]object), object{"mode": "PERSON", "personKey": "m2"})
		if out := a.call(t, "enterprise-personnel/"+path+"/publish", q, 400); out["reason"] != "PER_INVALID" {
			t.Fatal("不允许配置的第二步未明确拒绝")
		}
	}
}
