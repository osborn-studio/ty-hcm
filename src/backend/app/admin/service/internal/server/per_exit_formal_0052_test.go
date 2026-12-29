// 从空企业正式建档到离职变更，全程关闭旧发布和旧建单。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/server"
)

// formalExit52 新人和上级均有正式工作，所有断言都限定本次申请。
type formalExit52 struct {
	*formal0037
	job   *ent.HcmPerEmployment // 到岗才产生的雇佣。
	last  time.Time             // 当前核准的最后工作日。
	ready object                // 离职终审回执。
}

// formalExitCatalog52 入职权限已由第 5 批配置，只追加离职动作，避免重发同名目录项。
func formalExitCatalog52(items []object) []object {
	base := object{"id": "per.entry", "objects": items[0]["objects"], "profile": object{"fields": object{}}}
	for _, row := range exitCatalog53([]object{base}) {
		if strings.Contains(fmt.Sprint(row["action"]), "exit") {
			items = append(items, row)
		}
	}
	return items
}

// newFormalExit52 先办完新人正式执行，再双人发布离职审批规则。
func newFormalExit52(t *testing.T, applicant formalApplicant0037) *formalExit52 {
	t.Helper()
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	return x.prepareExit52(t, x.employ0037(t, applicant))
}

// prepareExit52 授予离职动作并发布规则，同一企业的另一份工作沿用已发布的规则。
func (x *formal0037) prepareExit52(t *testing.T, job *ent.HcmPerEmployment) *formalExit52 {
	t.Helper()
	a := &formalExit52{formal0037: x, job: job, last: job.ValidFrom.AddDate(0, 0, 1)}
	for _, act := range []string{"exit", "reschedule_exit", "cancel_exit"} {
		a.grant52(t, x.maker.User.UserID, act)
	}
	a.grant52(t, x.account, "exit_approve")
	a.publishExit52(t)
	return a
}

// grant52 授权有效期包含原截止与拟延长的截止，禁止事后手改授权行。
func (a *formalExit52) grant52(t *testing.T, id any, act string) {
	t.Helper()
	q := directRequest(t, a.fixture, id, "GRANT")
	q["itemId"] = "per." + act
	q["until"] = time.Now().UTC().AddDate(0, 0, 10).Format(time.RFC3339)
	q["dateTo"] = a.last.AddDate(0, 0, 8).Format(time.DateOnly)
	// 离职办理和终审是独立管理资格，按正式切换后的口径另给独立批准件。
	grantDocument(t, directApproval(t, a.fixture, q))
	directCommit(t, a.fixture, q)
}

// publishExit52 沿用正式单步配置原件，按相同企业门店发布第一家公司的独立离职流程。
func (a *formalExit52) publishExit52(t *testing.T) {
	t.Helper()
	a.publishExitRule52(t, "co1")
}

// publishExitRule52 每个雇主各有按规则键区分的离职流程，另一家公司不能借用第一家的规则。
func (x *formal0037) publishExitRule52(t *testing.T, company string) {
	t.Helper()
	v := routeDraft11(t, x.approvalEnv, object{"mode": "PERSON", "personKey": "m2"})
	var spec object
	ensure(t, json.Unmarshal(v.Draft.Spec, &spec))
	spec["formKey"], spec["basis"], spec["companyKey"] = "exit", "exit-proof", company
	raw, err := json.Marshal(spec)
	ensure(t, err)
	// 规则键由表单、雇主和门店决定，与正式发布一致。
	source, err := json.Marshal([]string{company, "4001"})
	ensure(t, err)
	v.Draft.Key = fmt.Sprintf("PER-EXIT-%x", sha256.Sum256(source))[:len("PER-EXIT-")+48]
	v.Draft.From, v.Draft.Proof, v.Draft.Spec = x.day, "exit-approved", raw
	x.confirmDraft11(t, x.maker, x.checkerHR, v)
	// 复用空库建档时的企业密钥。
	for _, f := range []*fixture{x.reader, x.checker} {
		f.http = server.NewPersonnelHTTP(f.platform, f.db.Client, x.keys)
	}
}

// issue52 由工作号与版本发起，不能预先写入离职、审批或投递。
func (a *formalExit52) issue52(t *testing.T) {
	t.Helper()
	a.approved52(t, a.sent52(t))
}

// sent52 发起并送审，返回待终审的回执。
func (a *formalExit52) sent52(t *testing.T) object {
	t.Helper()
	return approvalConfirm(t, a.reader, approvalAction(a.draft52(t), "SUBMIT"))
}

// draft52 只发起离职草稿，供列表读取或继续送审。
func (a *formalExit52) draft52(t *testing.T) object {
	t.Helper()
	q := object{"requestId": rand.Text(), "objectId": "a", "employmentNo": a.job.EmploymentNo,
		"expectedVersion": fmt.Sprint(a.job.Version), "lastDay": a.last.Format(time.DateOnly), "reason": "CONTRACT_END", "explanation": "合成到期说明"}
	return a.reader.call(t, issuePath50, q, 200)
}

// approved52 独立终审批准，停权意图只能由这次批准登记。
func (a *formalExit52) approved52(t *testing.T, sent object) {
	t.Helper()
	a.ready = approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
}

// TestPER0052FormalReschedule 原意图在改期批准前有效，换代后无提前退额。
func TestPER0052FormalReschedule(t *testing.T) {
	a := newFormalExit52(t, formalApplicant0037{})
	a.issue52(t)
	db, ctx := a.db.Client, a.ctx
	first := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	next := a.last.AddDate(0, 0, 1)
	q := entryAction(a.ready, "RESCHEDULE_EXIT")
	q["exitChange"], q["reason"] = object{"lastDay": next.Format(time.DateOnly)}, "调整最后工作日"
	sent := approvalConfirm(t, a.reader, q)
	if !db.HcmPerExitCurrent.GetX(ctx, first.ID).LastDay.Equal(a.last) {
		t.Fatal("未批准已改期")
	}
	// 重放终审不应生成新代。
	end := approvalAction(sent, "APPROVE")
	approvalConfirm(t, a.checker, end)
	a.checker.call(t, approvalPath+"change", end, 200)
	a.rescheduled52(t, first, next)
}

// rescheduled52 精确核对原、新停权件和该段唯一实际占用。
func (a *formalExit52) rescheduled52(t *testing.T, first *ent.HcmPerExitCurrent, next time.Time) {
	t.Helper()
	db, ctx := a.db.Client, a.ctx
	cut := db.HcmPerExitCurrent.Query().OnlyX(ctx)
	if cut.ID != first.ID || cut.EmploymentID != a.job.ID || !cut.LastDay.Equal(next) || cut.CutoffEpoch != first.CutoffEpoch+1 {
		t.Fatal("未按原工作生效新截止")
	}
	original := db.HcmPerDelivery.Query().Where(d.InstructionKey(*first.CutKey)).OnlyX(ctx)
	current := db.HcmPerDelivery.Query().Where(d.InstructionKey(*cut.CutKey)).OnlyX(ctx)
	seat := db.HcmPerSeat.Query().Where(s.RevisionID(a.job.RevisionID)).OnlyX(ctx)
	if original.State != "CANCELLED" || current.State != "PENDING" || db.HcmPerDelivery.Query().Where(d.Kind("EXIT_CUT")).CountX(ctx) != 2 || seat.State != "USED" || seat.ValidUntil != nil {
		t.Fatal("旧件仍有效、重复改期或提前退额")
	}
}
