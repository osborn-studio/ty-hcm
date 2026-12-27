// 借调经办、审批和名册读取逐店单独授权。
package server_test

import (
	"crypto/rand"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// loanItems 使用独立的申请和审批权限。
func loanItems(items []object) []object {
	items = transferItems(items)
	stores := append(items[0]["objects"].([]object), object{"id": "c", "kind": "STORE", "name": "三店", "key": "4003", "group": ""})
	for _, it := range items {
		it["objects"] = stores
	}
	for _, it := range items {
		// 复用测试中的双店字段，批准事项独立。
		switch it["action"] {
		case "transfer", "transfer_approve":
			action := "secondment"
			if it["action"] == "transfer_approve" {
				action += "_approve"
			}
			items = append(items, object{"id": "per." + action, "action": action, "name": "支援" + action, "resource": "personnel", "objects": it["objects"], "profile": it["profile"]})
		case "roster":
			it["profile"].(object)["fields"].(object)["fte"] = []string{"read"}
		}
	}
	return receptionItems15(items, "secondment")
}

// loanSetup 调动及入职之外独立发布接收资格。
func loanSetup(t *testing.T) *transferEnv {
	t.Helper()
	a := setupTransferItems(t, true, loanItems)
	a.allowPeriod(t, "", "")
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.userID, "secondment", store)
		a.transferGrant(t, a.account, "secondment_approve", store)
	}
	q := a.crossRule15(t, "secondment", "b")
	a.call(t, loanPath+"publish", q, 200)
	return a
}

// loanSpec 支援来源含独立的接收凭据和原始实占，不创建第二个单位。
func (a *transferEnv) loanSpec(t *testing.T) object {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := a.db.Client.HcmPerSegment.Query().Where(hcmpersegment.Kind("PRIMARY"), hcmpersegment.ValidUntilIsNil()).OnlyX(ctx)
	target := a.destination("co1")
	target["payGroup"] = row.PayGroup
	return object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "employmentNo": a.job, "store": fmt.Sprint(row.OrgID), "axis": "SECONDMENT",
		"effectiveOn": a.day.Format(time.DateOnly), "last": a.day.AddDate(0, 0, 2).Format(time.DateOnly), "service": "PER_ADDITIONAL", "authority": "LOCAL", "owner": "hr-office",
		"parentSegment": row.SegmentNo, "parentOccupancy": row.OccupancyKey, "share": row.ShareKey, "amount": row.Fte, "target": target}
}

// loanSource 仅对照核准版本和来源登记，不从客户端获取工资或岗位事实。
func (a *transferEnv) loanSource(t *testing.T, spec object) object {
	t.Helper()
	key := "aux-" + rand.Text()
	a.policy(t, "APPROVAL", "additional-"+key, spec)
	obj := map[string]string{"4001": "a", "4002": "b"}[spec["store"].(string)]
	return object{"objectId": obj, "axis": spec["axis"], "effectiveOn": spec["effectiveOn"], "sourceKey": key, "sourceVersion": "1", "requestId": rand.Text()}
}

// loanApply 两侧共同审批后，重放不能产生第二份任职。
func (a *transferEnv) loanApply(t *testing.T, spec object) {
	t.Helper()
	a.applyAdditional(t, spec, a.loanSource(t, spec))
}

// applyAdditional 受理、批准、派发和重放均走真实登录接口。
func (a *transferEnv) applyAdditional(t *testing.T, spec, q object) {
	t.Helper()
	draft := a.reader.call(t, loanPath+"create", q, 200)
	if draft["assignmentLast"] != spec["last"] {
		t.Fatal("缺少任职末日")
	}
	// 同一确认再次投递只能取回结果。
	row := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	row = a.receive15(t, row)
	out := approvalConfirm(t, a.checker, approvalAction(row, "APPROVE"))
	cmd := entryAction(out, "DISPATCH")
	if got := approvalConfirm(t, a.reader, cmd); got["execution"] != "APPLIED" {
		t.Fatal("未生效", got["execution"], got["issue"])
	}
	a.reader.call(t, approvalPath+"change", cmd, 200)
}

// TestPERSecondmentLoan 核对主职继续、支援起止和不重复占用。
func TestPERSecondmentLoan(t *testing.T) {
	a := loanSetup(t)
	a.loanApply(t, a.loanSpec(t))
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := a.db.Client
	parent := db.HcmPerSegment.Query().Where(hcmpersegment.Kind("PRIMARY")).OnlyX(ctx)
	child := db.HcmPerSegment.Query().Where(hcmpersegment.Kind("SECONDMENT")).OnlyX(ctx)
	if child.ParentID == nil || *child.ParentID != parent.ID || parent.ValidUntil != nil || child.ValidUntil == nil || !child.ValidUntil.Equal(a.day.AddDate(0, 0, 3)) {
		t.Fatal("父段或支援时间错误")
	}
	a.checkReceiving(t, *child.ValidUntil)
}

// checkReceiving 原店保持唯一实占，接收店不能读到原职。
func (a *transferEnv) checkReceiving(t *testing.T, end time.Time) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerSeat.Query().OnlyX(ctx).State != "USED" {
		t.Fatal("重复实占")
	}
	a.transferGrant(t, a.account, "roster", "b")
	q := object{"day": a.day.Format(time.DateOnly), "grain": "SEGMENT"}
	if oneRoster(t, rosterQuery(t, a.checker, q))["kind"] != "SECONDMENT" {
		t.Fatal("接收店应只见支援")
	}
	// 接收店只能看到支援期。
	q["day"] = end.Format(time.DateOnly)
	if sizeOf(rosterQuery(t, a.checker, q)["items"]) != 0 || oneRoster(t, rosterQuery(t, a.reader, q))["kind"] != "PRIMARY" {
		t.Fatal("支援结束未保留原职")
	}
}

// TestPERSecondmentPeriod 真实名册取全部获权段，不能从分页或门店小计推导份额。
func TestPERSecondmentPeriod(t *testing.T) {
	a := loanSetup(t)
	a.loanApply(t, a.loanSpec(t))
	a.transferGrant(t, a.userID, "roster", "b")
	q := object{"month": a.day.Format("2006-01"), "grain": "SEGMENT", "size": 1}
	page := rosterQuery(t, a.reader, q)
	if page["people"] != float64(1) || page["employments"] != float64(1) || page["segments"] != float64(2) {
		t.Fatal("获权正式任职计数错误", page["segments"])
	}
	parts, _ := page["ftePeriods"].([]any)
	if len(parts) != 3 {
		t.Fatal("应按支援首末边界切为三段", len(parts))
	}
	// 每一切片只有一个核准份额。
	for _, part := range parts {
		if part.(object)["value"] != "1" {
			t.Fatal("重复计算支援")
		}
	}
}

// TestPERSecondmentHidden 接收店不能看原职，但回查时仍应发现原额已经失效。
func TestPERSecondmentHidden(t *testing.T) {
	a := loanSetup(t)
	a.loanApply(t, a.loanSpec(t))
	a.transferGrant(t, a.account, "roster", "b")
	q := object{"day": a.day.Format(time.DateOnly), "grain": "SEGMENT"}
	if oneRoster(t, rosterQuery(t, a.checker, q))["kind"] != "SECONDMENT" {
		t.Fatal("无支援任职")
	}
	// 独立隔离事务模拟原额更正为支援日前即已释放。
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmPerSeat.Update().SetState("RELEASED").SetValidUntil(a.day).SetReleaseRef("cancelled").SetReleasedAt(time.Now()).AddVersion(1).ExecX(ctx)
	a.checker.call(t, rosterPath+"list", q, 409)
}
