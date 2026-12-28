// 已签发工资片引用原待遇行后，月中调薪须保留原行和原期间，只用 replaced_by 另立当前行。
package server_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperslice"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersliceproof"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/pkg/entgo/viewer"
)

// sliceRaiseItems 在调薪目录上补名册计薪列，并加工资签发和下载两项文件动作。
func sliceRaiseItems(items []object) []object {
	return sliceFileItems47(rosterPayrollFields47(payItems47(items)))
}

// rosterPayrollFields47 工资预览须读取名册中的计薪列，沿用旧工资目录的扩展。
func rosterPayrollFields47(items []object) []object {
	for _, item := range items {
		if item["id"] != "per.roster" {
			continue
		}
		fields := item["profile"].(object)["fields"].(object)
		for _, key := range []string{"kind", "worksite", "orgId", "orgVersion", "share", "fte", "payor", "currency", "bookId"} {
			fields[key] = []string{"read"}
		}
	}
	return items
}

// sliceFileItems47 追加无流程的工资文件动作，写动作用于签发、读动作用于下载。
func sliceFileItems47(items []object) []object {
	for _, action := range []string{"payroll_issue", "payroll_download"} {
		access := "write"
		if action == "payroll_download" {
			access = "read"
		}
		profile := object{"fields": object{"file": []string{access}}, "states": []string{"STATELESS"}}
		items = append(items, object{"id": "per." + action, "resource": "personnel", "action": action, "name": "工资文件" + action, "objects": items[0]["objects"], "profile": profile})
	}
	return items
}

// TestPER0047SignedSliceRaise 签发全月工资片后月中调薪：原片仍指原行，当前行另立，重复提交只成一次。
func TestPER0047SignedSliceRaise(t *testing.T) {
	s := signedSetup47(t)
	old := s.old
	// 调薪仍走真实建单、送审、批准和执行。
	draft, q := s.raiseInput47(t)
	s.grant = perDirect(t, s.fixture, s.account, "pay_approve")
	sent := approvalConfirm(t, s.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, s.checker, approvalAction(sent, "APPROVE"))
	s.confirmMove44(t, s.officer, ready)
	// 重放原请求只沿用原单，不再落第二笔待遇。
	again := s.reader.call(t, movePath44, q, 200)
	if again["caseId"] != draft["caseId"] || s.payCount47(old) != 2 {
		t.Fatal("重复提交产生了新单或新待遇")
	}
	cur := s.signedPay47(t, old)
	s.nextIssue47(t, cur)
}

// signedSetup47 建立正式与调薪夹具，签发当月全月工资片并登记签发引用。
func signedSetup47(t *testing.T) *salary47 {
	t.Helper()
	s := salaryBase47(t, sliceRaiseItems)
	s.grantFiles47(t)
	s.seed47(t)
	s.workUse47(t, s.old)
	s.issueMonth47(t, s.day.Format("2006-01"))
	s.adoptSlices47(t, s.old)
	return s
}

// grantFiles47 由审批人持有完整名册签发资格，避免与经办人已有名册直授重叠。
func (s *salary47) grantFiles47(t *testing.T) {
	t.Helper()
	a := s.approvalEnv
	q := directRequest(t, a.fixture, a.account, "GRANT")
	q["itemId"] = "per.roster"
	days := payrollRosterDays(t, a.book.TimeZone)
	q["dateFrom"], q["dateTo"] = days.first, days.last
	// 正式企业清点后新授权须有受控批准件，不能只凭经办人自填来源。
	grantDocument(t, directApproval(t, a.fixture, q))
	directCommit(t, a.fixture, q)
	for _, action := range []string{"payroll_issue", "payroll_download"} {
		g := directRequest(t, a.fixture, a.account, "GRANT")
		g["itemId"] = "per." + action
		g["dateFrom"], g["dateTo"] = days.first, days.last
		grantDocument(t, directApproval(t, a.fixture, g))
		directCommit(t, a.fixture, g)
	}
}

// raiseInput47 只读地取出调薪输入，供重复提交核对同一原单。
func (s *salary47) raiseInput47(t *testing.T) (object, object) {
	t.Helper()
	q := s.salaryInput47(t)
	return s.reader.call(t, movePath44, q, 200), q
}

// payCount47 该雇佣的全部待遇行数。
func (s *salary47) payCount47(pay *ent.HcmPerPay) int {
	ctx := viewer.NewSystemViewerContext(context.Background())
	return s.db.Client.HcmPerPay.Query().Where(hcmperpay.EmploymentID(pay.EmploymentID)).CountX(ctx)
}

// signedPay47 原片引用的待遇行保持开放期间并退出当前版本，新行按生效日接续。
func (s *salary47) signedPay47(t *testing.T, before *ent.HcmPerPay) *ent.HcmPerPay {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := db.HcmPerPay.GetX(ctx, before.ID)
	if old.ValidUntil != nil {
		t.Fatal("已签发工资片引用的原待遇被改期", old.ValidUntil)
	}
	cur := db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(old.EmploymentID), hcmperpay.ValidUntilIsNil(), hcmperpay.ReplacedByIsNil()).OnlyX(ctx)
	// 原行只按本次修订退出当前版本，不再被裁掉已签发期间。
	if old.ReplacedBy == nil || *old.ReplacedBy != cur.RevisionID {
		t.Fatal("原待遇未按修订退出当前版本")
	}
	if cur.ID == old.ID || !cur.ValidFrom.Equal(s.day) || cur.AmountID == old.AmountID {
		t.Fatal("当前待遇未按生效日另建", cur.ValidFrom)
	}
	if db.HcmPerSliceProof.Query().Where(hcmpersliceproof.PayID(old.ID)).CountX(ctx) == 0 {
		t.Fatal("原签发引用被删除")
	}
	if db.HcmPerSliceProof.Query().Where(hcmpersliceproof.PayID(cur.ID)).ExistX(ctx) {
		t.Fatal("原签发被回填到新行")
	}
	return cur
}

