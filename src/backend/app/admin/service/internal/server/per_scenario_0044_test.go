// PRD P12、P69 的同一原单恢复和兼岗边界，保留真实授权、工号及审计链。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPER0044KeepPart 同店换主岗不动原兼岗，包括生效期内的实际席位和责任。
func TestPER0044KeepPart(t *testing.T) {
	a, officer := arrival48(t)
	part := a.extra48(t, "kept", nil)
	c := storeRoute15{"TRANSFER", true}
	target := c.source(t, a.transferEnv, c.target(t, a.transferEnv))
	a.localPost44(t, target)
	sent := a.sentMove44(t, a.paidInput48(t, target, "co1"))
	ready := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	a.confirmMove44(t, officer, ready)
	a.checkPart48(t, part, false)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmPerSegment.Query().Where(hcmpersegment.Kind("PRIMARY"), hcmpersegment.ValidUntilIsNil()).OnlyX(ctx).SegmentNo != "own-segment" ||
		db.HcmPerSeat.Query().Where(hcmperseat.State("USED")).CountX(ctx) != 2 {
		t.Fatal("同店切主岗未保留兼岗独立实占")
	}
}

// TestPER0044RestoreOwner 临时失权必须等原人补齐资格后再办，同一批准只交割一次。
func TestPER0044RestoreOwner(t *testing.T) {
	a, officer := arrival48(t)
	ready := a.approveArrival48(t, a.paidInput48(t, a.source(t, "co2", a.day), "co2"))
	cmd := pendingAction(t, officer, entryAction(ready, "DISPATCH"))
	revoke := directRequest(t, a.fixture, a.userID, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = a.grant["id"], a.grant["version"]
	directCommit(t, a.fixture, revoke)
	officer.call(t, approvalPath+"change", cmd, 409)
	blocked := approvalConfirm(t, officer, entryAction(ready, "BLOCK"))
	officer.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 409)
	// 由同一经办人补回接收公司授权，审批人不能代执行。
	a.transferGrant(t, a.userID, "transfer", "b")
	a.checker.call(t, approvalPath+"preview", entryAction(blocked, "RESTORE"), 403)
	resumed := approvalConfirm(t, officer, entryAction(blocked, "RESTORE"))
	a.confirmMove44(t, officer, resumed)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if ready["caseId"] != resumed["caseId"] || db.HcmPerEmployment.Query().CountX(ctx) != 2 || db.HcmPerSeat.Query().Where(hcmperseat.State("USED")).CountX(ctx) != 1 {
		t.Fatal("恢复时换单或重复办理")
	}
}
