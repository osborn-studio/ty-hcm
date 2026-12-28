// 正式发单的退撤换稿不能依赖旧附件。新稿须独立查重和逐件重核。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPER0037RevisedEntry 联合验收本人声明、代录更正、同名冻结、重新送批和独立批准。
func TestPER0037RevisedEntry(t *testing.T) {
	for _, action := range []string{"WITHDRAW", "RETURN"} {
		t.Run(action+"/PROXY", func(t *testing.T) {
			x, v, _ := finalProxySaveFlow0036(t)
			v.verifyAllEntries37(t)
			v.readDraft0037(t)
			next := reviseIssued37(t, x, v, action)
			v.finalSave0036(t, x, map[string]string{"phone": "+8613912345678"}, true)
			approveRevised37(t, x, v, next)
		})
		// 本人没有改材料时沿用原声明，仍要重核全部项目。
		t.Run(action+"/SELF", func(t *testing.T) {
			x := startFormal0037(t)
			v := x.fillFormal0037(t, formalApplicant0037{})
			next := reviseIssued37(t, x, v, action)
			approveRevised37(t, x, v, next)
		})
	}
}

// TestPER0037RevisedSelfEdit 经办点名退补，本人只改电话并重新签署。
func TestPER0037RevisedSelfEdit(t *testing.T) {
	for _, action := range []string{"WITHDRAW", "RETURN"} {
		t.Run(action, func(t *testing.T) {
			x := startFormal0037(t)
			x.prepareApplicant0037(t, formalApplicant0037{})
			v, self := x.selfOpen0035(t, x.register0037(t))
			x.selfBegin0037(t, v, self, v.selfRead0037(t, self))
			v.selfPhoto0037(t, self, "ID_BOTH")
			v.selfPhoto0037(t, self, "BANK_CARD")
			v.selfDeclare0037(t, self, v.selfRead0037(t, self))
			// 完成原稿核验并送审，换稿后才开放定向补交。
			v.refresh0037(t)
			v.verifyAllEntries37(t)
			v.readDraft0037(t)
			next := reviseIssued37(t, x, v, action)
			revisePhone37(t, v, self)
			approveRevised37(t, x, v, next)
		})
	}
}

// revisePhone37 旧稿核验不产生新稿结论，员工暂存后须再次声明。
func revisePhone37(t *testing.T, v *intake0035, self *fixture) {
	t.Helper()
	q := object{"caseId": fmt.Sprint(v.d.CaseID), "purpose": "VERIFY"}
	v.checker.call(t, verifyPath+"read", q, 403)
	page := v.reader.call(t, verifyPath+"read", q, 200)
	req := itemRequest36(page["target"].(object), "phone", v.reviewGeneration36(t, "phone"))
	delete(req, "pass")
	delete(req, "verified")
	req["explanation"] = "请重新核对联系电话"
	v.reader.call(t, verifyPath+"item/verify", req, 200)
	// 退补时原件不再供核验，等本人重签后再重查。
	v.reader.call(t, verifyPath+"read", q, 403)
	v.refresh0037(t)
	v.selfSave0037(t, self, map[string]string{"phone": "+8613912345678"})
	v.selfDeclare0037(t, self, v.selfRead0037(t, self))
}

// reviseIssued37 新修订保留原登记，同时为本稿独立冻结查重依据。
func reviseIssued37(t *testing.T, x *formal0037, v *intake0035, action string) object {
	t.Helper()
	old := nameSetEvidence0037(x, v.d)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	q, who := approvalAction(sent, action), v.reader
	if action == "RETURN" {
		v.approvalPhoto0036(t, sent)
		q["reason"], who = "请重新核对联系电话", v.checker
	}
	next := approvalConfirm(t, who, q)
	v.refresh0037(t)
	require.NotEqual(t, old.RevisionID, v.d.RevisionID)
	require.NotEqual(t, old.ID, nameSetEvidence0037(x, v.d).ID)
	confirmRevisedNames28(t, v)
	return next
}

// approveRevised37 原批准和核验凭据不得转用，新审批仍须从独立待办查看。
func approveRevised37(t *testing.T, x *formal0037, v *intake0035, next object) {
	t.Helper()
	v.reader.call(t, approvalPath+"preview", approvalAction(next, "SUBMIT"), 409)
	q := object{"caseId": fmt.Sprint(v.d.CaseID), "purpose": "VERIFY"}
	page := v.reader.call(t, verifyPath+"read", q, 200)
	verifyPage36(t, v.reader, page)
	v.refresh0037(t)
	require.Equal(t, "VERIFY", v.d.Stage)
	sent := approvalConfirm(t, v.reader, approvalAction(next, "SUBMIT"))
	v.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 400)
	approvePage36(t, x, taskEntry36(t, v.checker, "pending"))
	v.refresh0037(t)
	require.Equal(t, "ARRIVAL", v.d.Stage)
}