// nextIssue47 再签发次月工资片，证明新签发采用新行且不再回写原片。
func (s *salary47) nextIssue47(t *testing.T, cur *ent.HcmPerPay) {
	t.Helper()
	month := s.day.AddDate(0, 1, 0).Format("2006-01")
	s.issueMonth47(t, month)
	if n := s.adoptSlices47(t, cur); n == 0 {
		t.Fatal("次月签发未产生切片")
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	if s.db.Client.HcmPerSliceProof.Query().Where(hcmpersliceproof.PayID(cur.ID)).CountX(ctx) == 0 {
		t.Fatal("新签发未指向当前待遇行")
	}
}

// issueMonth47 用真实预览快照签发指定工资月，业务日与审批人资格不变。
func (s *salary47) issueMonth47(t *testing.T, month string) {
	t.Helper()
	a := s.approvalEnv
	ctx := viewer.NewSystemViewerContext(t.Context())
	seg := a.db.Client.HcmPerSegment.Query().OnlyX(ctx)
	q := object{"month": month, "company": "co1", "bookId": fmt.Sprint(a.book.ID), "payGroup": seg.PayGroup}
	// 只有可采用且带真实快照的预览才能进入签发。
	preview := payrollPreview(t, a.checker, q, 200)
	snapshot, ok := preview["snapshot"].(string)
	if preview["eligible"] != true || !ok || snapshot == "" {
		t.Fatal("工资月不可采用或缺少快照", month, preview["issues"])
	}
	// 签发走真实受理与进度回查，成功后切片在库。
	srv := httptest.NewServer(a.checker.http)
	defer srv.Close()
	request := exportCreateBody(q, snapshot)
	accepted := requireExportAccepted(t, exportPost(srv, a.checker.token, exportCreatePath, request), request)
	requireExportCompleted(t, srv, a.checker.token, accepted)
}

// workUse47 旧入职夹具没有第 6 批的工作主号，按真实雇佣字段补一份工作用途主号。
func (s *salary47) workUse47(t *testing.T, pay *ent.HcmPerPay) *ent.HcmPerStaffUse {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	if rows := db.HcmPerStaffUse.Query().Where(hcmperstaffuse.EmploymentID(pay.EmploymentID), hcmperstaffuse.Role("WORK")).AllX(ctx); len(rows) > 0 {
		return rows[0]
	}
	job := db.HcmPerEmployment.GetX(ctx, pay.EmploymentID)
	owner := db.HcmPerStaffOwner.Create().SetTenantID(job.TenantID).SetCompanyKey(job.EmployerKey).SetStaffNo(job.EmploymentNo).
		SetSubjectKey(fmt.Sprint(job.PersonID)).SetProofKey("proof").SetRevisionID(pay.RevisionID).SaveX(ctx)
	return db.HcmPerStaffUse.Create().SetTenantID(job.TenantID).SetOriginBookID(job.OriginBookID).SetRevisionID(pay.RevisionID).
		SetCompanyKey(job.EmployerKey).SetPersonID(job.PersonID).SetEmploymentID(job.ID).SetOwnerID(owner.ID).SetRole("WORK").
		SetValidFrom(job.ValidFrom).SaveX(ctx)
}

// adoptSlices47 按真实签发证据登记该待遇段的切片引用，返回登记片数。
func (s *salary47) adoptSlices47(t *testing.T, pay *ent.HcmPerPay) int {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	seg := db.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(pay.EmploymentID)).OnlyX(ctx)
	rows := db.HcmPerSlice.Query().Where(hcmperslice.SegmentID(seg.ID)).AllX(ctx)
	use := db.HcmPerStaffUse.Query().Where(hcmperstaffuse.EmploymentID(pay.EmploymentID), hcmperstaffuse.Role("WORK"),
		hcmperstaffuse.ReplacedByIsNil()).OnlyX(ctx)
	tx, err := db.Tx(ctx)
	ensure(t, err)
	// 每片按原待遇和工作主号登记一次引用，重复调用不追加。
	for _, r := range rows {
		if tx.HcmPerSliceProof.Query().Where(hcmpersliceproof.SliceID(r.ID)).ExistX(ctx) {
			continue
		}
		tx.HcmPerSliceProof.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetSliceID(r.ID).SetPayID(pay.ID).
			SetUseID(use.ID).SetRevisionID(pay.RevisionID).SetSourceRows([]byte(`{"rows":[]}`)).
			SetBasisDigest(strings.Repeat("b", 64)).SaveX(ctx)
	}
	ensure(t, tx.Commit())
	return db.HcmPerSliceProof.Query().Where(hcmpersliceproof.PayID(pay.ID)).CountX(ctx)
}
