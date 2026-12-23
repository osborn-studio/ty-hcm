// 工资预览按真实调店和门店授权裁剪，新增权限立即使旧快照失效。
package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPERSlicesScope 核验甲店原段、乙店空集快照和授权后的真实新段。
func TestPERSlicesScope(t *testing.T) {
	a := setupTransferItems(t, true, payrollTransferItems)
	applyPayrollTransfer(t, a)
	// 甲店只能读取一日至十五日的原工资组片段。
	old := payrollPreview(t, a.reader, payrollTransferQuery(a, "pay1"), 200)
	checkPayrollOldSegment(t, a, old)
	q := payrollTransferQuery(a, "pay2")
	empty := payrollPreview(t, a.reader, q, 200)
	requirePayrollEmptyScope(t, empty)
	// 新增乙店名册权后，空集旧快照不得带出真实新段。
	a.transferGrant(t, a.userID, "roster", "b")
	q["snapshot"] = empty["snapshot"]
	payrollPreview(t, a.reader, q, 409)
	delete(q, "snapshot")
	checkPayrollNewSegment(t, a, payrollPreview(t, a.reader, q, 200))
}

// payrollTransferItems 保留调动目录，只扩展工资预览所需名册字段。
func payrollTransferItems(items []object) []object {
	items = transferItems(items)
	// 只修改本用例自己的名册授权目录。
	for _, item := range items {
		if item["id"] != "per.roster" {
			continue
		}
		fields := item["profile"].(object)["fields"].(object)
		// 逐项补齐计算和来源回读所需的只读字段。
		for _, key := range []string{"kind", "worksite", "orgId", "orgVersion", "share", "fte", "payor", "currency", "bookId"} {
			fields[key] = []string{"read"}
		}
	}
	return items
}

// applyPayrollTransfer 通过真实审批和执行在十六日完成同雇主调店。
func applyPayrollTransfer(t *testing.T, a *transferEnv) {
	t.Helper()
	a.allowPeriod(t, "", "")
	out := a.authorize(t, "co1", a.day)
	got := approvalConfirm(t, a.reader, entryAction(out, "DISPATCH"))
	if got["execution"] != "APPLIED" {
		t.Fatal("调店未实际生效", got["execution"], got["issue"])
	}
}

// payrollTransferQuery 以当前主账套和调店月份构造真实请求。
func payrollTransferQuery(a *transferEnv, group string) object {
	return object{"month": a.day.Format("2006-01"), "company": "co1", "bookId": fmt.Sprint(a.book.ID), "payGroup": group}
}

// checkPayrollOldSegment 原段月内片截止十五日，统计不含乙店新段。
func checkPayrollOldSegment(t *testing.T, a *transferEnv, reply object) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	segment := a.db.Client.HcmPerSegment.Query().Where(hcmpersegment.OrgID(4001)).OnlyX(ctx)
	first, last := a.day.AddDate(0, 0, -15), a.day.AddDate(0, 0, -1)
	want := object{"segmentNo": segment.SegmentNo, "payGroup": "pay1", "store": "4001",
		"first": first.Format(time.DateOnly), "last": last.Format(time.DateOnly),
		"monthFirst": first.Format(time.DateOnly), "monthLast": last.Format(time.DateOnly)}
	// 同时核对获权计数、批准摘要和隐藏详情。
	checkPayrollSourceFields(t, oneRoster(t, reply), want)
	requirePayrollSingle(t, reply, true)
	requirePayrollRowDigest(t, oneRoster(t, reply))
	requirePayrollNoHiddenTransfer(t, reply)
}

// requirePayrollSingle 核对一条完整可见片段或汇总账套的只读片段。
func requirePayrollSingle(t *testing.T, reply object, eligible bool) {
	t.Helper()
	// 五类计数均只统计当前获权单片。
	for _, key := range []string{"people", "employments", "segments", "payable", "rows"} {
		if reply[key] != float64(1) {
			t.Fatal("单片工资预览统计错误", key, reply[key])
		}
	}
	// 可采用时不得携带问题；不可采用允许 ProtoJSON 省略 false。
	if eligible && (reply["eligible"] != true || sizeOf(reply["issues"]) != 0) {
		t.Fatal("完整单片未标记可采用", reply["eligible"], reply["issues"])
	}
	if !eligible && reply["eligible"] != nil && reply["eligible"] != false {
		t.Fatal("只读跨账片段被标记可采用")
	}
	snapshot, ok := reply["snapshot"].(string)
	if !ok || snapshot == "" {
		t.Fatal("单片预览缺少快照")
	}
}

// requirePayrollEmptyScope 隐藏的新工资组不得泄露行、计数或可采用结论。
func requirePayrollEmptyScope(t *testing.T, reply object) {
	t.Helper()
	// 默认省略与显式零值都视为零计数。
	for _, key := range []string{"people", "employments", "segments", "payable", "rows"} {
		if reply[key] != nil && reply[key] != float64(0) {
			t.Fatal("空集泄露隐藏计数", key, reply[key])
		}
	}
	if sizeOf(reply["items"]) != 0 || reply["eligible"] != nil && reply["eligible"] != false {
		t.Fatal("空集出现隐藏行或可采用结论")
	}
	// 即使空集也必须签发可供后续复验的非空快照。
	snapshot, ok := reply["snapshot"].(string)
	if !ok || snapshot == "" {
		t.Fatal("空集快照缺失或为空")
	}
	requirePayrollNoHiddenTransfer(t, reply)
}

// requirePayrollNoHiddenTransfer 拒绝新工资组、段号、门店和岗位的任何投影。
func requirePayrollNoHiddenTransfer(t *testing.T, reply object) {
	t.Helper()
	raw, err := json.Marshal(reply)
	ensure(t, err)
	// 对受控响应整体检查隐藏标识。
	for _, hidden := range []string{"pay2", "segment-02", "4002", "post2"} {
		if bytes.Contains(raw, []byte(hidden)) {
			t.Fatal("响应泄露未获权调店详情", hidden)
		}
	}
}

// payrollNewSegmentSource 从真实任职及批准修订形成乙店片段期望。
func payrollNewSegmentSource(t *testing.T, a *transferEnv) object {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	segment := db.HcmPerSegment.Query().Where(hcmpersegment.SegmentNo("segment-02")).OnlyX(ctx)
	revision := db.HcmRevision.GetX(ctx, segment.RevisionID)
	return object{"segmentNo": segment.SegmentNo, "payGroup": "pay2", "store": "4002", "position": "post2",
		"first": a.day.Format(time.DateOnly), "last": "", "monthFirst": a.day.Format(time.DateOnly),
		"monthLast": payrollMonthEnd(t, a.day.Format("2006-01")), "caseId": fmt.Sprint(revision.CaseID),
		"revisionId": fmt.Sprint(revision.ID), "approvalVersion": fmt.Sprint(revision.RevisionNo),
		"bookId": fmt.Sprint(segment.OriginBookID)}
}

// checkPayrollNewSegment 获权后可采用乙店真实段，且期间与批准依据一致。
func checkPayrollNewSegment(t *testing.T, a *transferEnv, reply object) {
	t.Helper()
	row := oneRoster(t, reply)
	checkPayrollSourceFields(t, row, payrollNewSegmentSource(t, a))
	requirePayrollSingle(t, reply, true)
	requirePayrollRowDigest(t, row)
	if row["nonPayable"] != nil && row["nonPayable"] != false {
		t.Fatal("完整新段被标记为不可计薪")
	}
}
