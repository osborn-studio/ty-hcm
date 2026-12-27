// 同店换公司并变更工资单位，门店及两家公司均要独立核对调薪用途。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// companyPayItems48 通过批准的目录给调薪动作增加与调动相同的两个公司对象。
func companyPayItems48(items []object) []object {
	rows := moveCompanies15(groupItems47(items))
	var objects []object
	for _, r := range rows {
		if r["action"] == "transfer" {
			objects = r["objects"].([]object)
		}
	}
	for _, r := range rows {
		if r["action"] == "pay_change" || r["action"] == "pay_approve" {
			r["objects"] = objects
		}
	}
	return rows
}

// companySalary48 员工留在原店，目标雇主和工资单位一起变化。
func companySalary48(t *testing.T) (*salary47, *transferEnv, object) {
	t.Helper()
	return companyTeam48(t, companyPayItems48)
}

// companyTeam48 复用同一真实用户目录，只根据用例调整公司工资用途。
func companyTeam48(t *testing.T, catalog func([]object) []object) (*salary47, *transferEnv, object) {
	t.Helper()
	s := salaryCatalog47(t, catalog)
	a := &transferEnv{termEnv: s.termEnv}
	a.allowPeriod(t, "", "")
	a.companyRights15(t, true)
	a.transferGrant(t, a.userID, "transfer", "a")
	a.transferGrant(t, a.account, "transfer_approve", "a")
	a.transferGrant(t, a.userID, "pay_change", "org-co1")
	a.transferGrant(t, a.account, "pay_approve", "org-co1")
	perDirect(t, a.fixture, a.account, "pay_approve")
	// 执行人具备双公司调动权限，不能替代调薪审批人。
	id := a.db.Client.User.Query().Where(user.Username("approval_agent")).OnlyIDX(viewer.NewSystemViewerContext(t.Context()))
	for _, key := range []string{"a", "org-co1", "org-co2"} {
		a.transferGrant(t, id, "transfer_execute", key)
	}
	a.call(t, transferPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	seedMatrix12(t, a.approvalEnv, "co2")
	return s, a, a.companyInput48(t, s)
}

// companyInput48 核准一个同店接收岗位以及接收公司按小时计的工资组。
func (a *transferEnv) companyInput48(t *testing.T, s *salary47) object {
	t.Helper()
	c := storeRoute15{"TRANSFER", true}
	dest := c.target(t, a)
	for key, value := range a.destination("co2") {
		switch key {
		case "company", "legal", "payor", "staffNo", "status", "relation":
			dest[key] = value
		}
	}
	target := c.source(t, a, dest)
	a.localCompanyPost44(t, target, "co2")
	in := s.salaryInput47(t)
	in["kind"], in["targetKey"], in["targetVersion"], in["payPolicyKey"] = "TRANSFER", target["sourceKey"], target["sourceVersion"], s.companyPolicy48(t)
	return in
}

// companyPolicy48 将核准组合限定在接收公司和原店。
func (s *salary47) companyPolicy48(t *testing.T) string {
	t.Helper()
	spec := object{"group": "pay2", "payor": "co2", "unit": "HOUR", "currency": "CNY", "responsibilityVersion": 1}
	q := s.publication11(t, "APPROVAL", "PAYROLL", spec)
	spec["companyKey"] = "co2"
	raw, err := json.Marshal(spec)
	ensure(t, err)
	// 独立政策不覆盖原雇主仍有效的组合。
	q.Draft.Key, q.Draft.From, q.Draft.Spec = "company-hour", s.day.Format(time.DateOnly), raw
	s.publish11(t, q, 0)
	return q.Draft.Key
}

// companyDraft48 直接建单后补实际接收公司的号段及原主号。
func (a *transferEnv) companyDraft48(t *testing.T, q object) object {
	t.Helper()
	draft := a.reader.call(t, movePath44, q, 200)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := db.HcmPerDocket.Query().OnlyX(ctx)
	series0037(t, a.approvalEnv, db.HcmRevision.GetX(ctx, d.RevisionID), "co2")
	originalUse0033(t, a.termEnv)
	return draft
}

// TestPER0048CompanyWriter 目标公司只可调动却无调薪读写时不能建稿。
func TestPER0048CompanyWriter(t *testing.T) {
	_, a, q := companySalary48(t)
	a.reader.call(t, movePath44, q, 403)
	if a.db.Client.HcmPerDocket.Query().ExistX(viewer.NewSystemViewerContext(t.Context())) {
		t.Fatal("缺接收公司调薪资格仍已建单")
	}
}

// TestPER0048CompanySubmit 失去接收公司调薪权不能读回草稿或提交。
func TestPER0048CompanySubmit(t *testing.T) {
	_, a, q := companySalary48(t)
	g := a.transferGrant(t, a.userID, "pay_change", "org-co2")
	a.transferGrant(t, a.account, "pay_approve", "org-co2")
	draft := a.companyDraft48(t, q)
	rev := directRequest(t, a.fixture, a.userID, "REVOKE")
	rev["recordId"], rev["recordVersion"] = g["id"], g["version"]
	directCommit(t, a.fixture, rev)
	a.reader.call(t, payView47, object{"caseId": draft["caseId"], "requestId": rand.Text()}, 403)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 403)
}

