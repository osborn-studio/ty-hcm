// 切换后用正式双人配置走合拆入口，不从旧来源、批准件或手填的工作行起步。
package server_test

import (
	"crypto/rand"
	"testing"
)

const pairPath29 = "enterprise-personnel-records/"

// TestPER0029FormalAdmission 登录和选账完整时仍先核合拆独立职责，不能透露另一份档案是否存在。
func TestPER0029FormalAdmission(t *testing.T) {
	x := startFormal0037(t)
	q := object{"kind": "MERGE", "fromNumber": "P000037", "toNumber": "P000038", "objectId": "a", "reason": "合成历史归属核实", "requestId": rand.Text()}
	if got := personnelHTTPCode(t, x.reader, pairPath29+"open", q); got != 403 {
		t.Errorf("独立合并资格应在读取档案前核对，得到 %d", got)
	}
	// 撤销需指定批准合并的原修订，且不能退化为旧版更正来源。
	q["kind"] = "SPLIT"
	q["mergeRevisionId"] = "1"
	if got := personnelHTTPCode(t, x.checker, pairPath29+"open", q); got != 403 {
		t.Errorf("审批权不能代替拆回经办，得到 %d", got)
	}
	// 没有逐份核对时，不能通过空确认代替合拆决定。
	if got := personnelHTTPCode(t, x.reader, pairPath29+"review", object{}); got != 400 {
		t.Errorf("不完整核对必须拒绝，得到 %d", got)
	}
	if x.db.Client.HcmPerResolution.Query().ExistX(x.ctx) || x.db.Client.HcmPerDocket.Query().ExistX(x.ctx) {
		t.Fatal("拒绝申请后仍有合拆办理单或归属变更")
	}
}
