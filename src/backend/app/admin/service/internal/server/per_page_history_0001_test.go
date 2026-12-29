// 原单换版、报到消息和资料核验会影响可见结果，但不能增加逐行查询。
package server_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestPERPage0001Handled 退回后自动重开草稿，旧步骤仍可在已办理查看当时意见。
func TestPERPage0001Handled(t *testing.T) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	sent := approvalConfirm(t, x.reader, approvalAction(v.draft, "SUBMIT"))
	q := approvalAction(sent, "RETURN")
	q["reason"] = "请补本次资料"
	approvalConfirm(t, x.checker, q)
	desk := x.checker.call(t, approvalPath+"desk", object{"tab": "handled", "matter": "员工入职"}, 200)
	require.Equal(t, "1", desk["total"])
	row := desk["items"].([]any)[0].(object)
	require.Equal(t, "退回", row["decision"])
	require.NotEmpty(t, row["handledAt"])
	require.Equal(t, q["reason"], row["opinion"])
	require.NotContains(t, row["actions"], "APPROVE")
}

// TestPERPage0001Message 现场到店消息待核实期间未入职按钮与办理一起禁用。
func TestPERPage0001Message(t *testing.T) {
	_, a := approved0043(t)
	q := cancel0017(a.ready, "NO_SHOW")
	q["reason"] = "联系本人核实未到"
	require.Contains(t, pageList1(t, a.reader, "entries", object{})["actions"], "NO_SHOW")
	a.reader.call(t, approvalPath+"preview", q, 200)
	day := a.before.BusinessDate.Format(time.DateOnly)
	a.arrival42(t, "message", a.messageBody42(day, "90"), 200)
	a.reader.call(t, approvalPath+"preview", q, 409)
	require.NotContains(t, pageList1(t, a.reader, "entries", object{})["actions"], "NO_SHOW")
}

// TestPERPage0001VerifiedBatch 已核验的送审候选与完整姓名一起批量判定。
func TestPERPage0001VerifiedBatch(t *testing.T) {
	x := startFormal0037(t)
	var n atomic.Int32
	x.db.Client.Intercept(countNameQueries28(&n))
	var count [2]int32
	for i := range count {
		x.fillFormal0037(t, formalApplicant0037{Name: "合成送审"}.applicant0037(i+1))
		n.Store(0)
		out := x.reader.call(t, pageEntries1, object{"keyword": "合成送审", "tab": "等 HR 核验"}, 200)
		count[i] = n.Load()
		require.Len(t, out["items"], i+1)
	}
	// 同时包括批量原件结论、候选回避与授权资料解封。
	require.Equal(t, count[0], count[1])
	t.Logf("带当前逐项核验的入职查询次数 %v", count)
}
