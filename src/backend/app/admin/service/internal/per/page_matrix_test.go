// 按需求 6.12 独立列举查看权限，核对现有职责矩阵。
package per

import (
	"strings"
	"testing"
)

// TestPERPage0003Matrix 五列顺序为经办、审批、店长、到岗、本人，末列为接收店负责人。
func TestPERPage0003Matrix(t *testing.T) {
	m := InitialFieldMatrix()
	rows := map[string]string{
		"111111": "name position date",
		"111110": "phone company department store supervisor relation",
		"110110": "identity.kind identity.number identity.photo confirmation",
		"100010": "bank.name bank.number bank.holder bank.photo",
		"110010": "registration materials salary",
		"111001": "staffNo",
		"111000": "status history.position balance exemptReason handover",
		"110000": "history.salary payGroup proxyReason confirmationDetail opinion exitReason exitExplanation changeProof",
		"000010": "entryResult fillHint",
		"111100": "verification verified arrivalDate absenceReason",
		"100000": "note",
	}
	// 覆盖全部叶子，新增字段必须重新核准。
	verifyMatrix3(t, m, rows)
}

// verifyMatrix3 逐项校验，接收店负责人不借店长默认范围读取其他资料。
func verifyMatrix3(t *testing.T, m FieldMatrix, rows map[string]string) {
	total := 0
	for mask, fields := range rows {
		for _, key := range strings.Fields(fields) {
			total++
			for i, action := range []string{"handle", "approvalView", "storeView", "arrivalView", "selfView", "receive"} {
				if m.Allows(action, key, false) != (mask[i] == '1') {
					t.Errorf("%s %s", action, key)
				}
			}
		}
	}
	if total != len(m["handle"]) {
		t.Fatalf("覆盖 %d 项，目录 %d 项", total, len(m["handle"]))
	}
}
