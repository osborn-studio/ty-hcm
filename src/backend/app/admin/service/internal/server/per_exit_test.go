// 离职按真实账套业务日办理，另一份雇佣不参与变更。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	// 从合成事实回读正式雇佣。
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

const exitPath = "enterprise-personnel/exits/"

// exitItems 独立授权，不复用普通异动入口。
func exitItems(items []object) []object {
	return addExitItems(termItems(items))
}

// addExitItems 追加独立的离职发起和审批。
func addExitItems(items []object) []object {
	for _, a := range items {
		action := map[string]string{"promote": "exit", "term_approve": "exit_approve"}[fmt.Sprint(a["action"])]
		if action != "" {
			items = append(items, object{"action": action, "id": "per." + action, "objects": a["objects"], "name": "离职" + action, "resource": "personnel", "profile": a["profile"]})
		}
	}
	return items
}

// exitSetup 离职最后一日为昨天，首个不在册日为今天。
func exitSetup(t *testing.T) *termEnv {
	t.Helper()
	a := setupTermCatalog(t, exitItems)
	perDirect(t, a.fixture, a.userID, "exit")
	perDirect(t, a.fixture, a.account, "exit_approve")
	a.allowPeriod(t, "", "")
	return a
}

// exitSource 受控来源明确给出结算与未结项目。
func (a *termEnv) exitSource(t *testing.T, items []object) object {
	t.Helper()
	return a.exitSourceFor(t, items, "co1")
}

// exitSourceFor 同一名员工两份工作的离职依据分别由实际公司核准。
func (a *termEnv) exitSourceFor(t *testing.T, items []object, company string) object {
	t.Helper()
	last, key := a.day.AddDate(0, 0, -1).Format(time.DateOnly), "leave-"+rand.Text()
	spec := object{"bookId": fmt.Sprint(a.book.ID), "company": company, "employmentNo": a.job, "store": a.store, "axis": "EXIT",
		"effectiveOn": a.day.Format(time.DateOnly), "last": last, "value": "contract-end", "service": "PER_EXIT", "authority": "LOCAL", "owner": "hr", "items": items}
	a.policy(t, "APPROVAL", "exit-"+key, spec)
	return object{"objectId": "a", "sourceKey": key, "sourceVersion": "1", "requestId": rand.Text(), "lastDay": last}
}

// TestPERExitScope 审批人不能代发起离职，离职不能通过普通异动接口受理。
func TestPERExitScope(t *testing.T) {
	a := exitSetup(t)
	q := a.exitSource(t, exitList())
	if code := personnelHTTPCode(t, a.checker, exitPath+"create", q); code != 403 {
		t.Fatal("无离职发起资格应拒绝，实际", code)
	}
	delete(q, "lastDay")
	q["axis"], q["effectiveOn"] = "EXIT", a.day.Format(time.DateOnly)
	if code := termHTTP(t, a.reader, q); code != 400 {
		t.Fatal("普通入口误接收", code)
	}
}

// exitList 外部系统未接通，显式保留每个项目。
func exitList() []object {
	var rows []object
	for _, kind := range []string{"SCHEDULE", "LEAVE", "BALANCE", "EXPENSE", "DISPUTE", "SECONDMENT", "SETTLEMENT"} {
		rows = append(rows, object{"kind": kind, "item": "ref-" + kind, "period": "2026-12", "owner": "hr", "proof": "check-" + kind, "state": "PENDING"})
	}
	return rows
}

// exitApproved 双人确认，重复受理只产生一个申请。
func (a *termEnv) exitApproved(t *testing.T, q object) object {
	t.Helper()
	rule := approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"})
	a.call(t, exitPath+"publish", rule, 200)
	row := a.reader.call(t, exitPath+"create", q, 200)
	if row["caseId"] != a.reader.call(t, exitPath+"create", q, 200)["caseId"] {
		t.Fatal("重复离职草稿")
	}
	out := approvalConfirm(t, a.reader, approvalAction(row, "SUBMIT"))
	return approvalConfirm(t, a.checker, approvalAction(out, "APPROVE"))
}

// exitOther 同一自然人另有一份核准雇佣。
func (a *termEnv) exitOther(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	var spec object
	raw := db.HcmPerPolicy.Query().Where(hcmperpolicy.PolicyKeyHasPrefix("entry-")).OnlyX(ctx).Spec
	ensure(t, json.Unmarshal(raw, &spec))
	secondOrigin(t, a.approvalEnv, "co2")
	spec["company"], spec["sourceKey"], spec["payor"], spec["legal"] = "co2", "row-b", "co2", "co2"
	other := freeReady(t, a.approvalEnv, spec, "unit2")
	if approvalConfirm(t, a.reader, entryAction(other, "DISPATCH"))["execution"] != "APPLIED" {
		t.Fatal("第二份未生效")
	}
}

// TestPERExitTwoJobs 核对实际雇佣、历史名册和离职未结清单。
func TestPERExitTwoJobs(t *testing.T) {
	a := exitSetup(t)
	a.exitOther(t)
	out := a.exitApproved(t, a.exitSource(t, exitList()))
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if got["execution"] != "APPLIED" || got["assignmentLast"] != a.day.AddDate(0, 0, -1).Format(time.DateOnly) {
		t.Fatal("离职生效或日期不符合", got["execution"])
	}
	a.statusAt(t, -1, "PROBATION")
	checkTrialJob(t, a)
	// 目标关系和未接通的七项交接同一事务写入。
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmPerEmployment.Query().Where(hcmperemployment.EmploymentNo(a.job)).OnlyX(ctx)
	if row.ValidUntil == nil || !row.ValidUntil.Equal(a.day) || row.ExitRef == nil || db.HcmPerHandoff.Query().CountX(ctx) != 7 {
		t.Fatal("未按边界清退或漏交接")
	}
}
