// 接收节点退回只允许查原接收投影，不得借自动开稿取得两侧任职。
package server_test

import (
	"reflect"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// receiverReturns15 接收店在首步单独核准退回权，终审仍需两个门店的授权。
func receiverReturns15(items []object) []object {
	items = routeItems15(items)
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "assignment": []string{"read"}}
	profile := approvalProfile("return", fields)
	profile["node"] = "receive"
	return append(items, object{"id": "per.transfer_return", "resource": "personnel", "action": "transfer_return",
		"name": "接收退回", "objects": items[0]["objects"], "profile": profile})
}

// TestPER0015ReceiverReturnReplay 独立接收人退回后，首次回执和原号重试均只能核对接收字段。
func TestPER0015ReceiverReturnReplay(t *testing.T) {
	a := routeCatalog15(t, receiverReturns15)
	a.routeGrants15(t, "transfer")
	receiver := a.approvalAgent(t, "approve")
	id := a.db.Client.User.Query().Where(user.Username("approval_agent")).OnlyIDX(viewer.NewSystemViewerContext(t.Context()))
	a.transferGrant(t, id, "transfer_receive", "b")
	grant := a.transferGrant(t, id, "transfer_return", "b")
	// 甲店送审，乙店独立接收人在第一步退回。
	a.publish11(t, a.routeConfig11(t, "transfer", routeSteps11("m3")), 0)
	draft, _ := (storeRoute15{"TRANSFER", false}).register(t, a)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	q := approvalAction(sent, "RETURN")
	q["reason"] = "接收岗位需核实"
	checkReturnReplay15(t, receiver, q)
	// 撤掉原退回权，保留接收权不能再查决定。
	revoke := directRequest(t, a.fixture, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, a.fixture, revoke)
	receiver.call(t, approvalPath+"change", q, 403)
}

// checkReturnReplay15 对同一接收身份核对三次字段，并逐项比较后继回执。
func checkReturnReplay15(t *testing.T, receiver *fixture, q object) {
	t.Helper()
	checkReception15(t, receiver.call(t, approvalPath+"preview", q, 200))
	first := approvalConfirm(t, receiver, q)
	checkReception15(t, first)
	// 新草稿的初始定位不能替代原接收授权。
	again := receiver.call(t, approvalPath+"change", q, 200)
	checkReception15(t, again)
	if first["revisionNo"] != "2" || first["state"] != "DRAFT" || first["version"] != "1" || !reflect.DeepEqual(first, again) {
		t.Fatal("接收退回的后继修订或可见字段发生变化")
	}
}
