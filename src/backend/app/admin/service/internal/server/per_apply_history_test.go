// 历史原件按已批准内容逐项比对，独立复核通过前不能采用。
package server_test

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// applyHistory 制造与原批准依据完全一致的历史资料。
func applyHistory(t *testing.T, m *matchEnv, change string, offset int) object {
	t.Helper()
	day := time.Now().UTC().AddDate(0, 0, offset).Format(time.DateOnly)
	raw := []byte("来源键,来源版本,人员号,雇佣号,原批准依据,开始日,变更类型\nold-a,1,0007,J1,proof-old-a," + day + ",调动")
	options := perfile.Options{Format: "csv", Tab: "历史", Mode: "CREATE", First: day, Last: day}
	rows, err := options.Check(raw)
	ensure(t, err)
	sum := perfile.Bundle("staff", rows)[0].Digest
	// 审批资料由核准来源装载，不能从浏览器上送签认。
	m.policy(t, "APPROVAL", "old-a", object{"bookId": fmt.Sprint(m.book.ID), "store": "S1", "company": "co1", "source": "staff", "historyDigest": sum})
	q := importBody(append(raw, change...), "csv")
	q["tab"], q["first"], q["last"] = "历史", day, day
	return applyUpload(t, m, q)
}

// TestPERImportApplyHistoryProof 原批准编号存在但已改写业务内容时不得采用。
func TestPERImportApplyHistoryProof(t *testing.T) {
	m := applyTab(t, "历史")
	q := applyHistory(t, m, "补录", -1)
	m.reader.call(t, importPath+"confirm", applyRequest(q), 409)
	if m.db.Client.HcmCase.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("未核准的历史记录")
	}
}

// TestPERImportApplyHistoryScope 原批准不能扩大经办人可处理的业务日期。
func TestPERImportApplyHistoryScope(t *testing.T) {
	a := approvalChecker(t, applyTab(t, "历史"))
	a.onlyHistoryApproval(t)
	a.call(t, importPath+"history/publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	q := applyHistory(t, a.matchEnv, "", -20)
	a.reader.call(t, importPath+"confirm", applyRequest(q), 200)
	g := findGroup(t, applyGroups(t, a.reader, q), "ACCEPTED")
	g["revisionNo"], g["version"] = "1", "1"
	a.reader.call(t, approvalPath+"preview", approvalAction(g, "SUBMIT"), 403)
}

// TestPERImportApplyHistory 独立审批不能由同人代办，不得重新创建当前雇佣。
func TestPERImportApplyHistory(t *testing.T) {
	a := approvalChecker(t, applyTab(t, "历史"))
	a.call(t, importPath+"history/publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	q := applyHistory(t, a.matchEnv, "", -1)
	a.reader.call(t, importPath+"confirm", applyRequest(q), 200)
	g := findGroup(t, applyGroups(t, a.reader, q), "ACCEPTED")
	draft := object{"caseId": g["caseId"], "revisionNo": "1", "version": "1"}
	// 仅持通用入职权限的候选人不能审批历史。改授历史权限后再实际送审。
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	a.onlyHistoryApproval(t)
	pending := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	// 原经办人不能审批本人的历史采用申请。
	approve := approvalAction(pending, "APPROVE")
	a.reader.call(t, approvalPath+"preview", approve, 403)
	approved := approvalConfirm(t, a.checker, approve)
	if approved["state"] != "APPROVED" {
		t.Fatal("复核未通过")
	}
	a.checkHistoryOnly(t, q)
}

// onlyHistoryApproval 用独立历史权限替换审批人的入职权限。
func (a *approvalEnv) onlyHistoryApproval(t *testing.T) {
	t.Helper()
	perDirect(t, a.fixture, a.account, "history_approve")
	revokePolicy11(t, a, a.grant)
}

// checkHistoryOnly 采用历史凭据不应触发新雇佣或入职执行。
func (a *approvalEnv) checkHistoryOnly(t *testing.T, q object) {
	t.Helper()
	_ = findGroup(t, applyGroups(t, a.reader, q), "APPLIED")
	ctx := viewer.NewSystemViewerContext(t.Context())
	if a.db.Client.HcmPerEmployment.Query().CountX(ctx) != 0 || a.db.Client.HcmExecution.Query().CountX(ctx) != 0 {
		t.Fatal("历史资料错误进入入职执行")
	}
}