// TestPER0048CompanyApproval 补齐接收方调薪批准资格后方可送审，撤回后看不到金额。
func TestPER0048CompanyApproval(t *testing.T) {
	_, a, q := companySalary48(t)
	a.transferGrant(t, a.userID, "pay_change", "org-co2")
	draft := a.companyDraft48(t, q)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	g := a.transferGrant(t, a.account, "pay_approve", "org-co2")
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	view := object{"caseId": sent["caseId"], "requestId": rand.Text()}
	if a.checker.call(t, payView47, view, 200)["afterUnit"] != "HOUR" {
		t.Fatal("缺少接收单位")
	}
	// 撤权后旧请求也须重新授权。
	revokePolicy11(t, a.approvalEnv, g)
	a.checker.call(t, payView47, view, 403)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 403)
}

// TestPER0048CompanyExecution 调动权保留，撤销原批准人目标公司工资阅读权仍须阻止生效。
func TestPER0048CompanyExecution(t *testing.T) {
	s, a, q := companySalary48(t)
	a.transferGrant(t, a.userID, "pay_change", "org-co2")
	g := a.transferGrant(t, a.account, "pay_approve", "org-co2")
	draft := a.companyDraft48(t, q)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	preview := pendingAction(t, s.officer, entryAction(ready, "DISPATCH"))
	// 旧预览和重新预览都不得进入执行事务。
	revokePolicy11(t, a.approvalEnv, g)
	s.officer.call(t, approvalPath+"change", preview, 409)
	s.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	blocked := approvalConfirm(t, s.officer, entryAction(ready, "BLOCK"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if blocked["issue"] != "PER_DEPENDENCY" || db.HcmPerPay.Query().OnlyX(ctx).ValidUntil != nil || db.HcmPerEmployment.Query().OnlyX(ctx).ValidUntil != nil {
		t.Fatal("失权后调入已切段")
	}
}

// TestPER0048CompanyRead 两家公司与门店都允许填写，但缺工资读取用途仍不得办理。
func TestPER0048CompanyRead(t *testing.T) {
	_, a, q := companyTeam48(t, func(items []object) []object {
		rows := companyPayItems48(items)
		for _, r := range rows {
			if r["action"] == "pay_change" {
				r["profile"].(object)["fields"].(object)["salary"] = []string{"write"}
			}
		}
		return rows
	})
	a.transferGrant(t, a.userID, "pay_change", "org-co2")
	a.reader.call(t, movePath44, q, 403)
}
