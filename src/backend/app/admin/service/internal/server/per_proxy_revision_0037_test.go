// 正式发单的退撤换稿不能依赖旧附件。新稿须独立查重，未变的核验保留原签署事实。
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
			before := v.reviewedPage37(t)
			next := reviseIssued37(t, x, v, action)
			v.finalSave0036(t, x, map[string]string{"phone": "+8613912345678"}, true)
			recheckPhone37(t, v, before, next)
			approveRevised37(t, x, v, next)
		})
		// 本人没有改材料时沿用原声明，保留已核项目。
		t.Run(action+"/SELF", func(t *testing.T) {
			x := startFormal0037(t)
			v := x.fillFormal0037(t, formalApplicant0037{})
			next := reviseIssued37(t, x, v, action)
			require.Contains(t, v.reviewedPage37(t)["actions"], "SUBMIT")
			approveRevised37(t, x, v, next)
		})
	}
}

// TestPER0037RevisedSelfEdit 经办点名退补，本人只改电话并重新签署。
func TestPER0037RevisedSelfEdit(t *testing.T) {
	for _, action := range []string{"WITHDRAW", "RETURN"} {
		t.Run(action, func(t *testing.T) {
			x := startFormal0037(t)
			v, self := reviewedSelf37(t, x)
			before := v.reviewedPage37(t)
			next := reviseIssued37(t, x, v, action)
			revisePhone37(t, v, self)
			recheckPhone37(t, v, before, next)
			approveRevised37(t, x, v, next)
		})
	}
}

// revisePhone37 换稿后仍允许点名补交，员工暂存后须再次声明。
func revisePhone37(t *testing.T, v *intake0035, self *fixture) {
	t.Helper()
	q := object{"caseId": fmt.Sprint(v.d.CaseID), "purpose": "VERIFY"}
	v.checker.call(t, verifyPath+"read", q, 403)
	page := v.reader.call(t, verifyPath+"read", q, 200)
	phone := readingItem36(t, page, "phone")
	require.Equal(t, true, phone["canReturn"])
	// 同一张单未指定核验用途时仅能回读结果。
	status := v.reader.call(t, verifyPath+"read", object{"caseId": q["caseId"]}, 200)
	require.NotContains(t, readingItem36(t, status, "phone"), "canReturn")
	req := itemRequest36(page["target"].(object), "phone", int32(phone["generation"].(float64)))
	delete(req, "pass")
	delete(req, "verified")
	req["explanation"] = "请重新核对联系电话"
	v.reader.call(t, verifyPath+"item/verify", req, 200)
	// 退补时原件不再供核验，等本人重签后再重查。
	v.reader.call(t, verifyPath+"read", q, 403)
	require.Equal(t, []any{"phone"}, v.selfRead0037(t, self)["allowed"])
	v.selfSave0037(t, self, map[string]string{"phone": "+8613912345678"})
	v.selfDeclare0037(t, self, v.selfRead0037(t, self))
}

// reviseIssued37 新修订保留原登记，同时为本稿独立冻结查重依据。
func reviseIssued37(t *testing.T, x *formal0037, v *intake0035, action string) object {
	t.Helper()
	before := v.reviewedPage37(t)
	require.NotContains(t, readingItem36(t, before, "phone"), "canReturn")
	old := nameSetEvidence0037(x, v.d)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	q, who := approvalAction(sent, action), v.reader
	if action == "RETURN" {
		v.approvalPhoto0036(t, sent)
		q["reason"], who = "请重新核对联系电话", v.checker
	}
	// 审批决定只切换修订，查重仍按新稿重新冻结。
	next := approvalConfirm(t, who, q)
	v.refresh0037(t)
	require.NotEqual(t, old.RevisionID, v.d.RevisionID)
	require.NotEqual(t, old.ID, nameSetEvidence0037(x, v.d).ID)
	confirmRevisedNames28(t, v)
	if v.d.FillMode == "SELF" || action == "WITHDRAW" {
		sameReviews37(t, before, v.reviewedPage37(t), "")
	}
	return next
}

// recheckPhone37 只改电话后应由经办人单独补核，本人声明和审批重读不能代替核验。
func recheckPhone37(t *testing.T, v *intake0035, before, next object) {
	t.Helper()
	v.reader.call(t, approvalPath+"preview", approvalAction(next, "SUBMIT"), 409)
	page := v.reviewedPage37(t)
	sameReviews37(t, before, page, "phone")
	phone := readingItem36(t, page, "phone")
	// 代录稿仅能由经办自行修改，本人稿待核项仍可退补。
	if v.d.FillMode == "SELF" {
		require.Equal(t, true, phone["canReturn"])
	} else {
		require.NotContains(t, phone, "canReturn")
	}
	req := itemRequest36(page["target"].(object), "phone", int32(phone["generation"].(float64)))
	req["explanation"] = "已与本人重新核实联系电话"
	v.reader.call(t, verifyPath+"item/verify", req, 200)
	v.refresh0037(t)
	require.Equal(t, "VERIFY", v.d.Stage)
	require.NotContains(t, readingItem36(t, v.reviewedPage37(t), "phone"), "canReturn")
}

// approveRevised37 新审批必须独立查看当前修订的原件。
func approveRevised37(t *testing.T, x *formal0037, v *intake0035, next object) {
	t.Helper()
	sent := approvalConfirm(t, v.reader, approvalAction(next, "SUBMIT"))
	v.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 400)
	approvePage36(t, x, taskEntry36(t, v.checker, "pending"))
	v.refresh0037(t)
	require.Equal(t, "ARRIVAL", v.d.Stage)
}

// reviewedSelf37 保留本人会话以验证审批退撤后的定向补交和重新确认。
func reviewedSelf37(t *testing.T, x *formal0037) (*intake0035, *fixture) {
	t.Helper()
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
	return v, self
}
