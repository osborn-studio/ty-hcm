// 旧指派退回后由经办人另行开稿，已办决定只能回读原修订。
package server_test

import (
	"crypto/rand"
	"maps"
	"reflect"
	"slices"
	"testing"
)

// TestPER0018RevisedReturn 重开后未送审和已重送都只能查第一版退回，不能凭旧键写入。
func TestPER0018RevisedReturn(t *testing.T) {
	for _, stage := range []string{"draft", "sent"} {
		t.Run(stage, func(t *testing.T) {
			a := approvalSetup(t)
			q := approvalAction(a.submitApproval(t), "RETURN")
			q["reason"] = "请更正到岗日"
			out := approvalConfirm(t, a.checker, q)
			fresh := approvalConfirm(t, a.reader, approvalAction(out, "REVISE"))
			// 第二版是否已有冻结规则均不影响第一版的决定。
			if stage == "sent" {
				approvalConfirm(t, a.reader, approvalAction(fresh, "SUBMIT"))
			}
			cutover18(t, a)
			a.checkPastReturn18(t, q, out)
		})
	}
}

// checkPastReturn18 原决定按同一身份、原号和原文回读，不恢复旧写入。
func (a *approvalEnv) checkPastReturn18(t *testing.T, q, returned object) {
	t.Helper()
	before := legacyCounts18(t, a.fixture)
	got := a.checker.call(t, approvalPath+"change", q, 200)
	if !reflect.DeepEqual(got, returned) || got["state"] != "RETURNED" || got["revisionNo"] != "1" {
		t.Fatal("退回回查混入后继稿件或后续受理")
	}
	// 变更内容和换请求号均不能受理。
	bad := maps.Clone(q)
	bad["reason"] = "其他退回理由"
	a.checker.call(t, approvalPath+"change", bad, 409)
	bad = maps.Clone(q)
	bad["requestId"] = rand.Text()
	a.checker.call(t, approvalPath+"change", bad, 409)
	if !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("历史退回回查产生了写入")
	}
	a.revokeApproval(t)
	a.checker.call(t, approvalPath+"change", q, 403)
}

// finalReturn18 接收后允许由终审节点按两店权限退回。
func finalReturn18(items []object) []object {
	items = transferItems(items)
	fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "assignment": []string{"read"}}
	return append(items, object{"id": "per.transfer_return", "resource": "personnel", "action": "transfer_return",
		"name": "调动退回", "objects": items[0]["objects"], "profile": approvalProfile("return", fields)})
}

// TestPER0018RevisedReceive 接收完成后终审退回，手动重开不能让原接收人取到终审字段。
func TestPER0018RevisedReceive(t *testing.T) {
	a := setupTransferItems(t, true, finalReturn18)
	a.transferGrant(t, a.account, "transfer_return", "a")
	a.transferGrant(t, a.account, "transfer_return", "b")
	a.allowPeriod(t, "", "")
	draft := a.reader.call(t, transferPath+"create", a.source(t, "co1", a.day), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	q := approvalAction(sent, "APPROVE")
	first := approvalConfirm(t, a.checker, q)
	// 同一人先接收再退回，两个决定仅由当时的命令区分。
	back := approvalAction(first, "RETURN")
	back["reason"] = "再次核实岗位"
	out := approvalConfirm(t, a.checker, back)
	approvalConfirm(t, a.reader, approvalAction(out, "REVISE"))
	cutover18(t, a.approvalEnv)
	before := legacyCounts18(t, a.fixture)
	got := a.checker.call(t, approvalPath+"change", q, 200)
	checkReception15(t, got)
	if got["revisionId"] != first["revisionId"] || got["state"] != "RETURNED" || !reflect.DeepEqual(got["data"], first["data"]) || !slices.Equal(before, legacyCounts18(t, a.fixture)) {
		t.Fatal("接收决定回查串版、改写原单或未按原范围返回")
	}
}
