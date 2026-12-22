// 核对原请求结果的纯逻辑测试。
package flow

import (
	"bytes"
	"encoding/gob"
	"strings"
	"testing"
)

// C20 已按请求键定位到历史结果，必须先验读取权，再比较摘要。
func TestExecutionReplay(t *testing.T) {
	saved := Request{TenantID: 1, BookID: 12, ActorKey: "user-and-binding", ActionCode: "approve", ObjectKey: "task", RequestKey: "command", Digest: strings.Repeat("a", 64)}
	requireError(t, Replay(saved, saved, true), nil)
	requireError(t, Replay(saved, saved, false), ErrForbidden)
	// 同键异参拒绝，即使旧命令已办理。
	changed := saved
	changed.Digest = strings.Repeat("b", 64)
	requireError(t, Replay(saved, changed, true), ErrConflict)
	// 换绑不继承旧记录，不显示旧请求是否匹配。
	changed.ActorKey = "rebound"
	requireError(t, Replay(saved, changed, true), ErrForbidden)
}

// C20 相同指令的已生效状态经序列化、重载后仍不可重发。
func TestExecutionReload(t *testing.T) {
	e := checking(t)
	done := confirm(t, e, receipt(e, "APPLIED"), "APPLIED")
	// 用字节流模拟仓储重新装载，同一条执行指令已经生效。
	var buf bytes.Buffer
	requireError(t, gob.NewEncoder(&buf).Encode(done), nil)
	var loaded Execution
	requireError(t, gob.NewDecoder(&buf).Decode(&loaded), nil)
	// 不同请求号也不能再次发出同一项已生效业务。
	rejectExecution(t, loaded, command(loaded, "DISPATCH"), ErrState)
	// 重载后重复回查也不得产生额外结果。
	if confirm(t, loaded, receipt(e, "APPLIED"), "APPLIED") != loaded {
		t.Fatal("重复核对产生第二次变更")
	}
}
