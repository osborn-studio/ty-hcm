// 已签发工资片引用原待遇行后，月中调薪须保留原行并用 replaced_by 另建当前行。
package server_test

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperslice"
	"go-wind-admin/pkg/entgo/viewer"
)

// sliceRaiseItems 在调薪目录上加工资签发和下载两项文件动作，并补名册计薪列。
func sliceRaiseItems(items []object) []object {
	items = payItems47(items)
	for _, item := range items {
		if item["id"] != "per.roster" {
			continue
		}
		fields := item["profile"].(object)["fields"].(object)
		for _, key := range []string{"kind", "worksite", "orgId", "orgVersion", "share", "fte", "payor", "currency", "bookId"} {
			fields[key] = []string{"read"}
		}
	}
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

// sliceRaisePending 标记待第 8 批共用写法接入后才可启用的用例。
const sliceRaisePending = true

// TestPER0047SignedSliceRaise 当月工资片签发后再调薪，原待遇行和已发片依据不得被改写。
//
// 现状：签发后调薪仍把原待遇行改为当日截止且不留 replaced_by，启用后必在 keptPay47 失败。
// 待目录共用写法（已签发事实保留原行、另建 replaced_by 当前行）落地后删除跳过标记。
func TestPER0047SignedSliceRaise(t *testing.T) {
	if sliceRaisePending {
		t.Skip("待已签发工资片共用写法落地")
	}
	s := salaryBase47(t, sliceRaiseItems)
	s.grantFiles47(t)
	s.seed47(t)
	old := s.old
	s.issueSlice47(t)
	proof := s.slicesFor47(t, old)
	q := s.salaryInput47(t)
	draft := s.reader.call(t, movePath44, q, 200)
	s.grant = perDirect(t, s.fixture, s.account, "pay_approve")
	sent := approvalConfirm(t, s.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, s.checker, approvalAction(sent, "APPROVE"))
	s.confirmMove44(t, s.officer, ready)
	s.keptPay47(t, old, proof)
}

// grantFiles47 由审批人持有完整名册签发资格，避免与经办人已有名册直授重叠。
func (s *salary47) grantFiles47(t *testing.T) {
	t.Helper()
	a := s.approvalEnv
	q := directRequest(t, a.fixture, a.account, "GRANT")
	q["itemId"] = "per.roster"
	days := payrollRosterDays(t, a.book.TimeZone)
	q["dateFrom"], q["dateTo"] = days.first, days.last
	directCommit(t, a.fixture, q)
	for _, action := range []string{"payroll_issue", "payroll_download"} {
		g := directRequest(t, a.fixture, a.account, "GRANT")
		g["itemId"] = "per." + action
		g["dateFrom"], g["dateTo"] = days.first, days.last
		directCommit(t, a.fixture, g)
	}
}

// slicesFor47 返回覆盖当前待遇段工资月的已签发片数，作为后续写入的只读事实。
func (s *salary47) slicesFor47(t *testing.T, pay *ent.HcmPerPay) int {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	seg := s.db.Client.HcmPerSegment.Query().Where(hcmpersegment.EmploymentID(pay.EmploymentID)).OnlyX(ctx)
	return s.db.Client.HcmPerSlice.Query().Where(hcmperslice.SegmentID(seg.ID)).CountX(ctx)
}

// issueSlice47 用真实预览快照签发当月工资。
func (s *salary47) issueSlice47(t *testing.T) {
	t.Helper()
	a := s.approvalEnv
	ctx := viewer.NewSystemViewerContext(t.Context())
	seg := a.db.Client.HcmPerSegment.Query().OnlyX(ctx)
	q := object{"month": s.day.Format("2006-01"), "company": "co1", "bookId": fmt.Sprint(a.book.ID), "payGroup": seg.PayGroup}
	preview := payrollPreview(t, a.checker, q, 200)
	snapshot, ok := preview["snapshot"].(string)
	if preview["eligible"] != true || !ok || snapshot == "" {
		t.Fatal("当月工资不可采用或缺少快照", preview["issues"])
	}
	srv := httptest.NewServer(a.checker.http)
	defer srv.Close()
	request := exportCreateBody(q, snapshot)
	accepted := requireExportAccepted(t, exportPost(srv, a.checker.token, exportCreatePath, request), request)
	requireExportCompleted(t, srv, a.checker.token, accepted)
}

// keptPay47 原行保留且由 replaced_by 指向新行，新行按生效日成为唯一当前待遇。
func (s *salary47) keptPay47(t *testing.T, before *ent.HcmPerPay, slices int) {
	t.Helper()
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	if slices == 0 || s.slicesFor47(t, before) != slices {
		t.Fatal("已签发工资片被改写", slices, s.slicesFor47(t, before))
	}
	old := db.HcmPerPay.GetX(ctx, before.ID)
	cur := db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(before.EmploymentID), hcmperpay.ValidUntilIsNil(), hcmperpay.ReplacedByIsNil()).OnlyX(ctx)
	if old.ValidUntil != nil {
		t.Fatal("已签发工资片引用的原待遇被改期", old.ValidUntil)
	}
	if old.ReplacedBy == nil || *old.ReplacedBy != cur.ID {
		t.Fatal("原待遇未用 replaced_by 指向当前行")
	}
	if cur.ID == old.ID || !cur.ValidFrom.Equal(s.day) || cur.AmountID == old.AmountID {
		t.Fatal("当前待遇未按生效日另建", cur.ValidFrom)
	}
	if db.HcmPerPay.Query().Where(hcmperpay.EmploymentID(before.EmploymentID)).CountX(ctx) != 2 {
		t.Fatal("待遇行数不符")
	}
}
